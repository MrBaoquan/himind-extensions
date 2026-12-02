package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type assetDigest struct {
	Algorithm string `json:"algorithm"`
	Value     string `json:"value"`
}
type mediaAssetRef struct {
	Schema        string       `json:"schema"`
	CatalogID     string       `json:"catalog_id"`
	LibraryID     string       `json:"library_id"`
	AssetID       string       `json:"asset_id"`
	VersionID     string       `json:"version_id"`
	FileID        string       `json:"file_id"`
	ContentDigest *assetDigest `json:"content_digest,omitempty"`
	Role          string       `json:"role"`
}
type assetAccessInput struct {
	Ref       *mediaAssetRef `json:"ref,omitempty"`
	ID        string         `json:"id,omitempty"`
	LibraryID string         `json:"library_id,omitempty"`
}
type assetRecord struct {
	Ref          mediaAssetRef   `json:"ref"`
	EntryID      string          `json:"entry_id"`
	Title        string          `json:"title"`
	Kind         string          `json:"kind"`
	Bytes        int64           `json:"bytes"`
	HashState    string          `json:"hash_state"`
	Metadata     json.RawMessage `json:"metadata"`
	LicenseName  string          `json:"license_name"`
	LicenseURL   string          `json:"license_url,omitempty"`
	Availability string          `json:"availability"`
}

// Legacy imports deliberately start pending, even when the old sha256 column
// looks like a digest. An index value is not a current full-file verification.
func registerLegacyIdentity(tx *sql.Tx, entryID string) error {
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM media_members WHERE entry_id=?`, entryID).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	var library, kind, path, relative, hint, created string
	var bytes int64
	if err := tx.QueryRow(`SELECT library_id,kind,local_path,relative_path,sha256,bytes,adopted_at FROM library_items WHERE id=?`, entryID).Scan(&library, &kind, &path, &relative, &hint, &bytes, &created); err != nil {
		return err
	}
	asset, version, file := randomID("asset"), randomID("version"), randomID("file")
	if _, err := tx.Exec(`INSERT INTO media_assets VALUES(?,?,?,?)`, asset, kind, "legacy", created); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO media_files(id,bytes,storage_scope,hash_state,identity_hint,created_at) VALUES(?,?,?,'pending',?,?)`, file, bytes, library, hint, created); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO media_versions VALUES(?,?,?,?)`, version, asset, file, created); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO media_members VALUES(?,?,?,?)`, entryID, library, asset, version); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO media_aliases VALUES(?,?,?,?)`, "library:"+library, entryID, asset, version); err != nil {
		return err
	}
	var root string
	if err := tx.QueryRow(`SELECT root_uri FROM libraries WHERE id=?`, library).Scan(&root); err != nil && err != sql.ErrNoRows {
		return err
	}
	storage := "storage-" + library
	if root == "" || relative == "" || !isPathInside(root, path) {
		root = filepath.Dir(path)
		relative = filepath.Base(path)
		storage = randomID("storage")
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO media_storages(id,root_path) VALUES(?,?)`, storage, root); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO media_locations(id,file_id,storage_id,relative_path) VALUES(?,?,?,?)`, randomID("location"), file, storage, filepath.ToSlash(relative)); err != nil {
		return err
	}
	manifest, _ := json.Marshal(map[string]any{"schema": "himind.media-origin.v1", "legacy_entry_id": entryID, "provenance_incomplete": true})
	_, err := tx.Exec(`INSERT INTO media_origins VALUES(?,?,?,?,?,?,?)`, randomID("origin"), asset, version, "legacy:"+library, entryID, string(manifest), created)
	return err
}

func backfillAssetIdentities(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT li.id FROM library_items li LEFT JOIN media_members m ON m.entry_id=li.id WHERE m.entry_id IS NULL`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = registerLegacyIdentity(tx, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func getAssetRecord(db *sql.DB, in assetAccessInput) (*assetRecord, error) {
	var catalog string
	if err := db.QueryRow(`SELECT id FROM media_catalog WHERE singleton=1`).Scan(&catalog); err != nil {
		return nil, err
	}
	var asset, version, library string
	if in.Ref != nil {
		ref := in.Ref
		if ref.Schema != "himind.media-asset-ref.v1" || ref.CatalogID != catalog || ref.AssetID == "" || ref.VersionID == "" || ref.LibraryID == "" || ref.Role != "original" {
			return nil, fmt.Errorf("INVALID_ASSET_REF: 请提供本目录的固定版本原片引用")
		}
		asset, version, library = ref.AssetID, ref.VersionID, ref.LibraryID
	} else {
		if in.ID == "" || in.LibraryID == "" {
			return nil, fmt.Errorf("请指定 library_id 和旧素材 id，或固定 ref")
		}
		if err := db.QueryRow(`SELECT asset_id,version_id FROM media_aliases WHERE namespace=? AND legacy_id=?`, "library:"+in.LibraryID, in.ID).Scan(&asset, &version); err != nil {
			return nil, fmt.Errorf("ASSET_NOT_FOUND: 旧素材引用不存在")
		}
		library = in.LibraryID
	}
	r := &assetRecord{}
	var digest, metadata string
	err := db.QueryRow(`SELECT m.entry_id,a.kind,li.title,f.id,f.bytes,f.sha256,f.hash_state,li.metadata_json,li.license_name,li.license_url
 FROM media_members m JOIN media_assets a ON a.id=m.asset_id JOIN media_versions v ON v.id=? AND v.asset_id=a.id
 JOIN media_files f ON f.id=v.file_id JOIN library_items li ON li.id=m.entry_id
 JOIN libraries l ON l.id=m.library_id
		WHERE m.asset_id=? AND m.library_id=? AND li.deleted_at='' AND l.status='active' LIMIT 1`, version, asset, library).Scan(&r.EntryID, &r.Kind, &r.Title, &r.Ref.FileID, &r.Bytes, &digest, &r.HashState, &metadata, &r.LicenseName, &r.LicenseURL)
	if err != nil {
		return nil, fmt.Errorf("ASSET_NOT_FOUND: 固定版本不存在或已移出资源库: %w", err)
	}
	r.Metadata = json.RawMessage(metadata)
	r.Ref.Schema = "himind.media-asset-ref.v1"
	r.Ref.CatalogID = catalog
	r.Ref.LibraryID = library
	r.Ref.AssetID = asset
	r.Ref.VersionID = version
	r.Ref.Role = "original"
	if r.HashState == "verified" {
		r.Ref.ContentDigest = &assetDigest{"sha256", digest}
	}
	if in.Ref != nil {
		if in.Ref.FileID != "" && in.Ref.FileID != r.Ref.FileID {
			return nil, fmt.Errorf("REF_CONFLICT: 文件身份不匹配")
		}
		if in.Ref.ContentDigest != nil && (r.Ref.ContentDigest == nil || *in.Ref.ContentDigest != *r.Ref.ContentDigest) {
			return nil, fmt.Errorf("REF_CONFLICT: 内容摘要不匹配")
		}
	}
	r.Availability = "offline"
	if _, err := assetLocationPaths(db, r.Ref.FileID); err == nil {
		r.Availability = "registered"
	}
	return r, nil
}

func getMediaAsset(in assetAccessInput) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if in.Ref == nil && in.ID != "" {
		var count int
		if err = db.QueryRow(`SELECT COUNT(*) FROM media_aliases WHERE namespace=? AND legacy_id=?`, "library:"+in.LibraryID, in.ID).Scan(&count); err != nil {
			return nil, err
		}
		if count == 0 {
			// Reading a legacy selection never registers formal identities. The
			// explicit write capability verify performs that scoped transition.
			var title, kind string
			if err = db.QueryRow(`SELECT li.title,li.kind FROM library_items li JOIN libraries l ON l.id=li.library_id WHERE li.id=? AND li.library_id=? AND li.deleted_at='' AND l.status='active'`, in.ID, in.LibraryID).Scan(&title, &kind); err != nil {
				return nil, fmt.Errorf("ASSET_NOT_FOUND: 旧素材引用不存在")
			}
			return map[string]any{"entry_id": in.ID, "library_id": in.LibraryID, "title": title, "kind": kind, "hash_state": "pending", "registration_state": "pending"}, nil
		}
	}
	return getAssetRecord(db, in)
}

// Check existing parent links as well as the lexical path before any copy.
// A folder junction inside a workspace must not redirect writes outside it.
func assetTargetWithin(root, target string) (string, error) {
	lexical, err := resolveWithin(root, target)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	parent := lexical
	for {
		if _, err = os.Lstat(parent); err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		next := filepath.Dir(parent)
		if next == parent {
			return "", fmt.Errorf("目标父目录不可用")
		}
		parent = next
	}
	realParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	if _, err = resolveWithin(realRoot, realParent); err != nil {
		return "", fmt.Errorf("目标路径通过链接越出允许范围")
	}
	return lexical, nil
}

func assetLocationPaths(db *sql.DB, fileID string) ([]string, error) {
	rows, err := db.Query(`SELECT s.root_path,l.relative_path FROM media_locations l JOIN media_storages s ON s.id=l.storage_id WHERE l.file_id=? AND l.state!='retired' ORDER BY s.priority DESC,l.id`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var root, relative string
		if err = rows.Scan(&root, &relative); err != nil {
			return nil, err
		}
		p, e := resolveWithin(root, filepath.Join(root, filepath.FromSlash(relative)))
		if e != nil {
			return nil, e
		}
		paths = append(paths, p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("STORAGE_OFFLINE: 没有登记的存储位置")
	}
	return paths, nil
}

func resolveMediaAsset(in assetAccessInput) (any, error) {
	if in.Ref == nil {
		return nil, fmt.Errorf("FIXED_VERSION_REQUIRED: 读取须提供固定 ref")
	}
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	r, err := getAssetRecord(db, in)
	if err != nil {
		return nil, err
	}
	if r.HashState != "verified" {
		return nil, fmt.Errorf("HASH_PENDING: 请先执行完整校验")
	}
	paths, err := assetLocationPaths(db, r.Ref.FileID)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, p := range paths {
		info, e := os.Stat(p)
		if e != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.Size() != r.Bytes {
			changed = true
			continue
		}
		h, e := verifiedFileHash(p)
		if e != nil || h != r.Ref.ContentDigest.Value {
			changed = true
			continue
		}
		return map[string]any{"ref": r.Ref, "state": "ready", "path": p, "bytes": r.Bytes, "license_snapshot": map[string]any{"name": r.LicenseName, "url": r.LicenseURL, "authorization": "unknown"}}, nil
	}
	if changed {
		return nil, fmt.Errorf("CONTENT_CHANGED: 固定版本的文件字节已变化")
	}
	return nil, fmt.Errorf("STORAGE_OFFLINE: 原片位置当前不可读取")
}

// Check the same open file before and after hashing, then re-stat its path to
// reject replacement during the read. It never promotes a size-only identity.
func verifiedFileHash(path string) (string, error) {
	return verifiedFileHashContext(context.Background(), path)
}

func verifiedFileHashContext(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !before.Mode().IsRegular() {
		return "", fmt.Errorf("源文件不是普通文件")
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, &contextReader{ctx: ctx, reader: f}); err != nil {
		return "", err
	}
	readAfter, err := f.Stat()
	if err != nil {
		return "", err
	}
	after, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !os.SameFile(before, after) || before.Size() != after.Size() || before.Size() != readAfter.Size() || !before.ModTime().Equal(after.ModTime()) || !before.ModTime().Equal(readAfter.ModTime()) {
		return "", fmt.Errorf("CONTENT_CHANGED: 源文件在校验期间变化")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
