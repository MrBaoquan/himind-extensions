package validate

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func helpV2Fixture() (manifest, map[string][]byte) {
	item := manifest{Capabilities: []capability{{ID: "demo.status"}}, Contributes: contributions{Help: &helpContribution{SchemaVersion: 2, Entry: "help/index.json"}}}
	files := map[string][]byte{
		"help/index.json": []byte(`{"schema_version":2,"entries":[{"id":"inspect","subject_kind":"plugin","kind":"task","title":"检查状态","question":"怎样查看状态？","scenario":"需要确认工程状态时使用。","summary":"读取状态","content_path":"help/guide.md","action":"draft","prompt_template":"检查 {{request}}","arguments_schema":{"type":"object","properties":{"request":{"type":"string","maxLength":100}},"required":["request"],"additionalProperties":false},"capability_refs":["demo.status"],"prerequisites":["工程已打开"],"limitations":["只读取状态"],"expected_result":"状态摘要"}]}`),
		"help/guide.md":   []byte("# 使用说明\n只读检查"),
	}
	return item, files
}

func mutateHelpV2(t *testing.T, files map[string][]byte, mutate func(map[string]any, map[string]any)) {
	t.Helper()
	var index map[string]any
	if err := json.Unmarshal(files["help/index.json"], &index); err != nil {
		t.Fatal(err)
	}
	entry := index["entries"].([]any)[0].(map[string]any)
	mutate(index, entry)
	var err error
	files["help/index.json"], err = json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
}

func TestHelpV2Contract(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*manifest, map[string][]byte)
		valid  bool
	}{
		{"valid task", func(*manifest, map[string][]byte) {}, true},
		{"valid dependency", func(m *manifest, _ map[string][]byte) {
			m.Capabilities = nil
			m.CapabilityDependencies = []string{"demo.status"}
		}, true},
		{"valid topic", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(_ map[string]any, e map[string]any) {
				e["kind"] = "topic"
				e["action"] = "read"
				delete(e, "prompt_template")
				delete(e, "arguments_schema")
			})
		}, true},
		{"v2 pointer v1 index", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { i["schema_version"] = 1 })
		}, false},
		{"v1 pointer v2 index", func(m *manifest, _ map[string][]byte) { m.Contributes.Help.SchemaVersion = 1 }, false},
		{"missing index entries", func(_ *manifest, f map[string][]byte) { f["help/index.json"] = []byte(`{"schema_version":2}`) }, false},
		{"null index entries", func(_ *manifest, f map[string][]byte) {
			f["help/index.json"] = []byte(`{"schema_version":2,"entries":null}`)
		}, false},
		{"too many entries", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				rows := make([]any, 129)
				for n := range rows {
					rows[n] = e
				}
				i["entries"] = rows
			})
		}, false},
		{"duplicate id", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { i["entries"] = []any{e, e} })
		}, false},
		{"long id", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["id"] = strings.Repeat("a", 65) })
		}, false},
		{"wrong subject", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["subject_kind"] = "skill" })
		}, false},
		{"missing subject", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { delete(e, "subject_kind") })
		}, false},
		{"missing summary", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { delete(e, "summary") })
		}, false},
		{"null summary", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["summary"] = nil })
		}, false},
		{"long title", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["title"] = strings.Repeat("文", 41) })
		}, false},
		{"long question", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["question"] = strings.Repeat("文", 161) })
		}, false},
		{"long scenario", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["scenario"] = strings.Repeat("文", 501) })
		}, false},
		{"long summary", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["summary"] = strings.Repeat("文", 121) })
		}, false},
		{"long expected result", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["expected_result"] = strings.Repeat("文", 501) })
		}, false},
		{"long prompt", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["prompt_template"] = strings.Repeat("文", 16001) })
		}, false},
		{"too many keywords", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["keywords"] = make([]string, 33) })
		}, false},
		{"too many prerequisites", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["prerequisites"] = make([]string, 17) })
		}, false},
		{"too many limitations", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["limitations"] = make([]string, 17) })
		}, false},
		{"too many capabilities", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["capability_refs"] = make([]string, 65) })
		}, false},
		{"long prerequisite", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["prerequisites"] = []string{strings.Repeat("文", 241)} })
		}, false},
		{"long limitation", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["limitations"] = []string{strings.Repeat("文", 241)} })
		}, false},
		{"missing file", func(_ *manifest, f map[string][]byte) { delete(f, "help/guide.md") }, false},
		{"content traversal", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["content_path"] = "help/../guide.md" })
		}, false},
		{"source traversal", func(m *manifest, _ map[string][]byte) { m.Contributes.Help.Entry = "../index.json" }, false},
		{"oversized content", func(_ *manifest, f map[string][]byte) {
			f["help/guide.md"] = []byte(strings.Repeat("x", maxHelpBytes+1))
		}, false},
		{"non utf8 content", func(_ *manifest, f map[string][]byte) { f["help/guide.md"] = []byte{0xff} }, false},
		{"undeclared capability", func(m *manifest, _ map[string][]byte) { m.Capabilities = nil }, false},
		{"duplicate capability", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["capability_refs"] = []string{"demo.status", "demo.status"} })
		}, false},
		{"missing capability refs", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { delete(e, "capability_refs") })
		}, false},
		{"null capability refs", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["capability_refs"] = nil })
		}, false},
		{"null capability item", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["capability_refs"] = []any{nil} })
		}, false},
		{"forged status", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["status"] = "ready" })
		}, false},
		{"task read action", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["action"] = "read" })
		}, false},
		{"topic draft action", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["kind"] = "topic" })
		}, false},
		{"topic empty template forbidden", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				e["kind"] = "topic"
				e["action"] = "read"
				e["prompt_template"] = ""
				delete(e, "arguments_schema")
			})
		}, false},
		{"missing task arguments", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { delete(e, "arguments_schema") })
		}, false},
		{"missing expected result", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { delete(e, "expected_result") })
		}, false},
		{"null task arguments", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["arguments_schema"] = nil })
		}, false},
		{"unknown template argument", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["prompt_template"] = "{{unknown}}" })
		}, false},
		{"malformed template", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["prompt_template"] = "{{request}" })
		}, false},
		{"open arguments", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) { e["arguments_schema"].(map[string]any)["additionalProperties"] = true })
		}, false},
		{"too many arguments", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				properties := map[string]any{}
				for n := range 13 {
					properties[fmt.Sprintf("field_%d", n)] = map[string]any{"type": "string"}
				}
				e["arguments_schema"].(map[string]any)["properties"] = properties
			})
		}, false},
		{"argument bounds reversed", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				argument := e["arguments_schema"].(map[string]any)["properties"].(map[string]any)["request"].(map[string]any)
				argument["minLength"] = 101
			})
		}, false},
		{"null argument type", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				e["arguments_schema"].(map[string]any)["properties"].(map[string]any)["request"].(map[string]any)["type"] = nil
			})
		}, false},
		{"duplicate required argument", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				e["arguments_schema"].(map[string]any)["required"] = []string{"request", "request"}
			})
		}, false},
		{"duplicate enum", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				e["arguments_schema"].(map[string]any)["properties"].(map[string]any)["request"].(map[string]any)["enum"] = []string{"one", "one"}
			})
		}, false},
		{"empty enum", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				e["arguments_schema"].(map[string]any)["properties"].(map[string]any)["request"].(map[string]any)["enum"] = []string{}
			})
		}, false},
		{"null enum item", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				e["arguments_schema"].(map[string]any)["properties"].(map[string]any)["request"].(map[string]any)["enum"] = []any{nil}
			})
		}, false},
		{"invalid pattern", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				e["arguments_schema"].(map[string]any)["properties"].(map[string]any)["request"].(map[string]any)["pattern"] = "["
			})
		}, false},
		{"null argument max", func(_ *manifest, f map[string][]byte) {
			mutateHelpV2(t, f, func(i, e map[string]any) {
				e["arguments_schema"].(map[string]any)["properties"].(map[string]any)["request"].(map[string]any)["maxLength"] = nil
			})
		}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			item, files := helpV2Fixture()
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

func TestHelpV2SourcePointerRejectsUnknownMissingAndNullFields(t *testing.T) {
	for _, data := range []string{
		`{"schema_version":2,"entry":"help/index.json","status":"ready"}`,
		`{"schema_version":2}`, `{"schema_version":2,"entry":null}`,
		`{"schema_version":2,"entry":"help/../index.json"}`,
		`{"schema_version":2,"entry":"` + strings.Repeat("a", 241) + `"}`,
	} {
		var pointer helpContribution
		if json.Unmarshal([]byte(data), &pointer) == nil {
			t.Fatalf("accepted %s", data)
		}
	}
}

func TestHelpV2DirectoryAndArchiveUseSameGate(t *testing.T) {
	root := t.TempDir()
	_, files := helpV2Fixture()
	files["plugin.json"] = []byte(`{"id":"com.himind.demo","name":"示例工具","author":"测试","categories":["software-engineering"],"description":"检查状态。","release_notes":"增加指南。","version":"1.0.0","entry":"bin/demo.exe","runtime":"process-jsonrpc-stdio","storage":"managed-v1","governance":"optional","capabilities":[{"id":"demo.status","input_schema":{"type":"object"},"risk_level":"read_only"}],"contributes":{"help":{"schema_version":2,"entry":"help/index.json"}}}`)
	files["bin/demo.exe"] = []byte("fixture-not-executed")
	for path, data := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := ValidateDirectory(root); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "fixture.hmpkg")
	writeHelpArchive(t, archivePath, files)
	if err := ValidateArchive(archivePath); err != nil {
		t.Fatal(err)
	}
	delete(files, "help/guide.md")
	writeHelpArchive(t, archivePath, files)
	if err := ValidateArchive(archivePath); err == nil {
		t.Fatal("archive accepted missing help body")
	}
}

func writeHelpArchive(t *testing.T, path string, files map[string][]byte) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var sums strings.Builder
	for _, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write(files[name]); err != nil {
			t.Fatal(err)
		}
		hash := sha256.Sum256(files[name])
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(hash[:]), name)
	}
	entry, err := writer.Create("checksums.sha256")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write([]byte(sums.String())); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
}
