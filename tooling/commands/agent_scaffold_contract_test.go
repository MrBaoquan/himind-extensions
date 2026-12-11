package commands

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/MrBaoquan/himind-extensions/tooling/releaseplan"
	"github.com/MrBaoquan/himind-extensions/tooling/skillproject"
	"github.com/MrBaoquan/himind-extensions/tooling/workflowproject"
)

// The Agent test exports its actual Rust-generated projects. Consume them with
// the production repository and release gates instead of duplicating a validator.
func TestAgentGeneratedProjectsPassRepositoryAndReleaseGates(t *testing.T) {
	root := os.Getenv("HIMIND_SCAFFOLD_CONTRACT_OUTPUT")
	if root == "" {
		t.Skip("set HIMIND_SCAFFOLD_CONTRACT_OUTPUT to Agent-generated fixtures")
	}
	data, err := os.ReadFile(filepath.Join(root, "extensions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index extensionsIndex
	if err := json.Unmarshal(data, &index); err != nil {
		t.Fatal(err)
	}
	for _, entry := range index.Extensions {
		if entry.Type != "plugin" {
			continue
		}
		project := filepath.Join(root, entry.Path)
		for _, args := range [][]string{{"test", "./..."}} {
			command := exec.Command("go", args...)
			command.Dir = project
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("generated plugin go %v failed: %v\n%s", args, err, output)
			}
		}
		var manifest struct {
			Entry string `json:"entry"`
		}
		manifestBytes, err := os.ReadFile(filepath.Join(project, "plugin.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
			t.Fatal(err)
		}
		entryPath := filepath.Join(project, filepath.FromSlash(manifest.Entry))
		if err := os.MkdirAll(filepath.Dir(entryPath), 0o755); err != nil {
			t.Fatal(err)
		}
		command := exec.Command("go", "build", "-o", entryPath, ".")
		command.Dir = project
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("generated plugin go build failed: %v\n%s", err, output)
		}
	}
	catalogPath := filepath.Join(root, ".himind", "catalog.json")
	if err := os.MkdirAll(filepath.Dir(catalogPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalogPath, []byte(`{"schema_version":1,"source_id":"example/creator-extensions","distribution_id":"example/creator-extensions","channel":"stable","catalog_id":"public","generation":"fixture","plugins":[],"skills":[],"workflows":[],"feature_packs":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RepoCheck(root); err != nil {
		t.Fatal(err)
	}
	if len(index.Extensions) != 5 {
		t.Fatalf("expected 5 actual generated projects, got %d", len(index.Extensions))
	}
	for _, entry := range index.Extensions {
		t.Run(entry.ID, func(t *testing.T) {
			plan, err := releaseplan.Build(entry.Type, filepath.Join(root, entry.Path), "example/creator-extensions", "stable", "")
			if err != nil {
				t.Fatal(err)
			}
			if plan.ID != entry.ID || plan.ArtifactName == "" || plan.ManifestName == "" {
				t.Fatalf("invalid release identity: %+v", plan)
			}
			project := filepath.Join(root, entry.Path)
			manifestBytes, err := os.ReadFile(filepath.Join(project, entry.Type+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var manifest map[string]any
			if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
				t.Fatal(err)
			}
			help := manifest["contributes"].(map[string]any)["help"].(map[string]any)
			if help["schema_version"] != float64(2) {
				t.Fatal("generated project lacks explicit Help v2")
			}
			archive := filepath.Join(t.TempDir(), plan.ArtifactName)
			switch entry.Type {
			case "skill":
				if err := skillproject.Package(project, archive); err != nil {
					t.Fatal(err)
				}
				if err := skillproject.Validate(archive); err != nil {
					t.Fatal(err)
				}
			case "workflow":
				if err := workflowproject.Package(project, archive); err != nil {
					t.Fatal(err)
				}
				if err := workflowproject.Validate(archive); err != nil {
					t.Fatal(err)
				}
			}
			guide := filepath.Join(project, "help", "overview.md")
			content, err := os.ReadFile(guide)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(guide); err != nil {
				t.Fatal(err)
			}
			defer os.WriteFile(guide, content, 0o644)
			if err := RepoCheck(root); err == nil {
				t.Fatal("repository accepted missing generated guide")
			}
			if _, err := releaseplan.Build(entry.Type, project, "example/creator-extensions", "stable", ""); err == nil {
				t.Fatal("ReleasePlan accepted missing generated guide")
			}
		})
	}
}

func TestExtensionAuthoringSkillPassesRepositoryPackageAndReleaseGates(t *testing.T) {
	source := os.Getenv("HIMIND_EXTENSION_AUTHORING_SKILL_ROOT")
	if source == "" {
		t.Skip("set HIMIND_EXTENSION_AUTHORING_SKILL_ROOT to the authored source Skill")
	}
	manifestBytes, err := os.ReadFile(filepath.Join(source, "skill.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		ID                  string   `json:"id"`
		Version             string   `json:"version"`
		DistributionTargets []string `json:"distribution_targets"`
		Contents            []string `json:"contents"`
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	skillRoot := filepath.Join(root, "skills", "extension-authoring")
	if err := os.MkdirAll(skillRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, relative := range manifest.Contents {
		data, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(relative)))
		if err != nil {
			t.Fatalf("declared Skill content %s: %v", relative, err)
		}
		target := filepath.Join(skillRoot, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := skillproject.Validate(skillRoot); err != nil {
		t.Fatal(err)
	}
	packagePath := filepath.Join(t.TempDir(), manifest.ID+"-"+manifest.Version+".hmskill")
	if err := skillproject.Package(skillRoot, packagePath); err != nil {
		t.Fatal(err)
	}
	repository := map[string]any{
		"schema_version":               1,
		"repository":                   "https://github.com/example/creator-extensions.git",
		"distribution_id":              "example/creator-extensions",
		"channel":                      "stable",
		"catalog_id":                   "public",
		"default_branch":               "main",
		"default_distribution_targets": []string{"workbench"},
		"extensions":                   []any{map[string]string{"type": "skill", "id": manifest.ID, "path": "skills/extension-authoring"}},
	}
	if data, err := json.MarshalIndent(repository, "", "  "); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(filepath.Join(root, "extensions.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	catalogPath := filepath.Join(root, ".himind", "catalog.json")
	if err := os.MkdirAll(filepath.Dir(catalogPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalogPath, []byte(`{"schema_version":1,"source_id":"example/creator-extensions","distribution_id":"example/creator-extensions","channel":"stable","catalog_id":"public","generation":"fixture","plugins":[],"skills":[],"workflows":[],"feature_packs":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RepoCheck(root); err != nil {
		t.Fatal(err)
	}
	plan, err := releaseplan.Build("skill", skillRoot, "example/creator-extensions", "stable", "")
	if err != nil {
		t.Fatal(err)
	}
	if plan.ID != manifest.ID || plan.Version != manifest.Version || plan.ArtifactName != filepath.Base(packagePath) {
		t.Fatalf("invalid Skill release plan: %+v", plan)
	}
}
