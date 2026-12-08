package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
)

func TestAutomaticSmallTalkReplyUsesOnlyBoundCapabilityBroker(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org", AccountID: "account", ConversationID: smallTalkPilotConversationID}
	if _, err := saveFeedbackSource(root, feedbackSource{ConversationID: scope.ConversationID,
		OrganizationID: scope.OrganizationID, AccountID: scope.AccountID, Mode: "support"}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls++
		if request.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Errorf("authorization header = %q", request.Header.Get("Authorization"))
		}
		var payload struct {
			Capability string                       `json:"capability"`
			Input      productfeedback.ReplyRequest `json:"input"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.Capability != productfeedback.ReplyCapability || payload.Input.ConversationID != scope.ConversationID ||
			payload.Input.MessageID != "message-17" || payload.Input.SenderID != "sender-2" {
			t.Fatalf("broker request = %+v", payload)
		}
		_, _ = writer.Write([]byte(`{"result":{"sent":true,"message_id":"sent-18"}}`))
	}))
	defer server.Close()
	t.Setenv("HIMIND_CAPABILITY_BROKER_URL", server.URL+"/invoke")
	t.Setenv("HIMIND_CAPABILITY_BROKER_TOKEN", "fixture-token")
	request := productfeedback.ReplyRequest{
		OrganizationID: scope.OrganizationID, AccountID: scope.AccountID, ConversationID: scope.ConversationID,
		MessageID: "message-17", SenderID: "sender-2", Text: "谢谢，周末愉快！",
	}
	if _, err := sendAutomaticSmallTalkReply(root, request); err == nil || calls != 0 {
		t.Fatalf("reply attempted while the policy was off: calls=%d error=%v", calls, err)
	}
	policy, err := saveResponsePolicy(root, scope, responsePolicy{SmallTalk: true, SmallTalkAutoSend: true})
	if err != nil {
		t.Fatal(err)
	}
	outsidePilot := request
	outsidePilot.ConversationID = "other-group"
	if _, err := sendAutomaticSmallTalkReply(root, outsidePilot); err == nil || calls != 0 {
		t.Fatalf("reply attempted in another group: calls=%d error=%v", calls, err)
	}
	receipt, err := sendAutomaticSmallTalkReply(root, request)
	if err != nil || !receipt.(productfeedback.ReplyReceipt).Sent || calls != 1 {
		t.Fatalf("receipt=%+v calls=%d error=%v", receipt, calls, err)
	}
	invalidText := request
	invalidText.Text = "我已经完成工作台修复了 https://example.invalid"
	if _, err := sendAutomaticSmallTalkReply(root, invalidText); err == nil || calls != 1 {
		t.Fatalf("non-small-talk request sent: calls=%d error=%v", calls, err)
	}
	policy.SmallTalkAutoSend = false
	if _, err := saveResponsePolicy(root, scope, policy); err != nil {
		t.Fatal(err)
	}
	if _, err := sendAutomaticSmallTalkReply(root, request); err == nil || calls != 1 {
		t.Fatalf("reply attempted after switching the policy off: calls=%d error=%v", calls, err)
	}
}

func TestSupportGroupDraftAndRequirementKeepSeparateHistories(t *testing.T) {
	root := t.TempDir()
	group := feedbackSource{ConversationID: "product-group", Mode: "support", Product: "HiMind", ProductVersion: "0.3.94"}
	mixed := productfeedback.Message{Platform: "dingtalk", OrganizationID: "org", AccountID: "account",
		ConversationID: group.ConversationID, MessageID: "mixed", Kind: "requirement", Title: "工作日志",
		Text: "工作日志在哪？建议记住上次的标签。"}
	suggestion := mixed
	suggestion.MessageID, suggestion.Text = "suggestion", "建议工作日志记住上次的标签。"
	unknown := mixed
	unknown.MessageID, unknown.Text = "unknown", "工作日志的密钥怎么轮换？"
	invalid := mixed
	invalid.MessageID, invalid.Text = "invalid", "工作日志的引用无效。"
	batch := productfeedback.Response{OrganizationID: "org", AccountID: "account",
		Messages: []productfeedback.Message{mixed, suggestion, unknown, invalid}}
	must := func(result any, err error) any {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	registeredDirectory := t.TempDir()
	materialBroker(t, func(capability string, input map[string]any) (any, int) {
		if capability == "workspace.registry.project.list" {
			return agentWorkspaceSnapshot{Revision: "1",
				Projects:   []agentWorkspaceProject{{ID: "project", Name: "HiMind", Status: "active"}},
				Workspaces: []agentWorkspaceBinding{{ID: "dir", ProjectID: "project", Path: registeredDirectory}},
			}, 200
		}
		if capability != "media.text.generate" {
			t.Errorf("unexpected capability: %s", capability)
			return nil, 400
		}
		prompt := input["prompt"].(string)
		if strings.Contains(prompt, "OLD-ONLY") || strings.Contains(prompt, "OTHER-PRODUCT") {
			t.Error("out-of-scope public material entered the model prompt")
		}
		var response string
		switch {
		case strings.Contains(prompt, "\"messages\":"):
			response = `{"related":true,"title":"记住上次的工作日志标签","notes":"重新打开时恢复上次标签。","priority":"P2","priority_reason":"两条反馈均提到重复切换，当前流程仍可使用。"}`
		case strings.Contains(prompt, "密钥"):
			response = `{"state":"manual_review","reason":"摘录只说明入口，缺少密钥管理资料。"}`
		case strings.Contains(prompt, "引用无效"):
			response = `{"state":"draft","answer":"查看设置。","citations":[8]}`
		case strings.Contains(prompt, "在哪"):
			if !strings.Contains(prompt, "WORK-LOG-ENTRY") || !strings.Contains(prompt, "0.3.94") {
				t.Error("configured version evidence missing")
			}
			response = `{"state":"draft","answer":"在个人工作台打开工作日志。","suggestion":true,"citations":[1]}`
		default:
			response = `{"state":"no_reply","suggestion":true}`
		}
		return map[string]any{"text": response}, 200
	})
	group.Product = "Other"
	must(saveFeedbackSource(root, group))
	must(saveSupportArticle(root, feedbackInput{ConversationID: group.ConversationID, Article: &supportArticle{
		URL: "https://example.test/other", Title: "工作日志", Text: "工作日志 OTHER-PRODUCT",
	}}))
	group.Product = "HiMind"
	must(saveFeedbackSource(root, group))
	for _, a := range []supportArticle{
		{Title: "工作日志", Version: "0.3.93", URL: "https://example.test/old", Text: "工作日志 OLD-ONLY"},
		{Title: "工作日志", Version: "0.3.94", URL: "https://example.test/entry", Text: "工作日志 WORK-LOG-ENTRY"},
	} {
		must(saveSupportArticle(root, feedbackInput{ConversationID: group.ConversationID, Article: &a}))
	}
	must(storeFeedbackBatch(root, group.ConversationID, batch))
	draft := must(generateSupportReply(root, feedbackInput{FeedbackID: mixed.Key()})).(supportReply)
	if draft.State != "draft" || !draft.Promoted || len(draft.References) != 1 ||
		!strings.Contains(draft.Text, "example.test/entry") {
		t.Fatalf("mixed product message lost one path: %+v", draft)
	}
	must(saveSupportReply(root, feedbackInput{FeedbackID: mixed.Key(), Text: "人工核对的回复"}))
	if got := must(generateSupportReply(root, feedbackInput{FeedbackID: mixed.Key()})).(supportReply); got.Text != "人工核对的回复" {
		t.Fatalf("analysis retry replaced manual draft: %+v", got)
	}
	if got := must(generateSupportReply(root, feedbackInput{FeedbackID: unknown.Key()})).(supportReply); got.State != "manual_review" || got.ReviewReason == "" || got.Text != "" {
		t.Fatalf("insufficient evidence produced a reply: %+v", got)
	}
	if got := must(generateSupportReply(root, feedbackInput{FeedbackID: invalid.Key()})).(supportReply); got.State != "manual_review" || len(got.References) != 0 {
		t.Fatalf("invalid citation produced a reply: %+v", got)
	}
	must(generateSupportReply(root, feedbackInput{FeedbackID: suggestion.Key()}))
	if added := must(storeFeedbackBatch(root, group.ConversationID, batch)).(map[string]any)["added"]; added != 0 {
		t.Fatal("recapture added duplicate messages")
	}
	ids := []string{mixed.Key(), suggestion.Key()}
	proposal := must(proposeSupportRequirement(root, ids)).(supportRequirementProposal)
	confirm := feedbackInput{FeedbackIDs: ids, Kind: "requirement", Title: proposal.Title, Notes: proposal.Notes,
		Priority: proposal.Priority, PriorityReason: proposal.PriorityReason}
	item := must(confirmFeedback(root, confirm)).(workItem)
	if item.ProjectID != "" || item.Priority != priorityP2 || item.FeedbackPriorityReason != proposal.PriorityReason {
		t.Fatalf("unbound requirement or priority lost: %+v", item)
	}
	must(workItemUpdateCap(input{LogRoot: root, WorkItemID: item.ID, Patch: map[string]any{"notes": "已人工核对验收条件"}}))
	confirm.FeedbackIDs = []string{suggestion.Key(), mixed.Key()}
	reused := must(confirmFeedback(root, confirm)).(workItem)
	if reused.ID != item.ID || reused.Notes != "已人工核对验收条件" || !reflect.DeepEqual(reused.FeedbackIDs, ids) {
		t.Fatalf("retry did not reuse existing work item: %+v", reused)
	}
	handoff := feedbackInput{WorkItemID: item.ID, Route: "mission", ProjectID: "project", WorkspaceID: "dir", Permission: "workspace_write"}
	prepared := must(prepareFeedbackHandoff(root, handoff)).(map[string]any)["handoff"].(feedbackHandoff)
	if prepared.WorkItemID != item.ID || len(prepared.MessageRefs) != 2 || !strings.Contains(prepared.Draft, proposal.PriorityReason) ||
		!reflect.DeepEqual(prepared, must(prepareFeedbackHandoff(root, handoff)).(map[string]any)["handoff"]) {
		t.Fatalf("Mission source or retry scope changed: %+v", prepared)
	}
}

func TestSupportReplyRequiresStoredScopeAndConsumesOneAttempt(t *testing.T) {
	root := t.TempDir()
	const group = "fixture-support"
	message := productfeedback.Message{
		Platform: "dingtalk", OrganizationID: "org", AccountID: "account", ConversationID: group,
		MessageID: "question", SenderID: "author", Kind: "requirement", Title: "使用问题",
	}
	if _, err := saveFeedbackSource(root, feedbackSource{ConversationID: group, Mode: "support"}); err != nil {
		t.Fatal(err)
	}
	if _, err := storeFeedbackBatch(root, group, productfeedback.Response{
		OrganizationID: message.OrganizationID, AccountID: message.AccountID, Messages: []productfeedback.Message{message},
	}); err != nil {
		t.Fatal(err)
	}
	in := feedbackInput{
		FeedbackID: message.Key(), Text: "打开工作日志", Confirmed: true,
		Reply: productfeedback.ReplyRequest{OrganizationID: "org", AccountID: "account",
			ConversationID: group, MessageID: "question", SenderID: "author", Text: "打开工作日志"},
	}
	if _, err := saveSupportReply(root, in); err != nil {
		t.Fatal(err)
	}
	calls := 0
	materialBroker(t, func(capability string, input map[string]any) (any, int) {
		calls++
		expected := map[string]any{"organization_id": "org", "account_id": "account", "conversation_id": group,
			"message_id": "question", "sender_id": "author", "text": "打开工作日志"}
		if capability != productfeedback.ReplyCapability || !reflect.DeepEqual(input, expected) {
			t.Errorf("unexpected delegated request: %s %v", capability, input)
		}
		return map[string]any{}, http.StatusServiceUnavailable
	})
	mismatched := in
	mismatched.Reply.MessageID = "another-question"
	if _, err := sendSupportReply(root, mismatched); err == nil || calls != 0 {
		t.Fatal("mismatched scope was allowed to send")
	}
	if _, err := sendSupportReply(root, in); err == nil || calls != 1 {
		t.Fatal("uncertain attempt did not occur once")
	}
	if _, err := sendSupportReply(root, in); err == nil || calls != 1 {
		t.Fatal("uncertain attempt was sent again")
	}
}
