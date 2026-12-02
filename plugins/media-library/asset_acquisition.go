package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"
)

func importAcquisitionFile(ctx context.Context, db *sql.DB, record acquisitionRecord, owner string, file acquisitionFile) (string, string, error) {
	if err := validateAcquisitionDigest(file); err != nil {
		return "", "", err
	}
	if err := acquisitionStillOwned(db, record.ID, owner); err != nil {
		return "", "", err
	}
	library, err := getLibraryWithDB(db, record.LibraryID)
	if err != nil {
		return "", "", err
	}
	if library.State != "online" || library.BackendType == "smb" || library.AccessMode == "read_only" || library.AccessMode == "readonly" {
		return "", "", fmt.Errorf("目标资源库当前不可写")
	}
	if isAcquisitionSubtitle(file.Path) {
		relative := acquisitionReadableRelative(record, file)
		target := filepath.Join(library.RootURI, filepath.FromSlash(relative))
		if err = commitAcquisitionCopy(ctx, file.Path, target, file.SHA256); err != nil {
			return "", "", err
		}
		if err = commitAcquisitionAttachment(ctx, db, record, owner, file, target, relative); err != nil {
			return "", "", err
		}
		return "", target, nil
	}
	provider, providerID, sourceURL, err := acquisitionSource(record)
	if err != nil {
		return "", "", err
	}
	manifest, _ := json.Marshal(map[string]any{"schema": "himind.media-acquisition-origin.v1", "acquisition_id": record.ID, "provider": provider, "provider_id": providerID, "source_url": sourceURL, "file": map[string]any{"name": file.OriginalName, "sha256": file.SHA256, "bytes": file.Bytes}, "purpose": record.Purpose, "audio_process": record.Input.Audio})
	key := record.ID + ":" + file.SHA256
	hook := func(tx *sql.Tx, id string, ref mediaAssetRef) error {
		result, err := tx.Exec(`UPDATE acquisition_jobs SET updated_at=? WHERE id=? AND lease_owner=? AND lease_until>? AND cancel_requested=0`, nowRFC3339(), record.ID, owner, time.Now().Unix())
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return fmt.Errorf("采集已取消或执行租约已失效")
		}
		if _, err = tx.Exec(`INSERT OR IGNORE INTO asset_origins(library_item_id,provider,provider_id,source_url,acquisition_id,created_at) VALUES(?,?,?,?,?,?)`, id, provider, providerID, sourceURL, record.ID, nowRFC3339()); err != nil {
			return err
		}
		if _, err = tx.Exec(`UPDATE library_items SET source_provider=?,source_id=? WHERE id=?`, provider, providerID, id); err != nil {
			return err
		}
		kind := mediaExtensions[filepath.Ext(file.Path)]
		if err = audioMetadata(tx, record, id, kind, file.DurationMS); err != nil {
			return err
		}
		if file.DurationMS > 0 {
			if _, err = tx.Exec(`UPDATE library_items SET metadata_json=json_set(metadata_json,'$.duration_ms',?) WHERE id=?`, file.DurationMS, id); err != nil {
				return err
			}
		}
		if record.Input.Audio != nil {
			parent := record.Input.Audio.SourceAssetID
			if _, err = tx.Exec(`INSERT OR IGNORE INTO asset_origins(library_item_id,provider,provider_id,source_url,acquisition_id,created_at) SELECT ?,provider,provider_id,source_url,?,? FROM asset_origins WHERE library_item_id=?`, id, record.ID, nowRFC3339(), parent); err != nil {
				return err
			}
			if _, err = tx.Exec(`UPDATE library_items SET author=COALESCE((SELECT author FROM library_items WHERE id=?),author),license_name=COALESCE((SELECT license_name FROM library_items WHERE id=?),license_name),license_url=COALESCE((SELECT license_url FROM library_items WHERE id=?),license_url) WHERE id=?`, parent, parent, parent, id); err != nil {
				return err
			}
		}
		// Preserve legacy provenance/catalog consumers while the platform event is
		// the full portable transaction record.
		var relative, title, kindName string
		if err = tx.QueryRow(`SELECT relative_path,title,kind FROM library_items WHERE id=?`, id).Scan(&relative, &title, &kindName); err != nil {
			return err
		}
		event := catalogEvent{EventID: stableID("event", key), Type: "asset.adopt", LibraryID: library.ID, AssetID: id, RelativePath: relative, Title: title, Kind: kindName, SHA256: file.SHA256, SourceProvider: provider, SourceURL: sourceURL, Actor: "acquisition", CreatedAt: nowRFC3339()}
		payload, _ := json.Marshal(event)
		_, err = tx.Exec(`INSERT OR IGNORE INTO acquisition_outbox(event_id,library_id,payload_json,created_at) VALUES(?,?,?,?)`, event.EventID, library.ID, string(payload), event.CreatedAt)
		return err
	}
	var receipt *mediaIngestReceipt
	var previous string
	if db.QueryRow(`SELECT id FROM media_ingests WHERE producer='media-library.acquisition' AND idempotency_key=?`, key).Scan(&previous) == nil {
		job, e := loadMediaIngest(db, previous)
		if e != nil {
			return "", "", e
		}
		receipt, err = executeMediaIngest(ctx, db, job, hook)
	} else {
		receipt, err = ingestMediaFile(ctx, db, mediaIngestInput{LibraryID: library.ID, Producer: "media-library.acquisition", IdempotencyKey: key, SourcePath: file.Path, ExpectedSHA256: file.SHA256, OriginType: "download", Batch: firstNonEmpty(record.Title, record.ID), BatchID: record.ID, OriginalRelativePath: firstNonEmpty(file.OriginalName, filepath.Base(file.Path)), Title: firstNonEmpty(record.Title, filepath.Base(file.Path)), SourceURL: sourceURL, Manifest: manifest}, hook)
	}
	if err != nil {
		return "", "", err
	}
	return receipt.EntryID, receipt.Path, nil
}
