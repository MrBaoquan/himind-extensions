package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
	"github.com/MrBaoquan/himind-extensions/sdk/jsonrpc"
)

func TestAccountMentionTriage(t *testing.T) {
	created := time.Date(2026, 12, 7, 8, 53, 47, 0, time.FixedZone("UTC+8", 8*3600))
	for _, fixture := range []struct {
		text, date string
		review     bool
	}{
		{"@示例用户 种子的旅行,今天可以调试吗", "2026-12-07", false},
		{"@示例用户 请核对展项资源", "", false},
		{"@示例用户 明天能否检查展项设备？", "2026-12-08", false},
		{"@示例用户 今天可以调试一下吗", "", true},
		{"@示例用户 种子的旅行调试好了吗", "", true},
		{"@示例用户 谁负责调试种子的旅行", "", true},
		{"@示例用户 请问如何提交 SVN", "", true},
		{"@示例用户 请你不要调试种子的旅行", "", true},
	} {
		t.Run(fixture.text, func(t *testing.T) {
			got := organizeMentionText(fixture.text, created, created.Unix()+1)
			if (got.reviewReason != "") != fixture.review || got.date != fixture.date {
				t.Fatalf("unexpected decision: %+v", got)
			}
		})
	}
	if got := organizeMentionText("请核对展项资源", created, created.Unix()+3600); got.reviewReason == "" {
		t.Fatalf("delayed event advanced to a task: %+v", got)
	}
}

func TestAccountMentionPersistsWorkAndPreservesExistingItem(t *testing.T) {
	root := t.TempDir()
	material := &streamFeedbackMaterial{SubscriptionID: "stream-account", Kind: "group", OrganizationID: "org", AccountID: "account"}
	material.Message.ConversationID, material.Message.MessageID = "fixture-group", "fixture-message"
	material.Message.RequestID, material.Message.SenderID = "fixture-request", "fixture-sender"
	material.Message.Text = "@示例用户 种子的旅行,今天可以调试吗"
	material.Message.ReceivedAt, material.Message.OccurredAtMS = 1796604828, 1796604827000
	message := productfeedback.Message{Platform: "dingtalk", OrganizationID: "org", AccountID: "account",
		ConversationID: "fixture-group", MessageID: "fixture-message"}
	id := message.Key()
	if value, err := organizeChannelMessage(root, material); err != nil || value.(map[string]any)["state"] != "review" {
		t.Fatalf("initial organization: %v, %v", value, err)
	}
	file, err := readWorkItems(root)
	if err != nil || len(file.Items) != 0 || file.Feedback.Origins[id].SuggestedDate != "2026-12-07" ||
		file.Feedback.Messages[id].Title != "调试种子的旅行" || file.Feedback.Origins[id].RequestID != "fixture-request" {
		t.Fatalf("work suggestion or source missing: %+v, %v", file, err)
	}
	if _, err := confirmFeedback(root, feedbackInput{FeedbackIDs: []string{id}, Kind: "follow_up",
		Title: "调试种子的旅行", ScheduledFor: "2026-12-07", Unassigned: true}); err != nil {
		t.Fatal(err)
	}
	file, err = readWorkItems(root)
	if err != nil || len(file.Items) != 1 || file.Items[0].ScheduledFor != "2026-12-07" {
		t.Fatalf("confirmed work item: %+v, %v", file, err)
	}
	file.Items[0].Title, file.Items[0].ScheduledFor, file.Items[0].Status = "人工标题", "2026-12-09", "in_progress"
	if err := writeWorkItems(root, file); err != nil {
		t.Fatal(err)
	}
	if _, err := organizeChannelMessage(root, material); err != nil {
		t.Fatal(err)
	}
	latest, err := readWorkItems(root)
	if err != nil || !reflect.DeepEqual(latest.Items, file.Items) {
		t.Fatalf("replay changed manual edits: %+v, %v", latest.Items, err)
	}
	material.Message.MessageID, material.Message.RequestID = "different-message", "different-request"
	material.Message.Text = "谁负责调试？"
	if value, err := organizeChannelMessage(root, material); err != nil || value.(map[string]any)["state"] != "review" {
		t.Fatalf("ambiguous message should wait: %v, %v", value, err)
	}
	material.Kind = "direct"
	material.Message.MessageID = "private-message"
	material.Message.RequestID = "private-request"
	material.Message.Text = "请核对私聊中的演示资料"
	result, err := organizeChannelMessage(root, material)
	if err != nil {
		t.Fatal(err)
	}
	privateFile, err := readWorkItems(root)
	if err != nil || len(privateFile.Items) != 1 {
		t.Fatalf("private organization: %v %v", privateFile.Items, err)
	}
	privateID := result.(map[string]any)["feedback_id"].(string)
	if privateFile.Feedback.Messages[privateID].Title != "私聊跟进 · 核对" ||
		privateFile.Feedback.Messages[privateID].Text != "" ||
		privateFile.Feedback.Messages[privateID].ConversationID != "" ||
		!privateFile.Feedback.Origins[privateID].Private {
		t.Fatal("private source or summary was not minimized")
	}
	handoff := buildFeedbackHandoff(privateFile.Feedback, workItem{FeedbackIDs: []string{privateID}}, feedbackInput{}, "fixture")
	if !reflect.DeepEqual(handoff.MessageRefs, []string{"workbench:material:" + privateID}) {
		t.Fatalf("unexpected private handoff references: %v", handoff.MessageRefs)
	}
	t.Setenv("HIMIND_CHANNEL_ORGANIZER", "")
	if _, rpcErr := handleFeedback(jsonrpc.Request{Method: backgroundOrganizeCapability}); rpcErr == nil {
		t.Fatal("unfenced capability call accepted")
	}
	if _, rpcErr := handleFeedback(jsonrpc.Request{Method: desktopStreamStatusCapability}); rpcErr == nil {
		t.Fatal("unfenced status call accepted")
	}
	rows, err := desktopStreamStatuses(root, []string{"stream-account"})
	if err != nil || len(rows) != 3 {
		t.Fatalf("expected three stored source outcomes: %+v %v", rows, err)
	}
	byRequest := map[string]desktopStreamStatus{}
	for _, row := range rows {
		byRequest[row.RequestID] = row
	}
	if byRequest["fixture-request"].WorkItemID != file.Items[0].ID ||
		!byRequest["different-request"].Pending ||
		!byRequest["private-request"].Pending || byRequest["private-request"].WorkItemID != "" {
		t.Fatalf("wrong destination references: %+v", rows)
	}
	data, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(data), "私聊中的演示资料") || strings.Contains(string(data), "fixture-sender") {
		t.Fatalf("status leaked original message: %s %v", data, err)
	}
	empty, err := desktopStreamStatuses(root, []string{"other-account"})
	if err != nil || len(empty) != 0 {
		t.Fatalf("other account received outcomes: %+v %v", empty, err)
	}
}

func TestAccountMentionReusesPreviouslyConfirmedFeedback(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HIMIND_PLUGIN_DATA_ROOT", root)
	t.Setenv("HIMIND_PLUGIN_DATA_DIR", root)
	materialBroker(t, func(capability string, _ map[string]any) (any, int) {
		if capability != "workspace.registry.project.list" {
			t.Fatalf("unexpected capability %s", capability)
		}
		return agentWorkspaceSnapshot{Revision: "fixture", Projects: []agentWorkspaceProject{}, Workspaces: []agentWorkspaceBinding{}}, 200
	})
	const organization, account, group = "fixture-org", "fixture-account", "fixture-group"
	if _, err := saveFeedbackSource(root, feedbackSource{ConversationID: group}); err != nil {
		t.Fatal(err)
	}
	message := productfeedback.Message{Platform: "dingtalk", OrganizationID: organization, AccountID: account,
		ConversationID: group, MessageID: "msg", Title: "种子的旅行现场调试", Kind: "requirement"}
	batch := productfeedback.Response{OrganizationID: organization, AccountID: account, Messages: []productfeedback.Message{message}}
	if _, err := storeFeedbackBatch(root, group, batch); err != nil {
		t.Fatal(err)
	}
	value, err := confirmFeedback(root, feedbackInput{FeedbackIDs: []string{message.Key()}, Title: "正式待办", Kind: "follow_up"})
	if err != nil {
		t.Fatal(err)
	}
	item := value.(workItem)
	material := &streamFeedbackMaterial{SubscriptionID: "stream", Kind: "group", OrganizationID: organization, AccountID: account}
	material.Message.ConversationID, material.Message.MessageID = group, message.MessageID
	material.Message.SenderID, material.Message.RequestID = "sender", "request"
	material.Message.Text = "种子的旅行,今天可以调试吗"
	res, err := organizeChannelMessage(root, material)
	if err != nil || res.(map[string]any)["work_item_id"] != item.ID {
		t.Fatalf("manual item was not reused: %v, %v", res, err)
	}
	rows, err := desktopStreamStatuses(root, []string{"stream"})
	if err != nil || len(rows) != 1 || rows[0].WorkItemID != item.ID || rows[0].RequestID != "request" {
		t.Fatalf("existing work item has no stream destination: %+v %v", rows, err)
	}
	const date = "2026-12-07"
	const evidence = "模拟证据：已现场核对展项运行"
	log := feedbackInput{WorkItemID: item.ID, Date: date, Stage: "验证", Evidence: evidence}
	if _, err := feedbackLog(root, log); err != nil {
		t.Fatalf("existing work item cannot record results: %v", err)
	}
	if _, err := feedbackLog(root, log); err != nil {
		t.Fatal(err)
	}
	day, err := readDay(root, date)
	if err != nil || len(day.Entries) != 1 || day.Entries[0].Summary != evidence ||
		!reflect.DeepEqual(day.Entries[0].Refs, []ref{{Type: "work_item", Value: item.ID}}) {
		t.Fatalf("result did not link to the original work item: %+v, %v", day, err)
	}
}
