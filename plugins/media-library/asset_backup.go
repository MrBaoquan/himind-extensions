package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type mediaBackupInput struct {
	LibraryID    string `json:"library_id"`
	Destination  string `json:"destination"`
	SnapshotPath string `json:"snapshot_path"`
	RestoreRoot  string `json:"restore_root"`
	MetadataOnly bool   `json:"metadata_only,omitempty"`
}
type portableTable struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}
type backupFile struct {
	FileID      string   `json:"file_id,omitempty"`
	EntryID     string   `json:"entry_id,omitempty"`
	Role        string   `json:"role"`
	SHA256      string   `json:"sha256"`
	Bytes       int64    `json:"bytes"`
	PayloadPath string   `json:"payload_path"`
	RestorePath string   `json:"restore_path"`
	SourcePath  string   `json:"-"`
	SourcePaths []string `json:"-"`
}
type mediaBackupManifest struct {
	Schema           string          `json:"schema"`
	ID               string          `json:"snapshot_id"`
	CatalogID        string          `json:"catalog_id"`
	LibraryID        string          `json:"library_id"`
	Revision         int64           `json:"revision"`
	PortableRevision int64           `json:"portable_revision"`
	QueryRevision    int64           `json:"query_revision"`
	CreatedAt        string          `json:"created_at"`
	MetadataOnly     bool            `json:"metadata_only"`
	PayloadComplete  bool            `json:"payload_complete"`
	ProjectEditable  bool            `json:"project_editable"`
	Coverage         []string        `json:"coverage"`
	Tables           []portableTable `json:"tables"`
	Files            []backupFile    `json:"files"`
}

var portableBackupTables = []struct{ name, where string }{
	{"libraries", "id=?"}, {"library_items", "library_id=?"},
	{"media_assets", "id IN (SELECT asset_id FROM media_members WHERE library_id=?)"},
	{"media_files", "id IN (SELECT v.file_id FROM media_versions v JOIN media_members m ON m.asset_id=v.asset_id WHERE m.library_id=?)"},
	{"media_versions", "asset_id IN (SELECT asset_id FROM media_members WHERE library_id=?)"},
	{"media_storages", "id IN (SELECT storage_id FROM media_locations WHERE file_id IN (SELECT v.file_id FROM media_versions v JOIN media_members m ON m.asset_id=v.asset_id WHERE m.library_id=?))"},
	{"media_locations", "file_id IN (SELECT v.file_id FROM media_versions v JOIN media_members m ON m.asset_id=v.asset_id WHERE m.library_id=?)"},
	{"media_members", "library_id=?"}, {"media_aliases", "asset_id IN (SELECT asset_id FROM media_members WHERE library_id=?)"},
	{"media_origins", "asset_id IN (SELECT asset_id FROM media_members WHERE library_id=?)"},
	{"media_events", "library_id=?"}, {"library_events", "library_id=?"},
	{"user_asset_state", "asset_id IN (SELECT id FROM library_items WHERE library_id=?)"},
	{"asset_origins", "library_item_id IN (SELECT id FROM library_items WHERE library_id=?)"},
	{"asset_attachments", "library_item_id IN (SELECT id FROM library_items WHERE library_id=?)"},
	{"asset_derivations", "asset_id IN (SELECT id FROM library_items WHERE library_id=?)"},
	{"audio_derivations", "asset_id IN (SELECT id FROM library_items WHERE library_id=?)"},
	{"media_analysis", "version_id IN (SELECT v.id FROM media_versions v JOIN media_members m ON m.asset_id=v.asset_id WHERE m.library_id=?)"},
	{"media_segments", "version_id IN (SELECT v.id FROM media_versions v JOIN media_members m ON m.asset_id=v.asset_id WHERE m.library_id=?)"},
	{"media_uses", "asset_id IN (SELECT asset_id FROM media_members WHERE library_id=?)"},
	{"media_materializations", "json_extract(receipt_json,'$.ref.library_id')=?"},
}

func readPortableTable(tx *sql.Tx, name, where, library string) (portableTable, error) {
	out := portableTable{Name: name, Rows: [][]any{}}
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&exists); err != nil {
		return out, err
	}
	if exists == 0 {
		return out, nil
	}
	rows, err := tx.Query(`SELECT * FROM `+name+` WHERE `+where, library)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.Columns, err = rows.Columns()
	if err != nil {
		return out, err
	}
	for rows.Next() {
		values := make([]any, len(out.Columns))
		refs := make([]any, len(values))
		for i := range values {
			refs[i] = &values[i]
		}
		if err = rows.Scan(refs...); err != nil {
			return out, err
		}
		for i, v := range values {
			if b, ok := v.([]byte); ok {
				values[i] = string(b)
			}
			// Credentials belong to the Agent, never to a portable catalog.
			if out.Columns[i] == "credential_ref" {
				values[i] = ""
			}
		}
		out.Rows = append(out.Rows, values)
	}
	return out, rows.Err()
}

func captureMediaBackup(db *sql.DB, in mediaBackupInput) (*mediaBackupManifest, error) {
	if err := backfillAssetIdentities(db); err != nil {
		return nil, err
	}
	return captureMediaBackupSnapshot(db, in)
}

// A preflight may inspect an existing catalog without registering legacy items.
func captureMediaBackupSnapshot(db *sql.DB, in mediaBackupInput) (*mediaBackupManifest, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var unregistered int
	if err = tx.QueryRow(`SELECT COUNT(*) FROM library_items li WHERE li.library_id=? AND NOT EXISTS(SELECT 1 FROM media_members m WHERE m.entry_id=li.id)`, in.LibraryID).Scan(&unregistered); err != nil {
		return nil, err
	}
	if unregistered > 0 {
		return nil, fmt.Errorf("REGISTRATION_PENDING: %d 项历史素材尚未登记稳定身份，请先点击“校验并补全素材信息”", unregistered)
	}
	m := &mediaBackupManifest{Schema: "himind.media-backup.v1", ID: randomID("backup"), LibraryID: in.LibraryID, MetadataOnly: in.MetadataOnly, CreatedAt: nowRFC3339(), Coverage: []string{"formal-assets", "versions", "aliases", "origins", "rights", "user-state", "attachments", "derivations", "tombstones", "committed-events", "consumer-receipts", "analysis"}}
	if err = tx.QueryRow(`SELECT id,revision,portable_revision FROM media_catalog WHERE singleton=1`).Scan(&m.CatalogID, &m.Revision, &m.PortableRevision); err != nil {
		return nil, err
	}
	if err = tx.QueryRow(`SELECT revision FROM media_query_clock WHERE singleton=1`).Scan(&m.QueryRevision); err != nil {
		return nil, err
	}
	for _, table := range portableBackupTables {
		data, e := readPortableTable(tx, table.name, table.where, in.LibraryID)
		if e != nil {
			return nil, e
		}
		if len(data.Columns) > 0 {
			m.Tables = append(m.Tables, data)
		}
	}
	// Fixed versions include historical versions, soft deleted entries and external
	// references. Originals remain retained; this service never runs media GC.
	rows, err := tx.Query(`SELECT DISTINCT f.id,f.sha256,f.bytes,f.hash_state,m.entry_id,CASE WHEN current.file_id=f.id THEN li.relative_path ELSE '' END,li.local_path FROM media_files f JOIN media_versions v ON v.file_id=f.id JOIN media_members m ON m.asset_id=v.asset_id JOIN media_versions current ON current.id=m.version_id JOIN library_items li ON li.id=m.entry_id WHERE m.library_id=? ORDER BY f.id,m.entry_id`, in.LibraryID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for rows.Next() {
		var f backupFile
		var state, relative string
		if err = rows.Scan(&f.FileID, &f.SHA256, &f.Bytes, &state, &f.EntryID, &relative, &f.SourcePath); err != nil {
			rows.Close()
			return nil, err
		}
		if seen[f.FileID] {
			continue
		}
		seen[f.FileID] = true
		if state != "verified" && !in.MetadataOnly {
			rows.Close()
			return nil, fmt.Errorf("HASH_PENDING: 素材 %s 尚未完整校验，完整备份不能跳过", f.EntryID)
		}
		f.Role = "original"
		f.PayloadPath = filepath.ToSlash(filepath.Join("payload", safeArchiveComponent(f.FileID), safeArchiveComponent(filepath.Base(f.SourcePath))))
		f.RestorePath = relative
		if f.RestorePath == "" {
			f.RestorePath = filepath.ToSlash(filepath.Join("assets", "版本文件", safeArchiveComponent(f.FileID), safeArchiveComponent(filepath.Base(f.SourcePath))))
		}
		m.Files = append(m.Files, f)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	// Resolve every historical file from its own locations, never from the
	// membership's current browsing path. Freeze locations in this read snapshot.
	for i := range m.Files {
		f := &m.Files[i]
		locations, e := tx.Query(`SELECT s.root_path,l.relative_path FROM media_locations l JOIN media_storages s ON s.id=l.storage_id WHERE l.file_id=? AND l.state!='retired' ORDER BY s.priority DESC,l.id`, f.FileID)
		if e != nil {
			return nil, e
		}
		for locations.Next() {
			var root, rel string
			if e = locations.Scan(&root, &rel); e != nil {
				locations.Close()
				return nil, e
			}
			if e = validateBackupRelative(rel); e != nil {
				locations.Close()
				return nil, e
			}
			p, e := resolveWithin(root, filepath.Join(root, filepath.FromSlash(rel)))
			if e != nil {
				locations.Close()
				return nil, e
			}
			f.SourcePaths = append(f.SourcePaths, p)
		}
		e = locations.Err()
		locations.Close()
		if e != nil {
			return nil, e
		}
		f.SourcePath = ""
	}
	rows, err = tx.Query(`SELECT a.library_item_id,a.sha256,a.bytes,a.relative_path,a.local_path FROM asset_attachments a JOIN library_items li ON li.id=a.library_item_id WHERE li.library_id=? ORDER BY a.library_item_id,a.sha256`, in.LibraryID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		f := backupFile{Role: "attachment"}
		if err = rows.Scan(&f.EntryID, &f.SHA256, &f.Bytes, &f.RestorePath, &f.SourcePath); err != nil {
			rows.Close()
			return nil, err
		}
		f.PayloadPath = filepath.ToSlash(filepath.Join("payload", "attachments", f.EntryID, f.SHA256+filepath.Ext(f.SourcePath)))
		f.SourcePaths = []string{f.SourcePath}
		if f.RestorePath == "" {
			f.RestorePath = filepath.ToSlash(filepath.Join("assets", "附件", f.EntryID, safeArchiveComponent(filepath.Base(f.SourcePath))))
		}
		m.Files = append(m.Files, f)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(m.Tables) == 0 || len(m.Tables[0].Rows) != 1 {
		return nil, fmt.Errorf("资源库不存在")
	}
	if err = validateBackupFiles(m); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return m, nil
}

func mediaBackupPlan(in mediaBackupInput) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	m, err := captureMediaBackupSnapshot(db, in)
	if err != nil {
		return nil, err
	}
	var bytes int64
	for _, f := range m.Files {
		bytes += f.Bytes
	}
	return map[string]any{"schema": m.Schema, "library_id": m.LibraryID, "catalog_revision": m.Revision, "portable_revision": m.PortableRevision, "query_revision": m.QueryRevision, "files": len(m.Files), "bytes": bytes, "metadata_only": m.MetadataOnly, "project_editable": false, "coverage": m.Coverage, "source_cleanup": false, "restore_mode": "read_only_detached_catalog"}, nil
}

func createMediaBackup(in mediaBackupInput) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	m, err := captureMediaBackup(db, in)
	if err != nil {
		return nil, err
	}
	return writeMediaBackup(db, in, m)
}

func writeMediaBackup(db *sql.DB, in mediaBackupInput, m *mediaBackupManifest) (any, error) {
	destination, err := resolveWorkspace(in.Destination)
	if err != nil {
		return nil, err
	}
	library, err := getLibraryWithDB(db, in.LibraryID)
	if err != nil {
		return nil, err
	}
	if isPathInside(library.RootURI, destination) {
		return nil, fmt.Errorf("备份目标必须独立于当前资源库目录")
	}
	dir, err := assetTargetWithin(destination, filepath.Join(destination, m.ID))
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	for _, f := range m.Files {
		if m.MetadataOnly {
			continue
		}
		if !acquisitionDigestPattern.MatchString(f.SHA256) {
			return nil, fmt.Errorf("备份文件没有完整摘要")
		}
		target, err := assetTargetWithin(destination, filepath.Join(dir, filepath.FromSlash(f.PayloadPath)))
		if err != nil {
			return nil, err
		}
		if err = copyBackupFile(f, target); err != nil {
			return nil, err
		}
	}
	m.PayloadComplete = !m.MetadataOnly
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "manifest.json")
	if err = publishAcquisitionEvent(path, string(data)); err != nil {
		return nil, err
	}
	digest, err := verifiedFileHash(path)
	if err != nil {
		return nil, err
	}
	if err = publishAcquisitionEvent(filepath.Join(dir, "manifest.sha256"), digest); err != nil {
		return nil, err
	}
	return map[string]any{"snapshot_id": m.ID, "snapshot_path": dir, "manifest_sha256": digest, "state": "created", "payload_complete": m.PayloadComplete, "project_editable": false, "restore_verified": false}, nil
}

func readMediaBackup(path string) (*mediaBackupManifest, error) {
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	manifestPath, err := assetTargetWithin(root, filepath.Join(root, "manifest.json"))
	if err != nil {
		return nil, err
	}
	input, err := os.Open(manifestPath)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	data, err := io.ReadAll(io.LimitReader(input, (64<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 64<<20 {
		return nil, fmt.Errorf("备份清单超过64MiB")
	}
	actual, err := verifiedFileHash(filepath.Join(root, "manifest.json"))
	if err != nil {
		return nil, err
	}
	expected, err := os.ReadFile(filepath.Join(root, "manifest.sha256"))
	if err != nil || strings.TrimSpace(string(expected)) != actual {
		return nil, fmt.Errorf("BACKUP_CORRUPT: 清单摘要不匹配")
	}
	var m mediaBackupManifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&m) != nil || m.Schema != "himind.media-backup.v1" || m.LibraryID == "" || m.CatalogID == "" {
		return nil, fmt.Errorf("不支持的备份清单")
	}
	if err = validateBackupFiles(&m); err != nil {
		return nil, err
	}
	if m.MetadataOnly || !m.PayloadComplete {
		return &m, nil
	}
	for _, f := range m.Files {
		target, err := assetTargetWithin(root, filepath.Join(root, filepath.FromSlash(f.PayloadPath)))
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(target)
		if err != nil || info.Size() != f.Bytes {
			return nil, fmt.Errorf("BACKUP_CORRUPT: 文件缺失或大小不匹配")
		}
		hash, err := verifiedFileHash(target)
		if err != nil || hash != f.SHA256 {
			return nil, fmt.Errorf("BACKUP_CORRUPT: 文件摘要不匹配")
		}
	}
	return &m, nil
}

func validateBackupRelative(value string) error {
	if value == "" || strings.ContainsAny(value, "\\:\x00") || strings.HasPrefix(value, "/") {
		return fmt.Errorf("BACKUP_PATH_INVALID: 必须为可移植相对路径")
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("BACKUP_PATH_INVALID: 相对路径越界或不规范")
		}
	}
	return nil
}

func validateBackupFiles(m *mediaBackupManifest) error {
	restores, payloads, files := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, f := range m.Files {
		if err := validateBackupRelative(f.PayloadPath); err != nil {
			return err
		}
		if err := validateBackupRelative(f.RestorePath); err != nil {
			return err
		}
		if f.Role != "original" && f.Role != "attachment" {
			return fmt.Errorf("BACKUP_SCHEMA_INVALID: 不支持的文件角色")
		}
		if f.Bytes < 0 || (!m.MetadataOnly && !acquisitionDigestPattern.MatchString(f.SHA256)) {
			return fmt.Errorf("BACKUP_SCHEMA_INVALID: 文件大小或摘要无效")
		}
		key, payload := strings.ToLower(f.RestorePath), strings.ToLower(f.PayloadPath)
		if restores[key] || payloads[payload] || (f.Role == "original" && (f.FileID == "" || files[f.FileID])) {
			return fmt.Errorf("BACKUP_PATH_CONFLICT: 重复文件或恢复路径")
		}
		restores[key], payloads[payload] = true, true
		if f.Role == "original" {
			files[f.FileID] = true
		}
	}
	return nil
}

func copyBackupFile(f backupFile, target string) error {
	for _, source := range f.SourcePaths {
		info, err := os.Stat(source)
		if err != nil || !info.Mode().IsRegular() || info.Size() != f.Bytes {
			continue
		}
		digest, err := verifiedFileHash(source)
		if err != nil || digest != f.SHA256 {
			continue
		}
		return commitAcquisitionCopy(context.Background(), source, target, f.SHA256)
	}
	return fmt.Errorf("DEPENDENCY_MISSING: 文件 %s 没有可完整校验的在线副本", f.FileID)
}

func verifyMediaBackup(in mediaBackupInput) (any, error) {
	m, err := readMediaBackup(in.SnapshotPath)
	if err != nil {
		return nil, err
	}
	return map[string]any{"snapshot_id": m.ID, "state": "verified", "payload_complete": m.PayloadComplete, "metadata_only": m.MetadataOnly, "project_editable": false, "files": len(m.Files), "restore_verified": false}, nil
}
