package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestExactSourceFolderBrowsesDirectChildrenAcrossPages(t *testing.T) {
	t.Setenv("HIMIND_PLUGIN_DATA_ROOT", t.TempDir())
	root := t.TempDir()
	for _, path := range []string{"root.png", "中国舞/1.png", "中国舞/2.png", "中国舞/排练/3.png", "中国舞旧/4.png"} {
		file := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		writeTestPNG(t, file)
	}
	created, rpcErr := call(t, "media-library.source.add", map[string]any{"path": root})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	id := decode(t, created)["id"].(string)
	if _, rpcErr := call(t, "media-library.source.scan.batch", map[string]any{"source_id": id, "restart": true, "max_entries": 100}); rpcErr != nil {
		t.Fatal(rpcErr)
	}
	path := ""
	in := resourceSearchInput{Scope: "sources", SourceID: id, SourceFolder: &path, Limit: 1}
	search := func() map[string]any {
		t.Helper()
		result, err := searchResources(in)
		if err != nil {
			t.Fatal(err)
		}
		return result.(map[string]any)
	}
	result := search()
	if result["total"] != 1 || !slices.Equal(result["folders"].([]string), []string{"中国舞", "中国舞旧"}) {
		t.Fatal(result)
	}
	path = "中国舞"
	result = search()
	if result["total"] != 2 || !slices.Equal(result["folders"].([]string), []string{"排练"}) {
		t.Fatal(result)
	}
	firstID := result["items"].([]resourceSearchItem)[0].ID
	in.Cursor = result["next_cursor"].(string)
	result = search()
	if result["items"].([]resourceSearchItem)[0].ID == firstID || result["next_cursor"] != "" {
		t.Fatal(result)
	}
}

func TestExactChineseSearchTraversesOlderThan1000AndRejectsChangedQuery(t *testing.T) {
	db, lib, _ := platformFixture(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1207; i++ {
		id := fmt.Sprintf("old-%04d", i)
		if _, err = tx.Exec(`INSERT INTO library_items(id,library_id,sha256,relative_path,local_path,kind,title,bytes,adopted_at,updated_at,metadata_json) VALUES(?,?,?,'','missing','video',?,5,?,?,'{"width":3840,"height":2160,"duration_ms":12345,"probe_state":"ready"}')`, id, lib.ID, id, "城市夜景"+id, nowRFC3339(), nowRFC3339()); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	in := resourceSearchInput{Query: "夜景", Scope: "library", LibraryID: lib.ID, MinDimension: 3840, MinDurationMS: 10000, Limit: 97}
	seen := map[string]bool{}
	firstCursor := ""
	for page := 0; page < 20; page++ {
		value, err := searchResources(in)
		if err != nil {
			t.Fatal(err)
		}
		result := value.(map[string]any)
		if result["total"] != 1207 || result["total_mode"] != "exact" || result["coverage"] != "all" {
			t.Fatal(result)
		}
		for _, item := range result["items"].([]resourceSearchItem) {
			if seen[item.ID] {
				t.Fatal("duplicate " + item.ID)
			}
			seen[item.ID] = true
			if item.Width != 3840 {
				t.Fatal("formal technical metadata absent")
			}
		}
		in.Cursor = result["next_cursor"].(string)
		if firstCursor == "" {
			firstCursor = in.Cursor
		}
		if in.Cursor == "" {
			break
		}
	}
	if len(seen) != 1207 {
		t.Fatalf("truncated Chinese recall: %d", len(seen))
	}
	in.Cursor = firstCursor
	in.Query = "城市"
	if _, err = searchResources(in); err == nil || !strings.Contains(err.Error(), "INVALID_CURSOR") {
		t.Fatalf("cross query cursor accepted: %v", err)
	}
	in.Query = "夜景"
	if _, err = db.Exec(`UPDATE library_items SET title='新标题' WHERE id='old-0000'`); err != nil {
		t.Fatal(err)
	}
	if _, err = searchResources(in); err == nil || !strings.Contains(err.Error(), "CURSOR_EXPIRED") {
		t.Fatalf("catalog change silently shifted pages: %v", err)
	}
}

func TestExactSearchDurationDoesNotBypassLibraryScopeOrIncludeUnknown(t *testing.T) {
	db, lib, _ := platformFixture(t)
	_, err := db.Exec(`INSERT INTO library_items(id,library_id,sha256,relative_path,local_path,kind,title,bytes,adopted_at,updated_at,metadata_json) VALUES('unknown',?,'unknown','','missing','video','unknown',5,?,?,'{}'),('outside','outside','outside','','missing','video','outside',5,?,?,'{"duration_ms":10}')`, lib.ID, nowRFC3339(), nowRFC3339(), nowRFC3339(), nowRFC3339())
	if err != nil {
		t.Fatal(err)
	}
	result, err := searchResources(resourceSearchInput{Scope: "library", LibraryID: lib.ID, MaxDurationMS: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["total"] != 0 {
		t.Fatal("unknown duration or another library leaked")
	}
}

func TestExactAllCollapsesExplicitCandidateBeforeCountingAndPaging(t *testing.T) {
	db, lib, _ := platformFixture(t)
	now := nowRFC3339()
	for _, id := range []string{"source-a", "source-b"} {
		if _, err := db.Exec(`INSERT INTO candidates(id,source_id,path,relative_path,name,kind,extension,bytes,modified_at,created_at,updated_at) VALUES(?,'source',?,'same.mp4','same.mp4','video','.mp4',5,?,?,?)`, id, id, now, now, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"adopt-a", "independent-a"} {
		metadata := `{}`
		if id == "adopt-a" {
			metadata = `{"selection_asset_id":"source-a"}`
		}
		if _, err := db.Exec(`INSERT INTO library_items(id,library_id,sha256,relative_path,local_path,kind,title,bytes,adopted_at,updated_at,metadata_json) VALUES(?,?,'same-bytes','same.mp4',?,'video','same.mp4',5,?,?,?)`, id, lib.ID, id, now, now, metadata); err != nil {
			t.Fatal(err)
		}
	}
	in := resourceSearchInput{Query: "same", Scope: "all", Limit: 1}
	seen := map[string]bool{}
	for i := 0; i < 4; i++ {
		value, err := searchResources(in)
		if err != nil {
			t.Fatal(err)
		}
		result := value.(map[string]any)
		if result["total"] != 3 {
			t.Fatalf("candidate collapse changed independent occurrences: %v", result)
		}
		for _, item := range result["items"].([]resourceSearchItem) {
			if seen[item.ID] || item.ID == "source-a" {
				t.Fatal("duplicate candidate or page", item)
			}
			seen[item.ID] = true
			if item.ID == "adopt-a" && (!item.AlsoLocal || item.CandidateID != "source-a") {
				t.Fatal("lost explicit candidate lineage", item)
			}
		}
		in.Cursor = result["next_cursor"].(string)
		if in.Cursor == "" {
			break
		}
	}
	if len(seen) != 3 || !seen["source-b"] || !seen["independent-a"] {
		t.Fatal("incomplete page traversal", seen)
	}
}
