package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
)

func TestAutonomousResponseUsesOneCallAndOnlyApprovedText(t *testing.T) {
	policy := responsePolicy{
		Autonomous: true, ProductAnswer: true, SmallTalk: true, Product: "夹具", Version: "1.2.3",
		Rules: []responseRule{
			{Title: "入口", Version: "1.2.3", Questions: []string{"入口在哪"}, Answer: "在设置中查看。", ReferenceURL: "https://example.test/entry"},
			{Title: "旧版入口", Version: "1.2.2", Questions: []string{"旧版在哪"}, Answer: "旧版路径。", ReferenceURL: "https://example.test/old"},
		},
	}
	enabled := decisionSettings{Enabled: true, Fallback: "configured", MinConfidence: 0.75}
	oldInvoke := invokeDecisionText
	t.Cleanup(func() { invokeDecisionText = oldInvoke })
	const confident = `,"confidence":0.9,"mixed":false,"high_impact":false}`
	cases := []struct {
		name, question, output, state, kind string
		calls                               int
		disabled, failure, autonomousOnly   bool
	}{
		{name: "exact bypass", question: "入口在哪？", state: "product_reply", kind: replyFAQ, disabled: true},
		{name: "model selects approved FAQ", question: "在哪里进入设置", output: `{"intent":"faq","candidate_id":"c1"` + confident, state: "product_reply", kind: replyFAQ, calls: 1},
		{name: "model cannot select old FAQ", question: "在哪里进入设置", output: `{"intent":"faq","candidate_id":"c2"` + confident, state: "manual_review", calls: 1},
		{name: "deterministic version conflict", question: "1.2.2 的入口在哪", state: "manual_review"},
		{name: "multiple versions", question: "1.2.3 和 1.2.2 的入口一样吗", state: "manual_review"},
		{name: "mixed intent", question: "入口在哪？另外请帮忙检查。", state: "manual_review"},
		{name: "high impact", question: "请承诺明天上线", state: "manual_review"},
		{name: "model marks mixed", question: "什么时候可以使用这个功能", output: `{"intent":"faq","candidate_id":"c1","confidence":0.9,"mixed":true,"high_impact":false}`, state: "manual_review", calls: 1},
		{name: "model marks high impact", question: "什么时候可以使用这个功能", output: `{"intent":"acknowledge","confidence":0.9,"mixed":false,"high_impact":true}`, state: "manual_review", calls: 1},
		{name: "unavailable model", question: "在哪里进入设置", state: "manual_review", calls: 1, failure: true},
		{name: "disabled model", question: "在哪里进入设置", state: "manual_review", disabled: true},
		{name: "model attempts arbitrary text", question: "在哪里进入设置", output: `{"intent":"faq","candidate_id":"c1","answer":"我来负责"` + confident, state: "manual_review", calls: 1},
		{name: "malformed model output", question: "在哪里进入设置", output: "not json", state: "manual_review", calls: 1},
		{name: "unknown candidate", question: "在哪里进入设置", output: `{"intent":"faq","candidate_id":"missing"` + confident, state: "manual_review", calls: 1},
		{name: "clarify reproduction", question: "设置页打不开", output: `{"intent":"clarify","missing":"reproduction"` + confident, state: "prepared_reply", kind: replyReproduction, calls: 1},
		{name: "acknowledge", question: "谢谢！", output: `{"intent":"acknowledge"` + confident, state: "prepared_reply", kind: replyReceipt, calls: 1},
		{name: "work item suggestion", question: "建议保留打开的标签", output: `{"intent":"work_item","title":"保留标签"` + confident, state: "work_suggestion", calls: 1},
		{name: "autonomous only can suggest", question: "建议记住搜索条件", output: `{"intent":"work_item","title":"记住搜索条件"` + confident, state: "work_suggestion", calls: 1, autonomousOnly: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			invokeDecisionText = func(_ context.Context, input map[string]any, out any) error {
				calls++
				if input["fallback"] != "none" || strings.Contains(input["prompt"].(string), "旧版入口") {
					t.Errorf("unexpected model input: %+v", input)
				}
				out.(*decisionTextResult).Text = tc.output
				if tc.failure {
					return errors.New("fixture unavailable")
				}
				return nil
			}
			settings := enabled
			settings.Enabled = !tc.disabled
			casePolicy := policy
			if tc.autonomousOnly {
				casePolicy.ProductAnswer = false
				casePolicy.SmallTalk = false
			}
			decision := planAutonomousResponse(casePolicy, settings, tc.question)
			if calls != tc.calls || decision.State != tc.state || decision.ReplyKind != tc.kind {
				t.Fatalf("calls=%d decision=%+v", calls, decision)
			}
			if tc.kind == replyFAQ && (decision.Answer != policy.Rules[0].Answer || decision.Rule == nil || decision.Rule.ReferenceURL != policy.Rules[0].ReferenceURL) {
				t.Fatalf("unapproved answer or missing evidence: %+v", decision)
			}
		})
	}
}

func TestAutonomousModelSuggestionReplaysWithoutCreatingWorkItem(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org", AccountID: "account", ConversationID: "group"}
	policy, err := saveResponsePolicy(root, scope, responsePolicy{Autonomous: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saveDecisionSettings(root, decisionSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	modelCalls := 0
	materialBroker(t, func(capability string, _ map[string]any) (any, int) {
		if capability != "media.text.generate" {
			t.Errorf("unexpected capability %q", capability)
			return nil, 400
		}
		modelCalls++
		return map[string]any{"text": `{"intent":"work_item","title":"保留标签","confidence":0.95,"mixed":false,"high_impact":false}`}, 200
	})
	material := &streamFeedbackMaterial{Kind: "group", SubscriptionID: "subscription", OrganizationID: "org", AccountID: "account"}
	material.Message.RequestID, material.Message.ConversationID, material.Message.SenderID = "request", "group", "sender"
	material.Message.MessageID, material.Message.Text = "message", "建议保留标签"
	t.Setenv("HIMIND_CHANNEL_ORGANIZER", backgroundOrganizeCapability)
	staged, err := feedbackAction(backgroundOrganizeCapability, root, feedbackInput{Material: material})
	if err != nil || staged.(map[string]any)["state"] != "awaiting_response_decision" {
		t.Fatalf("organizer acted before classification: %+v err=%v", staged, err)
	}
	before, err := readWorkItems(root)
	if err != nil || len(before.Feedback.Messages) != 0 {
		t.Fatalf("an unclassified message entered the work queue: %+v err=%v", before.Feedback.Messages, err)
	}
	for range 2 {
		got, err := feedbackAction(backgroundOrganizeCapability, root, feedbackInput{Operation: "response", Material: material})
		if err != nil || got.(responseDecision).State != "work_suggestion" {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	}
	file, err := readWorkItems(root)
	if err != nil || modelCalls != 1 || len(file.Items) != 0 || len(file.Feedback.Messages) != 1 {
		t.Fatalf("calls=%d items=%d proposals=%d err=%v", modelCalls, len(file.Items), len(file.Feedback.Messages), err)
	}
	for id, proposal := range file.Feedback.Messages {
		if proposal.Title != "保留标签" || !file.Feedback.Origins[id].ModelSuggestion {
			t.Fatalf("incorrect persisted suggestion: %+v", proposal)
		}
	}
	if _, err := saveResponsePolicy(root, scope, policy); err != nil {
		t.Fatal(err)
	}
	got, err := planStreamResponse(root, material)
	if err != nil || modelCalls != 1 || got.State != "manual_review" || got.PilotSend {
		t.Fatalf("stale decision replayed: %+v calls=%d err=%v", got, modelCalls, err)
	}
}

func TestAutonomousSendRequiresCurrentBoundPolicyBeforeCallingBroker(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org", AccountID: "account", ConversationID: "explicit-test-group"}
	source := feedbackSource{Mode: "support", OrganizationID: scope.OrganizationID, AccountID: scope.AccountID, ConversationID: scope.ConversationID}
	if _, err := saveFeedbackSource(root, source); err != nil {
		t.Fatal(err)
	}
	if _, err := saveResponsePolicy(root, scope, responsePolicy{Autonomous: true, AutonomousSend: true, SmallTalk: true}); err == nil {
		t.Fatal("send policy was enabled before a group audience was configured")
	}
	source.GroupAudience = &feedbackGroupAudience{Mode: "selected", SenderIDs: []string{"member"}}
	if _, err := saveFeedbackGroupAudience(root, source); err != nil {
		t.Fatal(err)
	}
	policy, err := saveResponsePolicy(root, scope, responsePolicy{Autonomous: true, AutonomousSend: true, SmallTalk: true})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	materialBroker(t, func(capability string, input map[string]any) (any, int) {
		calls++
		if capability != productfeedback.ReplyCapability || input["conversation_id"] != scope.ConversationID || input["text"] != acknowledgeReceipt ||
			input["reply_kind"] != nil || input["policy_revision"] != nil {
			t.Errorf("incorrect child payload: %s %+v", capability, input)
		}
		return map[string]any{"sent": true, "message_id": "local-fixture-receipt"}, 200
	})
	request := productfeedback.ReplyRequest{OrganizationID: scope.OrganizationID, AccountID: scope.AccountID,
		ConversationID: scope.ConversationID, MessageID: "message", SenderID: "member", Text: acknowledgeReceipt}
	for _, change := range []func(*productfeedback.ReplyRequest){
		func(r *productfeedback.ReplyRequest) { r.AccountID = "other" },
		func(r *productfeedback.ReplyRequest) { r.ConversationID = "other" },
		func(r *productfeedback.ReplyRequest) { r.SenderID = "other" },
		func(r *productfeedback.ReplyRequest) { r.Text = "我会按时交付。" },
	} {
		invalid := request
		change(&invalid)
		if _, err := sendAutonomousReply(root, replyReceipt, policy.Revision, invalid); err == nil || calls != 0 {
			t.Fatalf("invalid send reached broker: %+v calls=%d err=%v", invalid, calls, err)
		}
	}
	if _, err := sendAutonomousReply(root, replyReceipt, policy.Revision, request); err != nil || calls != 1 {
		t.Fatalf("bounded fixture send: calls=%d err=%v", calls, err)
	}
	if _, err := saveResponsePolicy(root, scope, policy); err != nil {
		t.Fatal(err)
	}
	if _, err := sendAutonomousReply(root, replyReceipt, policy.Revision, request); err == nil || calls != 1 {
		t.Fatalf("stale send reached broker: calls=%d err=%v", calls, err)
	}
}
