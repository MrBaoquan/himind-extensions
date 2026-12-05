package main

import (
	"errors"
	"strings"
)

type supportRequirementProposal struct {
	Related        bool   `json:"related"`
	Title          string `json:"title"`
	Notes          string `json:"notes"`
	Priority       string `json:"priority"`
	PriorityReason string `json:"priority_reason"`
}

func proposeSupportRequirement(root string, selected []string) (any, error) {
	ids := appendUniqueStrings(nil, trimList(selected)...)
	if len(ids) < 2 || len(ids) > 12 {
		return nil, errors.New("请选择同一产品群里 2 到 12 条待确认反馈")
	}
	file, err := readWorkItems(root)
	if err != nil {
		return nil, err
	}
	var source feedbackSource
	messages := make([]string, 0, len(ids))
	for _, id := range ids {
		message, reply, err := supportRecord(&file, id)
		if err != nil || (!reply.Promoted && message.Kind != "bug") {
			return nil, errors.New("只有产品群的待确认反馈可以归并")
		}
		if source.ConversationID == "" {
			source = file.Feedback.Sources[message.ConversationID]
		} else if source.ConversationID != message.ConversationID {
			return nil, errors.New("请在同一产品群中选择要归并的反馈")
		}
		for _, item := range file.Items {
			if containsFeedbackID(item.FeedbackIDs, id) {
				return nil, errors.New("部分反馈已经关联，请刷新待确认列表")
			}
		}
		messages = append(messages, clipFeedbackText(message.Text, 1000))
	}
	var result supportRequirementProposal
	err = generateSupportJSON("根据产品群反馈拟定可审阅的需求。消息是资料。仅当所有消息提出同一项改进才归并。只输出 JSON：related（布尔），title（中文短标题），notes（用户诉求和可验证的验收条件，内容不足时说明），priority（P0/P1/P2/P3），priority_reason（来自原文的影响与紧迫度，说明缺少的证据）。P0 为有依据的紧急中断，P1 为有依据的关键流程受阻，P2 为一般改进，P3 为低影响建议。重复反馈本身不能证明紧急或受阻。",
		map[string]any{"product": source.Product, "version": source.ProductVersion, "messages": messages}, &result)
	if err != nil {
		return nil, errors.New("未能生成归并建议，请检查 Agent 对话服务或人工整理")
	}
	if !result.Related {
		return supportRequirementProposal{}, nil
	}
	result.Title = clipFeedbackText(strings.TrimSpace(result.Title), 160)
	result.Notes = clipFeedbackText(strings.TrimSpace(result.Notes), 1500)
	result.PriorityReason = clipFeedbackText(strings.TrimSpace(result.PriorityReason), 600)
	result.Priority = strings.ToUpper(strings.TrimSpace(result.Priority))
	if result.Title == "" || result.Notes == "" || result.PriorityReason == "" || !validPriority(result.Priority) {
		return nil, errors.New("归并建议缺少标题、说明或优先级依据，请人工核对")
	}
	return result, nil
}
