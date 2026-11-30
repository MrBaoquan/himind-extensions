package validate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func helpFixture() (manifest, map[string][]byte) {
	item := manifest{Capabilities: []capability{{ID: "demo.status"}}, Contributes: contributions{Help: &helpContribution{SchemaVersion: 1, Entry: "help/index.json"}}}
	files := map[string][]byte{
		"help/index.json": []byte(`{"schema_version":1,"entries":[{"id":"inspect","kind":"task","title":"检查状态","summary":"读取状态","content_path":"help/guide.md","prompt_template":"检查 {{request}}","arguments_schema":{"type":"object","properties":{"request":{"type":"string","maxLength":100}},"required":["request"],"additionalProperties":false},"required_capabilities":["demo.status"],"expected_output":"状态摘要"}]}`),
		"help/guide.md":   []byte("# 使用说明\n只读检查"),
	}
	return item, files
}
func TestHelpV1Contract(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*manifest, map[string][]byte)
		valid  bool
	}{
		{"valid", func(*manifest, map[string][]byte) {}, true},
		{"legacy", func(m *manifest, _ map[string][]byte) { m.Contributes.Help = nil }, true},
		{"unsupported", func(m *manifest, _ map[string][]byte) { m.Contributes.Help.SchemaVersion = 2 }, false},
		{"traversal", func(m *manifest, _ map[string][]byte) { m.Contributes.Help.Entry = "help/../index.json" }, false},
		{"missing", func(_ *manifest, f map[string][]byte) { delete(f, "help/guide.md") }, false},
		{"oversized", func(_ *manifest, f map[string][]byte) {
			f["help/guide.md"] = []byte(strings.Repeat("x", maxHelpBytes+1))
		}, false},
		{"unknown variable", func(_ *manifest, f map[string][]byte) {
			f["help/index.json"] = []byte(strings.ReplaceAll(string(f["help/index.json"]), "{{request}}", "{{unknown}}"))
		}, false},
		{"forged source", func(_ *manifest, f map[string][]byte) {
			f["help/index.json"] = []byte(strings.Replace(string(f["help/index.json"]), `"id":"inspect"`, `"id":"inspect","source_id":"core"`, 1))
		}, false},
		{"undeclared capability", func(m *manifest, _ map[string][]byte) { m.Capabilities = nil }, false},
		{"dependency", func(m *manifest, _ map[string][]byte) {
			m.Capabilities = nil
			m.CapabilityDependencies = []string{"demo.status"}
		}, true},
		{"open schema", func(_ *manifest, f map[string][]byte) {
			f["help/index.json"] = []byte(strings.ReplaceAll(string(f["help/index.json"]), `"additionalProperties":false`, `"additionalProperties":true`))
		}, false},
		{"duplicate", func(_ *manifest, f map[string][]byte) {
			var index map[string]any
			_ = json.Unmarshal(f["help/index.json"], &index)
			rows := index["entries"].([]any)
			index["entries"] = append(rows, rows[0])
			f["help/index.json"], _ = json.Marshal(index)
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			item, files := helpFixture()
			test.mutate(&item, files)
			err := validateHelp(item, func(path string) ([]byte, error) {
				data, ok := files[path]
				if !ok {
					return nil, fmt.Errorf("missing %s", path)
				}
				return data, nil
			})
			if (err == nil) != test.valid {
				t.Fatalf("valid=%v error=%v", test.valid, err)
			}
		})
	}
}
func TestHelpDirectoryReader(t *testing.T) {
	root := t.TempDir()
	item, files := helpFixture()
	for path, data := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := validateHelp(item, directoryHelpReader(root)); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../x", "/x", "C:/x", `help\guide.md`, "help/../guide.md", "help//guide.md"} {
		if helpPath(path) {
			t.Fatalf("unsafe path: %s", path)
		}
	}
}
