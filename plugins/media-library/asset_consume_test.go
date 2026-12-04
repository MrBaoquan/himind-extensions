package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaterializePinsVersionVerifiesCopyAndRecordsConsumerReceipt(t *testing.T) {
	db, lib, source := platformFixture(t)
	saved, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: lib.ID, Producer: "fixture", IdempotencyKey: "output", SourcePath: source, OriginType: "render"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	in := materializeInput{Ref: &saved.Ref, WorkspaceRoot: root, RelativePath: "project/source.mp4", Consumer: "workbench", IdempotencyKey: "project/artifact"}
	result, err := materializeMediaAsset(in)
	if err != nil {
		t.Fatal(err)
	}
	receipt := result.(materializationReceipt)
	if receipt.Ref.VersionID != saved.Ref.VersionID || receipt.SHA256 != saved.Ref.ContentDigest.Value {
		t.Fatal("materialization lost pinned reference")
	}
	if _, err = materializeMediaAsset(in); err != nil {
		t.Fatal(err)
	}
	use := assetUseInput{Consumer: "workbench", IdempotencyKey: "project/artifact", MaterializationID: receipt.ID, ConsumerRef: json.RawMessage(`{"project_id":"project","artifact_id":"artifact"}`)}
	if _, err = recordMediaAssetUse(use); err != nil {
		t.Fatal(err)
	}
	if _, err = recordMediaAssetUse(use); err != nil {
		t.Fatal(err)
	}
	use.Consumer = "other"
	if _, err = recordMediaAssetUse(use); err == nil {
		t.Fatal("another consumer claimed a receipt")
	}
	if err = os.WriteFile(filepath.Join(root, "project/source.mp4"), []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = materializeMediaAsset(in); err == nil || !strings.Contains(err.Error(), "MATERIALIZED_CONTENT_CHANGED") {
		t.Fatalf("overwrote edited project file: %v", err)
	}
	in.RelativePath = "../escape.mp4"
	if _, err = materializeMediaAsset(in); err == nil {
		t.Fatal("escaped workspace")
	}
}

func TestLegacyVerificationRejectsOldDigestMismatch(t *testing.T) {
	db, lib, source := platformFixture(t)
	_, err := db.Exec(`INSERT INTO library_items(id,library_id,sha256,local_path,relative_path,kind,title,bytes,adopted_at,updated_at) VALUES('old',?,? ,?,'','video','old',24,?,?)`, lib.ID, strings.Repeat("a", 64), source, nowRFC3339(), nowRFC3339())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = verifyMediaAsset(assetAccessInput{ID: "old", LibraryID: lib.ID}); err == nil || !strings.Contains(err.Error(), "CONTENT_CHANGED") {
		t.Fatalf("old mismatch accepted: %v", err)
	}
}

func TestLegacyGetIsReadOnlyAndVerificationOnlyRegistersRequestedAsset(t *testing.T) {
	db, lib, source := platformFixture(t)
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"selected", "unrelated"} {
		if _, err = db.Exec(`INSERT INTO library_items(id,library_id,sha256,local_path,relative_path,kind,title,bytes,adopted_at,updated_at) VALUES(?,?,'curated:hint',?,'','video',?,?,?,?)`, id, lib.ID, source, id, info.Size(), nowRFC3339(), nowRFC3339()); err != nil {
			t.Fatal(err)
		}
	}
	value, err := getMediaAsset(assetAccessInput{ID: "selected", LibraryID: lib.ID})
	if err != nil || value.(map[string]any)["registration_state"] != "pending" {
		t.Fatal(value, err)
	}
	var count int
	if err = db.QueryRow(`SELECT COUNT(*) FROM media_members`).Scan(&count); err != nil || count != 0 {
		t.Fatal("get registered identities", count, err)
	}
	if _, err = verifyMediaAsset(assetAccessInput{ID: "selected", LibraryID: "wrong-library"}); err == nil {
		t.Fatal("wrong library accepted")
	}
	value, err = verifyMediaAsset(assetAccessInput{ID: "selected", LibraryID: lib.ID})
	if err != nil || value.(*assetRecord).HashState != "verified" {
		t.Fatal(value, err)
	}
	if err = db.QueryRow(`SELECT COUNT(*) FROM media_members`).Scan(&count); err != nil || count != 1 {
		t.Fatal("verify registered unrelated assets", count, err)
	}
	again, err := verifyMediaAsset(assetAccessInput{Ref: &value.(*assetRecord).Ref})
	if err != nil || again.(*assetRecord).Ref.VersionID != value.(*assetRecord).Ref.VersionID || *again.(*assetRecord).Ref.ContentDigest != *value.(*assetRecord).Ref.ContentDigest {
		t.Fatal("verified response changed shape", again, err)
	}
}
