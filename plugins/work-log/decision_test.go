package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stubDecisionText(t *testing.T, reply string, failure error, calls *int) {
	t.Helper()
	original := invokeDecisionText
	invokeDecisionText = func(_ context.Context, _ map[string]any, out any) error {
		*calls = *calls + 1
		if failure != nil {
			return failure
		}
		result, ok := out.(*decisionTextResult)
		if !ok {
			t.Fatalf("unexpected output type %T", out)
		}
		result.Text = reply
		return nil
	}
	t.Cleanup(func() { invokeDecisionText = original })
}

func decisionTestRoot(t *testing.T) (string, responseScope) {
	t.Helper()
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org-1", AccountID: "account-1", ConversationID: "conversation-1"}
	if _, err := saveResponsePolicy(root, scope, responsePolicy{
		Product: "HiMind SVN", ProductAnswer: true, Rules: []responseRule{projectFormRule},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := saveDecisionSettings(root, decisionSettings{Enabled: true, Service: "opencode-go", Model: "jev"}); err != nil {
		t.Fatal(err)
	}
	return root, scope
}

func TestDecisionSettingsPersistAndValidate(t *testing.T) {
	root := t.TempDir()
	settings, err := readDecisionSettings(root)
	if err != nil || settings.Enabled || settings.Fallback != "none" || settings.MinConfidence != 0.75 || settings.CacheTTLHours != 168 {
		t.Fatalf("defaults = %+v, err = %v", settings, err)
	}
	saved, err := saveDecisionSettings(root, decisionSettings{Enabled: true, Service: "opencode-go", Model: "jev", MinConfidence: 0.8, CacheTTLHours: 24})
	if err != nil || !saved.Enabled || saved.UpdatedAt == "" {
		t.Fatalf("saved = %+v, err = %v", saved, err)
	}
	reloaded, err := readDecisionSettings(root)
	if err != nil || reloaded.Service != "opencode-go" || reloaded.Model != "jev" || reloaded.MinConfidence != 0.8 {
		t.Fatalf("reloaded = %+v, err = %v", reloaded, err)
	}
	if _, err := saveDecisionSettings(root, decisionSettings{MinConfidence: 1.5}); err == nil {
		t.Fatal("invalid confidence accepted")
	}
	if _, err := saveDecisionSettings(root, decisionSettings{Fallback: "surprise"}); err == nil {
		t.Fatal("invalid fallback accepted")
	}
}

func TestDecisionModelMatchesParaphrase(t *testing.T) {
	root, _ := decisionTestRoot(t)
	calls := 0
	stubDecisionText(t, `{"decision":"match","candidate_id":"c1","confidence":0.9,"reason":"问法不同但意图一致"}`, nil, &calls)
	decision, err := planStreamResponse(root, gapMaterial("message-1", "设计那边还需要填项目表吗"))
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || decision.State != "product_reply" || decision.Source != "model" ||
		decision.Rule == nil || decision.Rule.Title != projectFormRule.Title ||
		decision.Confidence != 0.9 || decision.LatencyMS < 0 {
		t.Fatalf("decision = %+v, calls = %d", decision, calls)
	}
}

func TestDecisionModelRejectsLowConfidenceOrUnknownCandidate(t *testing.T) {
	root, _ := decisionTestRoot(t)
	for name, reply := range map[string]string{
		"low":     `{"decision":"match","candidate_id":"c1","confidence":0.4}`,
		"unknown": `{"decision":"match","candidate_id":"c99","confidence":0.9}`,
		"none":    `{"decision":"none","confidence":0.9}`,
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			stubDecisionText(t, reply, nil, &calls)
			decision, err := planStreamResponse(root, gapMaterial("message-"+name, "设计那边还需要填项目表吗"))
			if err != nil || decision.State != "manual_review" || decision.Source != "" {
				t.Fatalf("decision = %+v, err = %v", decision, err)
			}
		})
	}
}

func TestDecisionModelFailureFallsBackToManual(t *testing.T) {
	root, _ := decisionTestRoot(t)
	calls := 0
	stubDecisionText(t, "", errors.New("model unavailable"), &calls)
	decision, err := planStreamResponse(root, gapMaterial("message-1", "设计那边还需要填项目表吗"))
	if err != nil || decision.State != "manual_review" || calls != 1 {
		t.Fatalf("decision = %+v, err = %v, calls = %d", decision, err, calls)
	}
}

func TestDecisionModelsReadsAgentServices(t *testing.T) {
	home := t.TempDir()
	body := `{"opencode-go":{"id":"opencode-go","display_name":"OpenCode Go","model":"deepseek-v4.1-flash","models":["gemini-4-argon"],"encrypted_api_key":"secret"}}`
	if err := os.WriteFile(filepath.Join(home, "ai-services.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HIMIND_AGENT_HOME", home)
	result, err := listDecisionModels()
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(result)
	text := string(encoded)
	if !strings.Contains(text, "opencode-go") || !strings.Contains(text, "gemini-4-argon") || !strings.Contains(text, "deepseek-v4.1-flash") {
		t.Fatalf("catalog = %s", text)
	}
	if strings.Contains(text, "secret") {
		t.Fatalf("catalog leaked credentials: %s", text)
	}
}

func TestDecisionCandidatesIncludeApprovedTopics(t *testing.T) {
	candidates := decisionCandidates(responsePolicy{})
	if len(candidates) < 10 {
		t.Fatalf("candidates = %d, want at least 10", len(candidates))
	}
	found := false
	for _, candidate := range candidates {
		if candidate.rule.TopicID == "svn.exhibit.checkout" {
			found = true
			if candidate.Title != "检出展项工程到本机" {
				t.Fatalf("checkout title = %q", candidate.Title)
			}
		}
	}
	if !found {
		t.Fatal("approved topic svn.exhibit.checkout not loaded")
	}
}

func TestDecisionModelSelectsApprovedTopic(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org-1", AccountID: "account-1", ConversationID: "conversation-1"}
	if _, err := saveResponsePolicy(root, scope, responsePolicy{Product: "HiMind SVN", ProductAnswer: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := saveDecisionSettings(root, decisionSettings{Enabled: true, Service: "opencode-go", Model: "jev"}); err != nil {
		t.Fatal(err)
	}
	candidateID := ""
	for _, candidate := range decisionCandidates(responsePolicy{Product: "HiMind SVN"}) {
		if candidate.rule.TopicID == "svn.exhibit.checkout" {
			candidateID = candidate.ID
			break
		}
	}
	if candidateID == "" {
		t.Fatal("checkout candidate missing")
	}
	calls := 0
	stubDecisionText(t, `{"decision":"match","candidate_id":"`+candidateID+`","confidence":0.88}`, nil, &calls)
	decision, err := planStreamResponse(root, gapMaterial("message-1", "工程怎么下载到电脑上"))
	if err != nil || decision.State != "product_reply" || decision.Rule == nil ||
		decision.Rule.TopicID != "svn.exhibit.checkout" {
		t.Fatalf("decision = %+v, err = %v", decision, err)
	}
}

func TestDecisionDisabledSkipsModel(t *testing.T) {
	root, _ := decisionTestRoot(t)
	if _, err := saveDecisionSettings(root, decisionSettings{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	stubDecisionText(t, `{"decision":"match","candidate_id":"c1","confidence":0.9}`, nil, &calls)
	decision, err := planStreamResponse(root, gapMaterial("message-1", "设计那边还需要填项目表吗"))
	if err != nil || decision.State != "manual_review" || calls != 0 {
		t.Fatalf("decision = %+v, err = %v, calls = %d", decision, err, calls)
	}
}
