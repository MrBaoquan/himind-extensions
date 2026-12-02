package main

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestMediaTransferCopySwitchOldReferenceAndRollback(t *testing.T) {
	db, lib, source := platformFixture(t)
	a, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: lib.ID, Producer: "fixture", IdempotencyKey: "one", SourcePath: source, OriginType: "capture"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := planMediaTransfer(mediaTransferInput{LibraryID: lib.ID, Destination: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	in := mediaTransferInput{JobID: result.(map[string]any)["job_id"].(string)}
	if _, err = mediaTransferOperation("copy", in); err != nil {
		t.Fatal(err)
	}
	if _, err = mediaTransferOperation("switch", in); err != nil {
		t.Fatal(err)
	}
	value, err := resolveMediaAsset(assetAccessInput{Ref: &a.Ref})
	if err != nil {
		t.Fatal(err)
	}
	path := value.(map[string]any)["path"].(string)
	if path == a.Path {
		t.Fatal("did not prefer new location")
	}
	if _, err = os.Stat(a.Path); err != nil {
		t.Fatal("source removed", err)
	}
	if _, err = mediaTransferOperation("rollback", in); err != nil {
		t.Fatal(err)
	}
	value, err = resolveMediaAsset(assetAccessInput{Ref: &a.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if value.(map[string]any)["path"] != a.Path {
		t.Fatal("old reference failed rollback")
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal("new copy removed on rollback", err)
	}
}

func TestMediaTransferRejectsStalePlanAndChangedRollbackSource(t *testing.T) {
	db, lib, source := platformFixture(t)
	a, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: lib.ID, Producer: "fixture", IdempotencyKey: "one", SourcePath: source, OriginType: "capture"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan := func() mediaTransferInput {
		v, e := planMediaTransfer(mediaTransferInput{LibraryID: lib.ID, Destination: t.TempDir()})
		if e != nil {
			t.Fatal(e)
		}
		return mediaTransferInput{JobID: v.(map[string]any)["job_id"].(string)}
	}
	in := plan()
	if _, err = mediaTransferOperation("copy", in); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE library_items SET title='new' WHERE id=?`, a.EntryID); err != nil {
		t.Fatal(err)
	}
	if _, err = mediaTransferOperation("switch", in); err == nil || !strings.Contains(err.Error(), "TRANSFER_PLAN_STALE") {
		t.Fatal("stale plan switched", err)
	}
	in = plan()
	if _, err = mediaTransferOperation("copy", in); err != nil {
		t.Fatal(err)
	}
	if _, err = mediaTransferOperation("switch", in); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(a.Path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = mediaTransferOperation("rollback", in); err == nil || !strings.Contains(err.Error(), "CONTENT_CHANGED") {
		t.Fatal("changed source accepted", err)
	}
}
