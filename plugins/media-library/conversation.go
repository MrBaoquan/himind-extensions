package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/MrBaoquan/himind-extensions/sdk/jsonrpc"
)

const libraryConversationProposalSchema = "himind.media-library.search-query.v1"

func libraryConversationContext(request jsonrpc.Request) (any, *jsonrpc.Error) {
	var in struct {
		Target struct {
			Kind    string `json:"kind"`
			ID      string `json:"id"`
			Version string `json:"version"`
		} `json:"target"`
	}
	if err := jsonrpc.DecodeParams(request, &in); err != nil {
		return nil, err
	}
	query := strings.TrimSpace(in.Target.ID)
	if query != in.Target.ID || query == "" || utf8.RuneCountInString(query) > 120 {
		return nil, jsonrpc.InvalidParams("请输入 1 到 120 字的素材关键词或描述")
	}
	if in.Target.Kind == "asset-description" {
		return librarySearchContext(in.Target.Kind, query, in.Target.Version, "素材描述", map[string]any{"description": query},
			"根据描述建议一个便于按素材名称、标签或分类路径匹配的检索词。保留明确的课程、物体或场景，去掉口语和无关修饰。优先给最有区分度的一个词，不要把多个备选词或解释拼在一起。text 只含建议词，最多 120 字。")
	}
	if in.Target.Kind != "asset-search" {
		return nil, jsonrpc.InvalidParams("不支持的素材检索目标")
	}
	result, err := searchResources(resourceSearchInput{Query: query, Scope: "library", Limit: 5})
	if err != nil {
		return rpcResult(nil, err)
	}
	rows, ok := result.(map[string]any)["items"].([]resourceSearchItem)
	if !ok {
		return nil, jsonrpc.InternalError("素材搜索结果格式不支持")
	}
	items := make([]map[string]string, 0, len(rows))
	for _, row := range rows {
		title := []rune(row.Title)
		if len(title) > 120 {
			title = title[:120]
		}
		items = append(items, map[string]string{"kind": row.Kind, "title": string(title)})
	}
	return librarySearchContext(in.Target.Kind, query, in.Target.Version, "素材检索 · "+query, map[string]any{"query": query, "matches": items},
		"根据用户要求建议一个可直接用于检索的短关键词。text 只含新关键词，最多 120 字。matches 为空时可以建议替代关键词。")
}

func librarySearchContext(kind, id, previousVersion, label string, data map[string]any, instructions string) (any, *jsonrpc.Error) {
	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, jsonrpc.InternalError(err.Error())
	}
	version := fmt.Sprintf("%x", sha256.Sum256(encoded))
	if previousVersion != "" && previousVersion != version {
		return nil, jsonrpc.InvalidParams("PLUGIN_CONVERSATION_CONTEXT_STALE")
	}
	return map[string]any{
		"schema":                "himind.plugin-conversation.context.v1",
		"target":                map[string]any{"kind": kind, "id": id, "version": version},
		"label":                 label,
		"data":                  data,
		"proposal_schema":       libraryConversationProposalSchema,
		"proposal_instructions": instructions,
	}, nil
}
