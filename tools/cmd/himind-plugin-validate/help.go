package validate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

const maxHelpBytes = 256 * 1024

type helpContribution struct {
	SchemaVersion int    `json:"schema_version"`
	Entry         string `json:"entry"`
}
type helpIndex struct {
	SchemaVersion int         `json:"schema_version"`
	Entries       []helpEntry `json:"entries"`
}
type helpEntry struct {
	ID                   string          `json:"id"`
	Kind                 string          `json:"kind"`
	Title                string          `json:"title"`
	Summary              string          `json:"summary"`
	Keywords             []string        `json:"keywords"`
	ContentPath          string          `json:"content_path"`
	PromptTemplate       string          `json:"prompt_template"`
	Arguments            json.RawMessage `json:"arguments_schema"`
	RequiredCapabilities []string        `json:"required_capabilities"`
	Prerequisites        []string        `json:"prerequisites"`
	ExpectedOutput       string          `json:"expected_output"`
}

var helpID = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
var helpArgument = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

func directoryHelpReader(root string) func(string) ([]byte, error) {
	return func(relative string) ([]byte, error) {
		base, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, err
		}
		path, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(relative)))
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(base, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("help path escapes package: %s", relative)
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		return io.ReadAll(io.LimitReader(file, maxHelpBytes+1))
	}
}

func helpPath(path string) bool {
	if path == "" || strings.ContainsAny(path, "\\:\x00") || filepath.IsAbs(path) {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
func decodeHelp(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return fmt.Errorf("trailing help JSON")
	}
	return nil
}
func validateHelp(item manifest, read func(string) ([]byte, error)) error {
	if item.Contributes.Help == nil {
		return nil
	}
	contribution := item.Contributes.Help
	if contribution.SchemaVersion != 1 {
		return fmt.Errorf("unsupported help schema_version")
	}
	load := func(path string) ([]byte, error) {
		if !helpPath(path) {
			return nil, fmt.Errorf("help path must be package-relative: %s", path)
		}
		data, err := read(path)
		if err != nil {
			return nil, err
		}
		if len(data) > maxHelpBytes || !utf8.Valid(data) {
			return nil, fmt.Errorf("help file exceeds 256 KiB or is not UTF-8: %s", path)
		}
		return data, nil
	}
	data, err := load(contribution.Entry)
	if err != nil {
		return err
	}
	var index helpIndex
	if err = decodeHelp(data, &index); err != nil {
		return fmt.Errorf("help index: %w", err)
	}
	if index.SchemaVersion != 1 || len(index.Entries) > 128 {
		return fmt.Errorf("unsupported help index or more than 128 entries")
	}
	declared := map[string]bool{}
	for _, cap := range item.Capabilities {
		declared[cap.ID] = true
	}
	for _, id := range item.CapabilityDependencies {
		declared[id] = true
	}
	seen := map[string]bool{}
	for _, entry := range index.Entries {
		if !helpID.MatchString(entry.ID) || seen[entry.ID] {
			return fmt.Errorf("invalid or duplicate help id: %s", entry.ID)
		}
		seen[entry.ID] = true
		if (entry.Kind != "task" && entry.Kind != "topic") || strings.TrimSpace(entry.Title) == "" || utf8.RuneCountInString(entry.Title) > 40 || utf8.RuneCountInString(entry.Summary) > 120 || len(entry.Keywords) > 32 || len(entry.Prerequisites) > 16 || len(entry.RequiredCapabilities) > 64 || utf8.RuneCountInString(entry.PromptTemplate) > 16000 {
			return fmt.Errorf("help entry violates v1 bounds: %s", entry.ID)
		}
		if _, err = load(entry.ContentPath); err != nil {
			return err
		}
		for _, id := range entry.RequiredCapabilities {
			if !declared[id] {
				return fmt.Errorf("help references undeclared capability: %s", id)
			}
		}
		args := entry.Arguments
		if len(args) == 0 {
			args = json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
		}
		properties, err := validateHelpArguments(args)
		if err != nil {
			return fmt.Errorf("help %s: %w", entry.ID, err)
		}
		if entry.Kind == "task" && (strings.TrimSpace(entry.PromptTemplate) == "" || strings.TrimSpace(entry.ExpectedOutput) == "") {
			return fmt.Errorf("help task requires a template and expected_output")
		}
		if entry.Kind == "topic" && (entry.PromptTemplate != "" || len(properties) > 0) {
			return fmt.Errorf("help topic cannot declare task arguments or template")
		}
		rest := entry.PromptTemplate
		for {
			start := strings.Index(rest, "{{")
			if start < 0 {
				if strings.Contains(rest, "}}") {
					return fmt.Errorf("unbalanced help template")
				}
				break
			}
			if strings.Contains(rest[:start], "}}") {
				return fmt.Errorf("unbalanced help template")
			}
			tail := rest[start+2:]
			end := strings.Index(tail, "}}")
			if end < 0 || !properties[tail[:end]] {
				return fmt.Errorf("unknown or malformed help template argument")
			}
			rest = tail[end+2:]
		}
	}
	return nil
}

func validateHelpArguments(data []byte) (map[string]bool, error) {
	var schema struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
		Additional *bool                      `json:"additionalProperties"`
	}
	if err := decodeHelp(data, &schema); err != nil {
		return nil, err
	}
	if schema.Type != "object" || schema.Properties == nil || len(schema.Properties) > 12 || schema.Additional == nil || *schema.Additional {
		return nil, fmt.Errorf("help arguments must be a closed object with at most 12 fields")
	}
	names := map[string]bool{}
	for name, data := range schema.Properties {
		var property struct {
			Type    string   `json:"type"`
			Title   string   `json:"title"`
			Format  *string  `json:"format"`
			Default *string  `json:"default"`
			Enum    []string `json:"enum"`
			Min     *uint    `json:"minLength"`
			Max     *uint    `json:"maxLength"`
			Pattern string   `json:"pattern"`
		}
		if err := decodeHelp(data, &property); err != nil {
			return nil, err
		}
		if !helpArgument.MatchString(name) || property.Type != "string" || utf8.RuneCountInString(property.Title) > 40 || (property.Format != nil && *property.Format != "date") || (property.Min != nil && property.Max != nil && *property.Min > *property.Max) || (property.Enum != nil && len(property.Enum) == 0) {
			return nil, fmt.Errorf("invalid help string argument: %s", name)
		}
		names[name] = true
	}
	required := map[string]bool{}
	for _, name := range schema.Required {
		if !names[name] || required[name] {
			return nil, fmt.Errorf("invalid required help argument: %s", name)
		}
		required[name] = true
	}
	return names, nil
}
