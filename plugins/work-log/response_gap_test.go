package main

import (
	"strings"
	"testing"
)

func gapMaterial(messageID, text string) *streamFeedbackMaterial {
	material := &streamFeedbackMaterial{
		SubscriptionID: "sub-1", Kind: "group", OrganizationID: "org-1", AccountID: "account-1",
	}
	material.Message.ConversationID = "conversation-1"
	material.Message.SenderID = "sender-1"
	material.Message.MessageID = messageID
	material.Message.Text = text
	return material
}

func TestResponseGapAggregatesManualReview(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org-1", AccountID: "account-1", ConversationID: "conversation-1"}
	if _, err := saveResponsePolicy(root, scope, responsePolicy{
		Product: "HiMind SVN", Version: "1.2", ProductAnswer: true, Rules: []responseRule{projectFormRule},
	}); err != nil {
		t.Fatal(err)
	}

	first, err := feedbackAction(backgroundOrganizeCapability, root, feedbackInput{
		Operation: "response", Material: gapMaterial("message-1", "SVN 提交后钉钉没通知"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision, ok := first.(responseDecision); !ok || decision.State != "manual_review" {
		t.Fatalf("decision = %#v", first)
	}

	file, err := readWorkItems(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Feedback.Gaps) != 1 {
		t.Fatalf("gaps = %+v", file.Feedback.Gaps)
	}
	for _, gap := range file.Feedback.Gaps {
		if gap.Count != 1 || !strings.Contains(gap.Question, "SVN") || gap.Product != "HiMind SVN" ||
			gap.ConversationID != "conversation-1" || gap.Kind != "group" {
			t.Fatalf("gap = %+v", gap)
		}
	}

	// 同一条消息重投不重复计数。
	if _, err := feedbackAction(backgroundOrganizeCapability, root, feedbackInput{
		Operation: "response", Material: gapMaterial("message-1", "SVN 提交后钉钉没通知"),
	}); err != nil {
		t.Fatal(err)
	}
	file, _ = readWorkItems(root)
	for _, gap := range file.Feedback.Gaps {
		if gap.Count != 1 {
			t.Fatalf("redelivery counted again: %+v", gap)
		}
	}

	// 同一问法的新消息聚合成一条缺口。
	if _, err := feedbackAction(backgroundOrganizeCapability, root, feedbackInput{
		Operation: "response", Material: gapMaterial("message-2", "SVN 提交后钉钉没通知"),
	}); err != nil {
		t.Fatal(err)
	}
	file, _ = readWorkItems(root)
	if len(file.Feedback.Gaps) != 1 {
		t.Fatalf("gaps after second message = %+v", file.Feedback.Gaps)
	}
	for _, gap := range file.Feedback.Gaps {
		if gap.Count != 2 || len(gap.MessageIDs) != 2 {
			t.Fatalf("gap after second message = %+v", gap)
		}
	}
}

func TestResponseGapListSortsAndLimits(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org-1", AccountID: "account-1", ConversationID: "conversation-1"}
	if _, err := saveResponsePolicy(root, scope, responsePolicy{
		Product: "HiMind SVN", ProductAnswer: true, Rules: []responseRule{projectFormRule},
	}); err != nil {
		t.Fatal(err)
	}
	for _, message := range []struct{ id, text string }{
		{"message-1", "SVN 提交后钉钉没通知"},
		{"message-2", "SVN 提交后钉钉没通知"},
		{"message-3", "备份失败怎么重试"},
	} {
		if _, err := feedbackAction(backgroundOrganizeCapability, root, feedbackInput{
			Operation: "response", Material: gapMaterial(message.id, message.text),
		}); err != nil {
			t.Fatal(err)
		}
	}

	result, err := feedbackAction("work-log.feedback.gap.list", root, feedbackInput{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	payload, ok := result.(map[string]any)
	if !ok || payload["total"].(int) != 2 {
		t.Fatalf("payload = %#v", result)
	}
	gaps, ok := payload["gaps"].([]responseGapView)
	if !ok || len(gaps) != 2 || gaps[0].Count != 2 || gaps[1].Count != 1 {
		t.Fatalf("gaps = %#v", payload["gaps"])
	}
	if gaps[0].Question != "SVN 提交后钉钉没通知" || gaps[0].Kind != "group" || gaps[0].Product != "HiMind SVN" {
		t.Fatalf("first gap = %+v", gaps[0])
	}

	limited, err := feedbackAction("work-log.feedback.gap.list", root, feedbackInput{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	payload = limited.(map[string]any)
	if payload["total"].(int) != 2 || len(payload["gaps"].([]responseGapView)) != 1 {
		t.Fatalf("limited = %#v", limited)
	}
}

func TestResponseGapSkipsAnsweredAndDisabled(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org-1", AccountID: "account-1", ConversationID: "conversation-1"}
	if _, err := saveResponsePolicy(root, scope, responsePolicy{
		Product: "HiMind SVN", ProductAnswer: true, Rules: []responseRule{projectFormRule},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := feedbackAction(backgroundOrganizeCapability, root, feedbackInput{
		Operation: "response", Material: gapMaterial("message-3", "设计侧要填项目表吗"),
	}); err != nil {
		t.Fatal(err)
	}
	file, _ := readWorkItems(root)
	if len(file.Feedback.Gaps) != 0 {
		t.Fatalf("answered question recorded: %+v", file.Feedback.Gaps)
	}

	// 未开启产品答疑的会话即使进入人工判定，也不进入缺口统计。
	other := t.TempDir()
	disabled := responseScope{Kind: "group", OrganizationID: "org-2", AccountID: "account-2", ConversationID: "conversation-2"}
	if _, err := saveResponsePolicy(other, disabled, responsePolicy{
		Product: "HiMind SVN", ProductAnswer: false, SmallTalk: true, Rules: []responseRule{projectFormRule},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := feedbackAction(backgroundOrganizeCapability, other, feedbackInput{
		Operation: "response", Material: gapMaterial("message-4", "SVN 提交后钉钉没通知"),
	}); err != nil {
		t.Fatal(err)
	}
	file, _ = readWorkItems(other)
	if len(file.Feedback.Gaps) != 0 {
		t.Fatalf("disabled product answer recorded: %+v", file.Feedback.Gaps)
	}

	// 完全未开启应答时返回 no_reply，也不写缺口。
	off := t.TempDir()
	noReply := responseScope{Kind: "group", OrganizationID: "org-3", AccountID: "account-3", ConversationID: "conversation-3"}
	if _, err := saveResponsePolicy(off, noReply, responsePolicy{}); err != nil {
		t.Fatal(err)
	}
	decision, err := feedbackAction(backgroundOrganizeCapability, off, feedbackInput{
		Operation: "response", Material: gapMaterial("message-5", "SVN 提交后钉钉没通知"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan, ok := decision.(responseDecision); !ok || plan.State != "no_reply" {
		t.Fatalf("decision = %#v", decision)
	}
	file, _ = readWorkItems(off)
	if len(file.Feedback.Gaps) != 0 {
		t.Fatalf("no_reply recorded: %+v", file.Feedback.Gaps)
	}
}
