// Package storage resolves the directories supplied by HiMind Agent for managed plugins.
package storage

import (
	"fmt"
	"os"
	"path/filepath"
)

// Directories describes the private storage and package roots for the current plugin.
type Directories struct {
	Root          string
	Data          string
	Cache         string
	Workspaces    string
	WorkspaceData string
	Settings      string
	Package       string
}

// FromEnvironment loads the storage contract supplied to plugins declaring managed-v1.
// Tests can inject the same environment variables using a temporary directory.
func FromEnvironment() (Directories, error) {
	var storage Directories
	for _, item := range []struct {
		name string
		dest *string
	}{
		{"HIMIND_PLUGIN_DATA_ROOT", &storage.Root},
		{"HIMIND_PLUGIN_DATA_DIR", &storage.Data},
		{"HIMIND_PLUGIN_CACHE_DIR", &storage.Cache},
		{"HIMIND_PLUGIN_WORKSPACES_DIR", &storage.Workspaces},
		{"HIMIND_PLUGIN_SETTINGS_FILE", &storage.Settings},
		{"HIMIND_PLUGIN_PACKAGE_ROOT", &storage.Package},
	} {
		path := os.Getenv(item.name)
		if !filepath.IsAbs(path) {
			return Directories{}, fmt.Errorf("%s must be an absolute path supplied by HiMind Agent", item.name)
		}
		*item.dest = filepath.Clean(path)
	}
	if path := os.Getenv("HIMIND_PLUGIN_WORKSPACE_DATA_DIR"); path != "" {
		if !filepath.IsAbs(path) {
			return Directories{}, fmt.Errorf("HIMIND_PLUGIN_WORKSPACE_DATA_DIR must be an absolute path supplied by HiMind Agent")
		}
		storage.WorkspaceData = filepath.Clean(path)
	}
	return storage, nil
}

// SettingsFile is the location of the extension's global settings.
func (d Directories) SettingsFile() string {
	return d.Settings
}
