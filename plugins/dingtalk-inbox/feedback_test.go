package main

import (
	"errors"
	"reflect"
	"testing"
)

func feedbackPage(group string, more bool, cursor string, messages ...map[string]any) map[string]any {
	var rows []any
	for _, message := range messages {
		rows = append(rows, message)
	}
	return map[string]any{"result": map[string]any{
		"hasMore": more, "nextCursor": cursor,
		"conversationMessagesList": []any{map[string]any{"openConversationId": group, "title": "反馈群", "messages": rows}},
	}}
}

func TestCollectFeedbackPagesUsesOneGroupAndStableReferences(t *testing.T) {
	first := map[string]any{"openMessageId": "msg-one", "content": "打开即闪退", "messageUrl": "https://example.test/message", "sender": "测试人员"}
	second := map[string]any{"openMessageId": "msg-two", "content": "支持 CSV 导出。验收标准：导出选中行"}
	var cursors []string
	result, err := collectFeedbackPages(func(args ...string) (map[string]any, error) {
		cursor := args[len(args)-1]
		if !reflect.DeepEqual(args, []string{"chat", "message", "list-mentions", "--group", "fixture-group", "--start", "start", "--end", "end", "--limit", "30", "--cursor", cursor}) {
			t.Fatalf("unexpected dws request: %v", args)
		}
		cursors = append(cursors, cursor)
		if cursor == "0" {
			return feedbackPage("fixture-group", true, "next-page", first), nil
		}
		return feedbackPage("fixture-group", false, "", first, second), nil
	}, authInfo{CorpID: "fixture-org", UserID: "fixture-account"}, "fixture-group", "start", "end")
	if err != nil || len(result.Messages) != 2 || !reflect.DeepEqual(cursors, []string{"0", "next-page"}) {
		t.Fatalf("collection returned %+v (%v), cursors=%v", result, err, cursors)
	}
	bug, requirement := result.Messages[0], result.Messages[1]
	if !bug.ValidFor("fixture-group") || bug.OrganizationID != "fixture-org" || bug.AccountID != "fixture-account" ||
		bug.MessageID != "msg-one" || bug.OriginalURL != "https://example.test/message" || bug.Kind != "bug" || len(bug.Missing) != 3 ||
		requirement.Kind != "requirement" || len(requirement.Missing) != 0 {
		t.Fatalf("unexpected normalized candidates: %+v", result.Messages)
	}
}

func TestCollectFeedbackPagesRejectsPartialOrForeignResponses(t *testing.T) {
	for _, variant := range []string{"foreign group", "cursor loop", "second page failure", "missing ID"} {
		t.Run(variant, func(t *testing.T) {
			call := 0
			result, err := collectFeedbackPages(func(args ...string) (map[string]any, error) {
				call++
				if call == 1 {
					return feedbackPage("fixture-group", true, "next", map[string]any{"openMessageId": "one"}), nil
				}
				switch variant {
				case "foreign group":
					return feedbackPage("other-group", false, ""), nil
				case "cursor loop":
					return feedbackPage("fixture-group", true, "next"), nil
				case "missing ID":
					return feedbackPage("fixture-group", false, "", map[string]any{"content": "no ID"}), nil
				default:
					return nil, errors.New("fixture interruption")
				}
			}, authInfo{}, "fixture-group", "start", "end")
			if err == nil || len(result.Messages) != 0 {
				t.Fatalf("invalid run returned %+v, %v", result, err)
			}
		})
	}
}
