package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestScanBatchRetainsDirectoryTailAndDoesNotMarkPresentFilesMissing(t *testing.T) {
	t.Setenv("HIMIND_PLUGIN_DATA_ROOT", t.TempDir())
	root := t.TempDir()
	for i := 0; i < 37; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("DJI_%04d.MP4", i)), []byte{byte(i)}, 0600); err != nil {
			t.Fatal(err)
		}
	}
	db, err := openLibraryDB()
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO source_roots(id,path,display_name,created_at) VALUES('scan-test',?,'scan-test',?)`, root, nowRFC3339())
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		done := false
		for batch := 0; batch < 20; batch++ {
			result, err := scanSourceBatch(sourceScanInput{SourceID: "scan-test", MaxEntries: 5})
			if err != nil {
				t.Fatal(err)
			}
			if result.(map[string]any)["done"].(bool) {
				done = true
				break
			}
		}
		if !done {
			t.Fatal("scan did not finish")
		}
		db, err = openLibraryDB()
		if err != nil {
			t.Fatal(err)
		}
		var visible, missing int
		err = db.QueryRow(`SELECT SUM(missing=0),SUM(missing=1) FROM candidates WHERE source_id='scan-test'`).Scan(&visible, &missing)
		db.Close()
		if err != nil || visible != 37 || missing != 0 {
			t.Fatalf("pass %d: visible=%d missing=%d err=%v", pass, visible, missing, err)
		}
	}
}
