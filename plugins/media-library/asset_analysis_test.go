package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLibraryAnalysisResumesFrozenVersionsAfterOfflineFile(t *testing.T) {
	db, lib, _ := platformFixture(t)
	source := filepath.Join(t.TempDir(), "batch.mp4")
	if !writeTestMP4(t, source) {
		t.Skip("ffmpeg unavailable")
	}
	for _, key := range []string{"first", "second"} {
		if key == "second" {
			f, e := os.OpenFile(source, os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				t.Fatal(e)
			}
			_, e = f.Write([]byte("extra trailing bytes"))
			f.Close()
			if e != nil {
				t.Fatal(e)
			}
		}
		if _, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: lib.ID, Producer: "fixture", IdempotencyKey: key, SourcePath: source, OriginType: "capture"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	value, err := startLibraryAnalysis(mediaAnalysisInput{LibraryID: lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	id := value.(map[string]any)["job_id"].(string)
	var raw string
	if err = db.QueryRow(`SELECT job_json FROM media_analysis_jobs WHERE id=?`, id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var job mediaAnalysisJob
	_ = json.Unmarshal([]byte(raw), &job)
	paths, err := assetLocationPaths(db, job.Targets[1].FileID)
	if err != nil {
		t.Fatal(err)
	}
	path := paths[0]
	if err = os.Rename(path, path+".offline"); err != nil {
		t.Fatal(err)
	}
	if err = runMediaAnalysisWorker(id); err == nil {
		t.Fatal("offline original ignored")
	}
	status, err := mediaAnalysisStatus(id)
	if err != nil || status.(map[string]any)["completed"] != 1 {
		t.Fatal(status, err)
	}
	if err = os.Rename(path+".offline", path); err != nil {
		t.Fatal(err)
	}
	if err = runMediaAnalysisWorker(id); err != nil {
		t.Fatal(err)
	}
	status, err = mediaAnalysisStatus(id)
	if err != nil || status.(map[string]any)["completed"] != 2 || status.(map[string]any)["state"] != "completed" {
		t.Fatal(status, err)
	}
}

func TestCoverageAndBackupPreflightDoNotRegisterLegacyAssets(t *testing.T) {
	db, lib, _ := platformFixture(t)
	if _, err := db.Exec(`INSERT INTO library_items(id,library_id,sha256,relative_path,local_path,kind,title,bytes,adopted_at,updated_at) VALUES('legacy',?,'curated:hint','old.mp4','missing','video','old',5,?,?)`, lib.ID, nowRFC3339(), nowRFC3339()); err != nil {
		t.Fatal(err)
	}
	value, err := mediaAnalysisCoverage(lib.ID)
	if err != nil || value.(map[string]any)["registered"] != 0 || value.(map[string]any)["discovered"] != 1 {
		t.Fatal(value, err)
	}
	if _, err = mediaBackupPlan(mediaBackupInput{LibraryID: lib.ID}); err == nil || !strings.Contains(err.Error(), "REGISTRATION_PENDING") {
		t.Fatal("preflight silently skipped legacy asset", err)
	}
	var count int
	if err = db.QueryRow(`SELECT COUNT(*) FROM media_members`).Scan(&count); err != nil || count != 0 {
		t.Fatal("read-only preflight registered identity", count, err)
	}
}

func TestFormalAnalysisAndProxyTrackIndependentCoverage(t *testing.T) {
	db, lib, _ := platformFixture(t)
	source := filepath.Join(t.TempDir(), "probe.mp4")
	if !writeTestMP4(t, source) {
		t.Skip("ffmpeg unavailable")
	}
	receipt, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: lib.ID, Producer: "fixture", IdempotencyKey: "analysis", SourcePath: source, OriginType: "capture"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := mediaAnalysisCoverage(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before.(map[string]any)["technical_ready"] != 0 {
		t.Fatal(before)
	}
	started, err := startMediaAnalysis(mediaAnalysisInput{Ref: &receipt.Ref, Proxy: true})
	if err != nil {
		t.Fatal(err)
	}
	id := started.(map[string]any)["job_id"].(string)
	if err = runMediaAnalysisWorker(id); err != nil {
		t.Fatal(err)
	}
	after, err := mediaAnalysisCoverage(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := after.(map[string]any)
	if c["hash_verified"] != 1 || c["technical_ready"] != 1 || c["proxy_ready"] != 1 || c["paid_models"] != false {
		t.Fatal(c)
	}
	result, err := searchResources(resourceSearchInput{LibraryID: lib.ID, Scope: "library", MinDimension: 300, MinDurationMS: 900})
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["total"] != 1 {
		t.Fatal("formal probe not searchable", result)
	}
	if err = runMediaAnalysisWorker(id); err != nil {
		t.Fatal(err)
	}
}

func TestSegmentRevisionAndSpatialSearchRemainPinnedToVersion(t *testing.T) {
	db, lib, source := platformFixture(t)
	receipt, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: lib.ID, Producer: "fixture", IdempotencyKey: "segment", SourcePath: source, OriginType: "capture"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	lat, lon := 31.8, 117.2
	in := mediaSegmentInput{Ref: &receipt.Ref, Revision: "manual-r1", Segments: []mediaSegment{{StartMS: 100, EndMS: 900, Text: "合肥城市夜景", Latitude: &lat, Longitude: &lon}}}
	if _, err = mediaSegmentOperation(true, in); err != nil {
		t.Fatal(err)
	}
	if _, err = mediaSegmentOperation(true, in); err != nil {
		t.Fatal(err)
	}
	minlat, maxlat, minlon, maxlon := 31.0, 32.0, 117.0, 118.0
	result, err := mediaSegmentOperation(false, mediaSegmentInput{Ref: &receipt.Ref, Revision: in.Revision, Query: "夜景", MinLat: &minlat, MaxLat: &maxlat, MinLon: &minlon, MaxLon: &maxlon})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.(map[string]any)["items"].([]map[string]any)) != 1 {
		t.Fatal(result)
	}
	in.Segments[0].Text = "changed"
	if _, err = mediaSegmentOperation(true, in); err == nil {
		t.Fatal("overwrote immutable analysis revision")
	}
	lat = 100
	if _, err = mediaSegmentOperation(true, in); err == nil {
		t.Fatal("invalid latitude accepted")
	}
}
