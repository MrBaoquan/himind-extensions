package mediadownload

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeFakeBinary(t *testing.T, dir, base string) string {
	t.Helper()
	name := base
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("fixture"), 0o755); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

func TestInjectedYtDlpWinsOverManagedAndPath(t *testing.T) {
	path := writeFakeBinary(t, t.TempDir(), "yt-dlp")
	t.Setenv(envYtDlp, path)

	location, err := locateYtDlp()
	if err != nil {
		t.Fatalf("locateYtDlp: %v", err)
	}
	if location.Path != path {
		t.Fatalf("path = %q, want %q", location.Path, path)
	}
	if location.Source != "environment" {
		t.Fatalf("source = %q, want environment", location.Source)
	}
}

func TestInjectedFFmpegWinsOverPath(t *testing.T) {
	path := writeFakeBinary(t, t.TempDir(), "ffmpeg")
	t.Setenv(envFFmpeg, path)

	got, _ := ffmpegStatus(context.Background())
	if got != path {
		t.Fatalf("ffmpeg path = %q, want %q", got, path)
	}
}

func TestInjectedPathThatDisappearedFallsBack(t *testing.T) {
	t.Setenv(envYtDlp, filepath.Join(t.TempDir(), "missing.exe"))
	if _, ok := injectedExecutable(envYtDlp); ok {
		t.Fatal("a missing injected path must not be used")
	}
}

func TestInjectedDirectoryIsRejected(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(envFFmpeg, dir)
	if _, ok := injectedExecutable(envFFmpeg); ok {
		t.Fatal("a directory must not be accepted as an executable")
	}
}

func TestInstallRuntimeDefersToHostManagedYtDlp(t *testing.T) {
	path := writeFakeBinary(t, t.TempDir(), "yt-dlp")
	t.Setenv(envYtDlp, path)

	result, err := installRuntime(context.Background(), false)
	if err != nil {
		t.Fatalf("installRuntime: %v", err)
	}
	if result.Mode != "environment" {
		t.Fatalf("mode = %q, want environment", result.Mode)
	}
	if result.Installed {
		t.Fatal("host-managed yt-dlp must not be installed twice")
	}
	if result.Path != path {
		t.Fatalf("path = %q, want %q", result.Path, path)
	}
	if result.State != "ready" {
		t.Fatalf("state = %q, want ready", result.State)
	}
}
