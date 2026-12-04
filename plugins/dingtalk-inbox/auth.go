package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// 登录授权的实现边界：
//
// dws 自己持有 OAuth token，插件只负责「把授权入口递到用户手上」，不读也不存 token。
// 插件进程是短生命周期的（一次能力调用一个进程），所以登录子进程必须脱离父进程存活，
// 状态落在插件数据目录里，由后续的 auth.status 调用回收。

const (
	loginStateFile = "auth-login.json"
	loginLogFile   = "auth-login.log"
	// loginURLWait 等 dws 把授权链接打出来的时间；它通常在 1 秒内就有输出。
	loginURLWait = 15 * time.Second
)

var loginURLPattern = regexp.MustCompile(`https://login\.dingtalk\.com/oauth2/auth\?[^\s"'<>]+`)

// loginState 是挂起中的登录尝试，落在插件数据目录，跨进程可读。
type loginState struct {
	PID       int    `json:"pid"`
	URL       string `json:"url"`
	StartedAt string `json:"started_at"`
	LogPath   string `json:"log_path"`
	State     string `json:"state"` // pending | done | failed | cancelled
	Message   string `json:"message,omitempty"`
}

// pluginDataDir 依次尝试候选目录，返回第一个真的能写的位置。
//
// 候选顺序：Agent 注入的插件数据根 → 本机 LOCALAPPDATA → 系统临时目录。
// 某些受限运行环境（例如从受控目录启动的可执行文件）拿不到前两个的写权限，
// 这里实测可写再返回，避免后续每个能力都因为一个目录权限整条失败。
func pluginDataDir() string {
	candidates := make([]string, 0, 3)
	if root := strings.TrimSpace(os.Getenv("HIMIND_PLUGIN_DATA_ROOT")); root != "" {
		candidates = append(candidates, filepath.Join(root, "com.himind.dingtalk-inbox"))
	}
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		candidates = append(candidates, filepath.Join(local, "HiMindAgent", "plugin-data", "com.himind.dingtalk-inbox"))
	}
	candidates = append(candidates, filepath.Join(os.TempDir(), "himind-dingtalk-inbox"))

	for _, candidate := range candidates {
		if err := os.MkdirAll(candidate, 0o755); err == nil {
			return candidate
		}
	}
	return candidates[len(candidates)-1]
}

func loginStatePath() string {
	return filepath.Join(pluginDataDir(), loginStateFile)
}

func readLoginState() (loginState, bool) {
	raw, err := os.ReadFile(loginStatePath())
	if err != nil {
		return loginState{}, false
	}
	var state loginState
	if err := json.Unmarshal(raw, &state); err != nil {
		return loginState{}, false
	}
	return state, true
}

func writeLoginState(state loginState) error {
	dir := pluginDataDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(loginStatePath(), raw, 0o600)
}

func clearLoginState() {
	_ = os.Remove(loginStatePath())
}

func tailFile(path string, limit int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(raw))
	if len(text) <= limit {
		return text
	}
	return text[len(text)-limit:]
}

// startLogin 拉起一个脱离父进程的 `dws auth login --no-browser`，
// 抓出授权链接交给调用方展示，然后立刻返回。
func startLogin() (loginState, error) {
	if info, authErr := probeAuth(); authErr == nil && info.Authenticated {
		clearLoginState()
		return loginState{State: "done", Message: "钉钉已登录"}, nil
	}

	command, err := dwsCommand()
	if err != nil {
		return loginState{}, err
	}

	// 上一轮挂起的进程先清掉，避免两个登录流程抢回调端口。
	if previous, ok := readLoginState(); ok && previous.PID > 0 && processAlive(previous.PID) {
		_ = killProcess(previous.PID)
	}

	dir := pluginDataDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return loginState{}, fmt.Errorf("创建插件数据目录失败: %w", err)
	}
	logPath := filepath.Join(dir, loginLogFile)
	logFile, err := os.Create(logPath)
	if err != nil {
		return loginState{}, fmt.Errorf("创建登录日志失败: %w", err)
	}
	defer logFile.Close()

	args := append([]string{}, command[1:]...)
	args = append(args, "auth", "login", "--no-browser", "--format", "json")

	cmd := exec.Command(command[0], args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Dir = dir
	detachProcess(cmd)

	if err := cmd.Start(); err != nil {
		return loginState{}, fmt.Errorf("启动 dws auth login 失败: %w", err)
	}

	state := loginState{
		PID:       cmd.Process.Pid,
		StartedAt: formatCST(nowCST()),
		LogPath:   logPath,
		State:     "pending",
	}

	// 等授权链接出现；出现即返回，等不到也让上层先看到 pending。
	deadline := time.Now().Add(loginURLWait)
	for time.Now().Before(deadline) {
		if url := loginURLPattern.FindString(tailFile(logPath, 8192)); url != "" {
			state.URL = url
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if state.URL == "" {
		state.Message = "未在预期时间内拿到授权链接，可稍后刷新状态或重试"
	}

	// 父进程退出后子进程继续跑；这里不 Wait，避免阻塞本次调用。
	_ = writeLoginState(state)
	return state, nil
}

// loginStatus 汇总「登录态 + 挂起中的登录尝试」，并回收已完成的进程。
func loginStatus() map[string]any {
	info, authErr := probeAuth()

	state, hasState := readLoginState()
	pending := false
	if hasState && state.PID > 0 && processAlive(state.PID) {
		pending = true
	}

	// 授权完成后子进程会自己退出；这里把状态收敛，避免 UI 一直转圈。
	if hasState {
		if info.Authenticated {
			state.State = "done"
			state.URL = ""
			state.Message = "授权完成"
			pending = false
			_ = writeLoginState(state)
			if state.PID > 0 && processAlive(state.PID) {
				_ = killProcess(state.PID)
			}
		} else if !pending && state.State == "pending" {
			state.State = "failed"
			state.Message = firstNonEmpty(
				lastMeaningfulLogLine(state.LogPath),
				"登录进程已退出但未拿到授权，请重试",
			)
			state.URL = ""
			_ = writeLoginState(state)
		}
	}

	result := map[string]any{
		"authenticated": info.Authenticated,
		"user_name":     info.Name,
		"corp_name":     info.CorpName,
		"pending":       pending,
	}
	if hasState {
		result["login"] = state
	} else {
		result["login"] = nil
	}
	if authErr != nil && !info.Authenticated {
		result["reason"] = authErr.Error()
	}
	return result
}

func cancelLogin() map[string]any {
	state, ok := readLoginState()
	if !ok {
		return map[string]any{"cancelled": false, "message": "没有进行中的登录"}
	}
	alive := state.PID > 0 && processAlive(state.PID)
	if alive {
		_ = killProcess(state.PID)
	}
	state.State = "cancelled"
	state.URL = ""
	state.Message = "已取消登录"
	_ = writeLoginState(state)
	return map[string]any{"cancelled": alive, "message": state.Message}
}

func lastMeaningfulLogLine(path string) string {
	tail := tailFile(path, 2048)
	if tail == "" {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(tail), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if line == "" {
			continue
		}
		return clipText(line, 200)
	}
	return ""
}
