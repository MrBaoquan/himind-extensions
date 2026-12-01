package archify

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ResolveWorkspacePath resolves a workspace-relative path and rejects absolute
// paths, drive-qualified paths, traversal and symlink escapes.
func ResolveWorkspacePath(root, relative string, mustExist bool) (string, error) {
	if strings.TrimSpace(relative) == "" {
		return "", errors.New("path is required")
	}
	if filepath.IsAbs(relative) || strings.Contains(relative, ":") ||
		strings.HasPrefix(relative, "/") || strings.HasPrefix(relative, "\\") {
		return "", fmt.Errorf("path must be workspace-relative: %s", relative)
	}
	if strings.ContainsRune(relative, '\x00') {
		return "", errors.New("path contains a NUL byte")
	}
	cleanRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolvedRoot := cleanRoot
	if resolved, resolveErr := filepath.EvalSymlinks(cleanRoot); resolveErr == nil {
		resolvedRoot = resolved
	}
	candidate := filepath.Clean(filepath.Join(resolvedRoot, filepath.FromSlash(relative)))
	inside, err := within(resolvedRoot, candidate)
	if err != nil {
		return "", err
	}
	if !inside {
		return "", fmt.Errorf("path escapes the workspace: %s", relative)
	}
	if mustExist {
		info, err := os.Stat(candidate)
		if err != nil {
			return "", fmt.Errorf("path does not exist: %s", relative)
		}
		if info.IsDir() {
			return "", fmt.Errorf("path is a directory, expected a file: %s", relative)
		}
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return "", err
		}
		inside, err := within(resolvedRoot, resolved)
		if err != nil {
			return "", err
		}
		if !inside {
			return "", fmt.Errorf("path resolves outside the workspace: %s", relative)
		}
		return resolved, nil
	}
	if err := checkExistingAncestor(resolvedRoot, candidate); err != nil {
		return "", err
	}
	return candidate, nil
}

// ResolveWorkspaceOutput resolves a workspace-relative output path and creates
// its parent directory.
func ResolveWorkspaceOutput(root, relative string) (string, error) {
	candidate, err := ResolveWorkspacePath(root, relative, false)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
		return "", fmt.Errorf("create output directory: %w", err)
	}
	return candidate, nil
}

// RequireArtifactPath keeps generated diagram artifacts inside
// <workspace>/.archify.
func RequireArtifactPath(root, relative string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(relative)))
	if !strings.HasPrefix(clean, ".archify/") {
		return "", fmt.Errorf("output must live under .archify/: %s", relative)
	}
	return ResolveWorkspaceOutput(root, relative)
}

// RequireArtifactDir creates and returns a directory under <workspace>/.archify.
func RequireArtifactDir(root, relative string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(relative)))
	if !strings.HasPrefix(clean, ".archify/") {
		return "", fmt.Errorf("output directory must live under .archify/: %s", relative)
	}
	candidate, err := ResolveWorkspacePath(root, relative, false)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(candidate, 0o755); err != nil {
		return "", fmt.Errorf("create artifact directory: %w", err)
	}
	return candidate, nil
}

// ResolveWorkspaceDir resolves an existing directory under the workspace.
func ResolveWorkspaceDir(root, relative string) (string, error) {
	if strings.TrimSpace(relative) == "" {
		return "", errors.New("directory is required")
	}
	if filepath.IsAbs(relative) || strings.Contains(relative, ":") ||
		strings.HasPrefix(relative, "/") || strings.HasPrefix(relative, "\\") {
		return "", fmt.Errorf("directory must be workspace-relative: %s", relative)
	}
	candidate, err := ResolveWorkspacePath(root, relative, false)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(candidate)
	if err != nil {
		return "", fmt.Errorf("directory does not exist: %s", relative)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("path is not a directory: %s", relative)
	}
	return candidate, nil
}

func checkExistingAncestor(root, candidate string) error {
	parent := filepath.Dir(candidate)
	for {
		resolved, err := filepath.EvalSymlinks(parent)
		if err == nil {
			remainder, relErr := filepath.Rel(parent, candidate)
			if relErr != nil {
				return relErr
			}
			inside, withinErr := within(root, filepath.Join(resolved, remainder))
			if withinErr != nil {
				return withinErr
			}
			if !inside {
				return fmt.Errorf("path resolves outside the workspace: %s", candidate)
			}
			return nil
		}
		next := filepath.Dir(parent)
		if next == parent {
			return nil
		}
		parent = next
	}
}

func within(root, candidate string) (bool, error) {
	normalizedRoot := normalizePath(root)
	normalizedCandidate := normalizePath(candidate)
	relative, err := filepath.Rel(normalizedRoot, normalizedCandidate)
	if err != nil {
		return false, err
	}
	if relative == "." {
		return true, nil
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false, nil
	}
	return !filepath.IsAbs(relative), nil
}

func normalizePath(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
