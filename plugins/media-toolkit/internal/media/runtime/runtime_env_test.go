package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTool(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("fixture"), 0o755); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

func TestEnvironmentInjectionWinsOverBundledAndPath(t *testing.T) {
	dir := t.TempDir()
	ffmpeg := writeTool(t, dir, "ffmpeg.exe")
	ffprobe := writeTool(t, dir, "ffprobe.exe")
	t.Setenv("HIMIND_ENV_FFMPEG", ffmpeg)
	t.Setenv("HIMIND_ENV_FFPROBE", ffprobe)

	tools, err := DefaultLocator().Locate()
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if tools.Source != SourceEnvironment {
		t.Fatalf("source = %q, want %q", tools.Source, SourceEnvironment)
	}
	if tools.FFmpeg != ffmpeg || tools.FFprobe != ffprobe {
		t.Fatalf("tools = %#v", tools)
	}
}

func TestEnvironmentInjectionNeedsBothBinaries(t *testing.T) {
	dir := t.TempDir()
	ffmpeg := writeTool(t, dir, "ffmpeg.exe")
	t.Setenv("HIMIND_ENV_FFMPEG", ffmpeg)
	t.Setenv("HIMIND_ENV_FFPROBE", "")

	if tools, ok := environmentTools(); ok {
		t.Fatalf("half a pair must not be accepted: %#v", tools)
	}
}

func TestEnvironmentInjectionIgnoresMissingFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HIMIND_ENV_FFMPEG", filepath.Join(dir, "missing-ffmpeg.exe"))
	t.Setenv("HIMIND_ENV_FFPROBE", filepath.Join(dir, "missing-ffprobe.exe"))

	if tools, ok := environmentTools(); ok {
		t.Fatalf("missing files must not be accepted: %#v", tools)
	}
}
