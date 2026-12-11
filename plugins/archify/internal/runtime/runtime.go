// Package runtime locates and verifies the bundled Archify runtime and the
// external tools it needs (Node, a Chromium-family browser, Go, Cargo, gh).
package runtime

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const manifestName = "manifest.json"

// Manifest describes the pinned upstream archive shipped with the plugin.
type Manifest struct {
	UpstreamVersion  string `json:"upstream_version"`
	SourceRepository string `json:"source_repository"`
	SourceCommit     string `json:"source_commit"`
	Archive          string `json:"archive"`
	SHA256           string `json:"sha256"`
	License          string `json:"license"`
	NodeMinimum      string `json:"node_minimum"`
	ExtractedBytes   int64  `json:"extracted_bytes,omitempty"`
}

// Bundle is the pinned Archify skill package inside the plugin payload.
type Bundle struct {
	PluginRoot  string
	DataRoot    string
	Manifest    Manifest
	ArchivePath string
	VersionDir  string
}

// NewBundle reads runtime/manifest.json from the plugin root.
func NewBundle(pluginRoot, dataRoot string) (*Bundle, error) {
	data, err := os.ReadFile(filepath.Join(pluginRoot, "runtime", manifestName))
	if err != nil {
		return nil, fmt.Errorf("read runtime manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("parse runtime manifest: %w", err)
	}
	if strings.TrimSpace(manifest.UpstreamVersion) == "" {
		return nil, errors.New("runtime manifest is missing upstream_version")
	}
	if strings.TrimSpace(manifest.Archive) == "" {
		manifest.Archive = "archify-" + manifest.UpstreamVersion + ".zip"
	}
	if strings.TrimSpace(manifest.NodeMinimum) == "" {
		manifest.NodeMinimum = "18"
	}
	return &Bundle{
		PluginRoot:  pluginRoot,
		DataRoot:    dataRoot,
		Manifest:    manifest,
		ArchivePath: filepath.Join(pluginRoot, "runtime", manifest.Archive),
	}, nil
}

// Ensure verifies the pinned archive and extracts it into the plugin data
// directory. The extraction is content-addressed by the manifest SHA-256.
func (b *Bundle) Ensure() error {
	sum, err := SHA256File(b.ArchivePath)
	if err != nil {
		return fmt.Errorf("read bundled Archify archive: %w", err)
	}
	if !strings.EqualFold(sum, b.Manifest.SHA256) {
		return fmt.Errorf("bundled Archify archive hash mismatch: got %s, want %s", sum, b.Manifest.SHA256)
	}

	target := filepath.Join(b.DataRoot, "runtime", b.Manifest.UpstreamVersion)
	if bundleReady(target, b.Manifest.SHA256) {
		b.VersionDir = target
		return nil
	}

	base := filepath.Join(b.DataRoot, "runtime")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return fmt.Errorf("create runtime cache: %w", err)
	}
	tmp, err := os.MkdirTemp(base, ".extract-")
	if err != nil {
		return fmt.Errorf("create runtime temporary directory: %w", err)
	}
	defer os.RemoveAll(tmp)

	if err := extractArchive(b.ArchivePath, tmp); err != nil {
		return err
	}
	contentRoot, err := findContentRoot(tmp)
	if err != nil {
		return err
	}
	if target != contentRoot {
		_ = os.RemoveAll(target)
		if err := os.Rename(contentRoot, target); err != nil {
			return fmt.Errorf("install Archify runtime: %w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(target, ".ready"), []byte(b.Manifest.SHA256+"\n"), 0o644); err != nil {
		return fmt.Errorf("write runtime marker: %w", err)
	}
	b.VersionDir = target
	return nil
}

func bundleReady(target, want string) bool {
	data, err := os.ReadFile(filepath.Join(target, ".ready"))
	if err != nil || !strings.EqualFold(strings.TrimSpace(string(data)), want) {
		return false
	}
	_, err = os.Stat(filepath.Join(target, "bin", "archify.mjs"))
	return err == nil
}

func findContentRoot(root string) (string, error) {
	direct := filepath.Join(root, "bin", "archify.mjs")
	if _, err := os.Stat(direct); err == nil {
		return root, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		candidate := filepath.Join(root, entry.Name())
		if _, err := os.Stat(filepath.Join(candidate, "bin", "archify.mjs")); err == nil {
			return candidate, nil
		}
	}
	return "", errors.New("bundled Archify archive does not contain bin/archify.mjs")
}

func extractArchive(archivePath, target string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open Archify archive: %w", err)
	}
	defer reader.Close()

	cleanTarget, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	for _, item := range reader.File {
		name := filepath.FromSlash(item.Name)
		if name == "" || item.FileInfo().IsDir() {
			continue
		}
		destination := filepath.Join(cleanTarget, name)
		relative, err := filepath.Rel(cleanTarget, destination)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
			return fmt.Errorf("archive entry escapes the runtime directory: %s", item.Name)
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		source, err := item.Open()
		if err != nil {
			return err
		}
		permission := item.Mode().Perm()
		if permission == 0 {
			permission = 0o644
		}
		file, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, permission)
		if err != nil {
			_ = source.Close()
			return err
		}
		_, copyErr := io.Copy(file, source)
		_ = file.Close()
		_ = source.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

// SHA256File returns the lowercase hex digest of a file.
func SHA256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// ToolStatus is the availability and version of one external tool.
type ToolStatus struct {
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	Version   string `json:"version,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Status is the runtime readiness matrix returned to the agent.
type Status struct {
	OK            bool                  `json:"ok"`
	Status        string                `json:"status"`
	PluginRoot    string                `json:"plugin_root"`
	DataRoot      string                `json:"data_root"`
	WorkspaceRoot string                `json:"workspace_root"`
	Upstream      UpstreamStatus        `json:"upstream"`
	Tools         map[string]ToolStatus `json:"tools"`
	Warnings      []string              `json:"warnings,omitempty"`
	NextSteps     []string              `json:"next_steps,omitempty"`
}

type UpstreamStatus struct {
	Version     string `json:"version"`
	Source      string `json:"source"`
	Commit      string `json:"commit"`
	Archive     string `json:"archive"`
	SHA256      string `json:"sha256"`
	License     string `json:"license"`
	BundleReady bool   `json:"bundle_ready"`
}

// CollectStatus inspects the bundle and every external tool without extracting
// the archive. Extraction happens on the first render call.
func (b *Bundle) CollectStatus(workspaceRoot string) Status {
	status := Status{
		PluginRoot:    b.PluginRoot,
		DataRoot:      b.DataRoot,
		WorkspaceRoot: workspaceRoot,
		Tools:         map[string]ToolStatus{},
		Upstream: UpstreamStatus{
			Version: b.Manifest.UpstreamVersion,
			Source:  b.Manifest.SourceRepository,
			Commit:  b.Manifest.SourceCommit,
			Archive: b.Manifest.Archive,
			SHA256:  b.Manifest.SHA256,
			License: b.Manifest.License,
		},
	}

	sum, err := SHA256File(b.ArchivePath)
	if err != nil {
		status.Warnings = append(status.Warnings, "bundled Archify archive is unreadable: "+err.Error())
	} else if !strings.EqualFold(sum, b.Manifest.SHA256) {
		status.Warnings = append(status.Warnings, "bundled Archify archive hash does not match the manifest")
	} else {
		status.Upstream.BundleReady = bundleReady(filepath.Join(b.DataRoot, "runtime", b.Manifest.UpstreamVersion), b.Manifest.SHA256)
	}

	status.Tools["node"] = locateNode(b.PluginRoot)
	status.Tools["browser"] = locateBrowser()
	status.Tools["go"] = locateTool("go", []string{"version"})
	status.Tools["cargo"] = locateTool("cargo", []string{"--version"})
	status.Tools["rustc"] = locateTool("rustc", []string{"--version"})
	status.Tools["gh"] = locateTool("gh", []string{"--version"})

	node := status.Tools["node"]
	if !node.Available {
		status.Status = "blocked"
		status.NextSteps = append(status.NextSteps,
			"Install Node.js 18 or newer and add node to PATH, or set HIMIND_NODE_PATH to node.exe.",
			"Rendering cannot start without Node; the skill falls back to Mermaid text.")
	} else if major, _ := majorVersion(node.Version); major > 0 && major < 18 {
		status.Status = "blocked"
		status.NextSteps = append(status.NextSteps, fmt.Sprintf("Node.js %s is too old; install Node.js 18 or newer.", node.Version))
	} else if !status.Tools["browser"].Available {
		status.Status = "degraded"
		status.Warnings = append(status.Warnings, "No Chrome/Chromium/Edge found; diagrams render without browser gates, SVG export and video are unavailable.")
		status.NextSteps = append(status.NextSteps,
			"Install Google Chrome, Chromium or Microsoft Edge, or set ARCHIFY_CHROME to the browser executable.")
	} else {
		status.Status = "ready"
	}

	if status.Tools["go"].Available {
		status.Tools["go"] = withVersion(status.Tools["go"], firstLine(status.Tools["go"].Version))
	}
	if status.Tools["cargo"].Available {
		status.Tools["cargo"] = withVersion(status.Tools["cargo"], firstLine(status.Tools["cargo"].Version))
	}
	if status.Tools["rustc"].Available {
		status.Tools["rustc"] = withVersion(status.Tools["rustc"], firstLine(status.Tools["rustc"].Version))
	}
	if status.Tools["gh"].Available {
		status.Tools["gh"] = withVersion(status.Tools["gh"], firstLine(status.Tools["gh"].Version))
	}

	status.OK = status.Status != "blocked"
	return status
}

func withVersion(tool ToolStatus, version string) ToolStatus {
	tool.Version = strings.TrimSpace(version)
	return tool
}

func locateNode(pluginRoot string) ToolStatus {
	candidates := []string{
		strings.TrimSpace(os.Getenv("HIMIND_NODE_PATH")),
		strings.TrimSpace(os.Getenv("ARCHIFY_NODE")),
		filepath.Join(pluginRoot, "runtime", "node", "node.exe"),
		"node",
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		path, err := resolveExecutable(candidate)
		if err != nil {
			continue
		}
		version, err := commandVersion(path, "--version")
		if err != nil {
			return ToolStatus{Available: false, Path: path, Error: err.Error()}
		}
		return ToolStatus{Available: true, Path: path, Version: strings.TrimSpace(version)}
	}
	return ToolStatus{Available: false, Error: "node was not found in PATH or HIMIND_NODE_PATH"}
}

func locateBrowser() ToolStatus {
	candidates := []string{strings.TrimSpace(os.Getenv("ARCHIFY_CHROME"))}
	if runtime.GOOS == "windows" {
		roots := []string{os.Getenv("PROGRAMFILES"), os.Getenv("PROGRAMFILES(X86)"), os.Getenv("LOCALAPPDATA")}
		for _, root := range roots {
			if root == "" {
				continue
			}
			candidates = append(candidates,
				filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(root, "Chromium", "Application", "chrome.exe"),
				filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"),
			)
		}
	}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates,
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		)
	}
	candidates = append(candidates, "chrome", "google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "msedge")
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		path, err := resolveExecutable(candidate)
		if err != nil {
			continue
		}
		version, _ := commandVersion(path, "--version")
		return ToolStatus{Available: true, Path: path, Version: strings.TrimSpace(version)}
	}
	return ToolStatus{Available: false, Error: "no Chrome/Chromium/Edge executable was found"}
}

func locateTool(name string, args []string) ToolStatus {
	path, err := exec.LookPath(name)
	if err != nil {
		return ToolStatus{Available: false, Error: name + " was not found in PATH"}
	}
	version, err := commandVersion(path, args...)
	if err != nil {
		return ToolStatus{Available: true, Path: path, Error: err.Error()}
	}
	return ToolStatus{Available: true, Path: path, Version: version}
}

func resolveExecutable(candidate string) (string, error) {
	if strings.ContainsAny(candidate, `/\`) {
		info, err := os.Stat(candidate)
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return "", errors.New("candidate is a directory")
		}
		return candidate, nil
	}
	return exec.LookPath(candidate)
}

func commandVersion(path string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, path, args...)
	ConfigureCommand(command)
	output, err := command.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func majorVersion(version string) (int, error) {
	value := strings.TrimSpace(strings.TrimPrefix(version, "v"))
	for index, char := range value {
		if char < '0' || char > '9' {
			value = value[:index]
			break
		}
	}
	if value == "" {
		return 0, errors.New("no version digits")
	}
	major := 0
	for _, char := range value {
		major = major*10 + int(char-'0')
	}
	return major, nil
}

func firstLine(value string) string {
	if index := strings.IndexByte(value, '\n'); index >= 0 {
		return strings.TrimSpace(value[:index])
	}
	return strings.TrimSpace(value)
}
