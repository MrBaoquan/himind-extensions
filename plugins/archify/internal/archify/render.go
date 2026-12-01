package archify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"himind-plugin/archify/internal/himindjsonrpc"
)

func (s *Service) diagramValidate(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		Type          string `json:"type"`
		CandidatePath string `json:"candidate_path"`
		RepoRoot      string `json:"repo_root"`
		Quality       string `json:"quality"`
		WorkspaceRoot string `json:"workspace_root"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if err := s.setWorkspace(input.WorkspaceRoot); err != nil {
		return failure(err.Error(), []string{"Pass workspace_root as the current project directory."}), nil
	}
	entry, ok := findType(input.Type)
	if !ok || entry.Family != "diagram" {
		return failure("unsupported diagram type: "+input.Type, []string{"Call archify.catalog.list to see the supported types."}), nil
	}
	candidate, err := ResolveWorkspacePath(s.WorkspaceRoot, input.CandidatePath, true)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	repo, err := s.resolveRepoRoot(input.RepoRoot)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	runner, status, err := s.prepare(false)
	if err != nil {
		return blocked(err.Error(), status, err), nil
	}
	args := []string{"validate", entry.ID, candidate, "--json"}
	if input.Quality != "" {
		args = append(args, "--quality", input.Quality)
	}
	if strings.TrimSpace(input.RepoRoot) != "" {
		args = append(args, "--repo-root", repo)
	}
	run := runner.Run(90*time.Second, args...)
	receipt, parseErr := ParseObject(run.Stdout)
	if parseErr != nil {
		return runFailure(run, parseErr), nil
	}
	return map[string]any{
		"ok":          boolValue(receipt, "ok"),
		"status":      stringValue(receipt, "status"),
		"diagnostics": NormalizeDiagnostics(receipt),
		"next_action": receipt["nextAction"],
		"duration_ms": run.Duration.Milliseconds(),
	}, nil
}

func (s *Service) diagramRender(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		Type          string `json:"type"`
		CandidatePath string `json:"candidate_path"`
		OutputPath    string `json:"output_path"`
		RepoRoot      string `json:"repo_root"`
		Quality       string `json:"quality"`
		BrowserCheck  string `json:"browser_check"`
		ProjectID     string `json:"project_id"`
		ProjectName   string `json:"project_name"`
		WorkspaceRoot string `json:"workspace_root"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if err := s.setWorkspace(input.WorkspaceRoot); err != nil {
		return failure(err.Error(), []string{"Pass workspace_root as the current project directory."}), nil
	}
	entry, ok := findType(input.Type)
	if !ok || entry.Family != "diagram" {
		return failure("unsupported diagram type: "+input.Type, []string{"Call archify.catalog.list to see the supported types."}), nil
	}
	candidate, err := ResolveWorkspacePath(s.WorkspaceRoot, input.CandidatePath, true)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	if strings.ToLower(filepath.Ext(input.OutputPath)) != ".html" {
		return failure("output_path must end with .html", nil), nil
	}
	output, err := RequireArtifactPath(s.WorkspaceRoot, input.OutputPath)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	repo, err := s.resolveRepoRoot(input.RepoRoot)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	runner, status, err := s.prepare(false)
	if err != nil {
		return blocked(err.Error(), status, err), nil
	}

	quality := strings.TrimSpace(input.Quality)
	if quality == "" {
		quality = "showcase"
	}
	browserMode := strings.TrimSpace(input.BrowserCheck)
	if browserMode == "" {
		browserMode = "auto"
	}
	if browserMode != "auto" && browserMode != "on" && browserMode != "off" {
		return failure("browser_check must be auto, on or off", nil), nil
	}
	useBrowser := status.Tools["browser"].Available && browserMode != "off"
	if browserMode == "on" && !status.Tools["browser"].Available {
		return blocked("browser_check=on requires Chrome/Chromium/Edge", status, nil), nil
	}

	started := time.Now()
	artifact := Artifact{
		SchemaVersion: 1,
		Family:        "diagram",
		Type:          entry.ID,
		Title:         candidateTitle(candidate),
		Workspace:     s.WorkspaceRoot,
		CreatedAt:     time.Now().Format(time.RFC3339),
		Folder:        filepath.Dir(output),
		Project:       projectPointer(s.WorkspaceRoot, input.ProjectID, input.ProjectName),
	}
	artifact.ID = filepath.Base(artifact.Folder)

	if useBrowser {
		args := []string{"finalize", entry.ID, candidate, output, "--json", "--no-update-notice", "--quality", quality}
		if strings.TrimSpace(input.RepoRoot) != "" {
			args = append(args, "--repo-root", repo)
		}
		run := runner.Run(180*time.Second, args...)
		receipt, parseErr := ParseObject(run.Stdout)
		if parseErr != nil {
			return runFailure(run, parseErr), nil
		}
		gates := Gates(receipt)
		if !boolValue(receipt, "ok") {
			return map[string]any{
				"ok":          false,
				"status":      "error",
				"error":       "render gates did not pass",
				"gates":       gates,
				"diagnostics": NormalizeDiagnostics(receipt),
				"duration_ms": run.Duration.Milliseconds(),
				"mode":        "finalize",
			}, nil
		}
		artifact.Gates = gates
		artifact.VisualReview = VisualReview(receipt)
		if evidence := mapValue(receipt, "evidence"); evidence != nil {
			artifact.AddSidecar(s.WorkspaceRoot, "receipt", stringValue(evidence, "receipt"))
			artifact.AddSidecar(s.WorkspaceRoot, "summary-receipt", stringValue(evidence, "summaryReceipt"))
			artifact.AddSidecar(s.WorkspaceRoot, "browser-check", stringValue(evidence, "browserCheckReceipt"))
		}
	} else {
		deliverArgs := []string{"deliver", entry.ID, candidate, output, "--json", "--no-update-notice", "--quality", quality}
		if strings.TrimSpace(input.RepoRoot) != "" {
			deliverArgs = append(deliverArgs, "--repo-root", repo)
		}
		deliverRun := runner.Run(120*time.Second, deliverArgs...)
		deliverReceipt, parseErr := ParseObject(deliverRun.Stdout)
		if parseErr != nil {
			return runFailure(deliverRun, parseErr), nil
		}
		if !boolValue(deliverReceipt, "ok") {
			return map[string]any{
				"ok":          false,
				"status":      "error",
				"error":       "deliver did not pass",
				"gates":       Gates(deliverReceipt),
				"diagnostics": NormalizeDiagnostics(deliverReceipt),
				"duration_ms": deliverRun.Duration.Milliseconds(),
				"mode":        "deliver",
			}, nil
		}
		checkRun := runner.Run(90*time.Second, "check", output, "--json", "--require-provenance")
		checkReceipt, checkErr := ParseObject(checkRun.Stdout)
		if checkErr != nil {
			return runFailure(checkRun, checkErr), nil
		}
		gates := map[string]string{
			"validate":      "pass",
			"deliver":       "pass",
			"check":         gateValue(boolValue(checkReceipt, "ok")),
			"browser-check": "skipped",
		}
		if validation := mapValue(deliverReceipt, "validation"); validation != nil {
			if errorsCount, ok := validation["errors"].(float64); ok && errorsCount > 0 {
				gates["validate"] = "fail"
			}
		}
		if gates["check"] != "pass" {
			return map[string]any{
				"ok":          false,
				"status":      "error",
				"error":       "artifact check did not pass",
				"gates":       gates,
				"diagnostics": NormalizeDiagnostics(checkReceipt),
				"duration_ms": checkRun.Duration.Milliseconds(),
				"mode":        "deliver",
			}, nil
		}
		artifact.Gates = gates
		artifact.VisualReview = "skipped"
		deliverSidecar := filepath.Join(artifact.Folder, "deliver.json")
		checkSidecar := filepath.Join(artifact.Folder, "check.json")
		_ = writeJSON(deliverSidecar, deliverReceipt)
		_ = writeJSON(checkSidecar, checkReceipt)
		artifact.AddSidecar(s.WorkspaceRoot, "deliver-receipt", deliverSidecar)
		artifact.AddSidecar(s.WorkspaceRoot, "check-receipt", checkSidecar)
	}

	primary, err := fileRef(s.WorkspaceRoot, "primary", output)
	if err != nil {
		return failure("artifact output is missing: "+err.Error(), nil), nil
	}
	artifact.Primary = primary
	artifact.Candidate, artifact.Commit, artifact.Counts = candidateMetadata(s.WorkspaceRoot, candidate)
	if err := Register(artifact); err != nil {
		return failure("register artifact: "+err.Error(), nil), nil
	}
	response := map[string]any{
		"ok":          true,
		"status":      "completed",
		"artifact":    artifact,
		"gates":       artifact.Gates,
		"diagnostics": []Diagnostic{},
		"duration_ms": time.Since(started).Milliseconds(),
		"mode":        chooseMode(useBrowser),
		"workspace":   s.WorkspaceRoot,
	}
	if err := AppendLibraryRecord(s.DataRoot, artifact); err != nil {
		response["library_warning"] = err.Error()
	} else {
		response["library_indexed"] = true
	}
	return response, nil
}

func (s *Service) diagramExport(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		Type          string `json:"type"`
		CandidatePath string `json:"candidate_path"`
		OutputPath    string `json:"output_path"`
		Theme         string `json:"theme"`
		RepoRoot      string `json:"repo_root"`
		Quality       string `json:"quality"`
		ProjectID     string `json:"project_id"`
		ProjectName   string `json:"project_name"`
		WorkspaceRoot string `json:"workspace_root"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if err := s.setWorkspace(input.WorkspaceRoot); err != nil {
		return failure(err.Error(), []string{"Pass workspace_root as the current project directory."}), nil
	}
	entry, ok := findType(input.Type)
	if !ok || entry.Family != "diagram" {
		return failure("unsupported diagram type: "+input.Type, nil), nil
	}
	candidate, err := ResolveWorkspacePath(s.WorkspaceRoot, input.CandidatePath, true)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	output, err := ResolveWorkspaceOutput(s.WorkspaceRoot, input.OutputPath)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	repo, err := s.resolveRepoRoot(input.RepoRoot)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	runner, status, err := s.prepare(true)
	if err != nil {
		return blocked(err.Error(), status, err), nil
	}
	theme := strings.TrimSpace(input.Theme)
	if theme == "" {
		theme = "both"
	}
	if theme != "both" && theme != "light" && theme != "dark" {
		return failure("theme must be both, light or dark", nil), nil
	}
	quality := strings.TrimSpace(input.Quality)
	if quality == "" {
		quality = "showcase"
	}
	args := []string{"export-svg", entry.ID, candidate, output, "--theme", theme, "--json", "--quality", quality}
	if strings.TrimSpace(input.RepoRoot) != "" {
		args = append(args, "--repo-root", repo)
	}
	run := runner.Run(120*time.Second, args...)
	receipt, parseErr := ParseObject(run.Stdout)
	if parseErr != nil {
		return runFailure(run, parseErr), nil
	}
	if !boolValue(receipt, "ok") {
		return map[string]any{
			"ok":          false,
			"status":      "error",
			"error":       "SVG export did not pass",
			"diagnostics": NormalizeDiagnostics(receipt),
			"duration_ms": run.Duration.Milliseconds(),
		}, nil
	}
	files := exportedFiles(output, theme)
	if len(files) == 0 {
		return failure("SVG export reported success but produced no SVG file", nil), nil
	}
	folder := filepath.Dir(files[0])
	relative, _ := filepath.Rel(s.WorkspaceRoot, folder)
	if !strings.HasPrefix(filepath.ToSlash(relative), ".archify/") {
		folder = filepath.Join(s.WorkspaceRoot, ".archify", "export-"+time.Now().Format("20060102-150405"))
	}
	artifact, exists := LoadArtifact(folder)
	if exists {
		artifact.Folder = folder
		if artifact.Gates == nil {
			artifact.Gates = map[string]string{}
		}
	} else {
		artifact = Artifact{
			SchemaVersion: 1,
			Family:        "diagram",
			Type:          entry.ID,
			Title:         candidateTitle(candidate),
			Workspace:     s.WorkspaceRoot,
			CreatedAt:     time.Now().Format(time.RFC3339),
			Folder:        folder,
			Gates:         Gates(receipt),
			VisualReview:  "not-requested",
			Project:       projectPointer(s.WorkspaceRoot, input.ProjectID, input.ProjectName),
		}
		primary, refErr := fileRef(s.WorkspaceRoot, "primary", files[0])
		if refErr != nil {
			return failure(refErr.Error(), nil), nil
		}
		artifact.Primary = primary
	}
	artifact.ID = filepath.Base(artifact.Folder)
	artifact.Gates["export"] = "pass"
	artifact.Candidate, artifact.Commit, artifact.Counts = candidateMetadata(s.WorkspaceRoot, candidate)
	for _, file := range files {
		if strings.EqualFold(file, artifact.Primary.Path) {
			continue
		}
		artifact.AddSidecar(s.WorkspaceRoot, "svg", file)
	}
	if err := Register(artifact); err != nil {
		return failure("register artifact: "+err.Error(), nil), nil
	}
	response := map[string]any{
		"ok":          true,
		"status":      "completed",
		"artifact":    artifact,
		"diagnostics": NormalizeDiagnostics(receipt),
		"duration_ms": run.Duration.Milliseconds(),
	}
	if err := AppendLibraryRecord(s.DataRoot, artifact); err != nil {
		response["library_warning"] = err.Error()
	} else {
		response["library_indexed"] = true
	}
	return response, nil
}

func (s *Service) analysisPrepare(request himindjsonrpc.Request) (any, *himindjsonrpc.Error) {
	var input struct {
		RepoRoot      string `json:"repo_root"`
		OutDir        string `json:"out_dir"`
		Language      string `json:"language"`
		Locale        string `json:"locale"`
		Scope         string `json:"scope"`
		Quality       string `json:"quality"`
		Mode          string `json:"mode"`
		IR            string `json:"ir"`
		Baseline      string `json:"baseline"`
		ProjectID     string `json:"project_id"`
		ProjectName   string `json:"project_name"`
		WorkspaceRoot string `json:"workspace_root"`
	}
	if rpcError := himindjsonrpc.DecodeParams(request, &input); rpcError != nil {
		return nil, rpcError
	}
	if err := s.setWorkspace(input.WorkspaceRoot); err != nil {
		return failure(err.Error(), []string{"Pass workspace_root as the current project directory."}), nil
	}
	mode := strings.TrimSpace(input.Mode)
	if mode == "" {
		mode = "report"
	}
	if mode != "report" && mode != "findings" {
		return failure("mode must be report or findings", nil), nil
	}
	language := strings.TrimSpace(input.Language)
	if language == "" {
		language = "auto"
	}
	allowed := map[string]bool{"auto": true, "ts": true, "py": true, "java": true, "go": true, "rust": true, "c": true, "cpp": true}
	if !allowed[language] {
		return failure("unsupported language: "+language, nil), nil
	}
	repo, err := s.resolveRepoRoot(input.RepoRoot)
	if err != nil {
		return failure(err.Error(), nil), nil
	}
	runner, status, err := s.prepare(false)
	if err != nil {
		return blocked(err.Error(), status, err), nil
	}
	if language == "go" && !status.Tools["go"].Available {
		return blocked("Go 1.18+ is required for Go code analysis", status, nil), nil
	}
	if language == "rust" && (!status.Tools["cargo"].Available || !status.Tools["rustc"].Available) {
		return blocked("Cargo/rustc 1.71+ is required for Rust code analysis", status, nil), nil
	}

	outDir := strings.TrimSpace(input.OutDir)
	if outDir == "" {
		outDir = filepath.ToSlash(filepath.Join(".archify", "analysis-"+slugify(filepath.Base(repo))+"-"+time.Now().Format("20060102-150405")))
	}
	outAbs, err := RequireArtifactDir(s.WorkspaceRoot, outDir)
	if err != nil {
		return failure(err.Error(), nil), nil
	}

	args := []string{"code-analysis", "prepare", repo, "--out", outAbs}
	if mode == "findings" {
		args = []string{"code-analysis", "check", repo, "--json", "--out", outAbs}
	}
	if language != "auto" {
		args = append(args, "--language", language)
	}
	if mode == "report" {
		locale := strings.TrimSpace(input.Locale)
		if locale == "" {
			locale = "zh-CN"
		}
		args = append(args, "--locale", locale)
		if scope := strings.TrimSpace(input.Scope); scope != "" {
			args = append(args, "--scope", scope)
		}
	}
	if mode == "report" {
		if quality := strings.TrimSpace(input.Quality); quality != "" {
			args = append(args, "--quality", quality)
		}
	}
	if ir := strings.TrimSpace(input.IR); ir != "" {
		irPath, err := ResolveWorkspacePath(s.WorkspaceRoot, ir, true)
		if err != nil {
			return failure("ir: "+err.Error(), nil), nil
		}
		args = append(args, "--ir", irPath)
	}
	if baseline := strings.TrimSpace(input.Baseline); baseline != "" {
		baselinePath, err := ResolveWorkspacePath(s.WorkspaceRoot, baseline, true)
		if err != nil {
			return failure("baseline: "+err.Error(), nil), nil
		}
		args = append(args, "--baseline", baselinePath)
	}

	run := runner.Run(900*time.Second, args...)
	receipt, parseErr := ParseObject(run.Stdout)
	if parseErr != nil {
		return runFailure(run, parseErr), nil
	}
	statusText := stringValue(receipt, "status")
	counts := mapValue(receipt, "counts")
	if counts == nil {
		counts = mapValue(mapValue(receipt, "summary"), "counts")
	}
	ok := statusText == "ok" || counts != nil || mapValue(receipt, "summary") != nil
	if statusText == "error" {
		ok = false
	}
	if !ok {
		return map[string]any{
			"ok":              false,
			"status":          "error",
			"error":           "code analysis did not complete",
			"upstream_status": statusText,
			"diagnostics":     NormalizeDiagnostics(receipt),
			"stderr":          truncate(strings.TrimSpace(run.Stderr), 4000),
			"duration_ms":     run.Duration.Milliseconds(),
		}, nil
	}

	analysisGate := "pass"
	if verdict := stringValue(receipt, "verdict"); verdict != "" {
		analysisGate = verdict
	} else if statusText != "ok" {
		analysisGate = "attention"
	}
	artifact := Artifact{
		SchemaVersion: 1,
		Family:        "analysis",
		Type:          mode,
		Title:         "代码分析 · " + filepath.Base(repo),
		Workspace:     s.WorkspaceRoot,
		CreatedAt:     time.Now().Format(time.RFC3339),
		Folder:        outAbs,
		Gates:         map[string]string{"analysis": analysisGate},
		Project:       projectPointer(s.WorkspaceRoot, input.ProjectID, input.ProjectName),
		Counts:        counts,
	}
	artifact.ID = filepath.Base(outAbs)

	if mode == "findings" {
		findingsPath := filepath.Join(outAbs, "findings.json")
		if err := writeJSON(findingsPath, receipt); err != nil {
			return failure("write findings: "+err.Error(), nil), nil
		}
		primary, err := fileRef(s.WorkspaceRoot, "primary", findingsPath)
		if err != nil {
			return failure(err.Error(), nil), nil
		}
		artifact.Primary = primary
	} else {
		htmlPath := stringValue(receipt, "html")
		if htmlPath == "" {
			htmlPath = filepath.Join(outAbs, "analysis", "repo.analysis.html")
		}
		if _, statErr := os.Stat(htmlPath); statErr != nil {
			return failure("code analysis finished but the report HTML was not found", nil), nil
		}
		primary, err := fileRef(s.WorkspaceRoot, "primary", htmlPath)
		if err != nil {
			return failure(err.Error(), nil), nil
		}
		artifact.Primary = primary
		summaryPath := filepath.Join(outAbs, "summary.json")
		if err := writeJSON(summaryPath, receipt); err == nil {
			artifact.AddSidecar(s.WorkspaceRoot, "summary", summaryPath)
		}
	}
	if err := Register(artifact); err != nil {
		return failure("register artifact: "+err.Error(), nil), nil
	}
	response := map[string]any{
		"ok":              true,
		"status":          "completed",
		"mode":            mode,
		"upstream_status": statusText,
		"verdict":         stringValue(receipt, "verdict"),
		"counts":          counts,
		"leads":           topLeads(receipt, 5),
		"artifact":        artifact,
		"diagnostics":     NormalizeDiagnostics(receipt),
		"duration_ms":     run.Duration.Milliseconds(),
	}
	if err := AppendLibraryRecord(s.DataRoot, artifact); err != nil {
		response["library_warning"] = err.Error()
	} else {
		response["library_indexed"] = true
	}
	return response, nil
}

func candidateTitle(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var candidate map[string]any
	if err := json.Unmarshal(data, &candidate); err != nil {
		return ""
	}
	meta := mapValue(candidate, "meta")
	return strings.TrimSpace(stringValue(meta, "title"))
}

func exportedFiles(output, theme string) []string {
	output = filepath.Clean(output)
	stem := strings.TrimSuffix(output, filepath.Ext(output))
	candidates := []string{output}
	if theme == "both" {
		candidates = nil
		if matches, err := filepath.Glob(stem + "-*.svg"); err == nil {
			candidates = append(candidates, matches...)
		}
		if len(candidates) == 0 {
			if matches, err := filepath.Glob(stem + ".svg"); err == nil {
				candidates = append(candidates, matches...)
			}
		}
	}
	files := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			files = append(files, candidate)
		}
	}
	return files
}

func topLeads(receipt map[string]any, limit int) []map[string]any {
	items := sliceValue(receipt, "leads")
	if len(items) == 0 {
		if investigation := mapValue(receipt, "investigation"); investigation != nil {
			items = sliceValue(investigation, "leads")
		}
	}
	if len(items) == 0 {
		if summary := mapValue(receipt, "summary"); summary != nil {
			items = sliceValue(summary, "leads")
		}
	}
	if len(items) == 0 {
		items = sliceValue(receipt, "findings")
	}
	result := make([]map[string]any, 0, limit)
	for _, item := range items {
		value, ok := item.(map[string]any)
		if !ok {
			continue
		}
		result = append(result, map[string]any{
			"id":       stringValue(value, "id"),
			"code":     stringValue(value, "code"),
			"severity": stringValue(value, "severity"),
			"message":  stringValue(value, "message"),
			"where":    stringValue(value, "where"),
		})
		if len(result) >= limit {
			break
		}
	}
	return result
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func gateValue(ok bool) string {
	if ok {
		return "pass"
	}
	return "fail"
}

func chooseMode(browser bool) string {
	if browser {
		return "finalize"
	}
	return "deliver"
}

func slugify(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	lastDash := false
	for _, char := range value {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9':
			builder.WriteRune(char)
			lastDash = false
		case !lastDash:
			builder.WriteByte('-')
			lastDash = true
		}
	}
	result := strings.Trim(builder.String(), "-")
	if result == "" {
		return "project"
	}
	if len(result) > 40 {
		result = result[:40]
	}
	return result
}
