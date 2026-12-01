package archify

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Diagnostic is the bounded, agent-facing form of one Archify diagnostic.
type Diagnostic struct {
	Code           string   `json:"code,omitempty"`
	Severity       string   `json:"severity,omitempty"`
	Message        string   `json:"message"`
	Where          string   `json:"where,omitempty"`
	SupportedFixes []string `json:"supported_fixes,omitempty"`
}

// ParseObject extracts one JSON object from CLI output that may also contain
// warnings. Archify always writes receipts to stdout; stderr carries warnings.
func ParseObject(output string) (map[string]any, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil, fmt.Errorf("command produced no JSON output")
	}
	var direct map[string]any
	if err := json.Unmarshal([]byte(trimmed), &direct); err == nil {
		return direct, nil
	}
	start := strings.IndexByte(trimmed, '{')
	if start < 0 {
		return nil, fmt.Errorf("command output did not contain a JSON object")
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed[start:]))
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("parse JSON receipt: %w", err)
	}
	return value, nil
}

func stringValue(object map[string]any, key string) string {
	if object == nil {
		return ""
	}
	if value, ok := object[key].(string); ok {
		return value
	}
	return ""
}

func boolValue(object map[string]any, key string) bool {
	if object == nil {
		return false
	}
	if value, ok := object[key].(bool); ok {
		return value
	}
	return false
}

func mapValue(object map[string]any, key string) map[string]any {
	if object == nil {
		return nil
	}
	if value, ok := object[key].(map[string]any); ok {
		return value
	}
	return nil
}

func sliceValue(object map[string]any, key string) []any {
	if object == nil {
		return nil
	}
	if value, ok := object[key].([]any); ok {
		return value
	}
	return nil
}

func stringSliceValue(object map[string]any, key string) []string {
	items := sliceValue(object, key)
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			result = append(result, text)
		}
	}
	return result
}

// NormalizeDiagnostics extracts at most 20 diagnostics from a receipt.
func NormalizeDiagnostics(object map[string]any) []Diagnostic {
	items := sliceValue(object, "diagnostics")
	result := make([]Diagnostic, 0, len(items))
	for _, item := range items {
		value, ok := item.(map[string]any)
		if !ok {
			continue
		}
		diagnostic := Diagnostic{
			Code:           stringValue(value, "code"),
			Severity:       stringValue(value, "severity"),
			Message:        stringValue(value, "message"),
			SupportedFixes: stringSliceValue(value, "supportedFixes"),
		}
		if subject := mapValue(value, "subject"); subject != nil {
			diagnostic.Where = describeSubject(subject)
		}
		if diagnostic.Message == "" {
			diagnostic.Message = diagnostic.Code
		}
		result = append(result, diagnostic)
		if len(result) >= 20 {
			break
		}
	}
	return result
}

func describeSubject(subject map[string]any) string {
	keys := []string{"file", "path", "module", "component", "relationship", "nodeId", "edgeId", "check"}
	parts := make([]string, 0, 3)
	for _, key := range keys {
		value := stringValue(subject, key)
		if value == "" {
			continue
		}
		if number, ok := subject["line"].(float64); ok && key == "file" {
			value = fmt.Sprintf("%s:%d", value, int(number))
		}
		parts = append(parts, value)
	}
	return strings.Join(parts, " · ")
}

// Gates returns a normalized gate map. Missing gates are not invented.
func Gates(object map[string]any) map[string]string {
	gates := map[string]string{}
	if raw := mapValue(object, "gates"); raw != nil {
		for key, value := range raw {
			if text, ok := value.(string); ok {
				gates[key] = text
			}
		}
	}
	if len(gates) == 0 {
		if boolValue(object, "ok") {
			gates["command"] = "pass"
		} else if _, ok := object["ok"]; ok {
			gates["command"] = "fail"
		}
	}
	return gates
}

// VisualReview returns the receipt's visual review status.
func VisualReview(object map[string]any) string {
	value := stringValue(object, "visualReview")
	if value == "" {
		if browser := mapValue(object, "browserCheck"); browser != nil {
			if boolValue(browser, "requested") {
				return "not-requested"
			}
		}
	}
	return value
}

func allGatesPass(gates map[string]string) bool {
	if len(gates) == 0 {
		return false
	}
	for _, value := range gates {
		if value != "pass" {
			return false
		}
	}
	return true
}
