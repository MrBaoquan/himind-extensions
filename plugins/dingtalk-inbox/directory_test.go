package main

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestDirectoryPreservesLoginScopeAndIdentifierKinds(t *testing.T) {
	for _, test := range []struct {
		request directoryRequest
		args    []string
		raw     string
		check   func(map[string]any) bool
	}{
		{
			request: directoryRequest{Kind: "group", Query: "展馆", Cursor: "3"},
			args:    []string{"chat", "search", "--query", "展馆", "--limit", "20", "--cursor", "3"},
			raw:     `{"result":{"groups":[{"corpId":"elsewhere","openConversationId":"group-away","title":"展馆"},{"corpId":"corp","openConversationId":"group-here","title":"展馆调试"}],"hasMore":true,"nextCursor":6}}`,
			check: func(result map[string]any) bool {
				choices := result["choices"].([]directoryChoice)
				return result["next_cursor"] == "6" && len(choices) == 1 && choices[0].ID == "group-here"
			},
		},
		{
			request: directoryRequest{Kind: "person", Query: "联系人"},
			args:    []string{"contact", "user", "search", "--query", "联系人"},
			raw:     `{"result":[{"name":"联系人","openDingTalkId":"open-id","userId":"corp-user","title":"项目组"},{"name":"联系人","nick":"好友昵称","openDingTalkId":"friend"},{"name":"联系人","openDingTalkId":"own","userId":"self"}]}`,
			check: func(result map[string]any) bool {
				choices := result["choices"].([]directoryChoice)
				return len(choices) == 3 && choices[0].ID == "open-id" && choices[0].PeerID == "corp-user" &&
					choices[1].Detail == "好友昵称" && choices[2].Detail == "本人"
			},
		},
		{
			request: directoryRequest{Kind: "direct", PeerID: "corp-user"},
			args:    []string{"chat", "conversation-info", "--user", "corp-user"},
			raw:     `{"result":{"conversationInfo":{"singleChat":true,"openConversationId":"direct-chat"}}}`,
			check:   func(result map[string]any) bool { return result["conversation_id"] == "direct-chat" },
		},
	} {
		t.Run(test.request.Kind, func(t *testing.T) {
			run := func(args ...string) (map[string]any, error) {
				if !slices.Equal(args, test.args) {
					t.Fatalf("dws args = %q, want %q", args, test.args)
				}
				var response map[string]any
				err := json.Unmarshal([]byte(test.raw), &response)
				return response, err
			}
			result, err := directoryResults(run, authInfo{CorpID: "corp", UserID: "self"}, test.request, map[string]any{"account_id": "self"})
			if err != nil || result["account_id"] != "self" || !test.check(result) {
				t.Fatalf("directory response = %#v, error = %v", result, err)
			}
		})
	}
}
