package storage

import (
	"path/filepath"
	"testing"
)

func TestFromEnvironmentUsesAgentPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Agent data", "extension-data", "com.himind.demo")
	data := filepath.Join(root, "data")
	cache := filepath.Join(root, "cache")
	workspaces := filepath.Join(root, "workspaces")
	workspaceData := filepath.Join(workspaces, "project-1")
	settings := filepath.Join(root, "settings.json")
	pkg := filepath.Join(t.TempDir(), "Demo package")
	t.Setenv("HIMIND_PLUGIN_DATA_ROOT", root)
	t.Setenv("HIMIND_PLUGIN_DATA_DIR", data)
	t.Setenv("HIMIND_PLUGIN_CACHE_DIR", cache)
	t.Setenv("HIMIND_PLUGIN_WORKSPACES_DIR", workspaces)
	t.Setenv("HIMIND_PLUGIN_WORKSPACE_DATA_DIR", workspaceData)
	t.Setenv("HIMIND_PLUGIN_SETTINGS_FILE", settings)
	t.Setenv("HIMIND_PLUGIN_PACKAGE_ROOT", pkg)
	dirs, err := FromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	want := Directories{Root: root, Data: data, Cache: cache, Workspaces: workspaces, WorkspaceData: workspaceData, Settings: settings, Package: pkg}
	if dirs != want || dirs.SettingsFile() != settings {
		t.Fatalf("unexpected storage directories: %+v", dirs)
	}
	t.Setenv("HIMIND_PLUGIN_CACHE_DIR", "relative-cache")
	if _, err := FromEnvironment(); err == nil {
		t.Fatal("relative cache directory accepted")
	}
	t.Setenv("HIMIND_PLUGIN_DATA_ROOT", "")
	if _, err := FromEnvironment(); err == nil {
		t.Fatal("missing agent storage accepted")
	}
}
