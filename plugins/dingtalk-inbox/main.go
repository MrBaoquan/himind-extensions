package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
	"github.com/MrBaoquan/himind-extensions/sdk/jsonrpc"
)

// input 是三条能力共用的入参。字段按能力裁剪，未使用的字段留在零值。
type input struct {
	// WorkspaceRoot 限定产物落点；inbox.list 必填，mention.list 不需要。
	WorkspaceRoot string `json:"workspace_root"`
	// OutDir 可显式指定产物目录，必须落在 WorkspaceRoot 内。
	OutDir string `json:"out_dir"`
	// Days 是通用回溯天数（待办/审批/听记/日志）。
	Days int `json:"days"`
	// MentionsDays 单独覆盖 @我 的回溯天数，便于只放大聊天窗口。
	MentionsDays int `json:"mentions_days"`
	// Sources 限定数据源；留空表示全部。
	Sources []string `json:"sources"`
	// IncludeDone 为 true 时保留「我已回过」的条目。
	IncludeDone bool `json:"include_done"`
	// CheckReplies 默认 true：回查会话历史，判断我是否已经回过。
	CheckReplies *bool `json:"check_replies"`
	// MaxItems 限制响应里的条目数，默认 60，最多 300。
	MaxItems int `json:"max_items"`
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--channel-stream-v1" {
		if err := runChannelStream(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := jsonrpc.Serve(os.Stdin, os.Stdout, handle); err != nil {
		fmt.Fprintln(os.Stderr, "钉钉待办清单插件已停止:", err)
	}
}

func handle(request jsonrpc.Request) (any, *jsonrpc.Error) {
	if request.Method == directoryCapability {
		var in directoryRequest
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		result, err := lookupDirectory(in)
		if err != nil {
			return nil, asRPCError(err)
		}
		return result, nil
	}
	if request.Method == productfeedback.ReplyCapability {
		var in productfeedback.ReplyRequest
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		result, err := feedbackReply(in)
		if err != nil {
			return nil, asRPCError(err)
		}
		return result, nil
	}
	if request.Method == productfeedback.Capability {
		var in productfeedback.Request
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		result, err := feedbackCollect(in)
		if err != nil {
			return nil, asRPCError(err)
		}
		return result, nil
	}
	var in input
	if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
		// 身份查询不需要参数。
		if request.Method == capabilityIdentity {
			in = input{}
		} else {
			return nil, rpcError
		}
	}

	switch request.Method {
	case capabilityIdentity:
		return identityGet()
	case capabilityEnvironment:
		return environmentStatus(), nil
	case capabilityAuthStatus:
		return loginStatus(), nil
	case capabilityAuthStart:
		return authStart()
	case capabilityAuthCancel:
		return cancelLogin(), nil
	case capabilityMentions:
		return mentionList(in)
	case capabilityInbox:
		return inboxList(in)
	case capabilityLinkOpen:
		return nil, &jsonrpc.Error{Code: -32601, Message: "该能力未开放"}
	default:
		return nil, &jsonrpc.Error{Code: -32601, Message: "未知能力: " + request.Method}
	}
}

const (
	capabilityIdentity    = "dingtalk.identity.get"
	capabilityEnvironment = "dingtalk.environment.status"
	capabilityAuthStatus  = "dingtalk.auth.status"
	capabilityAuthStart   = "dingtalk.auth.start"
	capabilityAuthCancel  = "dingtalk.auth.cancel"
	capabilityMentions    = "dingtalk.mention.list"
	capabilityInbox       = "dingtalk.inbox.list"
	capabilityLinkOpen    = "dingtalk.link.open"
)

func authStart() (any, *jsonrpc.Error) {
	state, err := startLogin()
	if err != nil {
		return nil, asRPCError(err)
	}
	if state.State == "done" {
		return map[string]any{"state": "done", "message": state.Message}, nil
	}
	return map[string]any{
		"state":      state.State,
		"url":        state.URL,
		"pid":        state.PID,
		"started_at": state.StartedAt,
		"message":    state.Message,
	}, nil
}

// ---------- 身份 ----------

type identityInfo struct {
	Name          string
	UserID        string
	CorpName      string
	Authenticated bool
}

func loadIdentity() (identityInfo, error) {
	probed, err := probeAuth()
	if err != nil {
		return identityInfo{}, err
	}
	if !probed.Authenticated {
		return identityInfo{}, fmt.Errorf("DINGTALK_AUTH_REQUIRED: 钉钉未登录，请运行 dws auth login 或在本插件界面点「登录钉钉」")
	}
	return identityInfo{
		Name:          probed.Name,
		UserID:        probed.UserID,
		CorpName:      probed.CorpName,
		Authenticated: true,
	}, nil
}

func identityGet() (any, *jsonrpc.Error) {
	info, err := loadIdentity()
	if err != nil {
		return nil, asRPCError(err)
	}
	return map[string]any{
		"authenticated": true,
		"user_name":     info.Name,
		"user_id":       info.UserID,
		"corp_name":     info.CorpName,
	}, nil
}

// ---------- @我 快查 ----------

func mentionList(in input) (any, *jsonrpc.Error) {
	info, err := loadIdentity()
	if err != nil {
		return nil, asRPCError(err)
	}

	days := firstPositive(in.MentionsDays, in.Days, 30)
	engine := &collector{myName: info.Name}
	items := engine.mentions(days)
	if checkReplies(in) {
		engine.enrichReplyState(items)
	}

	items = dedupe(items)
	classify(items)
	sortItems(items)
	summary := summarize(items, engine.warnings)
	capped, truncated := capItems(items, in.MaxItems, in.IncludeDone)

	return map[string]any{
		"user_name": info.Name,
		"days":      days,
		"summary":   summary,
		"items":     capped,
		"truncated": truncated,
	}, nil
}

// ---------- 待我处理清单 ----------

func inboxList(in input) (any, *jsonrpc.Error) {
	// workspace_root 可选：AI 调用时把产物写进工作区；插件界面没有工作区，
	// 就落到插件自己的数据目录，界面只消费返回的条目。
	absoluteWorkspace := ""
	if workspace := strings.TrimSpace(in.WorkspaceRoot); workspace != "" {
		absolute, err := filepath.Abs(workspace)
		if err != nil {
			return nil, jsonrpc.InvalidParams("workspace_root is not usable: " + err.Error())
		}
		absoluteWorkspace = absolute
	}

	info, identityErr := loadIdentity()
	if identityErr != nil {
		return nil, asRPCError(identityErr)
	}

	days := firstPositive(in.Days, 30)
	mentionsDays := firstPositive(in.MentionsDays, days)
	sources := selectedSources(in.Sources)

	engine := &collector{myName: info.Name}
	items := make([]Item, 0, 128)
	for _, source := range sources {
		switch source {
		case "mention":
			items = append(items, engine.mentions(mentionsDays)...)
		case "todo":
			items = append(items, engine.todos()...)
		case "approval":
			items = append(items, engine.approvals(days)...)
		case "minutes":
			items = append(items, engine.minutesTodos(days)...)
		case "report":
			items = append(items, engine.reportInbox(days)...)
		case "calendar":
			items = append(items, engine.calendarToday()...)
		}
	}

	if containsSource(sources, "mention") && checkReplies(in) {
		engine.enrichReplyState(items)
	}

	items = dedupe(items)
	classify(items)
	sortItems(items)
	summary := summarize(items, engine.warnings)

	stamp := dateStamp(nowCST())
	var outDir string
	if absoluteWorkspace == "" {
		outDir = filepath.Join(pluginDataDir(), "inbox", stamp)
	} else {
		resolved, outErr := resolveOutDir(absoluteWorkspace, in.OutDir, stamp)
		if outErr != nil {
			return nil, jsonrpc.InvalidParams(outErr.Error())
		}
		outDir = resolved
	}

	markdownPath, writeErr := writeArtifacts(outDir, stamp, summary, items)
	if writeErr != nil {
		// 产物落盘失败不该让只读采集整条失败：换到可写目录重试，
		// 再失败就退回纯内存结果，并把原因写进告警。
		fallbackDir := filepath.Join(os.TempDir(), "himind-dingtalk-inbox", stamp)
		if retryPath, retryErr := writeArtifacts(fallbackDir, stamp, summary, items); retryErr == nil {
			outDir = fallbackDir
			markdownPath = retryPath
			summary.Warnings = append(summary.Warnings, "插件数据目录不可写，产物已落到临时目录: "+fallbackDir)
		} else {
			outDir = ""
			markdownPath = ""
			summary.Warnings = append(summary.Warnings, "产物未能落盘，仅返回内存结果: "+writeErr.Error())
		}
	}

	capped, truncated := capItems(items, in.MaxItems, in.IncludeDone)

	return map[string]any{
		"workspace_root": absoluteWorkspace,
		"out_dir":        outDir,
		"markdown_path":  markdownPath,
		"user_name":      info.Name,
		"days":           days,
		"mentions_days":  mentionsDays,
		"sources":        sources,
		"summary":        summary,
		"items":          capped,
		"truncated":      truncated,
	}, nil
}

// ---------- 产物 ----------

func resolveOutDir(workspace, requested, stamp string) (string, error) {
	if strings.TrimSpace(requested) == "" {
		return filepath.Join(workspace, ".himind", "dingtalk-inbox", stamp), nil
	}
	absolute, err := filepath.Abs(strings.TrimSpace(requested))
	if err != nil {
		return "", fmt.Errorf("out_dir is not usable: %w", err)
	}
	relative, relErr := filepath.Rel(workspace, absolute)
	if relErr != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("out_dir must stay inside workspace_root")
	}
	return absolute, nil
}

func writeArtifacts(outDir, stamp string, summary Summary, items []Item) (string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	payload := map[string]any{"summary": summary, "items": items}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(outDir, "items.json"), raw, 0o644); err != nil {
		return "", err
	}
	summaryRaw, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(outDir, "summary.json"), summaryRaw, 0o644); err != nil {
		return "", err
	}
	markdownPath := filepath.Join(outDir, "inbox.md")
	if err := os.WriteFile(markdownPath, []byte(renderMarkdown(stamp, summary, items)), 0o644); err != nil {
		return "", err
	}
	return markdownPath, nil
}

// ---------- 入参归一化 ----------

func firstPositive(values ...int) int {
	for _, value := range values {
		if value > 0 {
			if value > 90 {
				return 90
			}
			return value
		}
	}
	return 0
}

func checkReplies(in input) bool {
	if in.CheckReplies == nil {
		return true
	}
	return *in.CheckReplies
}

func selectedSources(requested []string) []string {
	if len(requested) == 0 {
		result := make([]string, 0, len(allSources))
		for _, spec := range allSources {
			result = append(result, spec.Key)
		}
		return result
	}
	result := make([]string, 0, len(requested))
	for _, key := range requested {
		trimmed := strings.ToLower(strings.TrimSpace(key))
		if knownSource(trimmed) {
			result = append(result, trimmed)
		}
	}
	if len(result) == 0 {
		for _, spec := range allSources {
			result = append(result, spec.Key)
		}
	}
	return result
}

func containsSource(sources []string, target string) bool {
	for _, source := range sources {
		if source == target {
			return true
		}
	}
	return false
}

func capItems(items []Item, requested int, includeDone bool) ([]Item, bool) {
	limit := requested
	if limit <= 0 {
		limit = 60
	}
	if limit > 300 {
		limit = 300
	}

	filtered := make([]Item, 0, len(items))
	for _, item := range items {
		if !includeDone && item.Triage == "done" {
			continue
		}
		filtered = append(filtered, item)
	}
	if len(filtered) <= limit {
		return filtered, false
	}
	return filtered[:limit], true
}

func asRPCError(err error) *jsonrpc.Error {
	message := err.Error()
	if strings.HasPrefix(message, "DINGTALK_AUTH_REQUIRED") || strings.HasPrefix(message, "DWS_UNAVAILABLE") {
		code := strings.SplitN(message, ":", 2)[0]
		return &jsonrpc.Error{
			Code:    -32000,
			Message: message,
			Data: map[string]any{
				"code": code,
				"next": "先运行 dws auth login 完成登录，再重试",
			},
		}
	}
	return &jsonrpc.Error{Code: -32000, Message: message}
}
