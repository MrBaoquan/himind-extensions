package runtime

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeTestArchive(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, content := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureExtractsAndReusesArchive(t *testing.T) {
	root := t.TempDir()
	pluginRoot := filepath.Join(root, "plugin")
	runtimeDir := filepath.Join(pluginRoot, "runtime")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(runtimeDir, "archify-9.9.9.zip")
	writeTestArchive(t, archivePath, map[string]string{
		"archify/bin/archify.mjs": "console.log('ok');\n",
		"archify/SKILL.md":        "# fixture\n",
	})
	sum, err := SHA256File(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{
		UpstreamVersion: "9.9.9",
		Archive:         "archify-9.9.9.zip",
		SHA256:          sum,
		NodeMinimum:     "18",
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtimeDir, "manifest.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	bundle, err := NewBundle(pluginRoot, filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.Ensure(); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(bundle.VersionDir, "bin", "archify.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("expected extracted script: %v", err)
	}
	first := bundle.VersionDir
	if err := bundle.Ensure(); err != nil {
		t.Fatal(err)
	}
	if bundle.VersionDir != first {
		t.Fatalf("second ensure changed the runtime directory: %s -> %s", first, bundle.VersionDir)
	}
}

func TestEnsureRejectsZipSlip(t *testing.T) {
	root := t.TempDir()
	pluginRoot := filepath.Join(root, "plugin")
	runtimeDir := filepath.Join(pluginRoot, "runtime")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(runtimeDir, "archify-9.9.9.zip")
	writeTestArchive(t, archivePath, map[string]string{
		"archify/bin/archify.mjs": "console.log('ok');\n",
		"../escape.txt":           "bad\n",
	})
	sum, err := SHA256File(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{UpstreamVersion: "9.9.9", Archive: "archify-9.9.9.zip", SHA256: sum}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtimeDir, "manifest.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	bundle, err := NewBundle(pluginRoot, filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.Ensure(); err == nil {
		t.Fatal("expected zip-slip entry to be rejected")
	}
}
