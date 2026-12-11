package archify

import (
	"strings"

	"himind-plugin/archify/internal/himindjsonrpc"
)

// LibrarySummary is computed from every record, before list filters.
type LibrarySummary struct {
	Total         int            `json:"total"`
	Projects      int            `json:"projects"`
	Pass          int            `json:"pass"`
	Attention     int            `json:"attention"`
	Missing       int            `json:"missing"`
	Unverified    int            `json:"unverified"`
	Families      map[string]int `json:"families"`
	LastIndexedAt string         `json:"last_indexed_at"`
}

func summarizeLibrary(items []LibraryItem) LibrarySummary {
	summary := LibrarySummary{Families: map[string]int{}}
	projects := map[string]bool{}
	for _, item := range items {
		summary.Total++
		projects[item.Project.ID] = true
		summary.Families[item.Family]++
		if item.IndexedAt > summary.LastIndexedAt {
			summary.LastIndexedAt = item.IndexedAt
		}
		switch libraryGateState(item) {
		case "pass":
			summary.Pass++
		case "attention":
			summary.Attention++
		case "missing":
			summary.Missing++
		default:
			summary.Unverified++
		}
	}
	summary.Projects = len(projects)
	return summary
}

func libraryGateState(item LibraryItem) string {
	if item.Missing {
		return "missing"
	}
	if len(item.Gates) == 0 {
		return "unverified"
	}
	if allGatesPass(item.Gates) {
		return "pass"
	}
	return "attention"
}

func (s *Service) libraryList(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		ProjectID      string `json:"project_id"`
		Family         string `json:"family"`
		Type           string `json:"type"`
		Query          string `json:"query"`
		Gate           string `json:"gate"`
		IncludeMissing *bool  `json:"include_missing"`
		Limit          int    `json:"limit"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	items, err := ListLibraryRecords(s.DataRoot)
	if err != nil {
		return failure("read library: "+err.Error(), nil), nil
	}
	includeMissing := true
	if input.IncludeMissing != nil {
		includeMissing = *input.IncludeMissing
	}
	query := strings.ToLower(strings.TrimSpace(input.Query))
	filtered := make([]LibraryItem, 0, len(items))
	for _, item := range items {
		if item.Missing && !includeMissing {
			continue
		}
		if input.ProjectID != "" && item.Project.ID != input.ProjectID {
			continue
		}
		if input.Family != "" && item.Family != input.Family {
			continue
		}
		if input.Type != "" && item.Type != input.Type {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(strings.Join([]string{item.Title, item.Project.Name, item.Type, item.ArtifactID}, " "))
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		if !matchesGate(item, input.Gate) {
			continue
		}
		filtered = append(filtered, item)
	}
	limit := input.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return map[string]any{
		"ok":          true,
		"count":       len(filtered),
		"total":       len(items),
		"items":       filtered,
		"summary":     summarizeLibrary(items),
		"sources":     ReadLibrarySources(s.DataRoot),
		"library_dir": LibraryDir(s.DataRoot),
	}, nil
}

func (s *Service) librarySources(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	return map[string]any{
		"ok":    true,
		"roots": ReadLibrarySources(s.DataRoot),
	}, nil
}

func (s *Service) librarySourcesUpdate(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		Action string   `json:"action"`
		Roots  []string `json:"roots"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	action := strings.ToLower(strings.TrimSpace(input.Action))
	current := ReadLibrarySources(s.DataRoot)
	switch action {
	case "add":
		current = append(current, input.Roots...)
	case "remove":
		remove := map[string]bool{}
		for _, root := range normalizeRoots(input.Roots) {
			remove[strings.ToLower(root)] = true
		}
		filtered := make([]string, 0, len(current))
		for _, root := range current {
			if !remove[strings.ToLower(root)] {
				filtered = append(filtered, root)
			}
		}
		current = filtered
	case "replace":
		current = input.Roots
	default:
		return failure("action must be add, remove or replace", nil), nil
	}
	if err := WriteLibrarySources(s.DataRoot, current); err != nil {
		return failure("save library sources: "+err.Error(), nil), nil
	}
	return map[string]any{
		"ok":    true,
		"roots": ReadLibrarySources(s.DataRoot),
	}, nil
}

func matchesGate(item LibraryItem, gate string) bool {
	gate = strings.ToLower(strings.TrimSpace(gate))
	switch gate {
	case "", "any":
		return true
	case "missing":
		return item.Missing
	case "pass":
		return !item.Missing && len(item.Gates) > 0 && allGatesPass(item.Gates)
	case "attention", "fail", "failed":
		return !item.Missing && len(item.Gates) > 0 && !allGatesPass(item.Gates)
	default:
		return true
	}
}

func (s *Service) libraryOpen(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		RecordKey string `json:"record_key"`
		Action    string `json:"action"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if strings.TrimSpace(input.RecordKey) == "" {
		return nil, &himindjsonrpc.Error{Code: -32602, Message: "record_key is required"}
	}
	record, _, ok := FindLibraryRecord(s.DataRoot, input.RecordKey)
	if !ok {
		return failure("library record was not found: "+input.RecordKey, nil), nil
	}
	if err := OpenLibraryArtifact(record, input.Action); err != nil {
		return failure("open artifact: "+err.Error(), nil), nil
	}
	return map[string]any{
		"ok":         true,
		"record_key": input.RecordKey,
		"action":     input.Action,
		"path":       record.Primary.Path,
	}, nil
}

func (s *Service) libraryRemove(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		RecordKey string `json:"record_key"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if strings.TrimSpace(input.RecordKey) == "" {
		return nil, &himindjsonrpc.Error{Code: -32602, Message: "record_key is required"}
	}
	removed, err := RemoveLibraryRecord(s.DataRoot, input.RecordKey)
	if err != nil {
		return failure("remove library record: "+err.Error(), nil), nil
	}
	return map[string]any{
		"ok":         true,
		"removed":    removed,
		"record_key": input.RecordKey,
		"note":       "artifact files are left in place",
	}, nil
}

func (s *Service) libraryReindex(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		Roots         []string `json:"roots"`
		WorkspaceRoot string   `json:"workspace_root"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if strings.TrimSpace(input.WorkspaceRoot) != "" {
		if err := s.setWorkspace(input.WorkspaceRoot); err != nil {
			return failure(err.Error(), []string{"Pass workspace_root as the current project directory."}), nil
		}
	}
	fallback := ""
	if s.WorkspaceFromEnv || strings.TrimSpace(input.WorkspaceRoot) != "" {
		fallback = s.WorkspaceRoot
	}
	result, err := ReindexRoots(s.DataRoot, input.Roots, fallback)
	if err != nil {
		return failure("reindex library: "+err.Error(), nil), nil
	}
	return map[string]any{
		"ok":      true,
		"result":  result,
		"sources": ReadLibrarySources(s.DataRoot),
	}, nil
}
