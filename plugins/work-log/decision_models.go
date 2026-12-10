package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
)

// 工作台只读取 AI 服务目录的展示字段，不读取或返回任何加密密钥。
type aiServiceEntry struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"display_name"`
	Model       string   `json:"model"`
	Models      []string `json:"models"`
}

type decisionModelService struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Models []string `json:"models"`
}

func agentAIServicesPath() (string, error) {
	home := os.Getenv("HIMIND_AGENT_HOME")
	if home == "" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return "", errors.New("找不到本机 Agent 目录")
		}
		home = filepath.Join(base, "HiMindAgent")
	}
	candidates := []string{
		filepath.Join(home, "ai-services.json"),
		filepath.Join(home, "profiles", "production", "ai-services.json"),
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", errors.New("找不到本机 AI 服务配置，请先在 Agent 的 AI 连接中配置服务")
}

func listDecisionModels() (any, error) {
	path, err := agentAIServicesPath()
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("读取本机 AI 服务配置失败")
	}
	var services map[string]aiServiceEntry
	if err := json.Unmarshal(body, &services); err != nil {
		return nil, errors.New("本机 AI 服务配置不是合法 JSON")
	}
	rows := make([]decisionModelService, 0, len(services))
	for id, service := range services {
		models := make([]string, 0, len(service.Models)+1)
		seen := map[string]bool{}
		for _, model := range append([]string{service.Model}, service.Models...) {
			if model == "" || seen[model] {
				continue
			}
			seen[model] = true
			models = append(models, model)
		}
		if len(models) == 0 {
			continue
		}
		name := service.DisplayName
		if name == "" {
			name = id
		}
		rows = append(rows, decisionModelService{ID: id, Name: name, Models: models})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	if len(rows) == 0 {
		return nil, errors.New("本机还没有已配置模型的服务")
	}
	return map[string]any{"services": rows}, nil
}
