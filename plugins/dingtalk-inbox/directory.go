package main

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MrBaoquan/himind-extensions/internal/channelstream"
)

const directoryCapability = "dingtalk.directory.lookup"

type directoryRequest struct {
	Kind   string `json:"kind"`
	Query  string `json:"query"`
	Cursor string `json:"cursor"`
	PeerID string `json:"peer_id"`
}

type directoryChoice struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
	PeerID string `json:"peer_id,omitempty"`
}

func lookupDirectory(in directoryRequest) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	identity, err := probeAuthContext(ctx)
	if err != nil {
		return nil, err
	}
	if !identity.Authenticated || !channelstream.ValidIdentifier(identity.CorpID) || !channelstream.ValidIdentifier(identity.UserID) {
		return nil, errors.New("DINGTALK_AUTH_REQUIRED: 请先登录钉钉待办清单")
	}
	result := map[string]any{
		"organization_id": identity.CorpID, "organization": identity.CorpName,
		"account_id": identity.UserID, "account": identity.Name,
	}
	if in.Kind == "account" {
		// The account-wide private event is absent in older CLI releases.
		// Discover the actual command surface rather than inferring it from login.
		var schema map[string]any
		if output, err := runDwsContext(ctx, "event", "schema", dwsAllDirectEvent); err == nil {
			schema = output
		}
		result["account_direct_available"] = asString(schema, "event_key") == dwsAllDirectEvent
		return result, nil
	}
	run := func(args ...string) (map[string]any, error) {
		return runDwsContext(ctx, append(args, "--profile", identity.CorpID)...)
	}
	return directoryResults(run, identity, in, result)
}

func directoryResults(run func(...string) (map[string]any, error), identity authInfo, in directoryRequest, result map[string]any) (map[string]any, error) {
	if in.Kind == "direct" {
		if !channelstream.ValidIdentifier(in.PeerID) {
			return nil, errors.New("请选择拥有当前组织通讯录身份的联系人")
		}
		payload, err := run("chat", "conversation-info", "--user", in.PeerID)
		if err != nil {
			return nil, err
		}
		body, _ := asMap(payload["result"])
		conversation, _ := asMap(body["conversationInfo"])
		id := asString(conversation, "openConversationId")
		if !channelstream.ValidIdentifier(id) || !asBool(conversation, "singleChat") {
			return nil, errors.New("钉钉未返回可接收消息的私聊会话")
		}
		result["conversation_id"] = id
		return result, nil
	}
	query := strings.TrimSpace(in.Query)
	if query == "" || utf8.RuneCountInString(query) > 80 {
		return nil, errors.New("请输入 1 至 80 字的搜索关键词")
	}
	var rows []any
	switch in.Kind {
	case "group":
		cursor := firstNonEmpty(in.Cursor, "0")
		if !channelstream.ValidIdentifier(cursor) {
			return nil, errors.New("当前搜索的翻页标记无效")
		}
		payload, err := run("chat", "search", "--query", query, "--limit", "20", "--cursor", cursor)
		if err != nil {
			return nil, err
		}
		body, ok := asMap(payload["result"])
		if !ok {
			return nil, errors.New("钉钉未返回群聊搜索结果")
		}
		rows = asSlice(body["groups"])
		if next := asString(body, "nextCursor"); asBool(body, "hasMore") && channelstream.ValidIdentifier(next) && next != cursor {
			result["next_cursor"] = next
		}
	case "person":
		payload, err := run("contact", "user", "search", "--query", query)
		if err != nil {
			return nil, err
		}
		rows = asSlice(payload["result"])
	default:
		return nil, errors.New("未知的钉钉目录查询")
	}
	choices := []directoryChoice{}
	seen := map[string]bool{}
	for _, raw := range rows {
		row, _ := asMap(raw)
		choice := directoryChoice{
			ID: asString(row, "openDingTalkId"), Name: firstString(row, "name", "nick"),
			Detail: firstString(row, "title", "flowerName"), PeerID: asString(row, "userId"),
		}
		if in.Kind == "group" {
			// Search results can include groups from other organizations.
			if corp := asString(row, "corpId"); corp != "" && corp != identity.CorpID {
				continue
			}
			choice = directoryChoice{ID: asString(row, "openConversationId"), Name: asString(row, "title")}
		} else if choice.PeerID == identity.UserID {
			choice.Detail = "本人"
		} else if nick := asString(row, "nick"); choice.Detail == "" && nick != choice.Name {
			choice.Detail = nick
		}
		if in.Kind == "person" && choice.Detail == "" && channelstream.ValidIdentifier(choice.PeerID) {
			choice.Detail = identity.CorpName
		}
		if !channelstream.ValidIdentifier(choice.ID) || choice.Name == "" || seen[choice.ID] {
			continue
		}
		if !channelstream.ValidIdentifier(choice.PeerID) {
			choice.PeerID = ""
		}
		seen[choice.ID] = true
		choices = append(choices, choice)
	}
	result["choices"] = choices
	return result, nil
}
