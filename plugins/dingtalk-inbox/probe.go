package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// authInfo 是 `dws auth status` 的归一化结果。
type authInfo struct {
	Authenticated    bool
	Name             string
	UserID           string
	CorpName         string
	CorpID           string
	ExpiresAt        string
	RefreshExpiresAt string
}

func probeAuth() (authInfo, error) {
	return probeAuthContext(context.Background())
}

func probeAuthContext(ctx context.Context) (authInfo, error) {
	return probeAuthArgs(ctx)
}

func probeAuthArgs(ctx context.Context, args ...string) (authInfo, error) {
	payload, err := runDwsContext(ctx, append([]string{"auth", "status"}, args...)...)
	if err != nil {
		return authInfo{}, err
	}
	return authInfo{
		Authenticated:    asBool(payload, "authenticated"),
		Name:             asString(payload, "user_name"),
		UserID:           asString(payload, "user_id"),
		CorpName:         asString(payload, "corp_name"),
		CorpID:           asString(payload, "corp_id"),
		ExpiresAt:        asString(payload, "expires_at"),
		RefreshExpiresAt: asString(payload, "refresh_expires_at"),
	}, nil
}

// agentEnvironment 解析 Agent 注入的 HIMIND_ENV_JSON。
//
// 这是「环境依赖」的读取端：插件不自己去翻磁盘找工具，宿主已经解析并写在这里。
func agentEnvironment() map[string]any {
	raw := strings.TrimSpace(os.Getenv("HIMIND_ENV_JSON"))
	if raw == "" {
		return nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil
	}
	return parsed
}

// commandVersion 跑一次 `--version` 取版本号；失败不阻断，只返回空串。
func commandVersion(binary string, args ...string) string {
	if strings.TrimSpace(binary) == "" {
		return ""
	}
	ctxTimeout := 5 * time.Second
	done := make(chan string, 1)
	go func() {
		output, err := exec.Command(binary, args...).Output()
		if err != nil {
			done <- ""
			return
		}
		done <- strings.TrimSpace(strings.SplitN(string(output), "\n", 2)[0])
	}()
	select {
	case value := <-done:
		return clipText(value, 80)
	case <-time.After(ctxTimeout):
		return ""
	}
}

// dwsLocation 返回 dws 的实际入口，供环境自检展示。
func dwsLocation() (string, bool) {
	command, err := dwsCommand()
	if err != nil || len(command) == 0 {
		return "", false
	}
	if len(command) == 1 {
		return command[0], true
	}
	if strings.EqualFold(filepath.Base(command[0]), "cmd.exe") {
		return command[len(command)-1], true
	}
	return command[len(command)-1], true
}
