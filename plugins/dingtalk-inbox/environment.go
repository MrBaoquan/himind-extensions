package main

import (
	"os/exec"
	"strings"
	"time"
)

// dingtalk.environment.status：把「跑不跑得起来」一次说清。
//
// dws 不在 Agent 的环境工具注册表里（那张表只认 ffmpeg/node/python/yt-dlp/chrome 等），
// 声明进去会被判「未知环境 id」并阻断调用，所以 dws 只能由插件自检并给出补救步骤。
func environmentStatus() any {
	nodePath, hasNode := nodeCommand()
	node := map[string]any{
		"found":      hasNode,
		"path":       nodePath,
		"version":    "",
		"from_agent": false,
	}

	agentEnv := agentEnvironment()
	tools := map[string]any{}
	if agentEnv != nil {
		if parsed, ok := asMap(agentEnv["tools"]); ok {
			tools = parsed
		}
		if entry, ok := asMap(tools["node"]); ok {
			node["from_agent"] = true
			if path := asString(entry, "path"); path != "" {
				node["path"] = path
				nodePath = path
			}
			node["version"] = asString(entry, "version")
			node["source"] = asString(entry, "source")
		}
	}
	if hasNode && asString(node, "version") == "" {
		node["version"] = clipText(commandVersion(nodePath, "--version"), 40)
	}

	dwsPath, hasDws := dwsLocation()
	dws := map[string]any{
		"found":   hasDws,
		"path":    dwsPath,
		"version": "",
	}
	if hasDws {
		dws["version"] = dwsVersion()
	}

	auth, authErr := probeAuth()
	state := map[string]any{
		"authenticated": auth.Authenticated,
		"user_name":     auth.Name,
		"corp_name":     auth.CorpName,
	}
	if authErr != nil && !auth.Authenticated {
		state["reason"] = authErr.Error()
	}

	nextAction, ready := nextStep(hasNode, hasDws, auth.Authenticated)

	report := map[string]any{
		"ready":       ready,
		"node":        node,
		"dws":         dws,
		"auth":        state,
		"next_action": nextAction,
	}
	if agentEnv != nil {
		report["agent_tools"] = tools
		report["agent_environment_root"] = nestedMapString(agentEnv, "root", "path")
		if missing, ok := agentEnv["missing"].([]any); ok && len(missing) > 0 {
			report["agent_missing"] = missing
		}
	}
	if state, ok := readLoginState(); ok {
		report["login"] = state
	}
	return report
}

func nextStep(hasNode, hasDws, authenticated bool) (string, bool) {
	switch {
	case !hasNode:
		return "缺少 Node.js：安装 Node.js 20 或更高版本后重试", false
	case !hasDws:
		return "缺少钉钉 CLI：运行 npm install -g dingtalk-workspace-cli 后点「重新检测」", false
	case !authenticated:
		return "钉钉未登录：点「登录钉钉」完成一次授权", false
	default:
		return "就绪", true
	}
}

func nestedMapString(source map[string]any, keys ...string) string {
	current := source
	for index, key := range keys {
		if index == len(keys)-1 {
			return asString(current, key)
		}
		next, ok := asMap(current[key])
		if !ok {
			return ""
		}
		current = next
	}
	return ""
}

// dwsVersion 直接跑一次 --version 取文本输出版本号。
func dwsVersion() string {
	command, err := dwsCommand()
	if err != nil || len(command) == 0 {
		return ""
	}
	args := append([]string{}, command[1:]...)
	args = append(args, "--version")

	done := make(chan string, 1)
	go func() {
		output, runErr := exec.Command(command[0], args...).Output()
		if runErr != nil {
			done <- ""
			return
		}
		done <- strings.TrimSpace(strings.SplitN(string(output), "\n", 2)[0])
	}()
	select {
	case value := <-done:
		return clipText(value, 80)
	case <-time.After(8 * time.Second):
		return ""
	}
}
