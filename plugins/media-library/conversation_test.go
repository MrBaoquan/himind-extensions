package main

import (
	"encoding/json"
	"testing"

	"github.com/MrBaoquan/himind-extensions/sdk/jsonrpc"
)

func TestSearchConversationUsesBoundedVersionedContext(t *testing.T) {
	t.Setenv("HIMIND_PLUGIN_DATA_ROOT", t.TempDir())
	target := map[string]string{"kind": "asset-search", "id": "城市夜景"}
	resolve := func() (map[string]any, *jsonrpc.Error) {
		t.Helper()
		input, err := json.Marshal(map[string]any{"workspace_root": t.TempDir(), "target": target})
		if err != nil {
			t.Fatal(err)
		}
		value, rpcErr := handle(jsonrpc.Request{Method: "media-library.conversation.context", Params: input})
		if rpcErr != nil {
			return nil, rpcErr
		}
		return value.(map[string]any), nil
	}
	context, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	version := context["target"].(map[string]any)["version"].(string)
	matches := context["data"].(map[string]any)["matches"].([]map[string]string)
	if len(version) != 64 || len(matches) != 0 || context["proposal_schema"] != libraryConversationProposalSchema {
		t.Fatalf("invalid context: %#v", context)
	}
	target["version"] = version
	if _, err := resolve(); err != nil {
		t.Fatalf("same query version should resolve: %v", err)
	}
	target["id"] = "城市黎明"
	if _, err := resolve(); err == nil {
		t.Fatal("a different query must not reuse the original version")
	}
	description := "老师扶着学生做把杆练习的侧拍"
	target = map[string]string{"kind": "asset-description", "id": description}
	context, err = resolve()
	if err != nil {
		t.Fatal(err)
	}
	data := context["data"].(map[string]any)
	if len(data) != 1 || data["description"] != description || context["proposal_schema"] != libraryConversationProposalSchema {
		t.Fatalf("description context should contain only the user's prompt: %#v", context)
	}
	target["version"] = context["target"].(map[string]any)["version"].(string)
	if _, err := resolve(); err != nil {
		t.Fatalf("same description should resolve: %v", err)
	}
	target["id"] = "中国舞"
	if _, err := resolve(); err == nil {
		t.Fatal("changed description must invalidate the original request target")
	}
}
