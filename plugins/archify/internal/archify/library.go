package archify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	himindruntime "himind-plugin/archify/internal/runtime"
)

const librarySchemaVersion = 1

// ProjectInfo identifies the project an artifact belongs to.
type ProjectInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Root string `json:"root"`
}

// CommitInfo records the source revision when it is known.
type CommitInfo struct {
	Revision string `json:"revision,omitempty"`
	Branch   string `json:"branch,omitempty"`
}

// LibraryRecord is one indexed artifact, independent of its project folder.
type LibraryRecord struct {
	SchemaVersion int               `json:"schema_version"`
	ArtifactID    string            `json:"artifact_id"`
	Project       ProjectInfo       `json:"project"`
	Family        string            `json:"family"`
	Type          string            `json:"type,omitempty"`
	Title         string            `json:"title,omitempty"`
	Primary       FileRef           `json:"primary"`
	Candidate     *FileRef          `json:"candidate,omitempty"`
	Commit        *CommitInfo       `json:"commit,omitempty"`
	Gates         map[string]string `json:"gates,omitempty"`
	Counts        map[string]any    `json:"counts,omitempty"`
	VisualReview  string            `json:"visual_review,omitempty"`
	CreatedAt     string            `json:"created_at"`
	Workspace     string            `json:"workspace,omitempty"`
	IndexedAt     string            `json:"indexed_at"`
}

// LibraryItem adds list-only state to a record.
type LibraryItem struct {
	LibraryRecord
	RecordKey string `json:"record_key"`
	Missing   bool   `json:"missing"`
}

// ReindexResult summarizes a scan of project artifact folders.
type ReindexResult struct {
	Roots        []string `json:"roots"`
	Added        int      `json:"added"`
	Updated      int      `json:"updated"`
	Skipped      int      `json:"skipped"`
	MissingRoots []string `json:"missing_roots,omitempty"`
	Total        int      `json:"total"`
}

type librarySources struct {
	SchemaVersion int      `json:"schema_version"`
	Roots         []string `json:"roots"`
}

// LibraryDir is the global artifact library under the plugin data root.
func LibraryDir(dataRoot string) string {
	return filepath.Join(dataRoot, "library")
}

func libraryRecordsDir(dataRoot string) string {
	return filepath.Join(LibraryDir(dataRoot), "records")
}

func librarySourcesPath(dataRoot string) string {
	return filepath.Join(LibraryDir(dataRoot), "sources.json")
}

// ProjectFor derives a stable project identity from a workspace root.
func ProjectFor(root, id, name string) ProjectInfo {
	absolute, err := filepath.Abs(root)
	if err != nil {
		absolute = root
	}
	absolute = filepath.Clean(absolute)
	if strings.TrimSpace(id) == "" {
		normalized := absolute
		if runtime.GOOS == "windows" {
			normalized = strings.ToLower(normalized)
		}
		sum := sha256.Sum256([]byte(normalized))
		id = "proj_" + hex.EncodeToString(sum[:])[:12]
	}
	if strings.TrimSpace(name) == "" {
		name = filepath.Base(absolute)
	}
	return ProjectInfo{ID: id, Name: name, Root: absolute}
}

func libraryRecordKey(projectID, artifactID string) string {
	sum := sha256.Sum256([]byte(projectID + "\x00" + artifactID))
	return hex.EncodeToString(sum[:])[:20]
}

func validRecordKey(value string) bool {
	if len(value) != 20 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

// AppendLibraryRecord writes or replaces one record. Each record is a separate
// file so concurrent renders from different workspaces cannot corrupt a shared
// append-only index.
func AppendLibraryRecord(dataRoot string, artifact Artifact) error {
	if strings.TrimSpace(artifact.Primary.Path) == "" {
		return errors.New("artifact has no primary file")
	}
	project := ProjectFor(artifact.Workspace, "", "")
	if artifact.Project != nil {
		project = *artifact.Project
	}
	artifactID := strings.TrimSpace(artifact.ID)
	if artifactID == "" {
		artifactID = filepath.Base(filepath.Dir(artifact.Primary.Path))
	}
	createdAt := strings.TrimSpace(artifact.CreatedAt)
	if createdAt == "" {
		createdAt = time.Now().Format(time.RFC3339)
	}
	record := LibraryRecord{
		SchemaVersion: librarySchemaVersion,
		ArtifactID:    artifactID,
		Project:       project,
		Family:        artifact.Family,
		Type:          artifact.Type,
		Title:         artifact.Title,
		Primary:       artifact.Primary,
		Candidate:     artifact.Candidate,
		Commit:        artifact.Commit,
		Gates:         artifact.Gates,
		Counts:        artifact.Counts,
		VisualReview:  artifact.VisualReview,
		CreatedAt:     createdAt,
		Workspace:     artifact.Workspace,
		IndexedAt:     time.Now().Format(time.RFC3339),
	}
	recordsDir := libraryRecordsDir(dataRoot)
	if err := os.MkdirAll(recordsDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	key := libraryRecordKey(project.ID, artifactID)
	tmp := filepath.Join(recordsDir, key+".tmp-"+time.Now().Format("150405"))
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(recordsDir, key+".json")); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ListLibraryRecords reads every record and checks whether its primary file
// still exists.
func ListLibraryRecords(dataRoot string) ([]LibraryItem, error) {
	recordsDir := libraryRecordsDir(dataRoot)
	entries, err := os.ReadDir(recordsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []LibraryItem{}, nil
		}
		return nil, err
	}
	items := make([]LibraryItem, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		key := strings.TrimSuffix(entry.Name(), ".json")
		if !validRecordKey(key) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(recordsDir, entry.Name()))
		if err != nil {
			continue
		}
		var record LibraryRecord
		if err := json.Unmarshal(data, &record); err != nil {
			continue
		}
		item := LibraryItem{RecordKey: key, LibraryRecord: record}
		if info, statErr := os.Stat(record.Primary.Path); statErr != nil || info.IsDir() {
			item.Missing = true
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(left, right int) bool {
		return items[left].CreatedAt > items[right].CreatedAt
	})
	return items, nil
}

// FindLibraryRecord returns a record by its list key.
func FindLibraryRecord(dataRoot, key string) (LibraryRecord, string, bool) {
	key = strings.TrimSpace(key)
	if !validRecordKey(key) {
		return LibraryRecord{}, "", false
	}
	path := filepath.Join(libraryRecordsDir(dataRoot), key+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return LibraryRecord{}, "", false
	}
	var record LibraryRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return LibraryRecord{}, "", false
	}
	return record, path, true
}

// RemoveLibraryRecord deletes only the index record, never the artifact files.
func RemoveLibraryRecord(dataRoot, key string) (bool, error) {
	_, path, ok := FindLibraryRecord(dataRoot, key)
	if !ok {
		return false, nil
	}
	if err := os.Remove(path); err != nil {
		return false, err
	}
	return true, nil
}

// ReadLibrarySources returns the configured project roots.
func ReadLibrarySources(dataRoot string) []string {
	data, err := os.ReadFile(librarySourcesPath(dataRoot))
	if err != nil {
		return []string{}
	}
	var sources librarySources
	if err := json.Unmarshal(data, &sources); err != nil {
		return []string{}
	}
	return normalizeRoots(sources.Roots)
}

// WriteLibrarySources persists the configured project roots.
func WriteLibrarySources(dataRoot string, roots []string) error {
	normalized := normalizeRoots(roots)
	if err := os.MkdirAll(LibraryDir(dataRoot), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(librarySources{SchemaVersion: 1, Roots: normalized}, "", "  ")
	if err != nil {
		return err
	}
	target := librarySourcesPath(dataRoot)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// ReindexRoots scans <root>/.archify/*/artifact.json and indexes every artifact.
func ReindexRoots(dataRoot string, roots []string, fallbackRoot string) (ReindexResult, error) {
	normalized := normalizeRoots(roots)
	if len(normalized) == 0 {
		normalized = ReadLibrarySources(dataRoot)
	}
	if len(normalized) == 0 && strings.TrimSpace(fallbackRoot) != "" {
		normalized = normalizeRoots([]string{fallbackRoot})
	}
	if len(normalized) > 0 {
		existing := ReadLibrarySources(dataRoot)
		if err := WriteLibrarySources(dataRoot, append(existing, normalized...)); err != nil {
			return ReindexResult{}, err
		}
	}

	result := ReindexResult{Roots: normalized}
	for _, root := range normalized {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			result.MissingRoots = append(result.MissingRoots, root)
			continue
		}
		archifyDir := filepath.Join(root, ".archify")
		entries, err := os.ReadDir(archifyDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			artifactPath := filepath.Join(archifyDir, entry.Name(), "artifact.json")
			data, err := os.ReadFile(artifactPath)
			if err != nil {
				result.Skipped++
				continue
			}
			var artifact Artifact
			if err := json.Unmarshal(data, &artifact); err != nil || strings.TrimSpace(artifact.Primary.Path) == "" {
				result.Skipped++
				continue
			}
			if artifact.Workspace == "" {
				artifact.Workspace = root
			}
			if artifact.Project == nil {
				project := ProjectFor(root, "", "")
				artifact.Project = &project
			}
			if artifact.ID == "" {
				artifact.ID = entry.Name()
			}
			if artifact.CreatedAt == "" {
				if info, statErr := os.Stat(filepath.Join(archifyDir, entry.Name())); statErr == nil {
					artifact.CreatedAt = info.ModTime().Format(time.RFC3339)
				}
			}
			if artifact.Family == "" {
				artifact.Family = "diagram"
			}
			if artifact.Candidate == nil {
				candidatePath := filepath.Join(archifyDir, entry.Name(), "candidate.json")
				if _, statErr := os.Stat(candidatePath); statErr == nil {
					candidateFile, commit, counts := candidateMetadata(root, candidatePath)
					artifact.Candidate = candidateFile
					artifact.Commit = commit
					if artifact.Counts == nil {
						artifact.Counts = counts
					}
				}
			}
			if artifact.Counts == nil {
				for _, summaryName := range []string{"summary.json", "findings.json"} {
					summaryPath := filepath.Join(archifyDir, entry.Name(), summaryName)
					data, readErr := os.ReadFile(summaryPath)
					if readErr != nil {
						continue
					}
					var summary map[string]any
					if json.Unmarshal(data, &summary) != nil {
						continue
					}
					counts := mapValue(summary, "counts")
					if counts == nil {
						if nested := mapValue(summary, "summary"); nested != nil {
							counts = mapValue(nested, "counts")
						}
					}
					if counts != nil {
						artifact.Counts = counts
						break
					}
				}
			}
			key := libraryRecordKey(artifact.Project.ID, artifact.ID)
			_, _, existed := FindLibraryRecord(dataRoot, key)
			if err := AppendLibraryRecord(dataRoot, artifact); err != nil {
				result.Skipped++
				continue
			}
			if existed {
				result.Updated++
			} else {
				result.Added++
			}
			result.Total++
		}
	}
	return result, nil
}

// OpenLibraryArtifact opens or reveals a registered artifact through the OS.
func OpenLibraryArtifact(record LibraryRecord, action string) error {
	if _, err := os.Stat(record.Primary.Path); err != nil {
		return fmt.Errorf("artifact file is missing: %s", record.Primary.Path)
	}
	action = strings.TrimSpace(action)
	if action == "" {
		action = "open"
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		if action == "reveal" {
			command = exec.Command("explorer", "/select,"+record.Primary.Path)
		} else {
			command = exec.Command("cmd", "/c", "start", "", record.Primary.Path)
		}
	case "darwin":
		if action == "reveal" {
			command = exec.Command("open", "-R", record.Primary.Path)
		} else {
			command = exec.Command("open", record.Primary.Path)
		}
	default:
		if action == "reveal" {
			command = exec.Command("xdg-open", filepath.Dir(record.Primary.Path))
		} else {
			command = exec.Command("xdg-open", record.Primary.Path)
		}
	}
	himindruntime.ConfigureCommand(command)
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

func normalizeRoots(roots []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(roots))
	for _, root := range roots {
		value := strings.TrimSpace(root)
		if value == "" {
			continue
		}
		absolute, err := filepath.Abs(value)
		if err != nil {
			continue
		}
		absolute = filepath.Clean(absolute)
		key := absolute
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, absolute)
	}
	return result
}
