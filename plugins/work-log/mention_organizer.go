package main

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/MrBaoquan/himind-extensions/internal/channelstream"
	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
)

const backgroundOrganizeCapability = "work-log.feedback.stream.organize"

var (
	dingMentionPrefix = regexp.MustCompile(`^@[^\s，,：:、！？!?]{1,40}[\s，,：:、]+`)
	mentionDate       = regexp.MustCompile(`今天|明天|后天|\b\d{4}-\d{2}-\d{2}\b`)
	mentionRequest    = regexp.MustCompile(`请(你|您|帮忙|帮我|协助)|麻烦(你|您|帮忙|帮我)|能否|能不能|可以|方不方便|可不可以|辛苦(你|您)|^(请|麻烦|帮忙)`)
	mentionAction     = regexp.MustCompile(`现场调试|调试|核对|检查|确认|提交|补充|整理|提供|准备|验收|更新|修复|测试|跟进|处理|安装`)
	mentionUnclear    = regexp.MustCompile(`@|谁|负责人|由.+负责|可以吗|这件事|那个|他们|我们|是否已|有没有|好了吗|完成了吗|好没好|了没|怎么|如何|能不能用|能否正常|能否运行|可以运行|可以使用|先别|不要|不用|无需|不必|不需要|等我|我来|请问|帮问|[。！？!?].+|[\r\n]|(?:https?://)`)
	mentionBareObject = regexp.MustCompile(`^(?:一下|下|吗|一下吗|下吗|吧)?[，,。！？!?\s]*$`)
	mentionBarePrefix = regexp.MustCompile(`^(?:(?:今天|明天|后天|\d{4}-\d{2}-\d{2}|请|你|您|帮忙|帮我|协助|麻烦|能否|能不能|可以|方不方便|可不可以|辛苦|[，,：:\s])+)?$`)
)

type mentionDecision struct {
	title        string
	action       string
	date         string
	reviewReason string
}

// Use a conservative local rule. The group mention proves delivery to the
// owner, while the text must also contain a concrete request and action.
func organizeMentionText(text string, occurred time.Time, received int64) mentionDecision {
	text = strings.TrimSpace(text)
	body := dingMentionPrefix.ReplaceAllString(text, "")
	body = strings.TrimSpace(body)
	action := mentionAction.FindStringIndex(body)
	request := mentionRequest.FindStringIndex(body)
	if len(action) == 0 || len(request) == 0 || request[1] > action[0] ||
		(mentionBarePrefix.MatchString(body[:action[0]]) && mentionBareObject.MatchString(body[action[1]:])) ||
		len([]rune(body)) > 160 || mentionUnclear.MatchString(body) {
		return mentionDecision{reviewReason: "请确认由谁处理以及需要采取的行动"}
	}
	if occurred.UnixMilli() <= 0 || received <= 0 || occurred.After(time.Unix(received+60, 0)) ||
		time.Unix(received, 0).Sub(occurred) > 15*time.Minute {
		return mentionDecision{reviewReason: "消息时间缺失或超过实时处理范围"}
	}
	dates := mentionDate.FindAllString(body, -1)
	date := ""
	if len(dates) == 1 && !strings.Contains(body, "或") {
		day := occurred.In(time.FixedZone("UTC+8", 8*60*60))
		switch dates[0] {
		case "今天":
			date = day.Format("2006-01-02")
		case "明天":
			date = day.AddDate(0, 0, 1).Format("2006-01-02")
		case "后天":
			date = day.AddDate(0, 0, 2).Format("2006-01-02")
		default:
			if validDate(dates[0]) {
				date = dates[0]
			}
		}
	}
	title := strings.TrimSpace(strings.Trim(body, "，,。！？!? "))
	if separator := strings.LastIndexAny(body[:action[0]], "，,"); separator > 0 {
		prefix := body[:separator]
		if mentionBarePrefix.MatchString(strings.TrimLeft(body[separator:action[0]], "，,")) &&
			mentionBareObject.MatchString(body[action[1]:]) {
			title = body[action[0]:action[1]] + strings.TrimSpace(prefix)
		}
	}
	return mentionDecision{title: clipFeedbackText(title, 100), action: body[action[0]:action[1]], date: date}
}

func organizeChannelMessage(root string, material *streamFeedbackMaterial) (any, error) {
	if material != nil && material.Kind == channelstream.Group {
		scope := responseScope{Kind: material.Kind, OrganizationID: material.OrganizationID,
			AccountID: material.AccountID, ConversationID: material.Message.ConversationID}
		policy, err := readResponsePolicy(root, scope)
		if err != nil {
			return nil, err
		}
		if policy.Autonomous {
			return map[string]any{"state": "awaiting_response_decision"}, nil
		}
	}
	return organizeChannelSuggestion(root, material, "")
}

func organizeChannelSuggestion(root string, material *streamFeedbackMaterial, suggestedTitle string) (any, error) {
	if material == nil || (material.Kind != channelstream.Group && material.Kind != channelstream.Direct) {
		return nil, errors.New("需要 Agent 接收的会话消息")
	}
	private := material.Kind == channelstream.Direct
	msg := material.Message
	for _, id := range []string{material.SubscriptionID, material.OrganizationID, material.AccountID,
		msg.RequestID, msg.ConversationID, msg.SenderID, msg.MessageID} {
		if !channelstream.ValidIdentifier(id) {
			return nil, errors.New("消息来源不完整")
		}
	}
	body := strings.TrimSpace(msg.Text)
	if body == "" && !private {
		return nil, errors.New("消息正文为空")
	}
	occurred := time.UnixMilli(msg.OccurredAtMS)
	decision := organizeMentionText(body, occurred, msg.ReceivedAt)
	message := productfeedback.Message{
		Platform: "dingtalk", OrganizationID: material.OrganizationID, AccountID: material.AccountID,
		ConversationID: msg.ConversationID, MessageID: msg.MessageID, SenderID: msg.SenderID,
		Text: clipFeedbackText(body, 8000), Title: clipFeedbackText(strings.SplitN(body, "\n", 2)[0], 100),
		Kind: "follow_up",
	}
	if msg.OccurredAtMS > 0 {
		message.OccurredAt = occurred.UTC().Format(time.RFC3339)
	}
	id := message.Key()
	if private {
		id = shortHash("private-organized|" + material.AccountID + "|" + id)
		message = productfeedback.Message{Title: "私聊待确认", Kind: "follow_up", OccurredAt: message.OccurredAt}
		if decision.reviewReason == "" {
			decision.title = "私聊跟进 · " + decision.action
			message.Title = decision.title
		}
	}
	unlock, err := lockRoot(root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	file, err := readWorkItems(root)
	if err != nil {
		return nil, err
	}
	old, existed := file.Feedback.Messages[id]
	if existed && !private && old.AccountID != material.AccountID {
		return map[string]any{"state": "another_account"}, nil
	}
	for _, item := range file.Items {
		if containsFeedbackID(item.FeedbackIDs, id) {
			origin := file.Feedback.Origins[id]
			if existed && origin.RequestID == "" {
				if file.Feedback.Origins == nil {
					file.Feedback.Origins = map[string]streamFeedbackOrigin{}
				}
				file.Feedback.Origins[id] = streamFeedbackOrigin{
					SubscriptionID: material.SubscriptionID, RequestID: msg.RequestID, Private: private,
				}
				if err := writeWorkItems(root, file); err != nil {
					return nil, err
				}
			}
			return map[string]any{"state": "existing", "work_item_id": item.ID}, nil
		}
	}
	origin := file.Feedback.Origins[id]
	if origin.Organized {
		if !private && suggestedTitle != "" && !origin.ModelSuggestion {
			old.Title = suggestedTitle
			file.Feedback.Messages[id] = old
			origin.ModelSuggestion = true
			file.Feedback.Origins[id] = origin
			return map[string]any{"state": "review", "feedback_id": id}, writeWorkItems(root, file)
		}
		return map[string]any{"state": "existing", "feedback_id": id}, nil
	}
	source := file.Feedback.Sources[msg.ConversationID]
	sourceMatches := !private && (source.AccountID == "" || source.AccountID == material.AccountID) &&
		(source.OrganizationID == "" || source.OrganizationID == material.OrganizationID)
	if sourceMatches {
		message.Conversation = source.Label
	}
	if existed {
		message = old
	} else if decision.title != "" {
		message.Title = decision.title
	}
	if !private && suggestedTitle != "" {
		message.Title = suggestedTitle
	}
	message.Kind = "follow_up"
	if decision.reviewReason != "" {
		message.Missing = appendUniqueStrings(message.Missing, decision.reviewReason)
	}
	if file.Feedback.Messages == nil {
		file.Feedback.Messages = map[string]productfeedback.Message{}
	}
	file.Feedback.Messages[id] = message
	if file.Feedback.Origins == nil {
		file.Feedback.Origins = map[string]streamFeedbackOrigin{}
	}
	file.Feedback.Origins[id] = streamFeedbackOrigin{
		SubscriptionID: material.SubscriptionID, RequestID: msg.RequestID, Organized: true, Private: private,
		SuggestedDate:   decision.date,
		ModelSuggestion: !private && suggestedTitle != "",
	}
	return map[string]any{"state": "review", "feedback_id": id}, writeWorkItems(root, file)
}
