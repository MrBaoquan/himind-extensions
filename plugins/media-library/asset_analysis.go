package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type mediaAnalysisInput struct {
	Ref       *mediaAssetRef `json:"ref"`
	LibraryID string         `json:"library_id"`
	JobID     string         `json:"job_id"`
	Proxy     bool           `json:"proxy"`
}
type mediaAnalysisJob struct {
	ID        string             `json:"job_id"`
	State     string             `json:"state"`
	Input     mediaAnalysisInput `json:"input"`
	Error     string             `json:"error,omitempty"`
	UpdatedAt string             `json:"updated_at"`
	Targets   []mediaAssetRef    `json:"targets,omitempty"`
	Next      int                `json:"next_index"`
}

func launchMediaAnalysisWorker(id string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(filepath.Base(exe)), ".test") {
		return nil
	}
	return launchMediaWorker(exe, "--analysis-worker", id)
}

func startLibraryAnalysis(in mediaAnalysisInput) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if _, err = getLibraryWithDB(db, in.LibraryID); err != nil {
		return nil, err
	}
	// Freeze a batch of immutable versions, with one sequential disk/CPU worker.
	// Registration is explicit here; coverage/preflight never starts this work.
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id FROM library_items WHERE library_id=? AND deleted_at='' ORDER BY id`, in.LibraryID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err = registerLegacyIdentity(tx, id); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	job := mediaAnalysisJob{ID: randomID("analysis"), State: "queued", Input: in, UpdatedAt: nowRFC3339(), Targets: []mediaAssetRef{}}
	for _, id := range ids {
		record, e := getAssetRecord(db, assetAccessInput{ID: id, LibraryID: in.LibraryID})
		if e != nil {
			return nil, e
		}
		job.Targets = append(job.Targets, record.Ref)
	}
	data, _ := json.Marshal(job)
	if _, err = db.Exec(`INSERT INTO media_analysis_jobs VALUES(?,'',?,?,?)`, job.ID, job.State, string(data), job.UpdatedAt); err != nil {
		return nil, err
	}
	if err = launchMediaAnalysisWorker(job.ID); err != nil {
		return nil, err
	}
	return map[string]any{"job_id": job.ID, "state": job.State, "total": len(job.Targets), "paid_models": false, "network": false}, nil
}

func retryMediaAnalysis(id string) (any, error) {
	value, err := mediaAnalysisStatus(id)
	if err != nil {
		return nil, err
	}
	job := value.(map[string]any)
	if job["state"] != "completed" {
		if err = launchMediaAnalysisWorker(id); err != nil {
			return nil, err
		}
	}
	return job, nil
}

func startMediaAnalysis(in mediaAnalysisInput) (any, error) {
	if in.Ref == nil {
		return nil, fmt.Errorf("固定版本 ref 必填")
	}
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	record, err := getAssetRecord(db, assetAccessInput{Ref: in.Ref})
	if err != nil {
		return nil, err
	}
	recipe := "probe-v1"
	if in.Proxy {
		recipe += "-proxy720"
	}
	id := stableID("verify", in.Ref.CatalogID+"|"+in.Ref.VersionID+"|"+recipe)
	job := mediaAnalysisJob{ID: id, State: "queued", Input: in, UpdatedAt: nowRFC3339()}
	var existing string
	if db.QueryRow(`SELECT job_json FROM media_analysis_jobs WHERE id=?`, id).Scan(&existing) == nil {
		if err = json.Unmarshal([]byte(existing), &job); err != nil {
			return nil, err
		}
		if job.State == "completed" {
			return job, nil
		}
	}
	data, _ := json.Marshal(job)
	if _, err = db.Exec(`INSERT INTO media_analysis_jobs(id,version_id,state,job_json,updated_at) VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET state='queued',updated_at=excluded.updated_at`, id, record.Ref.VersionID, "queued", string(data), nowRFC3339()); err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if !strings.Contains(strings.ToLower(filepath.Base(exe)), ".test") {
		if err = launchMediaWorker(exe, "--analysis-worker", id); err != nil {
			return nil, err
		}
	}
	return map[string]any{"job_id": id, "state": "queued", "network": false, "paid_models": false}, nil
}

func mediaAnalysisStatus(id string) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var data string
	if err = db.QueryRow(`SELECT job_json FROM media_analysis_jobs WHERE id=?`, id).Scan(&data); err != nil {
		return nil, err
	}
	var job mediaAnalysisJob
	err = json.Unmarshal([]byte(data), &job)
	return map[string]any{"job_id": job.ID, "state": job.State, "library_id": job.Input.LibraryID, "total": len(job.Targets), "completed": job.Next, "error": job.Error, "proxy": job.Input.Proxy, "updated_at": job.UpdatedAt}, err
}

func runMediaAnalysisWorker(id string) error {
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
	var data string
	if err = db.QueryRow(`SELECT job_json FROM media_analysis_jobs WHERE id=?`, id).Scan(&data); err != nil {
		return err
	}
	var job mediaAnalysisJob
	if err = json.Unmarshal([]byte(data), &job); err != nil {
		return err
	}
	if job.State == "completed" {
		return nil
	}
	save := func() error {
		job.UpdatedAt = nowRFC3339()
		b, e := json.Marshal(job)
		if e != nil {
			return e
		}
		_, e = db.Exec(`UPDATE media_analysis_jobs SET state=?,job_json=?,updated_at=? WHERE id=?`, job.State, string(b), job.UpdatedAt, id)
		return e
	}
	job.State = "running"
	job.Error = ""
	if err = save(); err != nil {
		return err
	}
	if job.Input.Ref == nil {
		libraryUnlock, e := lockMediaOperation(stableID("analysis", "library|"+job.Input.LibraryID))
		if e != nil {
			job.State = "failed"
			job.Error = e.Error()
			_ = save()
			return e
		}
		defer libraryUnlock()
		for job.Next < len(job.Targets) {
			ref := job.Targets[job.Next]
			record, e := getAssetRecord(db, assetAccessInput{Ref: &ref})
			if e == nil && record.HashState == "pending" {
				_, e = verifyMediaAsset(assetAccessInput{Ref: &ref})
			}
			if e == nil {
				e = analyzeMediaVersion(db, mediaAnalysisInput{Ref: &ref, Proxy: job.Input.Proxy && record.Kind == "video"})
			}
			if e != nil {
				job.State = "failed"
				job.Error = fmt.Sprintf("%d/%d: %v", job.Next+1, len(job.Targets), e)
				_ = save()
				return e
			}
			job.Next++
			if err = save(); err != nil {
				return err
			}
		}
		job.State = "completed"
		return save()
	}
	// Legacy pending hashes are verified as a separate, visible coverage stage.
	record, err := getAssetRecord(db, assetAccessInput{Ref: job.Input.Ref})
	if err == nil && record.HashState == "pending" {
		_, err = verifyMediaAsset(assetAccessInput{Ref: job.Input.Ref})
	}
	if err == nil {
		err = analyzeMediaVersion(db, job.Input)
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

func analyzeMediaVersion(db *sql.DB, in mediaAnalysisInput) error {
	resolved, err := resolveMediaAsset(assetAccessInput{Ref: in.Ref})
	if err != nil {
		return err
	}
	record, err := getAssetRecord(db, assetAccessInput{Ref: in.Ref})
	if err != nil {
		return err
	}
	path := resolved.(map[string]any)["path"].(string)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	info, err := probeFile(ctx, path, record.Kind)
	if err != nil {
		return err
	}
	payload := map[string]any{"width": info.Width, "height": info.Height, "duration_ms": info.DurationMS, "fps": info.FPS, "codec": info.Codec, "bit_depth": info.BitDepth, "hdr": info.HDR, "rotation": info.Rotation, "captured_at": info.CapturedAt, "format": info.Format, "tags": info.Tags, "probe_state": "ready", "analysis_recipe": "ffprobe-v1"}
	if in.Proxy {
		if record.Kind != "video" {
			return fmt.Errorf("PROXY_UNSUPPORTED: 当前代理仅支持视频")
		}
		tool := resolveMediaTools().FFmpeg
		if tool == "" {
			return fmt.Errorf("PROXY_TOOL_MISSING: 未找到 ffmpeg")
		}
		root, err := pluginDataRoot()
		if err != nil {
			return err
		}
		dir := filepath.Join(root, "asset-derived", record.Ref.VersionID)
		if err = os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		output := filepath.Join(dir, "proxy720.mp4")
		stage := filepath.Join(dir, "proxy720.staging.mp4")
		command := exec.CommandContext(ctx, tool, "-hide_banner", "-loglevel", "error", "-y", "-i", path, "-map", "0:v:0", "-map", "0:a?", "-vf", "scale=-2:720:force_original_aspect_ratio=decrease", "-c:v", "libx264", "-preset", "fast", "-crf", "25", "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", stage)
		hideMediaWorker(command)
		if result, e := command.CombinedOutput(); e != nil {
			return fmt.Errorf("PROXY_FAILED: %v %s", e, string(result[:min(len(result), 500)]))
		}
		hash, err := verifiedFileHash(stage)
		if err != nil {
			return err
		}
		if err = commitAcquisitionCopy(ctx, stage, output, hash); err != nil {
			return err
		}
		_ = os.Remove(stage)
		payload["proxy"] = map[string]any{"role": "proxy", "path": output, "sha256": hash, "recipe": "h264-720p-v1", "original_ref": record.Ref}
	}
	// Probe/transcode reads can overlap an external edit; reject changed originals
	// before promoting technical facts or derived coverage.
	if _, err = resolveMediaAsset(assetAccessInput{Ref: &record.Ref}); err != nil {
		return err
	}
	data, _ := json.Marshal(payload)
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`INSERT INTO media_analysis VALUES(?,'technical','ffprobe-v1','ready',?,?) ON CONFLICT(version_id,analysis_type,recipe) DO UPDATE SET state=excluded.state,payload_json=excluded.payload_json,updated_at=excluded.updated_at`, record.Ref.VersionID, string(data), nowRFC3339()); err != nil {
		return err
	}
	if in.Proxy {
		proxy, _ := json.Marshal(payload["proxy"])
		if _, err = tx.Exec(`INSERT INTO media_analysis VALUES(?,'proxy','h264-720p-v1','ready',?,?) ON CONFLICT(version_id,analysis_type,recipe) DO UPDATE SET state=excluded.state,payload_json=excluded.payload_json,updated_at=excluded.updated_at`, record.Ref.VersionID, string(proxy), nowRFC3339()); err != nil {
			return err
		}
	}
	// Update only current memberships; old-version facts stay version-scoped.
	if _, err = tx.Exec(`UPDATE library_items SET metadata_json=json_patch(metadata_json,?) WHERE id IN (SELECT entry_id FROM media_members WHERE version_id=?)`, string(data), record.Ref.VersionID); err != nil {
		return err
	}
	return tx.Commit()
}

func mediaAnalysisCoverage(library string) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var discovered, registered, verified, probed, proxy int
	if err = db.QueryRow(`SELECT COUNT(*) FROM library_items WHERE library_id=? AND deleted_at=''`, library).Scan(&discovered); err != nil {
		return nil, err
	}
	if err = db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(f.hash_state='verified'),0),COALESCE(SUM(EXISTS(SELECT 1 FROM media_analysis a WHERE a.version_id=v.id AND a.analysis_type='technical' AND a.state='ready')),0),COALESCE(SUM(EXISTS(SELECT 1 FROM media_analysis a WHERE a.version_id=v.id AND a.analysis_type='proxy' AND a.state='ready')),0) FROM media_members m JOIN library_items li ON li.id=m.entry_id JOIN media_versions v ON v.id=m.version_id JOIN media_files f ON f.id=v.file_id WHERE m.library_id=? AND li.deleted_at=''`, library).Scan(&registered, &verified, &probed, &proxy); err != nil {
		return nil, err
	}
	return map[string]any{"library_id": library, "discovered": discovered, "registered": registered, "hash_verified": verified, "hash_pending": registered - verified, "technical_ready": probed, "technical_unknown": registered - probed, "proxy_ready": proxy, "proxy_missing": registered - proxy, "semantic_enabled": false, "paid_models": false, "proxy_coverage_semantics": "catalog_registration; availability checked when used"}, nil
}
