package main

import "testing"

func setPluginDataEnv(t *testing.T, dataDir string) {
	t.Helper()
	t.Setenv("HIMIND_PLUGIN_DATA_ROOT", dataDir)
	t.Setenv("HIMIND_PLUGIN_DATA_DIR", dataDir)
}
