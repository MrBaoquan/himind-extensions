package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type mediaTransferInput struct {
	LibraryID   string `json:"library_id"`
	Destination string `json:"destination"`
	JobID       string `json:"job_id"`
}
type mediaTransferPlan struct {
	ID               string               `json:"job_id"`
	State            string               `json:"state"`
	LibraryID        string               `json:"library_id"`
	SourceRoot       string               `json:"source_root"`
	TargetRoot       string               `json:"target_root"`
	StorageID        string               `json:"storage_id"`
	SwitchedRevision int64                `json:"switched_revision"`
	Manifest         *mediaBackupManifest `json:"manifest"`
	Error            string               `json:"error,omitempty"`
}

func ensureAssetMaintenanceSchema(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS media_transfers(id TEXT PRIMARY KEY,library_id TEXT NOT NULL,state TEXT NOT NULL,plan_json TEXT NOT NULL,updated_at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS media_backup_jobs(id TEXT PRIMARY KEY,state TEXT NOT NULL,job_json TEXT NOT NULL,manifest_json TEXT NOT NULL,updated_at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS media_analysis_jobs(id TEXT PRIMARY KEY,version_id TEXT NOT NULL,state TEXT NOT NULL,job_json TEXT NOT NULL,updated_at TEXT NOT NULL);`)
	return err
}

func planMediaTransfer(in mediaTransferInput) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	destination, err := resolveWorkspace(in.Destination)
	if err != nil {
		return nil, err
	}
	lib, err := getLibraryWithDB(db, in.LibraryID)
	if err != nil {
		return nil, err
	}
	if lib.AccessMode == "read_only" || lib.BackendType != "local" {
		return nil, fmt.Errorf("TRANSFER_UNSUPPORTED: 当前仅支持可写本地库的复制切换")
	}
	realSource, err := filepath.EvalSymlinks(lib.RootURI)
	if err != nil {
		return nil, err
	}
	realDestination, err := filepath.EvalSymlinks(destination)
	if err != nil {
		return nil, err
	}
	if isPathInside(realSource, realDestination) || isPathInside(realDestination, realSource) {
		return nil, fmt.Errorf("迁移目标必须独立于当前资源库目录")
	}
	manifest, err := captureMediaBackup(db, mediaBackupInput{LibraryID: in.LibraryID})
	if err != nil {
		return nil, err
	}
	id := randomID("transfer")
	plan := &mediaTransferPlan{ID: id, State: "planned", LibraryID: in.LibraryID, SourceRoot: lib.RootURI, TargetRoot: filepath.Join(destination, id), StorageID: "storage-" + id, Manifest: manifest}
	if err = saveMediaTransfer(db, plan); err != nil {
		return nil, err
	}
	return transferPublic(plan), nil
}

func saveMediaTransfer(db *sql.DB, p *mediaTransferPlan) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO media_transfers VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET state=excluded.state,plan_json=excluded.plan_json,updated_at=excluded.updated_at`, p.ID, p.LibraryID, p.State, string(data), nowRFC3339())
	return err
}
func loadMediaTransfer(db *sql.DB, id string) (*mediaTransferPlan, error) {
	var data string
	if err := db.QueryRow(`SELECT plan_json FROM media_transfers WHERE id=?`, id).Scan(&data); err != nil {
		return nil, fmt.Errorf("TRANSFER_NOT_FOUND: %w", err)
	}
	var p mediaTransferPlan
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		return nil, err
	}
	return &p, nil
}
func transferPublic(p *mediaTransferPlan) any {
	var size int64
	for _, f := range p.Manifest.Files {
		size += f.Bytes
	}
	return map[string]any{"job_id": p.ID, "state": p.State, "library_id": p.LibraryID, "source_root": p.SourceRoot, "target_root": p.TargetRoot, "files": len(p.Manifest.Files), "bytes": size, "error": p.Error, "source_cleanup": false, "resume_supported": true, "incremental_catchup": "new_plan_if_catalog_changed"}
}

func mediaTransferOperation(action string, in mediaTransferInput) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if action != "status" {
		unlock, e := lockMediaOperation(in.JobID)
		if e != nil {
			return nil, e
		}
		defer unlock()
	}
	p, err := loadMediaTransfer(db, in.JobID)
	if err != nil {
		return nil, err
	}
	switch action {
	case "status":
		return transferPublic(p), nil
	case "copy":
		if p.State == "switched" || p.State == "rolled_back" {
			return transferPublic(p), nil
		}
		p.State = "copying"
		p.Error = ""
		if err = saveMediaTransfer(db, p); err != nil {
			return nil, err
		}
		if err = os.MkdirAll(p.TargetRoot, 0700); err == nil {
			err = copyMediaTransfer(db, p)
		}
		if err != nil {
			p.State = "copy_failed"
			p.Error = err.Error()
			_ = saveMediaTransfer(db, p)
			return nil, err
		}
		p.State = "copied"
		err = saveMediaTransfer(db, p)
	case "switch":
		err = switchMediaTransfer(db, p, false)
	case "rollback":
		err = switchMediaTransfer(db, p, true)
	default:
		return nil, fmt.Errorf("不支持的迁移操作")
	}
	return transferPublic(p), err
}

func copyMediaTransfer(db *sql.DB, p *mediaTransferPlan) error {
	for _, f := range p.Manifest.Files {
		if f.Role == "original" {
			paths, err := assetLocationPaths(db, f.FileID)
			if err != nil {
				return err
			}
			f.SourcePaths = paths
		} else {
			var path string
			if err := db.QueryRow(`SELECT local_path FROM asset_attachments WHERE library_item_id=? AND sha256=?`, f.EntryID, f.SHA256).Scan(&path); err != nil {
				return err
			}
			f.SourcePaths = []string{path}
		}
		target, err := assetTargetWithin(p.TargetRoot, filepath.Join(p.TargetRoot, filepath.FromSlash(f.RestorePath)))
		if err != nil {
			return err
		}
		if err = copyBackupFile(f, target); err != nil {
			return err
		}
	}
	return nil
}

func switchMediaTransfer(db *sql.DB, p *mediaTransferPlan, rollback bool) error {
	if (!rollback && p.State == "switched") || (rollback && p.State == "rolled_back") {
		return nil
	}
	if (!rollback && p.State != "copied") || (rollback && p.State != "switched") {
		return fmt.Errorf("TRANSFER_STATE_INVALID: 请先完成复制校验或切换")
	}
	expected := p.Manifest.QueryRevision
	from, to := p.SourceRoot, p.TargetRoot
	if rollback {
		expected = p.SwitchedRevision
		from, to = p.TargetRoot, p.SourceRoot
	}
	// Verify the selected side before changing any catalog pointer. Originals are
	// retained, so readers already holding old paths continue through the switch.
	for _, f := range p.Manifest.Files {
		paths := []string{filepath.Join(p.TargetRoot, filepath.FromSlash(f.RestorePath))}
		if rollback {
			if f.Role == "original" {
				candidates, err := assetLocationPaths(db, f.FileID)
				if err != nil {
					return err
				}
				paths = nil
				for _, v := range candidates {
					if !isPathInside(p.TargetRoot, v) {
						paths = append(paths, v)
					}
				}
			} else {
				paths = portableTablePaths(p.Manifest, "asset_attachments", "library_item_id", f.EntryID, "local_path")
			}
		}
		valid := false
		for _, path := range paths {
			info, e := os.Stat(path)
			if e != nil || info.Size() != f.Bytes {
				continue
			}
			h, e := verifiedFileHash(path)
			if e == nil && h == f.SHA256 {
				valid = true
				break
			}
		}
		if !valid {
			return fmt.Errorf("CONTENT_CHANGED: 切换目标或回退原片校验失败")
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// First statement is a conditional write: SQLite serializes the check and
	// pointer change. Concurrent legacy item/user edits invalidate this plan too.
	result, err := tx.Exec(`UPDATE libraries SET root_uri=? WHERE id=? AND root_uri=? AND access_mode NOT IN ('read_only','readonly') AND (SELECT revision FROM media_query_clock WHERE singleton=1)=?`, to, p.LibraryID, from, expected)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("TRANSFER_PLAN_STALE: 目录已变化，请重新计划；现有位置保持不变")
	}
	if rollback {
		if _, err = tx.Exec(`UPDATE media_locations SET state='retired' WHERE storage_id=?`, p.StorageID); err != nil {
			return err
		}
		for _, table := range p.Manifest.Tables {
			if table.Name != "library_items" && table.Name != "asset_attachments" {
				continue
			}
			cols := map[string]int{}
			for i, c := range table.Columns {
				cols[c] = i
			}
			for _, row := range table.Rows {
				if table.Name == "library_items" {
					_, err = tx.Exec(`UPDATE library_items SET local_path=?,relative_path=? WHERE id=?`, row[cols["local_path"]], row[cols["relative_path"]], row[cols["id"]])
				} else {
					_, err = tx.Exec(`UPDATE asset_attachments SET local_path=?,relative_path=? WHERE library_item_id=? AND sha256=?`, row[cols["local_path"]], row[cols["relative_path"]], row[cols["library_item_id"]], row[cols["sha256"]])
				}
				if err != nil {
					return err
				}
			}
		}
		p.State = "rolled_back"
	} else {
		if _, err = tx.Exec(`INSERT INTO media_storages(id,root_path,kind,priority) VALUES(?,?,'local',1000)`, p.StorageID, p.TargetRoot); err != nil {
			return err
		}
		for _, f := range p.Manifest.Files {
			path := filepath.Join(p.TargetRoot, filepath.FromSlash(f.RestorePath))
			if f.Role == "original" {
				if _, err = tx.Exec(`INSERT INTO media_locations VALUES(?,?,?,?, 'verified',?)`, randomID("location"), f.FileID, p.StorageID, f.RestorePath, nowRFC3339()); err != nil {
					return err
				}
				_, err = tx.Exec(`UPDATE library_items SET local_path=?,relative_path=? WHERE id IN (SELECT m.entry_id FROM media_members m JOIN media_versions v ON v.id=m.version_id WHERE m.library_id=? AND v.file_id=?)`, path, f.RestorePath, p.LibraryID, f.FileID)
			} else {
				_, err = tx.Exec(`UPDATE asset_attachments SET local_path=?,relative_path=? WHERE library_item_id=? AND sha256=?`, path, f.RestorePath, f.EntryID, f.SHA256)
			}
			if err != nil {
				return err
			}
		}
		p.State = "switched"
	}
	if err = tx.QueryRow(`SELECT revision FROM media_query_clock WHERE singleton=1`).Scan(&p.SwitchedRevision); err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]any{"job_id": p.ID, "state": p.State, "source_root": from, "target_root": to, "source_cleanup": false})
	if _, err = tx.Exec(`INSERT INTO media_events(event_id,library_id,payload_json,created_at) VALUES(?,?,?,?)`, randomID("event"), p.LibraryID, string(detail), nowRFC3339()); err != nil {
		return err
	}
	if _, err = tx.Exec(`UPDATE media_catalog SET revision=(SELECT MAX(revision) FROM media_events) WHERE singleton=1`); err != nil {
		return err
	}
	data, _ := json.Marshal(p)
	if _, err = tx.Exec(`UPDATE media_transfers SET state=?,plan_json=?,updated_at=? WHERE id=?`, p.State, string(data), nowRFC3339(), p.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func portableTablePaths(m *mediaBackupManifest, table, key, value, column string) []string {
	var result []string
	for _, t := range m.Tables {
		if t.Name != table {
			continue
		}
		ki, ci := -1, -1
		for i, c := range t.Columns {
			if c == key {
				ki = i
			}
			if c == column {
				ci = i
			}
		}
		if ki < 0 || ci < 0 {
			continue
		}
		for _, r := range t.Rows {
			if fmt.Sprint(r[ki]) == value {
				result = append(result, fmt.Sprint(r[ci]))
			}
		}
	}
	return result
}

// Background copy isolates multi-terabyte I/O from the capability request.
func startMediaTransferCopy(in mediaTransferInput) (any, error) {
	if in.JobID == "" {
		return nil, fmt.Errorf("job_id 必填")
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(strings.ToLower(executable), ".test.exe") {
		return mediaTransferOperation("copy", in)
	}
	if err = launchMediaWorker(executable, "--transfer-worker", in.JobID); err != nil {
		return nil, err
	}
	return map[string]any{"job_id": in.JobID, "state": "queued"}, nil
}
