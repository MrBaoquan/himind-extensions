package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type materializeInput struct {
	Ref            *mediaAssetRef `json:"ref"`
	WorkspaceRoot  string         `json:"workspace_root"`
	RelativePath   string         `json:"relative_path"`
	Consumer       string         `json:"consumer"`
	IdempotencyKey string         `json:"idempotency_key"`
}
type materializationReceipt struct {
	Schema          string        `json:"schema"`
	ID              string        `json:"materialization_id"`
	Ref             mediaAssetRef `json:"ref"`
	Consumer        string        `json:"consumer"`
	RelativePath    string        `json:"relative_path"`
	Path            string        `json:"path"`
	Bytes           int64         `json:"bytes"`
	SHA256          string        `json:"sha256"`
	LicenseSnapshot any           `json:"license_snapshot"`
	CreatedAt       string        `json:"created_at"`
}

func materializeMediaAsset(in materializeInput) (any, error) {
	if in.Ref == nil || in.Consumer == "" || in.IdempotencyKey == "" {
		return nil, fmt.Errorf("固定 ref、consumer、idempotency_key 必填")
	}
	root, err := resolveWorkspace(in.WorkspaceRoot)
	if err != nil {
		return nil, err
	}
	if in.RelativePath == "" || filepath.IsAbs(in.RelativePath) {
		return nil, fmt.Errorf("请指定工作区内相对路径")
	}
	target, err := assetTargetWithin(root, filepath.Join(root, filepath.FromSlash(in.RelativePath)))
	if err != nil {
		return nil, err
	}
	in.WorkspaceRoot = root
	in.RelativePath = filepath.ToSlash(in.RelativePath)
	data, _ := json.Marshal(in)
	sum := sha256.Sum256(data)
	requestDigest := hex.EncodeToString(sum[:])
	id := stableID("materialize", in.Consumer+"|"+in.IdempotencyKey)
	unlock, err := lockMediaOperation(id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var previousDigest, previous string
	err = db.QueryRow(`SELECT request_digest,receipt_json FROM media_materializations WHERE consumer=? AND occurrence_key=?`, in.Consumer, in.IdempotencyKey).Scan(&previousDigest, &previous)
	if err == nil {
		if previousDigest != requestDigest {
			return nil, fmt.Errorf("IDEMPOTENCY_CONFLICT: 物化请求已变化")
		}
		var receipt materializationReceipt
		if err = json.Unmarshal([]byte(previous), &receipt); err != nil {
			return nil, err
		}
		actual, e := verifiedFileHash(receipt.Path)
		if e != nil || actual != receipt.SHA256 {
			return nil, fmt.Errorf("MATERIALIZED_CONTENT_CHANGED: 项目副本已修改或丢失，请使用新的物化意图")
		}
		return receipt, nil
	}
	// Resolve again at the server boundary; the caller's path/rights assertions
	// are never used as the source of the copy or the license snapshot.
	resolved, err := resolveMediaAsset(assetAccessInput{Ref: in.Ref})
	if err != nil {
		return nil, err
	}
	result := resolved.(map[string]any)
	ref := result["ref"].(mediaAssetRef)
	if err = commitAcquisitionCopy(context.Background(), result["path"].(string), target, ref.ContentDigest.Value); err != nil {
		return nil, err
	}
	receipt := materializationReceipt{Schema: "himind.media-materialization-receipt.v1", ID: id, Ref: ref, Consumer: in.Consumer, RelativePath: in.RelativePath, Path: target, Bytes: result["bytes"].(int64), SHA256: ref.ContentDigest.Value, LicenseSnapshot: result["license_snapshot"], CreatedAt: nowRFC3339()}
	payload, _ := json.Marshal(receipt)
	if _, err = db.Exec(`INSERT INTO media_materializations VALUES(?,?,?,?,?,?)`, id, in.Consumer, in.IdempotencyKey, requestDigest, string(payload), receipt.CreatedAt); err != nil {
		return nil, err
	}
	return receipt, nil
}

type assetUseInput struct {
	Consumer          string          `json:"consumer"`
	IdempotencyKey    string          `json:"idempotency_key"`
	MaterializationID string          `json:"materialization_id"`
	ConsumerRef       json.RawMessage `json:"consumer_ref"`
}

func recordMediaAssetUse(in assetUseInput) (any, error) {
	if in.Consumer == "" || in.IdempotencyKey == "" || in.MaterializationID == "" || len(in.ConsumerRef) == 0 {
		return nil, fmt.Errorf("消费方、幂等键、物化回执及使用引用必填")
	}
	var consumerRef any
	if json.Unmarshal(in.ConsumerRef, &consumerRef) != nil {
		return nil, fmt.Errorf("consumer_ref 必须为 JSON")
	}
	if err := validatePortableManifest(consumerRef); err != nil {
		return nil, err
	}
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var payload string
	if err = db.QueryRow(`SELECT receipt_json FROM media_materializations WHERE id=? AND consumer=?`, in.MaterializationID, in.Consumer).Scan(&payload); err != nil {
		return nil, fmt.Errorf("MATERIALIZATION_NOT_FOUND: 当前消费方没有此物化回执")
	}
	var receipt materializationReceipt
	if err = json.Unmarshal([]byte(payload), &receipt); err != nil {
		return nil, err
	}
	id := stableID("use", in.Consumer+"|"+in.IdempotencyKey)
	record, _ := json.Marshal(map[string]any{"schema": "himind.media-use.v1", "consumer_ref": consumerRef, "materialization_receipt": receipt})
	var existing string
	if db.QueryRow(`SELECT receipt_json FROM media_uses WHERE consumer=? AND occurrence_key=?`, in.Consumer, in.IdempotencyKey).Scan(&existing) == nil {
		if existing != string(record) {
			return nil, fmt.Errorf("IDEMPOTENCY_CONFLICT: 使用回执已变化")
		}
		return map[string]any{"usage_id": id, "state": "recorded"}, nil
	}
	_, err = db.Exec(`INSERT INTO media_uses VALUES(?,?,?,?,?,?,?)`, id, in.Consumer, in.IdempotencyKey, receipt.Ref.AssetID, receipt.Ref.VersionID, string(record), nowRFC3339())
	return map[string]any{"usage_id": id, "state": "recorded"}, err
}

func verifyMediaAsset(in assetAccessInput) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if in.Ref == nil && in.ID != "" {
		var count int
		if err = db.QueryRow(`SELECT COUNT(*) FROM library_items WHERE id=? AND library_id=? AND deleted_at=''`, in.ID, in.LibraryID).Scan(&count); err != nil {
			return nil, err
		}
		if count != 1 {
			return nil, fmt.Errorf("ASSET_NOT_FOUND: 旧素材引用不存在")
		}
		tx, e := db.Begin()
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		if e = registerLegacyIdentity(tx, in.ID); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
	}
	r, err := getAssetRecord(db, in)
	if err != nil {
		return nil, err
	}
	if r.HashState == "verified" {
		if _, err = resolveMediaAsset(assetAccessInput{Ref: &r.Ref}); err != nil {
			return nil, err
		}
		return r, nil
	}
	paths, err := assetLocationPaths(db, r.Ref.FileID)
	if err != nil {
		return nil, err
	}
	var hint string
	if err = db.QueryRow(`SELECT identity_hint FROM media_files WHERE id=?`, r.Ref.FileID).Scan(&hint); err != nil {
		return nil, err
	}
	for _, p := range paths {
		info, e := os.Stat(p)
		if e != nil {
			continue
		}
		if info.Size() != r.Bytes {
			return nil, fmt.Errorf("CONTENT_CHANGED: 已登记文件大小变化")
		}
		digest, e := verifiedFileHash(p)
		if e != nil {
			return nil, e
		}
		if acquisitionDigestPattern.MatchString(hint) && digest != hint {
			return nil, fmt.Errorf("CONTENT_CHANGED: 旧摘要与当前文件不同")
		}
		tx, e := db.Begin()
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		result, e := tx.Exec(`UPDATE media_files SET sha256=?,hash_state='verified' WHERE id=? AND hash_state='pending'`, digest, r.Ref.FileID)
		if e != nil {
			return nil, e
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return nil, fmt.Errorf("VERIFY_CONFLICT: 校验状态已由其他调用修改，请重新读取")
		}
		if _, e = tx.Exec(`UPDATE media_locations SET state='verified',verified_at=? WHERE file_id=?`, nowRFC3339(), r.Ref.FileID); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return getAssetRecord(db, assetAccessInput{ID: r.EntryID, LibraryID: r.Ref.LibraryID})
	}
	return nil, fmt.Errorf("STORAGE_OFFLINE: 校验来源当前不可用")
}
