package validate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// ValidatePackageHelp reuses the Plugin v2 contract for Skill/Workflow packages.
// The caller supplies the actual payload reader, including the Skill contents
// whitelist. No source document is scraped and no runtime state is inferred.
func ValidatePackageHelp(data []byte, kind string, read func(string) ([]byte, error)) error {
	if kind != "skill" && kind != "workflow" {
		return fmt.Errorf("unsupported Help host: %s", kind)
	}
	var envelope struct {
		Contributes  json.RawMessage   `json:"contributes"`
		Capabilities []json.RawMessage `json:"capabilities"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return err
	}
	if len(envelope.Contributes) == 0 {
		return nil
	}
	var contributes struct {
		Help json.RawMessage `json:"help"`
	}
	if bytes.Equal(bytes.TrimSpace(envelope.Contributes), []byte("null")) {
		return fmt.Errorf("contributes must be an object")
	}
	if err := decodeHelp(envelope.Contributes, &contributes); err != nil {
		return err
	}
	if len(contributes.Help) == 0 || bytes.Equal(bytes.TrimSpace(contributes.Help), []byte("null")) {
		return nil
	}
	var contribution helpContribution
	if err := decodeHelp(contributes.Help, &contribution); err != nil {
		return err
	}
	if contribution.SchemaVersion != 2 {
		return fmt.Errorf("%s Help requires schema_version 2", kind)
	}
	declared := map[string]bool{}
	for _, raw := range envelope.Capabilities {
		var id string
		if kind == "workflow" {
			if err := json.Unmarshal(raw, &id); err != nil {
				return err
			}
		} else {
			var capability struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(raw, &capability); err != nil {
				return err
			}
			id = capability.ID
		}
		declared[id] = true
	}
	load := func(path string) ([]byte, error) {
		if !helpPath(path) {
			return nil, fmt.Errorf("help path must be package-relative: %s", path)
		}
		content, err := read(path)
		if err != nil {
			return nil, err
		}
		if len(content) > maxHelpBytes || !utf8.Valid(content) {
			return nil, fmt.Errorf("help file exceeds 256 KiB or is not UTF-8: %s", path)
		}
		return content, nil
	}
	return validateHelpV2(&contribution, load, kind, declared)
}

// ValidateDirectoryHelp is for source/release-plan gates; Skill packaging uses
// its declared-files reader instead so a source-only guide cannot pass a build.
func ValidateDirectoryHelp(data []byte, kind, root string) error {
	if kind == "plugin" {
		var item manifest
		if err := json.Unmarshal(data, &item); err != nil {
			return err
		}
		return validateHelp(item, directoryHelpReader(root))
	}
	return ValidatePackageHelp(data, kind, directoryHelpReader(root))
}
