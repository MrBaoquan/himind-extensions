package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMediaBackupRestoresHistoricalVersionsAliasesUserStateAndAttachments(t *testing.T) {
	db, lib, source := platformFixture(t)
	a, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: lib.ID, Producer: "fixture", IdempotencyKey: "take", SourcePath: source, OriginType: "capture", Manifest: json.RawMessage(`{"schema":"fixture","project_id":"p1","rights":{"license":"private"}}`)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Advance the membership while retaining the first immutable version.
	current := filepath.Join(lib.RootURI, "current.mp4")
	if err = os.WriteFile(current, []byte("a newer file with different bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	digest, err := verifiedFileHash(current)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(current)
	statements := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO media_files(id,sha256,bytes,storage_scope,hash_state,created_at) VALUES('new-file',?,?,?,'verified',?)`, []any{digest, info.Size(), lib.ID, nowRFC3339()}},
		{`INSERT INTO media_versions VALUES('new-version',?,'new-file',?)`, []any{a.Ref.AssetID, nowRFC3339()}},
		{`INSERT INTO media_storages(id,root_path) VALUES('new-storage',?)`, []any{lib.RootURI}},
		{`INSERT INTO media_locations(id,file_id,storage_id,relative_path,state) VALUES('new-location','new-file','new-storage','current.mp4','verified')`, nil},
		{`UPDATE media_members SET version_id='new-version' WHERE entry_id=?`, []any{a.EntryID}},
		{`UPDATE library_items SET relative_path='current.mp4',local_path=?,metadata_json='{"width":3840,"duration_ms":12345}' WHERE id=?`, []any{current, a.EntryID}},
		{`INSERT INTO user_asset_state(asset_id,tags_json,rating,note,updated_at) VALUES(?,'["城市","航拍"]',5,'保留备注',?)`, []any{a.EntryID, nowRFC3339()}},
		{`UPDATE media_events SET delivered=0`, nil},
		{`UPDATE libraries SET credential_ref='agent-only-secret' WHERE id=?`, []any{lib.ID}},
	}
	for _, s := range statements {
		if _, err = db.Exec(s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	attachment := filepath.Join(lib.RootURI, "subtitle.srt")
	if err = os.WriteFile(attachment, []byte("1\n00:00:00,000 --> 00:00:01,000\n城市\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ah, _ := verifiedFileHash(attachment)
	ai, _ := os.Stat(attachment)
	if _, err = db.Exec(`INSERT INTO asset_attachments VALUES(?,?,?,'subtitle.srt','subtitle','zh','subtitle.srt',?,'','fixture',?)`, a.EntryID, ah, attachment, ai.Size(), nowRFC3339()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO media_analysis VALUES(?,'proxy','fixture','ready','{"path":"old-machine-proxy.mp4"}',?)`, a.Ref.VersionID, nowRFC3339()); err != nil {
		t.Fatal(err)
	}
	result, err := createMediaBackup(mediaBackupInput{LibraryID: lib.ID, Destination: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := result.(map[string]any)["snapshot_path"].(string)
	m, err := readMediaBackup(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Files) != 3 || !m.PayloadComplete || m.ProjectEditable {
		t.Fatalf("wrong coverage: %#v", m)
	}
	data, _ := os.ReadFile(filepath.Join(snapshot, "manifest.json"))
	if strings.Contains(string(data), "agent-only-secret") {
		t.Fatal("credential leaked")
	}
	restored, err := restoreMediaBackup(mediaBackupInput{SnapshotPath: snapshot, RestoreRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	desc := restored.(map[string]any)
	restoredDB, err := openLibraryDBAt(desc["database_path"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer restoredDB.Close()
	var proxyState string
	if err = restoredDB.QueryRow(`SELECT state FROM media_analysis WHERE analysis_type='proxy'`).Scan(&proxyState); err != nil || proxyState != "missing" {
		t.Fatal("unbacked proxy advertised as ready", proxyState, err)
	}
	record, err := getAssetRecord(restoredDB, assetAccessInput{Ref: &a.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if record.Ref != a.Ref { // digest pointers differ after decoding; compare serialized refs.
		x, _ := json.Marshal(record.Ref)
		y, _ := json.Marshal(a.Ref)
		if string(x) != string(y) {
			t.Fatal("fixed identity changed")
		}
	}
	paths, err := assetLocationPaths(restoredDB, a.Ref.FileID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := verifiedFileHash(paths[0])
	if err != nil || got != a.Ref.ContentDigest.Value {
		t.Fatal("historical bytes lost", err)
	}
	var mode, credential, note, tags string
	var count int
	if err = restoredDB.QueryRow(`SELECT access_mode,credential_ref FROM libraries WHERE id=?`, lib.ID).Scan(&mode, &credential); err != nil || mode != "read_only" || credential != "" {
		t.Fatal(mode, credential, err)
	}
	if err = restoredDB.QueryRow(`SELECT note,tags_json FROM user_asset_state WHERE asset_id=?`, a.EntryID).Scan(&note, &tags); err != nil || note != "保留备注" || !strings.Contains(tags, "城市") {
		t.Fatal(note, tags, err)
	}
	if err = restoredDB.QueryRow(`SELECT COUNT(*) FROM media_search_docs WHERE width=3840 AND duration_ms=12345`).Scan(&count); err != nil || count != 1 {
		t.Fatal("technical search projection lost", count, err)
	}
	if err = restoredDB.QueryRow(`SELECT COUNT(*) FROM media_events`).Scan(&count); err != nil || count != 1 {
		t.Fatal("undelivered committed event lost", count, err)
	}
	var local string
	if err = restoredDB.QueryRow(`SELECT local_path FROM asset_attachments`).Scan(&local); err != nil {
		t.Fatal(err)
	}
	got, err = verifiedFileHash(local)
	if err != nil || got != ah {
		t.Fatal("attachment lost", err)
	}
}

func TestMediaBackupRejectsMissingCorruptMetadataOnlyAndEscapingPayloads(t *testing.T) {
	db, lib, source := platformFixture(t)
	_, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: lib.ID, Producer: "fixture", IdempotencyKey: "one", SourcePath: source, OriginType: "import"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := createMediaBackup(mediaBackupInput{LibraryID: lib.ID, Destination: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := result.(map[string]any)["snapshot_path"].(string)
	m, err := readMediaBackup(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(snapshot, filepath.FromSlash(m.Files[0].PayloadPath))
	if err = os.WriteFile(payload, []byte(strings.Repeat("x", int(m.Files[0].Bytes))), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readMediaBackup(snapshot); err == nil || !strings.Contains(err.Error(), "BACKUP_CORRUPT") {
		t.Fatal("accepted corrupted payload", err)
	}
	if _, err = restoreMediaBackup(mediaBackupInput{SnapshotPath: snapshot, RestoreRoot: t.TempDir()}); err == nil {
		t.Fatal("restored corrupt payload")
	}
	m.MetadataOnly = true
	m.PayloadComplete = false
	m.Files[0].RestorePath = "../outside.mp4"
	writeBackupManifestFixture(t, snapshot, m)
	if _, err = readMediaBackup(snapshot); err == nil || !strings.Contains(err.Error(), "BACKUP_PATH_INVALID") {
		t.Fatal("accepted escaping metadata-only manifest", err)
	}
	m.Files[0].RestorePath = "safe.mp4"
	writeBackupManifestFixture(t, snapshot, m)
	if _, err = restoreMediaBackup(mediaBackupInput{SnapshotPath: snapshot, RestoreRoot: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "PAYLOAD_INCOMPLETE") {
		t.Fatal("claimed full restore from metadata only", err)
	}
	m.Tables = append(m.Tables, portableTable{Name: "schema_migrations", Columns: []string{"name"}, Rows: [][]any{{"bad"}}})
	target, err := openLibraryDBAt(filepath.Join(t.TempDir(), "restore.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if err = restorePortableTables(target, m); err == nil || !strings.Contains(err.Error(), "RESTORE_SCHEMA_INVALID") {
		t.Fatal("accepted non-portable table", err)
	}
}

func writeBackupManifestFixture(t *testing.T, root string, m *mediaBackupManifest) {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "manifest.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	h, err := verifiedFileHash(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "manifest.sha256"), []byte(h), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMediaBackupJobRetriesFrozenSnapshotWithoutDuplicatingDirectory(t *testing.T) {
	db, lib, source := platformFixture(t)
	receipt, err := ingestMediaFile(context.Background(), db, mediaIngestInput{LibraryID: lib.ID, Producer: "fixture", IdempotencyKey: "job", SourcePath: source, OriginType: "capture"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	destination := t.TempDir()
	value, err := startMediaBackupJob("create", mediaBackupInput{LibraryID: lib.ID, Destination: destination})
	if err != nil {
		t.Fatal(err)
	}
	id := value.(map[string]any)["job_id"].(string)
	offline := receipt.Path + ".offline"
	if err = os.Rename(receipt.Path, offline); err != nil {
		t.Fatal(err)
	}
	if err = runMediaBackupWorker(id); err == nil {
		t.Fatal("missing source unexpectedly succeeded")
	}
	var firstManifest string
	if err = db.QueryRow(`SELECT manifest_json FROM media_backup_jobs WHERE id=?`, id).Scan(&firstManifest); err != nil || firstManifest == "" {
		t.Fatal("snapshot was not pinned", err)
	}
	if err = os.Rename(offline, receipt.Path); err != nil {
		t.Fatal(err)
	}
	// A later user edit must not silently change the pinned metadata revision.
	if _, err = db.Exec(`UPDATE library_items SET title='later edit' WHERE id=?`, receipt.EntryID); err != nil {
		t.Fatal(err)
	}
	if err = runMediaBackupWorker(id); err != nil {
		t.Fatal(err)
	}
	if err = runMediaBackupWorker(id); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(destination)
	if err != nil || len(entries) != 1 {
		t.Fatal("retry created a second snapshot", len(entries), err)
	}
	status, err := mediaBackupJobStatus(id, false)
	if err != nil || status.(map[string]any)["state"] != "completed" {
		t.Fatal(status, err)
	}
	m, err := readMediaBackup(filepath.Join(destination, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range m.Tables {
		if table.Name == "library_items" {
			for i, c := range table.Columns {
				if c == "title" && table.Rows[0][i] == "later edit" {
					t.Fatal("retry silently refreshed frozen snapshot")
				}
			}
		}
	}
}
