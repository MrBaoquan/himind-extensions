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

func (contribution *helpContribution) UnmarshalJSON(data []byte) error {
	type fields helpContribution
	var parsed fields
	if err := json.Unmarshal(data, &parsed); err != nil {
		return err
	}
	if parsed.SchemaVersion == 2 {
		if err := decodeHelp(data, &parsed); err != nil {
			return fmt.Errorf("help v2 source: %w", err)
		}
		if err := requireHelpJSONKeys(data, "schema_version", "entry"); err != nil {
			return fmt.Errorf("help v2 source: %w", err)
		}
		if !helpSourcePath.MatchString(parsed.Entry) || !helpPath(parsed.Entry) || runeLength(parsed.Entry) > 240 {
			return fmt.Errorf("help v2 source entry must be an ASCII package-relative path of at most 240 characters")
		}
	}
	*contribution = helpContribution(parsed)
	return nil
}

type helpIndex struct {
	SchemaVersion int         `json:"schema_version"`
	Entries       []helpEntry `json:"entries"`
}

type helpIndexV2 struct {
	SchemaVersion int           `json:"schema_version"`
	Entries       []helpEntryV2 `json:"entries"`
}

type helpEntryV2 struct {
	ID              string          `json:"id"`
	SubjectKind     string          `json:"subject_kind"`
	Kind            string          `json:"kind"`
	Title           string          `json:"title"`
	Question        string          `json:"question"`
	Scenario        string          `json:"scenario"`
	Summary         string          `json:"summary"`
	Keywords        []string        `json:"keywords"`
	ContentPath     string          `json:"content_path"`
	Action          string          `json:"action"`
	ArgumentsSchema json.RawMessage `json:"arguments_schema"`
	CapabilityRefs  []string        `json:"capability_refs"`
	Prerequisites   []string        `json:"prerequisites"`
	Limitations     []string        `json:"limitations"`
	ExpectedResult  string          `json:"expected_result"`
	PromptTemplate  string          `json:"prompt_template"`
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
var helpSourcePath = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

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
	switch contribution.SchemaVersion {
	case 1:
		return validateHelpV1(contribution, load, item)
	case 2:
		if !helpSourcePath.MatchString(contribution.Entry) || runeLength(contribution.Entry) > 240 {
			return fmt.Errorf("help v2 source entry violates path bounds")
		}
		declared := map[string]bool{}
		for _, capability := range item.Capabilities {
			declared[capability.ID] = true
		}
		for _, id := range item.CapabilityDependencies {
			declared[id] = true
		}
		return validateHelpV2(contribution, load, "plugin", declared)
	default:
		return fmt.Errorf("unsupported help schema_version: %d", contribution.SchemaVersion)
	}
}

func validateHelpV1(contribution *helpContribution, load func(string) ([]byte, error), item manifest) error {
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

func validateHelpV2(contribution *helpContribution, load func(string) ([]byte, error), subjectKind string, declared map[string]bool) error {
	data, err := load(contribution.Entry)
	if err != nil {
		return err
	}
	if err := requireHelpJSONKeys(data, "schema_version", "entries"); err != nil {
		return fmt.Errorf("help v2 index: %w", err)
	}
	var index helpIndexV2
	if err := decodeHelp(data, &index); err != nil {
		return fmt.Errorf("help v2 index: %w", err)
	}
	// The manifest pointer and the package-owned index are a versioned pair.
	if index.SchemaVersion != contribution.SchemaVersion || len(index.Entries) > 128 {
		return fmt.Errorf("help contribution schema_version %d must point to an index of the same version (max 128 entries)", contribution.SchemaVersion)
	}
	var rawIndex struct {
		SchemaVersion int               `json:"schema_version"`
		Entries       []json.RawMessage `json:"entries"`
	}
	if err := decodeHelp(data, &rawIndex); err != nil {
		return fmt.Errorf("help v2 index: %w", err)
	}
	if !jsonArrayField(data, "entries") {
		return fmt.Errorf("help v2 entries must be an array")
	}
	seen := map[string]bool{}
	for entryIndex, entry := range index.Entries {
		rawEntry := rawIndex.Entries[entryIndex]
		if err := requireHelpJSONKeys(rawEntry, "id", "subject_kind", "kind", "title", "question", "scenario", "summary", "content_path", "action", "capability_refs"); err != nil {
			return fmt.Errorf("help v2 entry %d: %w", entryIndex, err)
		}
		for _, field := range []string{"keywords", "capability_refs", "prerequisites", "limitations"} {
			if hasHelpJSONKey(rawEntry, field) && !jsonArrayField(rawEntry, field) {
				return fmt.Errorf("help v2 %s must be an array: %s", field, entry.ID)
			}
			if hasHelpJSONKey(rawEntry, field) {
				if err := validateHelpStringArray(rawEntry, field); err != nil {
					return err
				}
			}
		}
		if !helpID.MatchString(entry.ID) || seen[entry.ID] {
			return fmt.Errorf("invalid or duplicate help v2 local id: %s", entry.ID)
		}
		seen[entry.ID] = true
		if entry.SubjectKind != subjectKind {
			return fmt.Errorf("help v2 subject_kind must be %s: %s", subjectKind, entry.ID)
		}
		if !validHelpV2Entry(entry) {
			return fmt.Errorf("help v2 entry violates contract bounds: %s", entry.ID)
		}
		seenCapabilities := map[string]bool{}
		for _, id := range entry.CapabilityRefs {
			if !helpCapabilityRef.MatchString(id) || seenCapabilities[id] {
				return fmt.Errorf("invalid help v2 capability reference: %s", id)
			}
			seenCapabilities[id] = true
		}
		for _, line := range append(append([]string{}, entry.Prerequisites...), entry.Limitations...) {
			if runeLength(line) > 240 {
				return fmt.Errorf("help v2 prerequisite or limitation exceeds 240 characters: %s", entry.ID)
			}
		}
		if _, err := load(entry.ContentPath); err != nil {
			return fmt.Errorf("help v2 content %s: %w", entry.ID, err)
		}
		for _, id := range entry.CapabilityRefs {
			if !declared[id] {
				return fmt.Errorf("help v2 references undeclared capability: %s", id)
			}
		}
		var present map[string]json.RawMessage
		if err := json.Unmarshal(rawIndex.Entries[entryIndex], &present); err != nil {
			return fmt.Errorf("help v2 entry %s: %w", entry.ID, err)
		}
		properties := map[string]bool{}
		if len(entry.ArgumentsSchema) != 0 {
			var argumentErr error
			properties, argumentErr = validateHelpArgumentsV2(entry.ArgumentsSchema)
			if argumentErr != nil {
				return fmt.Errorf("help v2 %s: %w", entry.ID, argumentErr)
			}
		}
		switch {
		case entry.Kind == "topic" && entry.Action == "read":
			if _, exists := present["arguments_schema"]; exists {
				return fmt.Errorf("help v2 topic cannot declare task arguments or template: %s", entry.ID)
			}
			if _, exists := present["prompt_template"]; exists {
				return fmt.Errorf("help v2 topic cannot declare task arguments or template: %s", entry.ID)
			}
		case entry.Kind == "task" && entry.Action == "draft":
			if strings.TrimSpace(entry.PromptTemplate) == "" || strings.TrimSpace(entry.ExpectedResult) == "" || len(entry.ArgumentsSchema) == 0 {
				return fmt.Errorf("help v2 task requires a prompt template, arguments_schema, and expected_result: %s", entry.ID)
			}
			if err := validateHelpTemplate(entry.PromptTemplate, properties); err != nil {
				return fmt.Errorf("help v2 %s: %w", entry.ID, err)
			}
		default:
			return fmt.Errorf("help v2 action does not match topic/task kind: %s", entry.ID)
		}
	}
	return nil
}

var helpCapabilityRef = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,199}$`)

func requireHelpJSONKeys(data []byte, keys ...string) error {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return err
	}
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			return fmt.Errorf("required field %q is missing", key)
		}
	}
	for key, value := range object {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("field %q cannot be null", key)
		}
	}
	return nil
}

func validateHelpStringArray(data []byte, key string) error {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return err
	}
	var values []json.RawMessage
	if err := json.Unmarshal(object[key], &values); err != nil {
		return err
	}
	for _, raw := range values {
		var value string
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &value) != nil {
			return fmt.Errorf("help v2 %s must contain strings", key)
		}
	}
	return nil
}

func hasHelpJSONKey(data []byte, key string) bool {
	var object map[string]json.RawMessage
	if json.Unmarshal(data, &object) != nil {
		return false
	}
	_, ok := object[key]
	return ok
}

func jsonArrayField(data []byte, key string) bool {
	var object map[string]json.RawMessage
	if json.Unmarshal(data, &object) != nil {
		return false
	}
	value, ok := object[key]
	return ok && len(bytes.TrimSpace(value)) > 0 && bytes.TrimSpace(value)[0] == '['
}

func validHelpV2Entry(entry helpEntryV2) bool {
	return utf8.ValidString(entry.ID) &&
		runeLength(entry.Title) >= 1 && runeLength(entry.Title) <= 40 &&
		runeLength(entry.Question) >= 1 && runeLength(entry.Question) <= 160 &&
		runeLength(entry.Scenario) >= 1 && runeLength(entry.Scenario) <= 500 &&
		runeLength(entry.Summary) <= 120 && len(entry.Keywords) <= 32 &&
		len(entry.CapabilityRefs) <= 64 && len(entry.Prerequisites) <= 16 &&
		len(entry.Limitations) <= 16 && runeLength(entry.ExpectedResult) <= 500 &&
		runeLength(entry.PromptTemplate) <= 16000 && helpPath(entry.ContentPath)
}

func runeLength(value string) int { return utf8.RuneCountInString(value) }

func validateHelpArgumentsV2(data []byte) (map[string]bool, error) {
	if err := requireHelpJSONKeys(data, "type", "properties", "additionalProperties"); err != nil {
		return nil, err
	}
	var schema struct {
		Type                 string                     `json:"type"`
		Properties           map[string]json.RawMessage `json:"properties"`
		Required             []string                   `json:"required"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	if err := decodeHelp(data, &schema); err != nil {
		return nil, fmt.Errorf("invalid arguments_schema: %w", err)
	}
	if schema.Type != "object" || schema.Properties == nil || len(schema.Properties) > 12 || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		return nil, fmt.Errorf("arguments_schema must be a closed object with at most 12 properties")
	}
	names := map[string]bool{}
	for name, raw := range schema.Properties {
		if err := requireHelpJSONKeys(raw, "type"); err != nil {
			return nil, fmt.Errorf("argument %s: %w", name, err)
		}
		if !helpArgument.MatchString(name) {
			return nil, fmt.Errorf("invalid help argument name: %s", name)
		}
		var property struct {
			Type      string   `json:"type"`
			Title     string   `json:"title"`
			Format    *string  `json:"format"`
			Default   *string  `json:"default"`
			Enum      []string `json:"enum"`
			MinLength *uint    `json:"minLength"`
			MaxLength *uint    `json:"maxLength"`
			Pattern   *string  `json:"pattern"`
		}
		if err := decodeHelp(raw, &property); err != nil {
			return nil, fmt.Errorf("invalid argument %s: %w", name, err)
		}
		if property.Type != "string" || runeLength(property.Title) > 40 || (property.Format != nil && *property.Format != "date") || (property.MinLength != nil && property.MaxLength != nil && *property.MinLength > *property.MaxLength) {
			return nil, fmt.Errorf("unsupported string argument declaration: %s", name)
		}
		if property.Enum != nil {
			if err := validateHelpStringArray(raw, "enum"); err != nil {
				return nil, err
			}
			if len(property.Enum) == 0 {
				return nil, fmt.Errorf("argument enum cannot be empty: %s", name)
			}
			seen := map[string]bool{}
			for _, value := range property.Enum {
				if seen[value] {
					return nil, fmt.Errorf("argument enum contains duplicates: %s", name)
				}
				seen[value] = true
			}
		}
		if property.Pattern != nil {
			if _, err := regexp.Compile(*property.Pattern); err != nil {
				return nil, fmt.Errorf("invalid argument pattern %s: %w", name, err)
			}
		}
		names[name] = true
	}
	seenRequired := map[string]bool{}
	for _, name := range schema.Required {
		if !names[name] || seenRequired[name] {
			return nil, fmt.Errorf("invalid or duplicate required help argument: %s", name)
		}
		seenRequired[name] = true
	}
	return names, nil
}

func validateHelpTemplate(template string, properties map[string]bool) error {
	rest := template
	for {
		start := strings.Index(rest, "{{")
		if start < 0 {
			if strings.Contains(rest, "}}") {
				return fmt.Errorf("unbalanced help template")
			}
			return nil
		}
		if strings.Contains(rest[:start], "}}") {
			return fmt.Errorf("unbalanced help template")
		}
		tail := rest[start+2:]
		end := strings.Index(tail, "}}")
		if end < 0 || !helpArgument.MatchString(tail[:end]) || !properties[tail[:end]] {
			return fmt.Errorf("help template references an unknown or invalid argument")
		}
		rest = tail[end+2:]
	}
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
