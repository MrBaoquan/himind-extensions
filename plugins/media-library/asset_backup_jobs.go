package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type mediaBackupJob struct {
	ID       string               `json:"job_id"`
	Action   string               `json:"action"`
	State    string               `json:"state"`
	Input    mediaBackupInput     `json:"input"`
	Manifest *mediaBackupManifest `json:"-"`
	Result   any                  `json:"result,omitempty"`
	Error    string               `json:"error,omitempty"`
}

func startMediaBackupJob(action string, in mediaBackupInput) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	id := randomID("backup")
	job := mediaBackupJob{ID: id, Action: action, State: "queued", Input: in}
	data, _ := json.Marshal(job)
	if _, err = db.Exec(`INSERT INTO media_backup_jobs(id,state,job_json,manifest_json,updated_at) VALUES(?,'queued',?,'',?)`, id, string(data), nowRFC3339()); err != nil {
		return nil, err
	}
	if err = launchMediaBackupWorker(id); err != nil {
		return nil, err
	}
	return map[string]any{"job_id": id, "state": "queued", "action": action}, nil
}

func launchMediaBackupWorker(id string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.HasSuffix(strings.ToLower(executable), ".test.exe") {
		return nil
	}
	return launchMediaWorker(executable, "--backup-worker", id)
}

func mediaBackupJobStatus(id string, retry bool) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var data string
	if err = db.QueryRow(`SELECT job_json FROM media_backup_jobs WHERE id=?`, id).Scan(&data); err != nil {
		return nil, fmt.Errorf("BACKUP_JOB_NOT_FOUND: %w", err)
	}
	var job mediaBackupJob
	if err = json.Unmarshal([]byte(data), &job); err != nil {
		return nil, err
	}
	if retry && job.State != "completed" {
		if err = launchMediaBackupWorker(id); err != nil {
			return nil, err
		}
	}
	return map[string]any{"job_id": job.ID, "state": job.State, "action": job.Action, "result": job.Result, "error": job.Error, "copy_resume_supported": job.Action == "create", "restore_retry_mode": "new_staging_folder"}, nil
}

func runMediaBackupWorker(id string) error {
	unlock, err := lockMediaOperation(id)
	if err != nil {
		return err
	}
	defer unlock()
	db, err := openLibraryDB()
	if err != nil {
		return err
	}
	defer db.Close()
	var data, manifest string
	if err = db.QueryRow(`SELECT job_json,manifest_json FROM media_backup_jobs WHERE id=?`, id).Scan(&data, &manifest); err != nil {
		return err
	}
	var job mediaBackupJob
	if err = json.Unmarshal([]byte(data), &job); err != nil {
		return err
	}
	if job.State == "completed" {
		return nil
	}
	save := func() error {
		data, err := json.Marshal(job)
		if err != nil {
			return err
		}
		_, err = db.Exec(`UPDATE media_backup_jobs SET state=?,job_json=?,updated_at=? WHERE id=?`, job.State, string(data), nowRFC3339(), id)
		return err
	}
	job.State = "running"
	job.Error = ""
	if err = save(); err != nil {
		return err
	}
	switch job.Action {
	case "create":
		var m *mediaBackupManifest
		if manifest == "" {
			m, err = captureMediaBackup(db, job.Input)
			if err == nil {
				var bytes []byte
				bytes, err = json.Marshal(m)
				if err == nil {
					_, err = db.Exec(`UPDATE media_backup_jobs SET manifest_json=? WHERE id=?`, string(bytes), id)
				}
			}
		} else {
			err = json.Unmarshal([]byte(manifest), &m)
		}
		if err == nil {
			// Rehydrate only pinned file IDs. Repeated copies verify/reuse completed
			// payloads; the snapshot revision and identity never change on retry.
			for i := range m.Files {
				f := &m.Files[i]
				if f.Role == "original" {
					f.SourcePaths, err = assetLocationPaths(db, f.FileID)
				} else {
					var p string
					err = db.QueryRow(`SELECT local_path FROM asset_attachments WHERE library_item_id=? AND sha256=?`, f.EntryID, f.SHA256).Scan(&p)
					f.SourcePaths = []string{p}
				}
				if err != nil {
					break
				}
			}
		}
		if err == nil {
			job.Result, err = writeMediaBackup(db, job.Input, m)
		}
	case "verify":
		job.Result, err = verifyMediaBackup(job.Input)
	case "restore":
		job.Result, err = restoreMediaBackup(job.Input)
	default:
		err = fmt.Errorf("不支持的备份操作")
	}
	if err != nil {
		job.State = "failed"
		job.Error = err.Error()
	} else {
		job.State = "completed"
	}
	if e := save(); e != nil {
		return e
	}
	return err
}
