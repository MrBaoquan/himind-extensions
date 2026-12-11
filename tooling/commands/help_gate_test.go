package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/MrBaoquan/himind-extensions/tooling/pluginproject"
	"github.com/MrBaoquan/himind-extensions/tooling/releaseplan"
)

func TestPluginHelpV2PassesRepositoryAndReleaseGates(t *testing.T) {
	root := t.TempDir()
	created, err := pluginproject.Create(pluginproject.Config{
		Name: "help-demo", DisplayName: "指南工具", Description: "检查工程状态。", Author: "测试用户",
		Categories: []string{"software-engineering"}, ReleaseNotes: "增加场景指南。", OutputDir: filepath.Join(root, "plugins"),
		Help: &pluginproject.HelpContribution{SchemaVersion: 2, Entry: "help/index.json"},
		HelpFiles: map[string][]byte{
			"help/index.json": []byte(`{"schema_version":2,"entries":[{"id":"overview","subject_kind":"plugin","kind":"topic","title":"使用指南","question":"怎样使用？","scenario":"初次使用工具时。","summary":"了解工具","content_path":"help/guide.md","action":"read","capability_refs":[]}]}`),
			"help/guide.md":   []byte("# 工具指南"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	index := map[string]any{
		"schema_version": 1, "repository": "https://github.com/example/extensions.git", "distribution_id": "example/extensions", "channel": "stable", "catalog_id": "public", "default_branch": "main", "default_distribution_targets": []string{"workbench", "github"},
		"extensions": []map[string]string{{"type": "plugin", "id": created.PluginID, "path": "plugins/help-demo"}},
	}
	data, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "extensions.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".himind"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".himind", "catalog.json"), []byte(`{"schema_version":1,"distribution_id":"example/extensions","channel":"stable","catalog_id":"public","plugins":[],"skills":[],"workflows":[],"feature_packs":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RepoCheck(root); err != nil {
		t.Fatal(err)
	}
	if _, err := releaseplan.Build("plugin", created.Root, "example/extensions", "stable", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(created.Root, "help", "guide.md")); err != nil {
		t.Fatal(err)
	}
	if err := RepoCheck(root); err == nil {
		t.Fatal("repository gate accepted Help v2 with missing content")
	}
}
