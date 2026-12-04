package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MrBaoquan/himind-extensions/tooling/metaguide"
)

type manifest struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Version             string   `json:"version"`
	Entry               string   `json:"entry"`
	Runtime             string   `json:"runtime"`
	CapabilityNamespace string   `json:"capability_namespace"`
	DistributionTargets []string `json:"distribution_targets"`
	Categories          []string `json:"categories"`
	Permissions         []string `json:"permissions"`
	Capabilities        []struct {
		ID           string         `json:"id"`
		Description  string         `json:"description"`
		Risk         string         `json:"risk_level"`
		Availability string         `json:"availability"`
		InputSchema  map[string]any `json:"input_schema"`
	} `json:"capabilities"`
}

func loadManifest(t *testing.T) manifest {
	t.Helper()
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatalf("read plugin.json: %v", err)
	}
	var parsed manifest
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse plugin.json: %v", err)
	}
	return parsed
}

func TestManifestDeclaresRequiredIdentity(t *testing.T) {
	parsed := loadManifest(t)

	if parsed.ID != "com.himind.dingtalk-inbox" {
		t.Fatalf("unexpected id: %q", parsed.ID)
	}
	if parsed.Name == "" || parsed.Version == "" || parsed.Entry == "" {
		t.Fatalf("name/version/entry must be set: %+v", parsed)
	}
	if parsed.Runtime != "process-jsonrpc-stdio" {
		t.Fatalf("unexpected runtime: %q", parsed.Runtime)
	}
	if len(parsed.DistributionTargets) == 0 {
		t.Fatalf("distribution_targets is required")
	}
	if len(parsed.Categories) == 0 {
		t.Fatalf("categories is required")
	}
	if parsed.Entry != "bin/dingtalk-inbox.exe" {
		t.Fatalf("entry should point at the built binary, got %q", parsed.Entry)
	}
}

func TestManifestCapabilityIDsFollowADR0119(t *testing.T) {
	parsed := loadManifest(t)
	ids := make([]string, 0, len(parsed.Capabilities))
	for _, capability := range parsed.Capabilities {
		ids = append(ids, capability.ID)
		if err := metaguide.CheckCapabilityIDShape(capability.ID); err != nil {
			t.Fatalf("capability %q violates ADR 0119: %v", capability.ID, err)
		}
		if !strings.HasPrefix(capability.ID, parsed.CapabilityNamespace+".") {
			t.Fatalf("capability %q is outside namespace %q", capability.ID, parsed.CapabilityNamespace)
		}
	}
	if err := metaguide.CheckNamespace(parsed.ID, parsed.CapabilityNamespace, ids); err != nil {
		t.Fatalf("namespace check failed: %v", err)
	}
}

func TestManifestCapabilitiesCarrySchemaAndRisk(t *testing.T) {
	parsed := loadManifest(t)
	if len(parsed.Capabilities) == 0 {
		t.Fatalf("plugin declares no capabilities")
	}

	allowedRisk := map[string]bool{"read_only": true, "local_write": true, "network_write": true}
	for _, capability := range parsed.Capabilities {
		if capability.Description == "" {
			t.Fatalf("capability %q has no description", capability.ID)
		}
		if !allowedRisk[capability.Risk] {
			t.Fatalf("capability %q has unexpected risk %q", capability.ID, capability.Risk)
		}
		if capability.Availability != "local" {
			t.Fatalf("capability %q should be local, got %q", capability.ID, capability.Availability)
		}
		if capability.InputSchema == nil {
			t.Fatalf("capability %q has no input schema", capability.ID)
		}
		if capability.InputSchema["type"] != "object" {
			t.Fatalf("capability %q schema must be an object", capability.ID)
		}
		if capability.InputSchema["additionalProperties"] != false {
			t.Fatalf("capability %q schema must set additionalProperties=false", capability.ID)
		}
	}
}

func TestWorkspaceWritingCapabilityKeepsWorkspaceRootOptional(t *testing.T) {
	parsed := loadManifest(t)
	for _, capability := range parsed.Capabilities {
		if capability.ID != "dingtalk.inbox.list" {
			continue
		}
		// AI 调用时会带 workspace_root，插件界面没有工作区；两者都要能跑。
		required, _ := capability.InputSchema["required"].([]any)
		for _, field := range required {
			if field == "workspace_root" {
				t.Fatalf("workspace_root must stay optional for the embedded view")
			}
		}
		properties, _ := capability.InputSchema["properties"].(map[string]any)
		if _, ok := properties["workspace_root"]; !ok {
			t.Fatalf("workspace_root should still be declared as an optional input")
		}
		return
	}
	t.Fatalf("dingtalk.inbox.list is missing from the manifest")
}

func TestManifestDeclaresEnvironmentProbe(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatalf("read plugin.json: %v", err)
	}
	var parsed struct {
		Environment []struct {
			ID    string `json:"id"`
			Probe *struct {
				Binaries    []string `json:"binaries"`
				VersionArgs []string `json:"version_args"`
			} `json:"probe"`
			Required bool `json:"required"`
		} `json:"environment"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse environment: %v", err)
	}
	if len(parsed.Environment) == 0 {
		t.Fatalf("plugin should declare its runtime tools")
	}
	var sawDws, sawNode bool
	for _, requirement := range parsed.Environment {
		switch requirement.ID {
		case "node":
			sawNode = true
			if !requirement.Required {
				t.Fatalf("node should be required")
			}
		case "dws":
			sawDws = true
			// 关键：dws 不在底座内置清单里，必须自带 probe 才能被解析。
			if requirement.Probe == nil || len(requirement.Probe.Binaries) == 0 {
				t.Fatalf("dws needs a declared probe; the agent no longer ships a tool list")
			}
		}
	}
	if !sawNode || !sawDws {
		t.Fatalf("expected node and dws in environment, got %+v", parsed.Environment)
	}
}

func TestManifestContributesViewAndHelp(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatalf("read plugin.json: %v", err)
	}
	var parsed struct {
		Contributes struct {
			Help *struct {
				SchemaVersion int    `json:"schema_version"`
				Entry         string `json:"entry"`
			} `json:"help"`
			Views []struct {
				ID           string `json:"id"`
				Entry        string `json:"entry"`
				Location     string `json:"location"`
				Presentation *struct {
					Default string `json:"default"`
				} `json:"presentation"`
			} `json:"views"`
		} `json:"contributes"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse contributes: %v", err)
	}

	if parsed.Contributes.Help == nil || parsed.Contributes.Help.SchemaVersion != 1 {
		t.Fatalf("help contribution must declare schema_version 1")
	}
	if _, err := os.Stat(parsed.Contributes.Help.Entry); err != nil {
		t.Fatalf("help entry is missing: %v", err)
	}
	if len(parsed.Contributes.Views) == 0 {
		t.Fatalf("plugin should ship a view")
	}
	for _, view := range parsed.Contributes.Views {
		if _, err := os.Stat(view.Entry); err != nil {
			t.Fatalf("view %q entry is missing: %v", view.ID, err)
		}
		if view.Location != "plugin_navigation" {
			t.Fatalf("view %q should live in plugin_navigation, got %q", view.ID, view.Location)
		}
		if view.Presentation == nil || view.Presentation.Default != "embedded" {
			t.Fatalf("view %q should opt into the embedded host", view.ID)
		}
	}
}

func TestBuiltBinaryMatchesEntry(t *testing.T) {
	parsed := loadManifest(t)
	info, err := os.Stat(filepath.FromSlash(parsed.Entry))
	if err != nil {
		t.Skipf("binary not built yet: %v", err)
	}
	if info.Size() == 0 {
		t.Fatalf("entry binary is empty: %s", parsed.Entry)
	}
}
