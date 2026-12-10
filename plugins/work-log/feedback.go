package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/MrBaoquan/himind-extensions/internal/channelstream"
	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
	"github.com/MrBaoquan/himind-extensions/sdk/capability"
	"github.com/MrBaoquan/himind-extensions/sdk/jsonrpc"
)

type feedbackSource struct {
	ConversationID string                 `json:"conversation_id"`
	ProjectID      string                 `json:"project_id,omitempty"`
	WorkspaceID    string                 `json:"workspace_id,omitempty"`
	Label          string                 `json:"label,omitempty"`
	OrganizationID string                 `json:"organization_id,omitempty"`
	AccountID      string                 `json:"account_id,omitempty"`
	Mode           string                 `json:"mode,omitempty"`
	Product        string                 `json:"product,omitempty"`
	ProductVersion string                 `json:"product_version,omitempty"`
	Actions        *streamFeedbackActions `json:"actions,omitempty"`
	GroupAudience  *feedbackGroupAudience `json:"group_audience,omitempty"`
}

type feedbackGroupAudience struct {
	Mode      string   `json:"mode"`
	SenderIDs []string `json:"sender_ids,omitempty"`
}

const streamActionScopeCapability = backgroundOrganizeCapability + ".action-scope"

type feedbackInbox struct {
	Sources          map[string]feedbackSource          `json:"sources,omitempty"`
	Messages         map[string]productfeedback.Message `json:"messages,omitempty"`
	Articles         map[string][]supportArticle        `json:"articles,omitempty"`
	Replies          map[string]supportReply            `json:"replies,omitempty"`
	Origins          map[string]streamFeedbackOrigin    `json:"stream_origins,omitempty"`
	ResponsePolicies map[string]responsePolicy          `json:"response_policies,omitempty"`
	Gaps             map[string]responseGap             `json:"gaps,omitempty"`
}

type feedbackInput struct {
	ResponseScope  responseScope                `json:"response_scope"`
	ResponsePolicy responsePolicy               `json:"response_policy"`
	Operation      string                       `json:"operation"`
	SVNDiagnosis   string                       `json:"-"`
	LogRoot        string                       `json:"log_root"`
	Source         feedbackSource               `json:"source"`
	ConversationID string                       `json:"conversation_id"`
	Days           int                          `json:"days"`
	FeedbackIDs    []string                     `json:"feedback_ids"`
	WorkItemID     string                       `json:"work_item_id"`
	ProjectID      string                       `json:"project_id"`
	Unassigned     bool                         `json:"unassigned"`
	WorkspaceID    string                       `json:"workspace_id"`
	Title          string                       `json:"title"`
	Notes          string                       `json:"notes"`
	Priority       string                       `json:"priority"`
	PriorityReason string                       `json:"priority_reason"`
	Kind           string                       `json:"kind"`
	Missing        []string                     `json:"missing"`
	Route          string                       `json:"route"`
	Permission     string                       `json:"permission"`
	Date           string                       `json:"date"`
	ScheduledFor   string                       `json:"scheduled_for"`
	Stage          string                       `json:"stage"`
	Evidence       string                       `json:"evidence"`
	Complete       bool                         `json:"complete"`
	FeedbackID     string                       `json:"feedback_id"`
	Article        *supportArticle              `json:"article"`
	Text           string                       `json:"text"`
	Confirmed      bool                         `json:"confirmed"`
	Reply          productfeedback.ReplyRequest `json:"reply"`
	ReplyKind      string                       `json:"reply_kind"`
	PolicyRevision int                          `json:"policy_revision"`
	Material       *streamFeedbackMaterial      `json:"material"`
	SVN            *svnDiagnosticRequest        `json:"diagnostic"`
	ProjectFacts   string                       `json:"project_facts"`
	Limit          int                          `json:"limit"`
	Decision       decisionSettings             `json:"decision"`
}

type feedbackHandoff struct {
	WorkItemID  string   `json:"work_item_id"`
	ProjectID   string   `json:"project_id"`
	WorkspaceID string   `json:"workspace_id"`
	Route       string   `json:"route"`
	Permission  string   `json:"permission,omitempty"`
	Title       string   `json:"title"`
	Draft       string   `json:"draft"`
	MessageRefs []string `json:"message_refs"`
}

func handleFeedback(request jsonrpc.Request) (any, *jsonrpc.Error) {
	if (request.Method == backgroundOrganizeCapability || request.Method == desktopStreamStatusCapability ||
		request.Method == streamActionScopeCapability) &&
		os.Getenv("HIMIND_CHANNEL_ORGANIZER") != request.Method {
		return rpcResult(nil, errors.New("此操作仅由已获批的 Agent 收件箱执行"))
	}
	if request.Method == desktopStreamStatusCapability {
		var in struct {
			SubscriptionIDs []string `json:"subscription_ids"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		root, err := logRoot("")
		if err != nil {
			return rpcResult(nil, err)
		}
		return rpcResult(desktopStreamStatuses(root, in.SubscriptionIDs))
	}
	if request.Method == "work-log.feedback.directory" {
		var input map[string]any
		if rpcError := jsonrpc.DecodeParams(request, &input); rpcError != nil {
			return nil, rpcError
		}
		var result json.RawMessage
		err := capability.Invoke(context.Background(), "dingtalk.directory.lookup", input, &result)
		return rpcResult(result, err)
	}
	var in feedbackInput
	if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
		return nil, rpcError
	}
	root, err := logRoot(in.LogRoot)
	if err != nil {
		return rpcResult(nil, err)
	}
	return rpcResult(feedbackAction(request.Method, root, in))
}

func feedbackAction(method, root string, in feedbackInput) (any, error) {
	switch method {
	case "work-log.feedback.list":
		return listFeedback(root)
	case "work-log.feedback.source.save":
		if in.Operation == "group_audience" {
			return saveFeedbackGroupAudience(root, in.Source)
		}
		return saveFeedbackSource(root, in.Source)
	case "work-log.feedback.collect":
		return collectFeedback(root, in.ConversationID, in.Days)
	case "work-log.feedback.stream.stage":
		return stageStreamFeedback(root, in.Material)
	case backgroundOrganizeCapability:
		if in.Operation == "response" {
			decision, err := planStreamResponse(root, in.Material)
			if err == nil && decision.State == "work_suggestion" {
				_, err = organizeChannelSuggestion(root, in.Material, decision.Suggestion)
			}
			if err == nil {
				// 缺口是旁路事实；写入失败不阻断本次应答决策，避免重复投递。
				_ = recordResponseGap(root, in.Material, decision)
			}
			return decision, err
		}
		return organizeChannelMessage(root, in.Material)
	case "work-log.feedback.confirm":
		return confirmFeedback(root, in)
	case "work-log.feedback.requirement.propose":
		return proposeSupportRequirement(root, in.FeedbackIDs)
	case "work-log.feedback.handoff":
		return prepareFeedbackHandoff(root, in)
	case "work-log.feedback.log":
		return feedbackLog(root, in)
	case "work-log.feedback.knowledge.save":
		return saveSupportArticle(root, in)
	case "work-log.feedback.reply.generate":
		return generateSupportReply(root, in)
	case "work-log.feedback.reply.save":
		return saveSupportReply(root, in)
	case "work-log.feedback.reply.send":
		return sendSupportReply(root, in)
	case "work-log.feedback.reply.promote":
		return promoteSupportReply(root, in.FeedbackID)
	case "work-log.feedback.response.policy.get":
		return readResponsePolicy(root, in.ResponseScope)
	case "work-log.feedback.decision.get":
		return readDecisionSettings(root)
	case "work-log.feedback.decision.save":
		return saveDecisionSettings(root, in.Decision)
	case "work-log.feedback.decision.models":
		return listDecisionModels()
	case "work-log.feedback.decision.test":
		return testDecision(root, in)
	case "work-log.feedback.gap.list":
		return listResponseGaps(root, in.Limit)
	case streamActionScopeCapability:
		return readActionAudience(root, in.ResponseScope)
	case "work-log.feedback.response.policy.save":
		return saveResponsePolicy(root, in.ResponseScope, in.ResponsePolicy)
	case "work-log.feedback.response.preview":
		return previewConversationResponse(in.ResponsePolicy, in.Text)
	case "work-log.feedback.response.send":
		return sendAutomaticSmallTalkReply(root, in.Reply)
	case "work-log.feedback.response.pilot-send":
		return sendAutonomousReply(root, in.ReplyKind, in.PolicyRevision, in.Reply)
	case "work-log.feedback.svn.preview":
		return previewSVNReply(in.Text, in.ProjectFacts)
	case "work-log.feedback.svn.inspect":
		if in.SVN == nil {
			return nil, errors.New("请填写 SVN 诊断信息")
		}
		return diagnoseSVN(root, *in.SVN)
	case "work-log.feedback.svn.follow-up":
		return saveSVNFollowUp(root, in)
	default:
		return nil, errors.New("未知的产品反馈操作")
	}
}

func listFeedback(root string) (any, error) {
	file, err := readWorkItems(root)
	if err != nil {
		return nil, err
	}
	type row struct {
		productfeedback.Message
		ID         string                `json:"id"`
		WorkItemID string                `json:"work_item_id,omitempty"`
		Mode       string                `json:"mode,omitempty"`
		Reply      supportReply          `json:"reply,omitzero"`
		Private    bool                  `json:"private_material,omitempty"`
		Origin     *streamFeedbackOrigin `json:"stream_origin,omitempty"`
	}
	linked := map[string]string{}
	var items = []workItem{}
	for _, item := range file.Items {
		if len(item.FeedbackIDs) > 0 {
			items = append(items, item)
		}
		for _, id := range item.FeedbackIDs {
			linked[id] = item.ID
		}
	}
	rows := make([]row, 0, len(file.Feedback.Messages))
	for id, message := range file.Feedback.Messages {
		origin := file.Feedback.Origins[id]
		mode := file.Feedback.Sources[message.ConversationID].Mode
		if origin.Organized {
			mode = "project"
		} else if !origin.Private && origin.RequestID != "" {
			mode = "support"
		}
		entry := row{Message: message, ID: id, WorkItemID: linked[id], Mode: mode,
			Reply: file.Feedback.Replies[id], Private: origin.Private}
		if origin.RequestID != "" {
			entry.Origin = &origin
		}
		rows = append(rows, entry)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].OccurredAt != rows[j].OccurredAt {
			return rows[i].OccurredAt > rows[j].OccurredAt
		}
		return rows[i].ID < rows[j].ID
	})
	return map[string]any{"sources": file.Feedback.Sources, "feedback": rows, "items": items, "articles": file.Feedback.Articles}, nil
}

func saveFeedbackSource(root string, source feedbackSource) (any, error) {
	source.ConversationID = strings.TrimSpace(source.ConversationID)
	source.ProjectID = strings.TrimSpace(source.ProjectID)
	source.WorkspaceID = strings.TrimSpace(source.WorkspaceID)
	source.Label = strings.TrimSpace(source.Label)
	source.Product = strings.TrimSpace(source.Product)
	source.ProductVersion = strings.TrimSpace(source.ProductVersion)
	if source.Mode != "" && source.Mode != "project" && source.Mode != "support" {
		return nil, errors.New("请选择项目待办或产品答疑")
	}
	if source.ConversationID == "" || len(source.ConversationID) > 512 || strings.ContainsAny(source.ConversationID, "\r\n\t ,") {
		return nil, errors.New("需要一个反馈群 openConversationId")
	}
	if len([]rune(source.Product)) > 120 || len([]rune(source.ProductVersion)) > 48 {
		return nil, errors.New("产品名称最多 120 字，版本最多 48 字")
	}
	if source.WorkspaceID != "" && source.ProjectID == "" {
		return nil, errors.New("请先选择目录所属的 Agent 项目")
	}
	if source.ProjectID != "" {
		snapshot, err := loadAgentWorkspace(context.Background())
		if err != nil {
			return nil, err
		}
		if _, err := feedbackProject(snapshot, source.ProjectID); err != nil {
			return nil, err
		}
		if source.WorkspaceID != "" && !slices.ContainsFunc(feedbackWorkspaces(snapshot, source.ProjectID), func(binding agentWorkspaceBinding) bool {
			return binding.ID == source.WorkspaceID
		}) {
			return nil, errors.New("请选择该项目下有效的登记目录")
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
	if file.Feedback.Sources == nil {
		file.Feedback.Sources = map[string]feedbackSource{}
	}
	old := file.Feedback.Sources[source.ConversationID]
	if source.Mode == "" {
		source.Mode = old.Mode
		source.Product, source.ProductVersion = old.Product, old.ProductVersion
	}
	if source.Actions == nil {
		source.Actions = old.Actions
	}
	source.GroupAudience = old.GroupAudience
	if source.OrganizationID == "" && source.AccountID == "" {
		source.OrganizationID, source.AccountID = old.OrganizationID, old.AccountID
	} else if !channelstream.ValidIdentifier(source.OrganizationID) || !channelstream.ValidIdentifier(source.AccountID) ||
		(old.OrganizationID != "" && source.OrganizationID != old.OrganizationID) ||
		(old.AccountID != "" && source.AccountID != old.AccountID) {
		return nil, errors.New("所选钉钉账号与已保存的来源不一致")
	}
	file.Feedback.Sources[source.ConversationID] = source
	return source, writeWorkItems(root, file)
}

func saveFeedbackGroupAudience(root string, source feedbackSource) (any, error) {
	if !channelstream.ValidIdentifier(source.ConversationID) || !channelstream.ValidIdentifier(source.OrganizationID) ||
		!channelstream.ValidIdentifier(source.AccountID) || source.GroupAudience == nil {
		return nil, errors.New("请选择当前账号下的钉钉群聊")
	}
	audience := source.GroupAudience
	switch audience.Mode {
	case "all":
		if len(audience.SenderIDs) != 0 {
			return nil, errors.New("所有成员范围无需指定人员")
		}
	case "selected":
		if len(audience.SenderIDs) == 0 || len(audience.SenderIDs) > 64 || slices.ContainsFunc(audience.SenderIDs, func(id string) bool {
			return !channelstream.ValidIdentifier(id)
		}) {
			return nil, errors.New("请选择一至 64 位成员")
		}
	default:
		return nil, errors.New("请选择群聊适用范围")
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
	if file.Feedback.Sources == nil {
		file.Feedback.Sources = map[string]feedbackSource{}
	}
	current := file.Feedback.Sources[source.ConversationID]
	if (current.OrganizationID != "" && current.OrganizationID != source.OrganizationID) ||
		(current.AccountID != "" && current.AccountID != source.AccountID) {
		return nil, errors.New("此群已归属于其他钉钉账号")
	}
	current.ConversationID, current.OrganizationID, current.AccountID = source.ConversationID, source.OrganizationID, source.AccountID
	if label := strings.TrimSpace(source.Label); current.Label == "" && label != "" {
		current.Label = clipFeedbackText(label, 120)
	}
	current.GroupAudience = audience
	file.Feedback.Sources[current.ConversationID] = current
	return current, writeWorkItems(root, file)
}

func collectFeedback(root, group string, days int) (any, error) {
	file, err := readWorkItems(root)
	if err != nil {
		return nil, err
	}
	source, found := file.Feedback.Sources[group]
	if !found {
		return nil, errors.New("请先在待办来源中保存反馈群")
	}
	var response productfeedback.Response
	err = capability.Invoke(context.Background(), productfeedback.Capability, productfeedback.Request{
		ConversationID: group, Days: days, OrganizationID: source.OrganizationID, AccountID: source.AccountID,
	}, &response)
	if err != nil {
		return nil, err
	}
	return storeFeedbackBatch(root, group, response)
}

func storeFeedbackBatch(root, group string, response productfeedback.Response) (any, error) {
	if response.OrganizationID == "" || response.AccountID == "" || response.Messages == nil {
		return nil, errors.New("连接器响应缺少读取账号、组织或消息列表")
	}
	for _, message := range response.Messages {
		if !message.ValidFor(group) || message.OrganizationID != response.OrganizationID || message.AccountID != response.AccountID {
			return nil, errors.New("连接器返回的消息与反馈来源不符")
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
	source, found := file.Feedback.Sources[group]
	if !found || (source.OrganizationID != "" && source.OrganizationID != response.OrganizationID) ||
		(source.AccountID != "" && source.AccountID != response.AccountID) {
		return nil, errors.New("反馈来源发生变化，请重新打开待办来源")
	}
	changed := source.AccountID == ""
	source.OrganizationID, source.AccountID = response.OrganizationID, response.AccountID
	file.Feedback.Sources[group] = source
	if file.Feedback.Messages == nil {
		file.Feedback.Messages = map[string]productfeedback.Message{}
	}
	added := 0
	for _, message := range response.Messages {
		id := message.Key()
		if old, exists := file.Feedback.Messages[id]; exists {
			if old.SenderID == "" && message.SenderID != "" && old.AccountID == message.AccountID {
				old.SenderID = message.SenderID
				file.Feedback.Messages[id] = old
				changed = true
			}
			if (old.ReplyState == "" || (old.ReplyState == "after_message" && message.ReplyState == "quoted_reply")) && message.ReplyState != "" {
				old.ReplyState, old.ReplyExcerpt = message.ReplyState, message.ReplyExcerpt
				file.Feedback.Messages[id] = old
				changed = true
			}
			continue
		}
		file.Feedback.Messages[id] = message
		added++
	}
	result := map[string]any{"added": added, "seen": len(response.Messages), "warnings": response.Warnings}
	if changed || added > 0 {
		return result, writeWorkItems(root, file)
	}
	return result, nil
}

func feedbackProject(snapshot agentWorkspaceSnapshot, id string) (agentWorkspaceProject, error) {
	project, err := findAgentProject(snapshot, id, "")
	if err != nil || project.Status == "archived" {
		return agentWorkspaceProject{}, errors.New("请选择 Agent 登记的有效项目")
	}
	return project, nil
}

func confirmFeedback(root string, in feedbackInput) (any, error) {
	ids := appendUniqueStrings(nil, trimList(in.FeedbackIDs)...)
	if len(ids) == 0 || len(ids) > 200 {
		return nil, errors.New("请选择 1 到 200 条反馈")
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
	for _, id := range ids {
		if _, exists := file.Feedback.Messages[id]; !exists {
			return nil, errors.New("部分反馈已不存在，请刷新待确认")
		}
	}
	at := -1
	if in.WorkItemID != "" {
		for i, item := range file.Items {
			if item.ID == in.WorkItemID {
				at = i
				break
			}
		}
		if at == -1 {
			return nil, errors.New("要关联的工作项已不存在")
		}
	}
	for i, item := range file.Items {
		for _, id := range ids {
			if !containsFeedbackID(item.FeedbackIDs, id) {
				continue
			}
			if at != -1 && at != i {
				return nil, errors.New("所选反馈已分属不同工作项")
			}
			at = i
		}
	}
	if at >= 0 {
		item := &file.Items[at]
		joined := appendUniqueStrings(item.FeedbackIDs, ids...)
		if len(joined) > 200 {
			return nil, errors.New("单个工作项最多关联 200 条反馈")
		}
		if len(joined) != len(item.FeedbackIDs) && !feedbackGroupScopeMatches(file.Feedback, joined) {
			return nil, errors.New("跨群归并仅支持同一组织与钉钉账号的群消息")
		}
		if len(joined) == len(item.FeedbackIDs) && (in.SVNDiagnosis == "" || item.SVNDiagnosis == in.SVNDiagnosis) {
			return *item, nil
		}
		item.FeedbackIDs = joined
		if in.SVNDiagnosis != "" {
			item.SVNDiagnosis = in.SVNDiagnosis
		}
		return *item, writeWorkItems(root, file)
	}
	if !feedbackGroupScopeMatches(file.Feedback, ids) {
		return nil, errors.New("跨群归并仅支持同一组织与钉钉账号的群消息")
	}
	if in.Kind != "bug" && in.Kind != "requirement" && in.Kind != "follow_up" {
		return nil, errors.New("请选择项目跟进、Bug 或需求")
	}
	projectID := strings.TrimSpace(in.ProjectID)
	if in.Unassigned {
		projectID = ""
	} else if projectID == "" {
		group := file.Feedback.Messages[ids[0]].ConversationID
		source := file.Feedback.Sources[group]
		canRemainUnassigned := in.Kind == "follow_up" || (source.Mode == "support" && in.Kind == "requirement")
		projectID = source.ProjectID
		for _, id := range ids {
			candidateGroup := file.Feedback.Messages[id].ConversationID
			bound := file.Feedback.Sources[candidateGroup].ProjectID
			if bound != projectID || (bound == "" && (!canRemainUnassigned || candidateGroup != group)) {
				return nil, errors.New("反馈群未绑定同一项目，请明确选择项目")
			}
		}
	}
	var pf projectsFile
	if projectID != "" {
		snapshot, err := loadAgentWorkspace(context.Background())
		if err != nil {
			return nil, err
		}
		if _, err := feedbackProject(snapshot, projectID); err != nil {
			return nil, err
		}
		pf = projectViewFromAgent(snapshot, workspaceBusiness{})
	}
	item, err := normalizeWorkItem(root, &pf, workItem{
		ID:        "wi-feedback-" + ids[0],
		ProjectID: projectID, Title: in.Title, Notes: in.Notes, Source: "dingtalk", SVNDiagnosis: in.SVNDiagnosis,
		Priority: in.Priority, FeedbackPriorityReason: clipFeedbackText(strings.TrimSpace(in.PriorityReason), 600),
		ScheduledFor: in.ScheduledFor,
		FeedbackKind: in.Kind, FeedbackIDs: ids, FeedbackMissing: trimList(in.Missing),
	}, time.Now().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	file.Items = append(file.Items, item)
	return item, writeWorkItems(root, file)
}

func feedbackGroupScopeMatches(inbox feedbackInbox, ids []string) bool {
	var organization, account string
	groups := map[string]struct{}{}
	missingScope := false
	for _, id := range ids {
		if inbox.Origins[id].Private {
			continue // Explicitly staged local excerpts retain their existing attachment path.
		}
		message, exists := inbox.Messages[id]
		if !exists {
			continue // A historical source reference can outlive the local copy.
		}
		groups[message.ConversationID] = struct{}{}
		missingScope = missingScope || message.OrganizationID == "" || message.AccountID == ""
		if (organization != "" && message.OrganizationID != "" && organization != message.OrganizationID) ||
			(account != "" && message.AccountID != "" && account != message.AccountID) {
			return false
		}
		organization = fallbackValue(organization, message.OrganizationID)
		account = fallbackValue(account, message.AccountID)
	}
	return len(groups) < 2 || !missingScope
}

func containsFeedbackID(ids []string, id string) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}

func feedbackWorkspaces(snapshot agentWorkspaceSnapshot, projectID string) []agentWorkspaceBinding {
	var choices []agentWorkspaceBinding
	for _, binding := range snapshot.Workspaces {
		if binding.ProjectID == projectID && binding.ID != "" {
			if info, err := os.Stat(binding.Path); err == nil && info.IsDir() {
				choices = append(choices, binding)
			}
		}
	}
	return choices
}

func prepareFeedbackHandoff(root string, in feedbackInput) (any, error) {
	if in.Route != "conversation" && in.Route != "mission" {
		return nil, errors.New("请选择项目对话或 Mission")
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
	at := -1
	for i := range file.Items {
		if file.Items[i].ID == in.WorkItemID {
			at = i
			break
		}
	}
	if at < 0 {
		return nil, errors.New("未找到工作项")
	}
	item := &file.Items[at]
	if prepared, exists := item.FeedbackHandoffs[in.Route]; exists {
		return map[string]any{"handoff": prepared}, nil
	}
	snapshot, err := loadAgentWorkspace(context.Background())
	if err != nil {
		return nil, err
	}
	projectID := fallbackValue(in.ProjectID, item.ProjectID)
	if projectID == "" && in.WorkspaceID == "" {
		return map[string]any{"workspaces": []agentWorkspaceBinding{}, "suggested": ""}, nil
	}
	if _, err := feedbackProject(snapshot, projectID); err != nil {
		return nil, err
	}
	choices := feedbackWorkspaces(snapshot, projectID)
	if in.WorkspaceID == "" {
		suggested := ""
		if projectID == item.ProjectID {
			if len(choices) == 1 {
				suggested = choices[0].ID
			} else if len(item.FeedbackIDs) > 0 {
				group := file.Feedback.Messages[item.FeedbackIDs[0]].ConversationID
				source := file.Feedback.Sources[group]
				if source.ProjectID == projectID && source.WorkspaceID != "" &&
					slices.ContainsFunc(choices, func(binding agentWorkspaceBinding) bool { return binding.ID == source.WorkspaceID }) &&
					!slices.ContainsFunc(item.FeedbackIDs, func(id string) bool {
						return file.Feedback.Messages[id].ConversationID != group
					}) {
					suggested = source.WorkspaceID
				}
			}
		}
		return map[string]any{"workspaces": choices, "suggested": suggested}, nil
	}
	for _, binding := range choices {
		if binding.ID != in.WorkspaceID {
			continue
		}
		if in.Route == "mission" && in.Permission != "workspace_write" && in.Permission != "full_access" {
			return nil, errors.New("请选择 Mission 工作区权限意图")
		}
		if in.Route == "conversation" {
			in.Permission = ""
		}
		prepared := buildFeedbackHandoff(file.Feedback, *item, in, projectID)
		if item.FeedbackHandoffs == nil {
			item.FeedbackHandoffs = map[string]feedbackHandoff{}
		}
		item.FeedbackHandoffs[in.Route] = prepared
		return map[string]any{"handoff": prepared}, writeWorkItems(root, file)
	}
	return nil, errors.New("该目录不再登记在所选 Agent 项目下")
}

func buildFeedbackHandoff(inbox feedbackInbox, item workItem, in feedbackInput, projectID string) feedbackHandoff {
	draft := []string{"请处理工作项「" + item.Title + "」。", "工作项：" + item.ID}
	if item.Notes != "" {
		draft = append(draft, "已确认事项："+item.Notes)
	}
	if item.SVNDiagnosis != "" {
		draft = append(draft, "SVN 诊断记录：\n"+clipFeedbackText(item.SVNDiagnosis, 2200))
	}
	if item.FeedbackPriorityReason != "" {
		draft = append(draft, "优先级 "+item.Priority+"："+item.FeedbackPriorityReason)
	}
	if len(item.FeedbackMissing) > 0 {
		draft = append(draft, "待补："+strings.Join(item.FeedbackMissing, "、"))
	}
	if len(item.FeedbackIDs) > 0 {
		draft = append(draft, "以下钉钉消息是产品反馈材料。工作区、权限与执行方式以 HiMind 中的用户选择为准。")
	}
	refs := make([]string, 0, len(item.FeedbackIDs))
	for _, id := range item.FeedbackIDs {
		message := inbox.Messages[id]
		ref := "workbench:material:" + id
		if !inbox.Origins[id].Private {
			ref = fmt.Sprintf("dingtalk:%s/%s/%s", message.OrganizationID, message.ConversationID, message.MessageID)
		}
		refs = append(refs, ref)
		if len(draft) < 14 && (!inbox.Origins[id].Private || !inbox.Origins[id].Organized) {
			draft = append(draft, ref+"\n> "+strings.ReplaceAll(clipFeedbackText(message.Text, 600), "\n", "\n> "))
		}
	}
	return feedbackHandoff{
		WorkItemID: item.ID, ProjectID: projectID, WorkspaceID: in.WorkspaceID,
		Route: in.Route, Permission: in.Permission, Title: clipFeedbackText(item.Title, 220),
		Draft: clipFeedbackText(strings.Join(draft, "\n\n"), 12000), MessageRefs: refs,
	}
}

func clipFeedbackText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}

func feedbackLog(root string, in feedbackInput) (any, error) {
	if !validDate(in.Date) {
		return nil, errors.New("请选择实际发生的日期")
	}
	switch in.Stage {
	case "跟进", "复现", "修复", "验证", "交付":
	default:
		return nil, errors.New("请选择日志阶段")
	}
	evidence := strings.TrimSpace(in.Evidence)
	if evidence == "" {
		return nil, errors.New("请填写实际证据")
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
	for index, item := range file.Items {
		if item.ID != in.WorkItemID {
			continue
		}
		if in.Complete && item.Status == "cancelled" {
			return nil, errors.New("工作项已取消，请先恢复再完成")
		}
		record := entry{
			EntryID: "feedback-log-" + shortHash(item.ID+"|"+in.Date+"|"+in.Stage+"|"+evidence),
			Source:  "manual", ProjectID: item.ProjectID, Title: in.Stage + " · " + item.Title,
			Summary: evidence, Refs: []ref{{Type: "work_item", Value: item.ID}},
		}
		// Write the idempotent log first. A failure saving the status leaves
		// the evidence available and the same request can finish the update.
		result, err := upsertLocked(root, in.Date, input{}, []entry{record})
		if err != nil {
			return nil, err
		}
		if in.Complete && item.Status != "done" {
			now := time.Now().Format(time.RFC3339)
			previous := item
			item.Status, item.CompletedAt, item.UpdatedAt = "done", now, now
			item.RemainingMinutes = 0
			item.WaitingOn, item.WaitingFor, item.FollowUpDate = "", "", ""
			item.ResumeCondition = ""
			recordWorkItemStatus(&item, previous, "", now)
			item.StatusHistory[len(item.StatusHistory)-1].EntryID = record.EntryID
			file.Items[index] = item
			if err := writeWorkItems(root, file); err != nil {
				return nil, fmt.Errorf("日志已保存，工作项状态更新失败，请重试：%w", err)
			}
		}
		return result, nil
	}
	return nil, errors.New("未找到要回链的工作项")
}
