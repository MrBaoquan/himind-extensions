package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// dwsCallTimeout 限制单次 dws 调用；整条能力的上限由清单里的 timeout_seconds 控制。
	dwsCallTimeout = 90 * time.Second
	// cstOffset 让所有时间都落在公司所在的 +08:00，避免机器时区不同导致日期漂移。
	cstOffset = 8 * 3600
)

var cst = time.FixedZone("CST", cstOffset)

var timeLayouts = []string{
	"2006-01-02T15:04:05-07:00",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02",
}

// nodeCommand 定位 node。Agent 声明了 environment 时会注入 HIMIND_ENV_NODE，
// 那是宿主解析过的绝对路径，优先级高于 PATH。
func nodeCommand() (string, bool) {
	if injected := strings.TrimSpace(os.Getenv("HIMIND_ENV_NODE")); injected != "" {
		if _, err := os.Stat(injected); err == nil {
			return injected, true
		}
	}
	if path, err := exec.LookPath("node"); err == nil {
		return path, true
	}
	return "", false
}

// dwsCommand 返回调用 dws 的 argv 前缀。
//
// dws 在 Windows 上是个 Node CLI（npm 装的 dws.cmd/.ps1 只是壳），直接执行 .cmd
// 需要经 cmd.exe，绕一层还容易丢退出码。这里优先直接用 node 跑真正的 dws.js。
func dwsCommand() ([]string, error) {
	if custom := strings.TrimSpace(os.Getenv("DWS_COMMAND")); custom != "" {
		return []string{custom}, nil
	}

	node, hasNode := nodeCommand()
	if explicit := strings.TrimSpace(os.Getenv("DWS_JS")); explicit != "" && hasNode {
		if _, statErr := os.Stat(explicit); statErr == nil {
			return []string{node, explicit}, nil
		}
	}
	// Prefer a native executable from Agent over the npm shim.
	injected := strings.TrimSpace(os.Getenv("HIMIND_ENV_DWS"))
	if injected != "" {
		ext := strings.ToLower(filepath.Ext(injected))
		if ext != ".cmd" && ext != ".bat" {
			return []string{injected}, nil
		}
	}
	if hasNode {
		candidate := filepath.Join(
			filepath.Dir(node),
			"node_modules",
			"dingtalk-workspace-cli",
			"bin",
			"dws.js",
		)
		if _, statErr := os.Stat(candidate); statErr == nil {
			return []string{node, candidate}, nil
		}
	}
	if injected != "" {
		return []string{"cmd.exe", "/c", injected}, nil
	}

	if path, err := exec.LookPath("dws"); err == nil {
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".cmd" || ext == ".bat" {
			return []string{"cmd.exe", "/c", path}, nil
		}
		return []string{path}, nil
	}

	return nil, errors.New("DWS_UNAVAILABLE: 找不到 dws CLI；请安装 dws，或用 DWS_JS / DWS_COMMAND 指定位置")
}

// runDws 执行一条 dws 命令并返回解析后的 JSON 对象。
// dws 把业务失败也写在 stdout 的 error 信封里，所以先看信封再看退出码。
func runDws(args ...string) (map[string]any, error) {
	return runDwsContext(context.Background(), args...)
}

func runDwsContext(parent context.Context, args ...string) (map[string]any, error) {
	prefix, err := dwsCommand()
	if err != nil {
		return nil, err
	}
	return runDwsWithPrefix(parent, prefix, args...)
}

func runDwsWithPrefix(parent context.Context, prefix []string, args ...string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(parent, dwsCallTimeout)
	defer cancel()

	callArgs := append([]string{}, prefix[1:]...)
	callArgs = append(callArgs, args...)
	callArgs = append(callArgs, "--format", "json")

	cmd := exec.CommandContext(ctx, prefix[0], callArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	raw := bytes.TrimSpace(stdout.Bytes())
	if len(raw) == 0 {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("dws %s 超时", strings.Join(args, " "))
		}
		if runErr != nil {
			detail := strings.TrimSpace(stderr.String())
			if detail == "" {
				detail = runErr.Error()
			}
			return nil, fmt.Errorf("dws %s 失败: %s", strings.Join(args, " "), clipText(detail, 300))
		}
		return nil, fmt.Errorf("dws %s 没有输出", strings.Join(args, " "))
	}

	var payload map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decodeErr := decoder.Decode(&payload); decodeErr != nil {
		return nil, fmt.Errorf("dws %s 输出不是 JSON: %s", strings.Join(args, " "), clipText(string(raw), 200))
	}

	if envelope, ok := asMap(payload["error"]); ok {
		message := asString(envelope, "message")
		category := asString(envelope, "category")
		if category == "auth" || strings.Contains(message, "未登录") {
			return nil, fmt.Errorf("DINGTALK_AUTH_REQUIRED: %s", firstNonEmpty(message, "钉钉未登录，请运行 dws auth login"))
		}
		return nil, fmt.Errorf(
			"dws %s 失败: %s",
			strings.Join(args, " "),
			firstNonEmpty(message, category, "未知错误"),
		)
	}
	if success, ok := payload["success"].(bool); ok && !success {
		return nil, fmt.Errorf("dws %s 返回失败: %s", strings.Join(args, " "), clipText(string(raw), 300))
	}
	if runErr != nil {
		return nil, fmt.Errorf("dws 退出失败: %w", runErr)
	}

	return payload, nil
}

// ---------- JSON 取值助手 ----------
//
// dws 各产品返回的字段命名并不统一（createdTime / createTime、subject / title），
// 取值一律走这些容忍型助手，缺字段返回零值而不是 panic。

func asMap(value any) (map[string]any, bool) {
	mapped, ok := value.(map[string]any)
	return mapped, ok
}

func asSlice(value any) []any {
	slice, ok := value.([]any)
	if !ok {
		return nil
	}
	return slice
}

func asString(source map[string]any, key string) string {
	if source == nil {
		return ""
	}
	switch value := source[key].(type) {
	case string:
		return strings.TrimSpace(value)
	case json.Number:
		return value.String()
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(value)
	}
	return ""
}

func firstString(source map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := asString(source, key); value != "" {
			return value
		}
	}
	return ""
}

func asInt(source map[string]any, key string, fallback int) int {
	if source == nil {
		return fallback
	}
	switch value := source[key].(type) {
	case json.Number:
		if parsed, err := value.Int64(); err == nil {
			return int(parsed)
		}
	case float64:
		return int(value)
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
			return parsed
		}
	}
	return fallback
}

func asBool(source map[string]any, key string) bool {
	if source == nil {
		return false
	}
	switch value := source[key].(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(strings.TrimSpace(value), "true")
	}
	return false
}

func nestedMap(source map[string]any, keys ...string) map[string]any {
	current := source
	for _, key := range keys {
		next, ok := asMap(current[key])
		if !ok {
			return nil
		}
		current = next
	}
	return current
}

// ---------- 时间助手 ----------

func nowCST() time.Time { return time.Now().In(cst) }

func formatCST(moment time.Time) string {
	return moment.In(cst).Format("2006-01-02T15:04:05-07:00")
}

func parseTimeValue(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case json.Number:
		millis, err := typed.Int64()
		if err != nil {
			return time.Time{}, false
		}
		return time.UnixMilli(millis).In(cst), true
	case float64:
		return time.UnixMilli(int64(typed)).In(cst), true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return time.Time{}, false
		}
		for _, layout := range timeLayouts {
			if parsed, err := time.ParseInLocation(layout, text, cst); err == nil {
				return parsed, true
			}
		}
	}
	return time.Time{}, false
}

func isoOrEmpty(value any) string {
	if moment, ok := parseTimeValue(value); ok {
		return formatCST(moment)
	}
	return ""
}

func startOfDayCST(daysAgo int) string {
	moment := nowCST().AddDate(0, 0, -daysAgo)
	return formatCST(time.Date(moment.Year(), moment.Month(), moment.Day(), 0, 0, 0, 0, cst))
}

func endOfDayCST(daysAgo int) string {
	moment := nowCST().AddDate(0, 0, -daysAgo)
	return formatCST(time.Date(moment.Year(), moment.Month(), moment.Day(), 23, 59, 59, 0, cst))
}

func clipText(text string, limit int) string {
	trimmed := strings.TrimSpace(text)
	if limit <= 0 || len([]rune(trimmed)) <= limit {
		return trimmed
	}
	return string([]rune(trimmed)[:limit]) + "…"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
