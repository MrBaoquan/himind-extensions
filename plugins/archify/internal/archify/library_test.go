package archify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeLibraryFixture(t *testing.T, workspace string) string {
	t.Helper()
	folder := filepath.Join(workspace, ".archify", "demo-diagram")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	htmlPath := filepath.Join(folder, "diagram.html")
	if err := os.WriteFile(htmlPath, []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	candidatePath := filepath.Join(folder, "candidate.json")
	candidate := `{"schema_version":1,"diagram_type":"architecture","meta":{"title":"Demo"},"components":[{"id":"a","type":"frontend","label":"A"},{"id":"b","type":"database","label":"B"}],"connections":[{"from":"a","to":"b"}]}`
	if err := os.WriteFile(candidatePath, []byte(candidate), 0o644); err != nil {
		t.Fatal(err)
	}
	artifact := Artifact{
		SchemaVersion: 1,
		ID:            "demo-diagram",
		Family:        "diagram",
		Type:          "architecture",
		Title:         "Demo",
		Primary:       FileRef{Path: htmlPath, Format: "html"},
		Gates:         map[string]string{"validate": "pass"},
		CreatedAt:     "2026-12-01T10:00:00+08:00",
		Workspace:     workspace,
	}
	data, err := json.MarshalIndent(artifact, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "artifact.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return folder
}

func TestReindexAndRemoveLibraryRecord(t *testing.T) {
	workspace := t.TempDir()
	dataRoot := t.TempDir()
	writeLibraryFixture(t, workspace)

	result, err := ReindexRoots(dataRoot, []string{workspace}, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Added != 1 || result.Total != 1 {
		t.Fatalf("unexpected reindex result: %#v", result)
	}
	items, err := ListLibraryRecords(dataRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected one item, got %d", len(items))
	}
	item := items[0]
	if item.Project.Name != filepath.Base(workspace) {
		t.Fatalf("unexpected project: %#v", item.Project)
	}
	if counts, ok := item.Counts["components"].(float64); !ok || counts != 2 {
		t.Fatalf("unexpected counts: %#v", item.Counts)
	}
	if item.Candidate == nil {
		t.Fatal("expected candidate metadata")
	}
	removed, err := RemoveLibraryRecord(dataRoot, item.RecordKey)
	if err != nil || !removed {
		t.Fatalf("remove failed: removed=%v err=%v", removed, err)
	}
	items, _ = ListLibraryRecords(dataRoot)
	if len(items) != 0 {
		t.Fatalf("expected empty library, got %d", len(items))
	}
}

func TestLibraryMarksMissingPrimary(t *testing.T) {
	workspace := t.TempDir()
	dataRoot := t.TempDir()
	folder := writeLibraryFixture(t, workspace)
	if _, err := ReindexRoots(dataRoot, []string{workspace}, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(folder, "diagram.html")); err != nil {
		t.Fatal(err)
	}
	items, err := ListLibraryRecords(dataRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !items[0].Missing {
		t.Fatalf("expected one missing item: %#v", items)
	}
}

func TestLibrarySourcesRoundTrip(t *testing.T) {
	dataRoot := t.TempDir()
	workspace := t.TempDir()
	if err := WriteLibrarySources(dataRoot, []string{workspace, workspace}); err != nil {
		t.Fatal(err)
	}
	sources := ReadLibrarySources(dataRoot)
	if len(sources) != 1 {
		t.Fatalf("expected one deduplicated source, got %#v", sources)
	}
}
