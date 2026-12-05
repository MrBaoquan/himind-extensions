package main

import (
	"os"
	"strings"
	"testing"
)

func TestStreamMaterialCombinesGroupAndSelectedPrivateExcerpt(t *testing.T) {
	root, workspace := t.TempDir(), t.TempDir()
	group := feedbackSource{ConversationID: "exhibit-group", Mode: "project", Product: "展项工作台",
		ProductVersion: "2.1", ProjectID: "exhibit", Actions: &streamFeedbackActions{ProductAnswer: true, FollowUp: true, Feedback: true}}
	materialBroker(t, func(capability string, args map[string]any) (any, int) {
		switch capability {
		case "workspace.registry.project.list":
			return agentWorkspaceSnapshot{Revision: "fixture", Projects: []agentWorkspaceProject{{ID: "exhibit", Status: "active", Name: "展项"}},
				Workspaces: []agentWorkspaceBinding{{ID: "exhibit-dir", ProjectID: "exhibit", Path: workspace}}}, 200
		case "workspace.registry.context.get":
			return map[string]any{"matched": false}, 200
		case "media.text.generate":
			prompt := args["prompt"].(string)
			if !strings.Contains(prompt, "建工程公开流程") || !strings.Contains(prompt, "2.1") ||
				strings.Contains(prompt, "验收资源已到") || strings.Contains(prompt, "direct-peer") {
				t.Fatalf("model received wrong scope: %s", prompt)
			}
			return map[string]any{"text": `{"state":"draft","answer":"在工作台点击新建工程。","suggestion":true,"citations":[1],"follow_up":"核对资源 v2，等待设计组。","chat_draft":"你好。"}`}, 200
		default:
			t.Fatalf("unexpected capability %s", capability)
			return nil, 404
		}
	})
	must := func(value any, err error) any {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	must(saveFeedbackSource(root, group))
	must(saveSupportArticle(root, feedbackInput{ConversationID: group.ConversationID, Article: &supportArticle{
		Title: "建工程", Version: "2.1", URL: "https://example.test/new", Text: "建工程公开流程",
	}}))
	groupMessage := &streamFeedbackMaterial{SubscriptionID: "sub", Kind: "group", OrganizationID: "org", AccountID: "account"}
	groupMessage.Message.RequestID, groupMessage.Message.MessageID = "group-request", "group-message"
	groupMessage.Message.ConversationID, groupMessage.Message.SenderID = group.ConversationID, "group-peer"
	groupMessage.Message.Text = "2.1 怎么建工程？建议添模板。资源 v2 等待设计组。"
	stage := func(material *streamFeedbackMaterial) string {
		return must(stageStreamFeedback(root, material)).(map[string]any)["feedback_id"].(string)
	}
	id := stage(groupMessage)
	draft := must(generateSupportReply(root, feedbackInput{FeedbackID: id})).(supportReply)
	if draft.State != "draft" || len(draft.References) != 1 || !draft.Promoted || draft.FollowUp == "" || draft.ChatDraft != "" {
		t.Fatalf("mixed intents violated the group settings: %+v", draft)
	}
	private := *groupMessage
	private.Kind = "direct"
	private.Message.RequestID, private.Message.MessageID = "private-request", "private-message"
	private.Message.ConversationID, private.Message.SenderID = "private-conversation", "direct-peer"
	private.Message.Text = "验收资源已到，版本 v2，等待设计组确认。"
	if _, err := stageStreamFeedback(root, &private); err == nil {
		t.Fatal("accepted private material containing sender identity")
	}
	private.Message.SenderID = ""
	privateID := stage(&private)
	if stage(&private) != privateID || stage(groupMessage) != id {
		t.Fatal("repeated stream staging changed a candidate's identity")
	}
	changed := private
	changed.Message.Text += " 不应在重试时追加"
	if _, err := stageStreamFeedback(root, &changed); err == nil {
		t.Fatal("private retry silently modified the selected excerpt")
	}
	if _, err := generateSupportReply(root, feedbackInput{FeedbackID: privateID}); err == nil {
		t.Fatal("private material can enter group model processing")
	}
	item := must(confirmFeedback(root, feedbackInput{FeedbackIDs: []string{id, privateID}, ProjectID: "exhibit",
		Title: "核对展项资源", Notes: draft.FollowUp, Kind: "requirement"})).(workItem)
	retry := must(confirmFeedback(root, feedbackInput{FeedbackIDs: []string{privateID}, ProjectID: "exhibit",
		Title: "重复确认", Kind: "requirement"})).(workItem)
	prepared := must(prepareFeedbackHandoff(root, feedbackInput{WorkItemID: item.ID, ProjectID: "exhibit", Route: "mission",
		WorkspaceID: "exhibit-dir", Permission: "workspace_write"})).(map[string]any)["handoff"].(feedbackHandoff)
	if item.ID != retry.ID || !strings.Contains(prepared.Draft, "验收资源已到") || !strings.Contains(prepared.Draft, "等待设计组") ||
		len(prepared.MessageRefs) != 2 || prepared.MessageRefs[1] != "workbench:material:"+privateID {
		t.Fatalf("work item or handoff missing staged evidence: %+v %+v", retry, prepared)
	}
	raw, err := os.ReadFile(workItemsPath(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"private-conversation", "private-message", "direct-peer"} {
		if strings.Contains(prepared.Draft, forbidden) || strings.Contains(string(raw), forbidden) {
			t.Fatalf("private metadata escaped inbox: %s", forbidden)
		}
	}
}
