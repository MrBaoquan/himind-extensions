package main

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/MrBaoquan/himind-extensions/sdk/capability"
)

// 决策模型是工作台级设置：所有会话默认共用，模型只负责在候选规则中选一条，
// 答案仍取已核准规则的正文。
type decisionSettings struct {
	Enabled       bool    `json:"enabled"`
	Service       string  `json:"service,omitempty"`
	Model         string  `json:"model,omitempty"`
	Fallback      string  `json:"fallback,omitempty"`
	MinConfidence float64 `json:"min_confidence,omitempty"`
	CacheTTLHours int     `json:"cache_ttl_hours,omitempty"`
	UpdatedAt     string  `json:"updated_at,omitempty"`
}

func defaultDecisionSettings() decisionSettings {
	return decisionSettings{Fallback: "none", MinConfidence: 0.75, CacheTTLHours: 168}
}

func normalizeDecisionSettings(settings decisionSettings) decisionSettings {
	settings.Service = strings.TrimSpace(settings.Service)
	settings.Model = strings.TrimSpace(settings.Model)
	settings.Fallback = strings.TrimSpace(settings.Fallback)
	if settings.Fallback == "" {
		settings.Fallback = "none"
	}
	if settings.MinConfidence == 0 {
		settings.MinConfidence = 0.75
	}
	if settings.CacheTTLHours == 0 {
		settings.CacheTTLHours = 168
	}
	return settings
}

func readDecisionSettings(root string) (decisionSettings, error) {
	file, err := readWorkItems(root)
	if err != nil {
		return decisionSettings{}, err
	}
	return normalizeDecisionSettings(file.Decision), nil
}

func validateDecisionSettings(settings decisionSettings) (decisionSettings, error) {
	settings = normalizeDecisionSettings(settings)
	if len(settings.Service) > 80 || len(settings.Model) > 160 {
		return settings, errors.New("决策模型的服务或模型名称过长")
	}
	if (settings.Service == "") != (settings.Model == "") {
		return settings, errors.New("决策模型的服务与模型需同时填写，或都留空跟随 Agent 默认")
	}
	if settings.Fallback != "none" && settings.Fallback != "configured" {
		return settings, errors.New("决策模型的回退策略无效")
	}
	if settings.MinConfidence < 0 || settings.MinConfidence > 1 {
		return settings, errors.New("最低置信度需在 0 到 1 之间")
	}
	if settings.CacheTTLHours < 0 || settings.CacheTTLHours > 720 {
		return settings, errors.New("决策缓存时长需在 0 到 720 小时之间")
	}
	return settings, nil
}

func saveDecisionSettings(root string, settings decisionSettings) (decisionSettings, error) {
	settings, err := validateDecisionSettings(settings)
	if err != nil {
		return settings, err
	}
	unlock, err := lockRoot(root)
	if err != nil {
		return settings, err
	}
	defer unlock()
	file, err := readWorkItems(root)
	if err != nil {
		return settings, err
	}
	settings.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	file.Decision = settings
	if err := writeWorkItems(root, file); err != nil {
		return settings, err
	}
	return settings, nil
}

type decisionCandidate struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Version   string   `json:"version,omitempty"`
	Questions []string `json:"questions,omitempty"`
	rule      responseRule
}

func decisionCandidates(policy responsePolicy) []decisionCandidate {
	rules := append([]responseRule{}, policy.Rules...)
	rules = append(rules, approvedTopicRules(policy.Product)...)
	builtin, _ := builtinResponseRules(policy.Product)
	rules = append(rules, builtin...)
	seen := map[string]bool{}
	candidates := make([]decisionCandidate, 0, len(rules))
	for _, rule := range rules {
		key := strings.ToLower(strings.TrimSpace(rule.Title)) + "\x00" + strings.TrimSpace(rule.Version)
		if seen[key] {
			continue
		}
		seen[key] = true
		candidates = append(candidates, decisionCandidate{
			ID:        "c" + strconv.Itoa(len(candidates)+1),
			Title:     rule.Title,
			Version:   rule.Version,
			Questions: rule.Questions,
			rule:      rule,
		})
	}
	return candidates
}

func isNoApprovedRuleReason(reason string) bool {
	return strings.Contains(reason, "没有可用于应答") || strings.Contains(reason, "缺少适用的核准答案")
}

type modelDecision struct {
	Decision    string  `json:"decision"`
	CandidateID string  `json:"candidate_id"`
	Confidence  float64 `json:"confidence"`
	Reason      string  `json:"reason"`
}

type decisionTextResult struct {
	Text string `json:"text"`
}

// 测试时可替换为本地桩，避免真实模型调用。
var invokeDecisionText = func(ctx context.Context, input map[string]any, out any) error {
	return capability.Invoke(ctx, "media.text.generate", input, out)
}

func decisionModelLabel(settings decisionSettings) string {
	if settings.Service == "" && settings.Model == "" {
		return "agent-default"
	}
	if settings.Model == "" {
		return settings.Service
	}
	if settings.Service == "" {
		return settings.Model
	}
	return settings.Service + "/" + settings.Model
}

func decideProductReply(policy responsePolicy, settings decisionSettings, text string) (responseDecision, bool) {
	candidates := decisionCandidates(policy)
	if len(candidates) == 0 {
		return responseDecision{}, false
	}
	payload := map[string]any{
		"product":    policy.Product,
		"version":    policy.Version,
		"question":   text,
		"candidates": candidates,
	}
	prompt, err := json.Marshal(payload)
	if err != nil {
		return responseDecision{}, false
	}
	system := "你是产品答疑路由器。只能从 candidates 中选择一条已核准规则，不得创作答案。" +
		"只输出一个 JSON 对象，不要 Markdown，不要额外文字。字段：decision（match、none、clarify）、" +
		"candidate_id（decision=match 时必填）、confidence（0 到 1）、reason（中文，不超过 80 字）。" +
		"问题涉及排期、承诺、赔偿、权限、多个意图或候选都不贴切时，返回 none 或 clarify。"
	input := map[string]any{
		"system": system, "prompt": string(prompt), "max_output_tokens": 300, "temperature": 0,
	}
	if settings.Service != "" {
		input["selection"] = map[string]any{
			"mode": "pinned", "service_id": settings.Service, "model": settings.Model,
		}
	}
	if settings.Fallback != "" {
		input["fallback"] = settings.Fallback
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var result decisionTextResult
	if err := invokeDecisionText(ctx, input, &result); err != nil {
		return responseDecision{}, false
	}
	parsed, err := parseModelDecision(result.Text)
	if err != nil || parsed.Decision != "match" || parsed.Confidence < settings.MinConfidence {
		return responseDecision{}, false
	}
	for _, candidate := range candidates {
		if candidate.ID != parsed.CandidateID {
			continue
		}
		rule := candidate.rule
		if strings.TrimSpace(rule.Answer) == "" {
			return responseDecision{}, false
		}
		return responseDecision{
			State: "product_reply", Answer: rule.Answer, Rule: &rule, Source: "model",
			Confidence: parsed.Confidence, Model: decisionModelLabel(settings),
			LatencyMS: time.Since(started).Milliseconds(),
		}, true
	}
	return responseDecision{}, false
}

func parseModelDecision(text string) (modelDecision, error) {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") {
		if _, rest, found := strings.Cut(text, "\n"); found {
			text = strings.TrimSpace(strings.TrimSuffix(rest, "```"))
		}
	}
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return modelDecision{}, errors.New("决策模型没有返回 JSON")
	}
	var parsed modelDecision
	if err := json.Unmarshal([]byte(text[start:end+1]), &parsed); err != nil {
		return modelDecision{}, err
	}
	return parsed, nil
}

func testDecision(root string, in feedbackInput) (any, error) {
	text := strings.TrimSpace(in.Text)
	if text == "" || len([]rune(text)) > 1500 {
		return nil, errors.New("请输入 1–1500 字的试跑消息")
	}
	policy, err := readResponsePolicy(root, in.ResponseScope)
	if err != nil {
		return nil, err
	}
	settings, err := readDecisionSettings(root)
	if err != nil {
		return nil, err
	}
	if policy.Autonomous {
		decision := planAutonomousResponse(policy, settings, conversationResponseText(text, in.ResponseScope.Kind))
		result := map[string]any{
			"matched": decision.State == "product_reply", "state": decision.State, "source": decision.Source,
			"answer": decision.Answer, "message_suggestion": decision.Suggestion, "reason": decision.Reason,
		}
		if decision.Rule != nil {
			result["title"] = decision.Rule.Title
			result["reference_url"] = decision.Rule.ReferenceURL
		}
		if decision.Source == "model" {
			result["model"], result["confidence"], result["latency_ms"] = decision.Model, decision.Confidence, decision.LatencyMS
		}
		return result, nil
	}
	if !settings.Enabled {
		return map[string]any{"matched": false, "reason": "决策模型未开启"}, nil
	}
	decision, ok := decideProductReply(policy, settings, text)
	if !ok {
		return map[string]any{"matched": false, "reason": "未命中候选规则"}, nil
	}
	return map[string]any{
		"matched": true, "title": decision.Rule.Title, "answer": decision.Answer,
		"confidence": decision.Confidence, "model": decision.Model, "latency_ms": decision.LatencyMS,
	}, nil
}
