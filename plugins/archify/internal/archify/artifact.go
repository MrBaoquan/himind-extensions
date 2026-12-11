package archify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"himind-plugin/archify/internal/runtime"
)

// FileRef describes one file that belongs to an artifact.
type FileRef struct {
	Role     string `json:"role,omitempty"`
	Path     string `json:"path"`
	Format   string `json:"format,omitempty"`
	Bytes    int64  `json:"bytes,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
	Relative string `json:"workspace_relative,omitempty"`
}

// Artifact is the stable, agent-facing description of one delivered output.
type Artifact struct {
	SchemaVersion int               `json:"schema_version"`
	ID            string            `json:"id"`
	Family        string            `json:"family"`
	Type          string            `json:"type,omitempty"`
	Title         string            `json:"title,omitempty"`
	Primary       FileRef           `json:"primary"`
	Candidate     *FileRef          `json:"candidate,omitempty"`
	Commit        *CommitInfo       `json:"commit,omitempty"`
	Project       *ProjectInfo      `json:"project,omitempty"`
	Counts        map[string]any    `json:"counts,omitempty"`
	Sidecars      []FileRef         `json:"sidecars,omitempty"`
	Gates         map[string]string `json:"gates,omitempty"`
	VisualReview  string            `json:"visual_review,omitempty"`
	CreatedAt     string            `json:"created_at"`
	Workspace     string            `json:"workspace,omitempty"`
	Sources       []string          `json:"sources,omitempty"`
	Note          string            `json:"note,omitempty"`
	Folder        string            `json:"-"`
}

// NewArtifact builds an artifact from a primary file.
func NewArtifact(workspace, family, kind, title, primaryPath string) (Artifact, error) {
	file, err := fileRef(workspace, "primary", primaryPath)
	if err != nil {
		return Artifact{}, err
	}
	folder := filepath.Base(filepath.Dir(primaryPath))
	return Artifact{
		SchemaVersion: 1,
		ID:            folder,
		Family:        family,
		Type:          kind,
		Title:         title,
		Primary:       file,
		CreatedAt:     time.Now().Format(time.RFC3339),
		Workspace:     workspace,
	}, nil
}

// AddSidecar appends a sidecar file when it exists.
func (artifact *Artifact) AddSidecar(workspace, role, path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	if _, err := os.Stat(path); err != nil {
		return
	}
	file, err := fileRef(workspace, role, path)
	if err != nil {
		return
	}
	for _, existing := range artifact.Sidecars {
		if strings.EqualFold(existing.Path, file.Path) {
			return
		}
	}
	artifact.Sidecars = append(artifact.Sidecars, file)
}

// Register writes artifact.json next to the primary file so artifact.list can
// find it without re-parsing every upstream receipt.
func Register(artifact Artifact) error {
	if strings.TrimSpace(artifact.Primary.Path) == "" {
		return fmt.Errorf("artifact has no primary file")
	}
	folder := artifact.Folder
	if strings.TrimSpace(folder) == "" {
		folder = filepath.Dir(artifact.Primary.Path)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(artifact, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, "artifact.json"), append(data, '\n'), 0o644)
}

// LoadArtifact reads the artifact sidecar in one folder.
func LoadArtifact(folder string) (Artifact, bool) {
	data, err := os.ReadFile(filepath.Join(folder, "artifact.json"))
	if err != nil {
		return Artifact{}, false
	}
	var artifact Artifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return Artifact{}, false
	}
	return artifact, true
}

// ListArtifacts scans <workspace>/.archify for registered artifacts.
func ListArtifacts(workspace, family string, limit int) ([]Artifact, error) {
	root := filepath.Join(workspace, ".archify")
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return []Artifact{}, nil
		}
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	artifacts := make([]Artifact, 0, limit)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name(), "artifact.json")
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var artifact Artifact
		if err := json.Unmarshal(data, &artifact); err != nil {
			continue
		}
		if family != "" && artifact.Family != family {
			continue
		}
		artifacts = append(artifacts, artifact)
	}
	sort.SliceStable(artifacts, func(left, right int) bool {
		return artifacts[left].CreatedAt > artifacts[right].CreatedAt
	})
	if len(artifacts) > limit {
		artifacts = artifacts[:limit]
	}
	return artifacts, nil
}

func fileRef(workspace, role, path string) (FileRef, error) {
	info, err := os.Stat(path)
	if err != nil {
		return FileRef{}, err
	}
	sum, err := runtime.SHA256File(path)
	if err != nil {
		return FileRef{}, err
	}
	relative, _ := filepath.Rel(workspace, path)
	return FileRef{
		Role:     role,
		Path:     path,
		Format:   strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."),
		Bytes:    info.Size(),
		SHA256:   sum,
		Relative: filepath.ToSlash(relative),
	}, nil
}
