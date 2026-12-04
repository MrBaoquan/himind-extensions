package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

func adoptViaAssetPlatform(db *sql.DB, lib *libraryRecord, mode, actor string, requested adoptItem, source, digest, title, kind, filename string, tags []string, collection string) (map[string]any, error) {
	key := requested.IdempotencyKey
	implicit := key == ""
	if implicit {
		key = stableID("legacy-adopt", lib.ID+"|"+firstNonEmpty(requested.CandidateID, requested.SourceURL, source)+"|"+digest)
	}
	producer := "legacy-adopt:" + lib.ID
	if requested.DownloadURL != "" {
		root, err := pluginDataRoot()
		if err != nil {
			return nil, err
		}
		staged := filepath.Join(root, "asset-ingest-sources", stableID("source", producer+"|"+key), filepath.Base(source))
		// The randomized temporary basename is not the durable producer intent.
		staged = filepath.Join(filepath.Dir(staged), "source"+filepath.Ext(source))
		if err = commitAcquisitionCopy(context.Background(), source, staged, digest); err != nil {
			return nil, err
		}
		source = staged
	}
	var receipt *mediaIngestReceipt
	var jobID string
	dedup := false
	if implicit && db.QueryRow(`SELECT id FROM media_ingests WHERE producer=? AND idempotency_key=? AND receipt_json!='{}'`, producer, key).Scan(&jobID) == nil {
		j, err := loadMediaIngest(db, jobID)
		if err != nil {
			return nil, err
		}
		receipt = j.Receipt
		dedup = true
	} else {
		manifest := requested.Manifest
		if len(manifest) == 0 {
			manifest, _ = json.Marshal(map[string]any{"schema": "himind.media-origin.v1", "provider": requested.Provider, "provider_id": requested.ProviderID, "candidate_id": requested.CandidateID, "source_url": requested.SourceURL, "actor_label": actor, "provenance_incomplete": true})
		}
		original := requested.OriginalRelativePath
		if original == "" && requested.CandidateID != "" {
			_ = db.QueryRow(`SELECT relative_path FROM candidates WHERE id=?`, requested.CandidateID).Scan(&original)
		}
		if original == "" {
			original = firstNonEmpty(filename, filepath.Base(source))
		}
		origin := firstNonEmpty(requested.OriginType, "import")
		if requested.DownloadURL != "" {
			origin = "download"
		}
		in := mediaIngestInput{LibraryID: lib.ID, Producer: producer, IdempotencyKey: key, SourcePath: source, ExpectedSHA256: digest, Mode: mode, OriginType: origin, Batch: requested.Batch, BatchID: requested.BatchID, OriginalRelativePath: original, Title: title, Tags: tags, Collection: collection, LicenseName: requested.LicenseName, LicenseURL: requested.LicenseURL, Author: requested.Author, SourceURL: requested.SourceURL, Manifest: manifest}
		var err error
		receipt, err = ingestMediaFile(context.Background(), db, in, nil)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"id": receipt.EntryID, "library_id": lib.ID, "relative_path": receipt.RelativePath, "local_path": receipt.Path, "kind": kind, "title": title, "sha256": digest, "tags": tags, "collection": collection, "deduplicated": dedup, "ref": receipt.Ref, "ingest_receipt": receipt}, nil
}

func adoptGenerationViaPlatform(db *sql.DB, library *libraryRecord, s generationSession, index int) (map[string]any, error) {
	output := s.Outputs[index]
	path, _ := output["path"].(string)
	digest, _ := output["sha256"].(string)
	if !acquisitionDigestPattern.MatchString(digest) {
		return nil, fmt.Errorf("生成结果缺少内容校验值")
	}
	if actual, e := verifiedFileHash(path); e != nil || actual != digest {
		return nil, fmt.Errorf("生成结果已丢失或变化，请核对原任务；无需重新调用模型")
	}
	manifest := map[string]any{"schema_version": "himind.generation-manifest.v1", "session_id": s.ID, "job_id": s.JobID, "capability": s.Capability, "input": s.Input, "references": s.References, "created_at": s.CreatedAt, "output": output, "execution": s.Job["result"], "license_state": "unknown", "usage_state": "provider_reported_or_unknown"}
	origin := "generation"
	if s.Capability == "image.process" {
		origin = "processing"
		manifest["schema_version"] = "himind.image-edit-manifest.v1"
		manifest["width"], manifest["height"] = s.Input["width"], s.Input["height"]
		delete(manifest, "execution")
		delete(manifest, "usage_state")
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	title := string([]rune(s.Prompt)[:min(len([]rune(s.Prompt)), 60)])
	key := fmt.Sprintf("%s:%d:%s", s.ID, index, library.ID)
	var previousJob *mediaIngestJob
	var previousID string
	if db.QueryRow(`SELECT id FROM media_ingests WHERE producer='media-library.generation' AND idempotency_key=?`, key).Scan(&previousID) == nil {
		previousJob, err = loadMediaIngest(db, previousID)
		if err != nil {
			return nil, err
		}
		data = previousJob.Input.Manifest
	}
	hook := func(tx *sql.Tx, id string, ref mediaAssetRef) error {
		if _, err := tx.Exec(`UPDATE library_items SET metadata_json=? WHERE id=?`, string(data), id); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO asset_derivations(asset_id,session_id,output_index,manifest_json,created_at) VALUES(?,?,?,?,?)`, id, s.ID, index, string(data), nowRFC3339()); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO generation_outputs(session_id,output_index,library_id,asset_id,state,updated_at) VALUES(?,?,?,?,'adopted',?) ON CONFLICT(session_id,output_index,library_id) DO UPDATE SET state='adopted',asset_id=excluded.asset_id,error='',updated_at=excluded.updated_at`, s.ID, index, library.ID, id, nowRFC3339()); err != nil {
			return err
		}
		if s.Capability == "audio.speech" {
			_, err := tx.Exec(`INSERT OR IGNORE INTO audio_derivations(asset_id,job_id,role,purpose,parameters_json,engine,created_at) VALUES(?,?,'voiceover','voiceover',?,'agent',?)`, id, s.JobID, string(data), nowRFC3339())
			return err
		}
		return nil
	}
	// Historical timestamps and output descriptions can be refreshed by the owner;
	// an already archived result is identified by the production occurrence.
	if previousJob != nil {
		dedup := previousJob.Receipt != nil
		receipt, e := executeMediaIngest(context.Background(), db, previousJob, hook)
		if e != nil {
			return nil, e
		}
		return generationArchiveResult(index, receipt, dedup), nil
	}
	receipt, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: library.ID, Producer: "media-library.generation", IdempotencyKey: key, SourcePath: path, ExpectedSHA256: digest, OriginType: origin, Batch: s.ID, BatchID: s.ID, Title: title, Manifest: data}, hook)
	if err != nil {
		return nil, err
	}
	return generationArchiveResult(index, receipt, false), nil
}

func generationArchiveResult(index int, r *mediaIngestReceipt, dedup bool) map[string]any {
	return map[string]any{"index": index, "state": "adopted", "asset_id": r.EntryID, "library_id": r.Ref.LibraryID, "deduplicated": dedup, "ref": r.Ref, "ingest_receipt": r}
}

func acquisitionReadableRelative(record acquisitionRecord, file acquisitionFile) string {
	name := firstNonEmpty(file.OriginalName, filepath.Base(file.Path))
	name = safeArchiveComponent(name)
	batch := safeArchiveComponent(firstNonEmpty(record.Title, "采集批次")) + "__" + strings.TrimPrefix(record.ID, "acq-")[:12]
	return filepath.ToSlash(filepath.Join("assets", "在线采集", batch, name))
}
