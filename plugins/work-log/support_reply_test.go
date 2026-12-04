package main

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
)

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
