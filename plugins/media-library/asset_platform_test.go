package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func platformFixture(t *testing.T) (*sql.DB, *libraryRecord, string) {
	t.Helper()
	t.Setenv("HIMIND_PLUGIN_DATA_ROOT", t.TempDir())
	root := t.TempDir()
	created, err := createLibrary(createLibraryInput{Name: "稳定身份测试", BackendType: "local", RootPath: root})
	if err != nil {
		t.Fatal(err)
	}
	_ = created
	db, err := openLibraryDB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var id string
	if err = db.QueryRow(`SELECT id FROM libraries WHERE root_uri=?`, root).Scan(&id); err != nil {
		t.Fatal(err)
	}
	lib, err := getLibraryWithDB(db, id)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "DJI_0001.MP4")
	if err = os.WriteFile(source, []byte("fixed media output bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	return db, lib, source
}

func TestExplicitMediaBatchGroupsFilesWithoutOverwritingCameraNames(t *testing.T) {
	db, lib, source := platformFixture(t)
	in := mediaIngestInput{LibraryID: lib.ID, Producer: "drone", IdempotencyKey: "card-a/1", SourcePath: source, OriginType: "capture", Batch: "合肥日落", BatchID: "flight-20261124", OriginalRelativePath: "飞行01/卡A/DJI_0001.MP4"}
	a, err := ingestMediaFile(context.Background(), db, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(source, []byte("different recording bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	in.IdempotencyKey = "card-a/2"
	b, err := ingestMediaFile(context.Background(), db, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(a.RelativePath) != filepath.Dir(b.RelativePath) || a.RelativePath == b.RelativePath || a.Ref.FileID == b.Ref.FileID {
		t.Fatal(a, b)
	}
	if !strings.Contains(a.RelativePath, "航拍原片/合肥日落__") || !strings.Contains(a.RelativePath, "/飞行01/卡A/DJI_0001__") {
		t.Fatal(a.RelativePath)
	}
	if content, e := os.ReadFile(a.Path); e != nil || string(content) != "fixed media output bytes" {
		t.Fatal("original overwritten", e)
	}
	c, err := ingestMediaFile(context.Background(), db, in, nil)
	if err != nil || c.Path != b.Path || c.Ref.AssetID != b.Ref.AssetID {
		t.Fatal("retry changed batch path", c, err)
	}
	in.BatchID = "next-flight"
	in.IdempotencyKey = "card-a/3"
	d, err := ingestMediaFile(context.Background(), db, in, nil)
	if err != nil || filepath.Dir(d.RelativePath) == filepath.Dir(b.RelativePath) {
		t.Fatal("independent flights merged", d, err)
	}
}

func TestMediaIngestIdempotencySeparatesBusinessIdentityFromBytes(t *testing.T) {
	db, lib, source := platformFixture(t)
	in := mediaIngestInput{LibraryID: lib.ID, Producer: "test", IdempotencyKey: "take-01", SourcePath: source, OriginType: "capture", Batch: "合肥 夜景", OriginalRelativePath: "飞行01/卡A/DJI_0001.MP4"}
	a, err := ingestMediaFile(context.Background(), db, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ingestMediaFile(context.Background(), db, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Ref.AssetID != b.Ref.AssetID || a.Ref.VersionID != b.Ref.VersionID {
		t.Fatal("retry duplicated identity")
	}
	if !strings.Contains(a.RelativePath, "航拍原片/合肥 夜景") || !strings.HasSuffix(a.RelativePath, "飞行01/卡A/DJI_0001.MP4") {
		t.Fatal(a.RelativePath)
	}
	in.IdempotencyKey = "take-02"
	c, err := ingestMediaFile(context.Background(), db, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Ref.AssetID == c.Ref.AssetID || a.Ref.FileID != c.Ref.FileID {
		t.Fatal("business identities merged or identical bytes not shared")
	}
	in.Title = "changed request"
	if _, err = ingestMediaFile(context.Background(), db, in, nil); err == nil || !strings.Contains(err.Error(), "IDEMPOTENCY_CONFLICT") {
		t.Fatalf("expected conflict: %v", err)
	}
	var count int
	if err = db.QueryRow(`SELECT COUNT(*) FROM media_origins`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("origins=%d %v", count, err)
	}
	result, err := resolveMediaAsset(assetAccessInput{Ref: &a.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["ref"].(mediaAssetRef).VersionID != a.Ref.VersionID {
		t.Fatal("version was not pinned")
	}
	// Every registered copy is tampered: a matching size must not prove identity.
	paths, err := assetLocationPaths(db, a.Ref.FileID)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if err = os.WriteFile(p, []byte("changed media byte output"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = resolveMediaAsset(assetAccessInput{Ref: &a.Ref}); err == nil || !strings.Contains(err.Error(), "CONTENT_CHANGED") {
		t.Fatalf("expected changed content: %v", err)
	}
}

func TestMediaIngestRollbackRetriesPublishedFileWithoutDuplicateCommit(t *testing.T) {
	db, lib, source := platformFixture(t)
	in := mediaIngestInput{LibraryID: lib.ID, Producer: "test", IdempotencyKey: "failure", SourcePath: source, OriginType: "generation"}
	job, err := reserveMediaIngest(db, in)
	if err != nil {
		t.Fatal(err)
	}
	_, err = executeMediaIngest(context.Background(), db, job, func(*sql.Tx, string, mediaAssetRef) error { return fmt.Errorf("injected consumer failure") })
	if err == nil {
		t.Fatal("expected failure")
	}
	var count int
	db.QueryRow(`SELECT COUNT(*) FROM media_assets`).Scan(&count)
	if count != 0 {
		t.Fatal("failed transaction leaked identity")
	}
	receipt, err := executeMediaIngest(context.Background(), db, job, nil)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Ref.AssetID != job.AssetID || receipt.EntryID != job.EntryID {
		t.Fatal("retry changed reserved identity")
	}
	if receipt.State != "portable_ready" || receipt.PortableRevision < receipt.Revision {
		t.Fatalf("portable watermark missing: %#v", receipt)
	}
	if _, err = db.Exec(`UPDATE media_versions SET file_id='other' WHERE id=?`, receipt.Ref.VersionID); err == nil {
		t.Fatal("immutable version was updated")
	}
	if _, err = db.Exec(`UPDATE media_files SET sha256=? WHERE id=?`, strings.Repeat("a", 64), receipt.Ref.FileID); err == nil {
		t.Fatal("verified file was updated")
	}
}

func TestLegacyIdentityPreservesAliasesAndDoesNotTrustPlaceholder(t *testing.T) {
	db, lib, source := platformFixture(t)
	_, err := db.Exec(`INSERT INTO library_items(id,library_id,sha256,relative_path,local_path,kind,title,bytes,adopted_at,updated_at) VALUES('legacy',?,'curated:placeholder','',?,'video','old',23,?,?)`, lib.ID, source, nowRFC3339(), nowRFC3339())
	if err != nil {
		t.Fatal(err)
	}
	if err = backfillAssetIdentities(db); err != nil {
		t.Fatal(err)
	}
	a, err := getAssetRecord(db, assetAccessInput{ID: "legacy", LibraryID: lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	if a.HashState != "pending" || a.Ref.ContentDigest != nil {
		t.Fatal("placeholder became a verified digest")
	}
	if err = backfillAssetIdentities(db); err != nil {
		t.Fatal(err)
	}
	b, err := getAssetRecord(db, assetAccessInput{ID: "legacy", LibraryID: lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	if a.Ref.AssetID != b.Ref.AssetID {
		t.Fatal("backfill changed stable alias")
	}
	if _, err = resolveMediaAsset(assetAccessInput{Ref: &a.Ref}); err == nil || !strings.Contains(err.Error(), "HASH_PENDING") {
		t.Fatalf("pending file resolved: %v", err)
	}
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("schema migration broke foreign keys")
	}
}

func TestReadableArchiveRejectsTraversalAndPortableSecrets(t *testing.T) {
	for _, path := range []string{"../outside.mp4", "C:/outside.mp4", "/outside.mp4", "卡A/../../outside.mp4"} {
		if _, err := readableAssetRelative(mediaIngestInput{OriginType: "capture", OriginalRelativePath: path}, "ingest-01234567890123456789012345678901"); err == nil {
			t.Fatal(path)
		}
	}
	if safeArchiveComponent("CON.mp4") != "_CON.mp4" {
		t.Fatal("Windows reserved name not escaped")
	}
	if validatePortableManifest(map[string]any{"input": map[string]any{"api_key": "secret"}}) == nil {
		t.Fatal("secret accepted")
	}
	if validatePortableManifest("https://host/media?X-Amz-Signature=secret") == nil {
		t.Fatal("signed URL accepted")
	}
}
