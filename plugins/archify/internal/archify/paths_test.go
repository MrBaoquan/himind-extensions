package archify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveWorkspacePathRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	for _, value := range []string{"../escape.txt", "C:\\Windows\\system.ini", "/etc/passwd", "..\\escape.txt"} {
		if _, err := ResolveWorkspacePath(root, value, false); err == nil {
			t.Fatalf("expected %q to be rejected", value)
		}
	}
}

func TestResolveWorkspacePathAcceptsNestedFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".archify", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".archify", "demo", "diagram.html")
	if err := os.WriteFile(path, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolveWorkspacePath(root, ".archify/demo/diagram.html", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(filepath.ToSlash(resolved), ".archify/demo/diagram.html") {
		t.Fatalf("unexpected resolved path: %s", resolved)
	}
}

func TestRequireArtifactPathRejectsOutsideFolder(t *testing.T) {
	root := t.TempDir()
	if _, err := RequireArtifactPath(root, "docs/diagram.html"); err == nil {
		t.Fatal("expected docs/diagram.html to be rejected")
	}
	if _, err := RequireArtifactPath(root, ".archify/demo/diagram.html"); err != nil {
		t.Fatal(err)
	}
}

func TestParseObjectToleratesLeadingWarning(t *testing.T) {
	value, err := ParseObject("warning: something\n{\"ok\":true,\"gates\":{\"validate\":\"pass\"}}")
	if err != nil {
		t.Fatal(err)
	}
	if value["ok"] != true {
		t.Fatalf("unexpected value: %#v", value["ok"])
	}
}

func TestNormalizeDiagnosticsBoundsItems(t *testing.T) {
	items := make([]any, 0, 30)
	for index := 0; index < 30; index++ {
		items = append(items, map[string]any{
			"code":    "demo",
			"message": "message",
			"subject": map[string]any{"file": "a.go", "line": float64(12)},
		})
	}
	diagnostics := NormalizeDiagnostics(map[string]any{"diagnostics": items})
	if len(diagnostics) != 20 {
		t.Fatalf("expected 20 diagnostics, got %d", len(diagnostics))
	}
	if diagnostics[0].Where != "a.go:12" {
		t.Fatalf("unexpected where: %s", diagnostics[0].Where)
	}
}
