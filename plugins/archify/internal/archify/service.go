package archify

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"himind-plugin/archify/internal/himindjsonrpc"
	"himind-plugin/archify/internal/runtime"
)

// Service owns the plugin runtime and workspace for one JSON-RPC session.
type Service struct {
	PluginRoot       string
	WorkspaceRoot    string
	WorkspaceFromEnv bool
	DataRoot         string
	Bundle           *runtime.Bundle
}

// NewService discovers the plugin root, workspace and runtime cache.
func NewService() (*Service, error) {
	pluginRoot, err := resolvePluginRoot()
	if err != nil {
		return nil, err
	}
	workspaceRoot, workspaceFromEnv, err := resolveWorkspaceRoot()
	if err != nil {
		return nil, err
	}
	dataRoot, err := resolveDataRoot()
	if err != nil {
		return nil, err
	}
	bundle, err := runtime.NewBundle(pluginRoot, dataRoot)
	if err != nil {
		return nil, err
	}
	return &Service{
		PluginRoot:       pluginRoot,
		WorkspaceRoot:    workspaceRoot,
		WorkspaceFromEnv: workspaceFromEnv,
		DataRoot:         dataRoot,
		Bundle:           bundle,
	}, nil
}

// setWorkspace applies an explicit workspace_root. When the plugin runs under
// the Agent the process cwd is the plugin package, so cwd is never accepted as
// an implicit workspace.
func (s *Service) setWorkspace(input string) error {
	if strings.TrimSpace(input) == "" {
		if s.WorkspaceFromEnv {
			return nil
		}
		return errors.New("workspace_root is required; pass the current workspace directory")
	}
	absolute, err := filepath.Abs(input)
	if err != nil {
		return err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return fmt.Errorf("workspace_root does not exist: %w", err)
	}
	if !info.IsDir() {
		return errors.New("workspace_root must be a directory")
	}
	s.WorkspaceRoot = absolute
	return nil
}

// workspaceForStatus returns the workspace used in diagnostics, or an empty
// string when the caller has not supplied one.
func (s *Service) workspaceForStatus(input string) string {
	if strings.TrimSpace(input) != "" {
		if absolute, err := filepath.Abs(input); err == nil {
			if info, statErr := os.Stat(absolute); statErr == nil && info.IsDir() {
				return absolute
			}
		}
	}
	if s.WorkspaceFromEnv {
		return s.WorkspaceRoot
	}
	return ""
}

// Handle routes one capability invocation.
func (s *Service) Handle(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	switch request.Method {
	case "archify.runtime.status":
		return s.runtimeStatus(request)
	case "archify.catalog.list":
		return CatalogFor(s.Bundle), nil
	case "archify.spec.get":
		return s.specGet(request)
	case "archify.diagram.validate":
		return s.diagramValidate(request)
	case "archify.diagram.render":
		return s.diagramRender(request)
	case "archify.diagram.export":
		return s.diagramExport(request)
	case "archify.analysis.prepare":
		return s.analysisPrepare(request)
	case "archify.artifact.list":
		return s.artifactList(request)
	case "archify.artifact.check":
		return s.artifactCheck(request)
	case "archify.library.list":
		return s.libraryList(request)
	case "archify.library.open":
		return s.libraryOpen(request)
	case "archify.library.remove":
		return s.libraryRemove(request)
	case "archify.library.reindex":
		return s.libraryReindex(request)
	case "archify.library.sources":
		return s.librarySources(request)
	case "archify.library.sources.update":
		return s.librarySourcesUpdate(request)
	default:
		return nil, &himindjsonrpc.Error{Code: -32601, Message: "unknown capability: " + request.Method}
	}
}

func (s *Service) runtimeStatus(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		WorkspaceRoot string `json:"workspace_root"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	workspace := s.workspaceForStatus(input.WorkspaceRoot)
	status := s.Bundle.CollectStatus(workspace)
	if workspace == "" {
		status.Warnings = append(status.Warnings, "workspace_root was not provided; artifact operations will ask for it.")
		status.NextSteps = append(status.NextSteps, "Pass workspace_root (the current project directory) when invoking workspace-scoped capabilities.")
	}
	return map[string]any{
		"ok":            status.OK,
		"status":        status.Status,
		"runtime":       status,
		"capabilities":  []string{"archify.runtime.status", "archify.catalog.list", "archify.spec.get", "archify.diagram.validate", "archify.diagram.render", "archify.diagram.export", "archify.analysis.prepare", "archify.artifact.list", "archify.artifact.check", "archify.library.list", "archify.library.open", "archify.library.remove", "archify.library.reindex", "archify.library.sources", "archify.library.sources.update"},
		"workspace":     workspace,
		"runtime_ready": status.Tools["node"].Available,
	}, nil
}

func (s *Service) specGet(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		Type      string `json:"type"`
		Section   string `json:"section"`
		Reference string `json:"reference"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if strings.TrimSpace(input.Type) == "" {
		return nil, &himindjsonrpc.Error{Code: -32602, Message: "type is required"}
	}
	if err := s.Bundle.Ensure(); err != nil {
		return blocked("Archify runtime is not ready", s.Bundle.CollectStatus(s.WorkspaceRoot), err), nil
	}
	result, err := SpecFor(s.Bundle, input.Type, input.Section, input.Reference)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	return result, nil
}

func (s *Service) artifactList(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		WorkspaceRoot string `json:"workspace_root"`
		Family        string `json:"family"`
		Limit         int    `json:"limit"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if err := s.setWorkspace(input.WorkspaceRoot); err != nil {
		return failure(err.Error(), []string{"Pass workspace_root as the current project directory."}), nil
	}
	workspace := s.WorkspaceRoot
	items, err := ListArtifacts(workspace, input.Family, input.Limit)
	if err != nil {
		return failure("list artifacts: "+err.Error(), nil), nil
	}
	return map[string]any{
		"ok":        true,
		"count":     len(items),
		"workspace": workspace,
		"items":     items,
	}, nil
}

func (s *Service) artifactCheck(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		ArtifactPath  string `json:"artifact_path"`
		BrowserCheck  bool   `json:"browser_check"`
		WorkspaceRoot string `json:"workspace_root"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if err := s.setWorkspace(input.WorkspaceRoot); err != nil {
		return failure(err.Error(), []string{"Pass workspace_root as the current project directory."}), nil
	}
	target, err := ResolveWorkspacePath(s.WorkspaceRoot, input.ArtifactPath, true)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	if strings.ToLower(filepath.Ext(target)) != ".html" {
		return failure("artifact_path must point to an HTML file", nil), nil
	}
	runner, status, err := s.prepare(false)
	if err != nil {
		return blocked(err.Error(), status, err), nil
	}
	result := runner.Run(90*time.Second, "check", target, "--json", "--require-provenance")
	receipt, parseErr := ParseObject(result.Stdout)
	if parseErr != nil {
		return runFailure(result, parseErr), nil
	}
	gates := Gates(receipt)
	response := map[string]any{
		"ok":          boolValue(receipt, "ok"),
		"gates":       gates,
		"diagnostics": NormalizeDiagnostics(receipt),
		"artifact":    target,
		"duration_ms": result.Duration.Milliseconds(),
	}
	if input.BrowserCheck {
		if !status.Tools["browser"].Available {
			gates["browser-check"] = "skipped"
			response["next_steps"] = []string{"Install Chrome/Chromium/Edge or set ARCHIFY_CHROME to run browser checks."}
		} else {
			dir := filepath.Join(filepath.Dir(target), "check-"+time.Now().Format("20060102-150405"))
			browser := runner.Run(120*time.Second, "browser-check", target, "--json", "--require-provenance", "--out-dir", dir)
			browserReceipt, browserErr := ParseObject(browser.Stdout)
			if browserErr != nil {
				gates["browser-check"] = "fail"
				response["browser_error"] = browserErr.Error()
			} else {
				if boolValue(browserReceipt, "ok") {
					gates["browser-check"] = "pass"
				} else {
					gates["browser-check"] = "fail"
				}
				response["browser_diagnostics"] = NormalizeDiagnostics(browserReceipt)
			}
		}
	}
	response["gates"] = gates
	return response, nil
}

func (s *Service) prepare(browserRequired bool) (Runner, runtime.Status, error) {
	status := s.Bundle.CollectStatus(s.WorkspaceRoot)
	if !status.Tools["node"].Available {
		return Runner{}, status, errors.New("Node.js is not available")
	}
	if browserRequired && !status.Tools["browser"].Available {
		return Runner{}, status, errors.New("a Chrome/Chromium/Edge browser is required for this capability")
	}
	if err := s.Bundle.Ensure(); err != nil {
		return Runner{}, status, err
	}
	runner := Runner{
		NodePath:      status.Tools["node"].Path,
		ScriptPath:    filepath.Join(s.Bundle.VersionDir, "bin", "archify.mjs"),
		WorkspaceRoot: s.WorkspaceRoot,
	}
	if status.Tools["browser"].Available {
		runner.BrowserPath = status.Tools["browser"].Path
	}
	return runner, status, nil
}

func (s *Service) resolveRepoRoot(input string) (string, error) {
	if strings.TrimSpace(input) == "" || input == "." {
		return s.WorkspaceRoot, nil
	}
	return ResolveWorkspaceDir(s.WorkspaceRoot, input)
}

func failure(message string, nextSteps []string) map[string]any {
	result := map[string]any{
		"ok":     false,
		"status": "error",
		"error":  message,
	}
	if len(nextSteps) > 0 {
		result["next_steps"] = nextSteps
	}
	return result
}

func blocked(message string, status runtime.Status, err error) map[string]any {
	result := map[string]any{
		"ok":      false,
		"status":  "blocked",
		"error":   message,
		"runtime": status,
	}
	if err != nil {
		result["detail"] = err.Error()
	}
	if len(status.NextSteps) > 0 {
		result["next_steps"] = status.NextSteps
	}
	return result
}

func runFailure(result RunResult, parseErr error) map[string]any {
	message := "Archify CLI failed"
	if result.Err != nil {
		message = result.Err.Error()
	} else if parseErr != nil {
		message = parseErr.Error()
	}
	detail := strings.TrimSpace(result.Stderr)
	if detail == "" {
		detail = strings.TrimSpace(result.Stdout)
	}
	response := map[string]any{
		"ok":          false,
		"status":      "error",
		"error":       message,
		"exit_code":   result.ExitCode,
		"stderr":      truncate(detail, 4000),
		"duration_ms": result.Duration.Milliseconds(),
	}
	if parseErr != nil {
		response["parse_error"] = parseErr.Error()
	}
	if result.Err != nil {
		response["detail"] = result.Err.Error()
		if strings.Contains(strings.ToLower(result.Err.Error()), "timed out") {
			response["timed_out"] = true
			response["next_steps"] = []string{
				"Reduce the analysis scope or retry with a shorter path.",
				"Rust analysis compiles Archify's helper on first use; pre-warm it or allow a longer timeout.",
			}
		}
	}
	return response
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "… (truncated)"
}

func resolvePluginRoot() (string, error) {
	if value := strings.TrimSpace(os.Getenv("ARCHIFY_PLUGIN_ROOT")); value != "" {
		return filepath.Abs(value)
	}
	if executable, err := os.Executable(); err == nil {
		dir := filepath.Dir(executable)
		for _, candidate := range []string{dir, filepath.Dir(dir)} {
			if _, statErr := os.Stat(filepath.Join(candidate, "runtime", "manifest.json")); statErr == nil {
				return candidate, nil
			}
		}
	}
	if working, err := os.Getwd(); err == nil {
		for _, candidate := range []string{working, filepath.Dir(working)} {
			if _, statErr := os.Stat(filepath.Join(candidate, "runtime", "manifest.json")); statErr == nil {
				return candidate, nil
			}
		}
	}
	return "", errors.New("cannot locate the Archify plugin root; set ARCHIFY_PLUGIN_ROOT")
}

func resolveWorkspaceRoot() (string, bool, error) {
	for _, key := range []string{"ARCHIFY_WORKSPACE_ROOT", "HIMIND_WORKSPACE_ROOT"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			absolute, err := filepath.Abs(value)
			return absolute, true, err
		}
	}
	working, err := os.Getwd()
	return working, false, err
}

func resolveDataRoot() (string, error) {
	if value := strings.TrimSpace(os.Getenv("HIMIND_PLUGIN_DATA_ROOT")); value != "" {
		return filepath.Join(value, "archify"), nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache: %w", err)
	}
	return filepath.Join(cache, "himind-archify"), nil
}
