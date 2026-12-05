package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/MrBaoquan/himind-extensions/internal/channelstream"
	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
)

var (
	bugFeedback        = regexp.MustCompile(`(?i)\bbug\b|报错|异常|崩溃|闪退|卡死|失败|无法|黑屏|白屏|不生效|没反应|不工作|不显示|无法打开|打不开|不能`)
	versionEvidence    = regexp.MustCompile(`(?i)(?:\bv|版本\s*[:：]?\s*)?\d+\.\d+(?:\.\d+)?\b`)
	reproEvidence      = regexp.MustCompile(`复现(?:步骤|条件)[：:]?\s*\S|(?:点击|打开|进入|切换|选择|启动).+(?:时|后|会|就|后出现)`)
	acceptanceEvidence = regexp.MustCompile(`(?:预期|验收标准|应当|成功条件)[：:]?\s*\S`)
)

func feedbackCollect(in productfeedback.Request) (productfeedback.Response, error) {
	group := strings.TrimSpace(in.ConversationID)
	if group == "" || len(group) > 512 || strings.ContainsAny(group, "\r\n\t ,") {
		return productfeedback.Response{}, errors.New("需要一个有效的反馈群 openConversationId")
	}
	days := in.Days
	if days == 0 {
		days = 7
	}
	if days < 1 || days > 30 {
		return productfeedback.Response{}, errors.New("回溯天数须为 1 到 30")
	}
	// Keep the full read within the Agent broker client's 120-second window.
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	var profile []string
	if in.OrganizationID != "" {
		if !channelstream.ValidIdentifier(in.OrganizationID) {
			return productfeedback.Response{}, errors.New("反馈来源组织无效")
		}
		profile = []string{"--profile", in.OrganizationID}
	}
	identity, err := probeAuthArgs(ctx, profile...)
	if err != nil {
		return productfeedback.Response{}, err
	}
	if !identity.Authenticated || identity.CorpID == "" || identity.UserID == "" || strings.Contains(identity.CorpID, ",") {
		return productfeedback.Response{}, errors.New("DINGTALK_AUTH_REQUIRED: 请先登录指定钉钉组织，确认当前账号与组织")
	}
	if (in.OrganizationID != "" && in.OrganizationID != identity.CorpID) ||
		(in.AccountID != "" && in.AccountID != identity.UserID) {
		return productfeedback.Response{}, errors.New("当前钉钉组织或账号与反馈来源不一致")
	}
	run := func(args ...string) (map[string]any, error) {
		return runDwsContext(ctx, append(args, "--profile", identity.CorpID)...)
	}
	result, err := collectFeedbackPages(run, identity, group, startOfDayCST(days-1), endOfDayCST(0))
	if err != nil || len(result.Messages) == 0 {
		return result, err
	}
	items := make([]Item, len(result.Messages))
	for i, message := range result.Messages {
		items[i] = Item{Source: "mention", ConversationID: group, MessageID: message.MessageID, OccurredAt: message.OccurredAt}
	}
	collector := &collector{myName: identity.Name, replyCommand: run, replyLimit: "30"}
	collector.enrichReplyState(items)
	for i, item := range items {
		// A later message without a quote is only a possible reply.
		if item.ReplyState == "quoted_reply" || item.ReplyState == "after_message" {
			result.Messages[i].ReplyState = item.ReplyState
			result.Messages[i].ReplyExcerpt = item.MyReplyExcerpt
		}
	}
	result.Warnings = collector.warnings
	return result, nil
}

func collectFeedbackPages(run func(...string) (map[string]any, error), identity authInfo, group, start, end string) (productfeedback.Response, error) {
	result := productfeedback.Response{
		OrganizationID: identity.CorpID, AccountID: identity.UserID, Messages: []productfeedback.Message{},
	}
	cursor := "0"
	seenCursors := map[string]bool{}
	seenMessages := map[string]bool{}
	for page := 0; page < maxPages; page++ {
		seenCursors[cursor] = true
		payload, err := run("chat", "message", "list-mentions", "--group", group,
			"--start", start, "--end", end, "--limit", "30", "--cursor", cursor)
		if err != nil {
			return productfeedback.Response{}, fmt.Errorf("读取反馈群第 %d 页: %w", page+1, err)
		}
		body, ok := asMap(payload["result"])
		if !ok {
			return productfeedback.Response{}, errors.New("钉钉分页响应缺少 result")
		}
		for _, raw := range asSlice(body["conversationMessagesList"]) {
			conversation, _ := asMap(raw)
			if asString(conversation, "openConversationId") != group || asBool(conversation, "singleChat") {
				return productfeedback.Response{}, errors.New("钉钉返回了反馈群范围之外的消息")
			}
			for _, rawMessage := range asSlice(conversation["messages"]) {
				message, _ := asMap(rawMessage)
				id := asString(message, "openMessageId")
				if id == "" {
					return productfeedback.Response{}, errors.New("钉钉反馈缺少消息 ID")
				}
				if seenMessages[id] {
					continue
				}
				seenMessages[id] = true
				result.Messages = append(result.Messages, toProductFeedback(identity, group, conversation, message))
			}
		}
		if !asBool(body, "hasMore") {
			return result, nil
		}
		cursor = asString(body, "nextCursor")
		if cursor == "" || seenCursors[cursor] {
			return productfeedback.Response{}, errors.New("钉钉返回了空白或重复的翻页游标")
		}
	}
	return productfeedback.Response{}, errors.New("反馈超过本次分页上限，请缩短回溯范围")
}

func toProductFeedback(identity authInfo, group string, conversation, message map[string]any) productfeedback.Message {
	body := strings.TrimSpace(asString(message, "content"))
	item := productfeedback.Message{
		Platform: "dingtalk", OrganizationID: identity.CorpID, Organization: identity.CorpName,
		AccountID: identity.UserID, Account: identity.Name, ConversationID: group,
		Conversation: asString(conversation, "title"), MessageID: asString(message, "openMessageId"),
		Sender: asString(message, "sender"), OccurredAt: isoOrEmpty(message["createTime"]),
		SenderID: asString(message, "senderOpenDingTalkId"),
		Text:     clipText(body, 2000), Title: firstNonEmpty(clipText(firstLine(body), 100), "钉钉产品反馈"),
		Kind: "requirement",
	}
	if original, err := url.Parse(firstString(message, "messageUrl", "jumpUrl")); err == nil &&
		original.Scheme == "https" && original.Host != "" && original.User == nil {
		item.OriginalURL = original.String()
	}
	if bugFeedback.MatchString(body) {
		item.Kind = "bug"
		if !versionEvidence.MatchString(body) {
			item.Missing = append(item.Missing, "版本")
		}
		if !reproEvidence.MatchString(body) {
			item.Missing = append(item.Missing, "复现条件")
		}
	}
	if !acceptanceEvidence.MatchString(body) {
		item.Missing = append(item.Missing, "验收信息")
	}
	return item
}

func feedbackReply(in productfeedback.ReplyRequest) (productfeedback.ReplyReceipt, error) {
	for _, id := range []string{in.OrganizationID, in.AccountID, in.ConversationID, in.MessageID, in.SenderID} {
		if id == "" || len(id) > 512 || strings.ContainsAny(id, ", \t\r\n\x00") {
			return productfeedback.ReplyReceipt{}, errors.New("引用回复缺少有效的账号、群或消息身份")
		}
	}
	if strings.TrimSpace(in.Text) == "" || len([]rune(in.Text)) > 1500 || strings.ContainsRune(in.Text, 0) {
		return productfeedback.ReplyReceipt{}, errors.New("引用回复需要 1–1500 字")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	prefix, err := dwsCommand()
	if err != nil {
		return productfeedback.ReplyReceipt{}, err
	}
	executable := strings.ToLower(filepath.Base(prefix[0]))
	switch executable {
	case "cmd", "cmd.exe", "powershell", "powershell.exe", "pwsh", "pwsh.exe":
		return productfeedback.ReplyReceipt{}, errors.New("引用回复需要可直接执行的 dws 或 Node 版 dws")
	}
	identity, err := probeAuthContext(ctx)
	if err != nil || !identity.Authenticated || identity.CorpID != in.OrganizationID || identity.UserID != in.AccountID {
		return productfeedback.ReplyReceipt{}, errors.New("钉钉登录账号或组织与原消息不一致")
	}
	payload, err := runDwsWithPrefix(ctx, prefix, "chat", "message", "reply",
		"--profile="+in.OrganizationID, "--conversation-id="+in.ConversationID,
		"--ref-msg-id="+in.MessageID, "--ref-sender="+in.SenderID, "--text="+in.Text)
	if err != nil {
		return productfeedback.ReplyReceipt{}, errors.New("钉钉发送结果待核对")
	}
	body, _ := asMap(payload["result"])
	messageID := firstNonEmpty(firstString(body, "openMessageId", "messageId"), firstString(payload, "openMessageId", "messageId"))
	if !asBool(payload, "success") && messageID == "" {
		return productfeedback.ReplyReceipt{}, errors.New("钉钉未返回可确认的发送结果")
	}
	return productfeedback.ReplyReceipt{Sent: true, MessageID: messageID}, nil
}
