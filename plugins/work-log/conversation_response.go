package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/MrBaoquan/himind-extensions/internal/channelstream"
)

const smallTalkPilotConversationID = "cid5OYDC7QYd+5/UhooPfM8Fw=="

type responseScope struct {
	Kind           string `json:"kind"`
	OrganizationID string `json:"organization_id"`
	AccountID      string `json:"account_id"`
	ConversationID string `json:"conversation_id"`
}

type responsePolicy struct {
	Revision          int            `json:"revision"`
	Product           string         `json:"product"`
	Version           string         `json:"version"`
	ProductAnswer     bool           `json:"product_answer"`
	SmallTalk         bool           `json:"small_talk"`
	SmallTalkAutoSend bool           `json:"small_talk_auto_send"`
	FallbackSmallTalk bool           `json:"fallback_small_talk"`
	Autonomous        bool           `json:"autonomous,omitempty"`
	AutonomousSend    bool           `json:"autonomous_send,omitempty"`
	Rules             []responseRule `json:"rules"`
}

type responseRule struct {
	Title        string   `json:"title"`
	TopicID      string   `json:"topic_id,omitempty"`
	Version      string   `json:"version,omitempty"`
	Questions    []string `json:"questions"`
	Answer       string   `json:"answer"`
	ReferenceURL string   `json:"reference_url"`
}

type responseDecision struct {
	State             string        `json:"state"`
	Answer            string        `json:"answer,omitempty"`
	Reason            string        `json:"reason,omitempty"`
	Rule              *responseRule `json:"rule,omitempty"`
	SmallTalkAutoSend bool          `json:"small_talk_auto_send,omitempty"`
	Fallback          bool          `json:"fallback,omitempty"`
	Source            string        `json:"source,omitempty"`
	Confidence        float64       `json:"confidence,omitempty"`
	Model             string        `json:"model,omitempty"`
	LatencyMS         int64         `json:"latency_ms,omitempty"`
	ReplyKind         string        `json:"reply_kind,omitempty"`
	Suggestion        string        `json:"suggestion,omitempty"`
	PilotSend         bool          `json:"pilot_send,omitempty"`
	PolicyRevision    int           `json:"policy_revision,omitempty"`
}

//go:embed assets/product-response-rules.json
var productResponseRulesJSON []byte

func builtinResponseRules(product string) ([]responseRule, error) {
	var catalog []struct {
		Products []string       `json:"products"`
		Rules    []responseRule `json:"rules"`
	}
	if err := json.Unmarshal(productResponseRulesJSON, &catalog); err != nil {
		return nil, err
	}
	for _, entry := range catalog {
		for _, name := range entry.Products {
			if strings.EqualFold(name, product) {
				return entry.Rules, nil
			}
		}
	}
	return nil, nil
}

func (scope responseScope) key() (string, error) {
	if scope.Kind != "group" && scope.Kind != "direct" {
		return "", errors.New("请选择已登记的群聊或私聊")
	}
	for _, value := range []string{scope.OrganizationID, scope.AccountID, scope.ConversationID} {
		if value == "" || len(value) > 512 || strings.TrimSpace(value) != value {
			return "", errors.New("会话缺少稳定的账号或来源")
		}
	}
	encoded, _ := json.Marshal(scope)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func readResponsePolicy(root string, scope responseScope) (responsePolicy, error) {
	policy, _, err := readResponseSettings(root, scope)
	return policy, err
}

func readResponseSettings(root string, scope responseScope) (responsePolicy, *feedbackGroupAudience, error) {
	key, err := scope.key()
	if err != nil {
		return responsePolicy{}, nil, err
	}
	file, err := readWorkItems(root)
	if err != nil {
		return responsePolicy{}, nil, err
	}
	policy := file.Feedback.ResponsePolicies[key]
	if policy.SmallTalkAutoSend && !smallTalkPilotScope(file, scope) {
		policy.SmallTalkAutoSend = false
	}
	if policy.AutonomousSend && !autonomousPilotScope(file, scope) {
		policy.AutonomousSend = false
	}
	source := file.Feedback.Sources[scope.ConversationID]
	if scope.Kind == "group" && source.OrganizationID == scope.OrganizationID && source.AccountID == scope.AccountID {
		return policy, source.GroupAudience, nil
	}
	return policy, nil, nil
}

func (audience *feedbackGroupAudience) allows(sender string) bool {
	return audience == nil || audience.Mode == "all" ||
		(audience.Mode == "selected" && sender != "" && slices.Contains(audience.SenderIDs, sender))
}

func readActionAudience(root string, scope responseScope) (feedbackGroupAudience, error) {
	if scope.Kind != "group" {
		return feedbackGroupAudience{}, errors.New("群闲聊授权需要群聊范围")
	}
	if _, err := scope.key(); err != nil {
		return feedbackGroupAudience{}, err
	}
	file, err := readWorkItems(root)
	if err != nil {
		return feedbackGroupAudience{}, err
	}
	source, exists := file.Feedback.Sources[scope.ConversationID]
	if !exists || source.OrganizationID != scope.OrganizationID || source.AccountID != scope.AccountID {
		return feedbackGroupAudience{}, errors.New("当前群尚未绑定到此钉钉账号")
	}
	if source.GroupAudience == nil {
		// Existing bound sources apply to all senders until explicitly limited.
		return feedbackGroupAudience{Mode: "all"}, nil
	}
	audience := *source.GroupAudience
	switch audience.Mode {
	case "all":
		if len(audience.SenderIDs) != 0 {
			return feedbackGroupAudience{}, errors.New("所有成员范围包含了指定人员，请重新保存范围")
		}
	case "selected":
		if len(audience.SenderIDs) == 0 || len(audience.SenderIDs) > 64 || slices.ContainsFunc(audience.SenderIDs, func(id string) bool {
			return !channelstream.ValidIdentifier(id)
		}) {
			return feedbackGroupAudience{}, errors.New("已保存的群成员范围无效，请重新选择成员")
		}
		audience.SenderIDs = slices.Clone(audience.SenderIDs)
		slices.Sort(audience.SenderIDs)
		audience.SenderIDs = slices.Compact(audience.SenderIDs)
	default:
		return feedbackGroupAudience{}, errors.New("已保存的群成员范围无效，请重新选择范围")
	}
	return audience, nil
}

func smallTalkPilotScope(file workItemsFile, scope responseScope) bool {
	if scope.Kind != "group" || scope.ConversationID != smallTalkPilotConversationID {
		return false
	}
	source, exists := file.Feedback.Sources[scope.ConversationID]
	return exists && source.OrganizationID == scope.OrganizationID && source.AccountID == scope.AccountID
}

func autonomousPilotScope(file workItemsFile, scope responseScope) bool {
	source, exists := file.Feedback.Sources[scope.ConversationID]
	return scope.Kind == "group" && exists && source.GroupAudience != nil &&
		source.OrganizationID == scope.OrganizationID && source.AccountID == scope.AccountID
}

func saveResponsePolicy(root string, scope responseScope, policy responsePolicy) (responsePolicy, error) {
	key, err := scope.key()
	if err != nil {
		return responsePolicy{}, err
	}
	if policy.SmallTalkAutoSend && (scope.Kind != "group" || !policy.SmallTalk) {
		return responsePolicy{}, errors.New("闲聊自动回复仅适用于已开启闲聊的群聊")
	}
	if policy.AutonomousSend && (!policy.Autonomous || scope.Kind != "group") {
		return responsePolicy{}, errors.New("自动发送试点需要开启该群的自主消息处理")
	}
	if policy.Autonomous && policy.SmallTalkAutoSend {
		return responsePolicy{}, errors.New("自主处理使用独立的自动回复授权")
	}
	policy, err = cleanResponsePolicy(policy)
	if err != nil {
		return responsePolicy{}, err
	}
	unlock, err := lockRoot(root)
	if err != nil {
		return responsePolicy{}, err
	}
	defer unlock()
	file, err := readWorkItems(root)
	if err != nil {
		return responsePolicy{}, err
	}
	if policy.SmallTalkAutoSend && !smallTalkPilotScope(file, scope) {
		return responsePolicy{}, errors.New("群聊自动回复仅适用于已登记且账号匹配的 HiMind AI 产品反馈交流群")
	}
	if policy.AutonomousSend && !autonomousPilotScope(file, scope) {
		return responsePolicy{}, errors.New("请先为已绑定账号的试点群保存成员范围")
	}
	current := file.Feedback.ResponsePolicies[key]
	if current.Revision != policy.Revision {
		return responsePolicy{}, errors.New("会话应答设置已有更新，请重新打开")
	}
	if file.Feedback.ResponsePolicies == nil {
		file.Feedback.ResponsePolicies = map[string]responsePolicy{}
	}
	policy.Revision++
	file.Feedback.ResponsePolicies[key] = policy
	return policy, writeWorkItems(root, file)
}

func cleanResponsePolicy(policy responsePolicy) (responsePolicy, error) {
	policy.Product = strings.TrimSpace(policy.Product)
	policy.Version = strings.TrimSpace(policy.Version)
	if len([]rune(policy.Product)) > 120 || len([]rune(policy.Version)) > 48 || len(policy.Rules) > 30 {
		return policy, errors.New("请检查产品、版本或规则条数")
	}
	if policy.Product == "" && (policy.ProductAnswer || len(policy.Rules) > 0) {
		return policy, errors.New("请填写应答规则适用的产品")
	}
	for i, rule := range policy.Rules {
		rule.Title = strings.TrimSpace(rule.Title)
		rule.Version = strings.TrimSpace(rule.Version)
		rule.Answer = strings.TrimSpace(rule.Answer)
		rule.ReferenceURL = strings.TrimSpace(rule.ReferenceURL)
		ref, err := url.Parse(rule.ReferenceURL)
		if err != nil || ref.Scheme != "https" || ref.Hostname() == "" || ref.User != nil || len(rule.ReferenceURL) > 400 ||
			rule.Title == "" || len([]rune(rule.Title)) > 120 || len([]rune(rule.Version)) > 48 ||
			rule.Answer == "" || len([]rune(rule.Answer)) > 900 || supportLink.MatchString(rule.Answer) ||
			len(rule.Questions) == 0 || len(rule.Questions) > 12 {
			return policy, errors.New("规则需要标题、问法、核准的答案及可对该会话引用的 HTTPS 依据")
		}
		for j, question := range rule.Questions {
			question = strings.TrimSpace(question)
			if normalizeResponseQuestion(question) == "" || len([]rune(question)) > 180 || strings.ContainsAny(question, "\r\n") {
				return policy, errors.New("每条问法须为一句不超过 180 字的问题")
			}
			rule.Questions[j] = question
		}
		policy.Rules[i] = rule
	}
	if !policy.SmallTalk {
		policy.FallbackSmallTalk = false
	}
	return policy, nil
}

func normalizeResponseQuestion(value string) string {
	value = strings.TrimFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	})
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func previewConversationResponse(policy responsePolicy, text string) (responseDecision, error) {
	if normalizeResponseQuestion(text) == "" || len([]rune(text)) > 1500 {
		return responseDecision{}, errors.New("请输入 1–1500 字的试跑消息")
	}
	policy, err := cleanResponsePolicy(policy)
	if err != nil {
		return responseDecision{}, err
	}
	if !policy.ProductAnswer && !policy.SmallTalk {
		return responseDecision{State: "no_reply", Reason: "此会话未开启应答"}, nil
	}
	question := normalizeResponseQuestion(text)
	if policy.ProductAnswer {
		requested := supportVersion.FindString(text)
		version := policy.Version
		if configured := supportVersion.FindString(version); requested != "" && configured != "" && requested != configured {
			return responseDecision{State: "manual_review", Reason: "消息版本与会话设置不一致"}, nil
		}
		if version == "" {
			version = requested
		}
		builtin, err := builtinResponseRules(policy.Product)
		if err != nil {
			return responseDecision{}, err
		}
		for _, rules := range [][]responseRule{policy.Rules, builtin} {
			matched, ambiguous := matchConversationRules(rules, question, version)
			if ambiguous {
				return responseDecision{State: "manual_review", Reason: "同一问题命中多条适用规则，请人工核对"}, nil
			}
			if matched != nil {
				return responseDecision{State: "product_reply", Answer: matched.Answer, Rule: matched}, nil
			}
		}
	}
	switch question {
	case "你好", "您好", "嗨", "早上好", "晚上好", "谢谢", "多谢", "谢谢你", "hello", "hi":
		if !policy.SmallTalk {
			return responseDecision{State: "no_reply", Reason: "此会话未开启闲聊"}, nil
		}
		answer := "你好！"
		if strings.Contains(question, "谢") {
			answer = "不客气！"
		}
		return responseDecision{State: "casual_reply", Answer: answer}, nil
	default:
		if policy.SmallTalk && policy.FallbackSmallTalk {
			return responseDecision{State: "chat_draft", Fallback: true, Reason: "没有已核准答案，按兜底回复拟稿"}, nil
		}
		return responseDecision{State: "manual_review", Reason: "没有可用于应答的已核准规则，请人工核对"}, nil
	}
}

func matchConversationRules(rules []responseRule, question, version string) (*responseRule, bool) {
	var found *responseRule
	for i := range rules {
		rule := &rules[i]
		if rule.Version != "" && !strings.EqualFold(rule.Version, version) {
			continue
		}
		for _, phrase := range rule.Questions {
			if normalizeResponseQuestion(phrase) == question {
				if found != nil {
					return nil, true
				}
				found = rule
				break
			}
		}
	}
	return found, false
}

var productInquiry = regexp.MustCompile(`(?i)\b(svn|himind|unity|ue[45]?)\b|产品|版本|仓库|提交流程|报错|权限|安装|配置|检出|提交|通知|工作流`)
var smallTalkQuestion = regexp.MustCompile(`^(?:周末过得怎么样|今天过得怎么样|最近过得怎么样|最近怎么样|今天心情怎么样|最近还好吗)[？?]?$|^(?:周末愉快|节日快乐|早安|晚安)[！!]?$`)
var dingMentionSuffix = regexp.MustCompile(`^(.{1,40})@[^\s@，,：:、！？!?。.!]{1,40}[，,：:、！？!?。.!]*$`)

func isSupportedSmallTalkGreeting(text string) bool {
	question := normalizeResponseQuestion(text)
	switch question {
	case "你好", "您好", "嗨", "早上好", "晚上好", "谢谢", "多谢", "谢谢你", "hello", "hi":
		return true
	default:
		return smallTalkQuestion.MatchString(question)
	}
}

func conversationResponseText(text string, kind string) string {
	if kind == "group" {
		text = dingMentionPrefix.ReplaceAllString(text, "")
		if match := dingMentionSuffix.FindStringSubmatch(text); len(match) == 2 && isSupportedSmallTalkGreeting(match[1]) {
			text = match[1]
		}
	}
	return strings.TrimSpace(text)
}

func planStreamResponse(root string, material *streamFeedbackMaterial) (responseDecision, error) {
	if material == nil {
		return responseDecision{}, errors.New("需要 Agent 接收的会话消息")
	}
	scope := responseScope{Kind: material.Kind, OrganizationID: material.OrganizationID,
		AccountID: material.AccountID, ConversationID: material.Message.ConversationID}
	policy, audience, err := readResponseSettings(root, scope)
	if err != nil {
		return responseDecision{}, err
	}
	if !audience.allows(material.Message.SenderID) || policy.Revision == 0 ||
		(!policy.ProductAnswer && !policy.SmallTalk && !policy.Autonomous) {
		return responseDecision{State: "no_reply"}, nil
	}
	text := conversationResponseText(material.Message.Text, material.Kind)
	if text == "" || len([]rune(text)) > 1500 {
		return responseDecision{State: "manual_review", Reason: "需要人工核对消息正文"}, nil
	}
	if policy.Autonomous {
		settings, _ := readDecisionSettings(root)
		return processAutonomousResponse(root, scope, material, policy, settings, text)
	}
	decision, err := previewConversationResponse(policy, text)
	if err != nil || decision.State == "product_reply" || decision.State == "no_reply" ||
		decision.State == "chat_draft" && decision.Fallback ||
		decision.State == "manual_review" && decision.Reason != "没有可用于应答的已核准规则，请人工核对" {
		return decision, err
	}
	// 精确规则没有命中时，才交给工作台级决策模型；模型只选规则，不生成答案。
	if decision.State == "manual_review" && policy.ProductAnswer && isNoApprovedRuleReason(decision.Reason) {
		if settings, settingsErr := readDecisionSettings(root); settingsErr == nil && settings.Enabled {
			if modeled, ok := decideProductReply(policy, settings, text); ok {
				return modeled, nil
			}
		}
	}
	productName := strings.ToLower(policy.Product)
	if productInquiry.MatchString(text) || (productName != "" && strings.Contains(strings.ToLower(text), productName)) {
		// 没有已核准答案时，按会话设置决定是转人工还是用闲聊兜底；
		// 兜底永远不会自动发送，避免把未核实的答复直接发进群。
		if policy.SmallTalk && policy.FallbackSmallTalk {
			return responseDecision{State: "chat_draft", Fallback: true, Reason: "没有已核准答案，按兜底回复拟稿"}, nil
		}
		return responseDecision{State: "manual_review", Reason: "缺少适用的核准答案，请人工核对"}, nil
	}
	if !policy.SmallTalk {
		if policy.ProductAnswer && decision.State == "manual_review" {
			return decision, nil
		}
		return responseDecision{State: "no_reply"}, nil
	}
	// The managed ChatOnly conversation can interpret short follow-ups using
	// the approved conversation history, and can defer non-social requests.
	autoSend := policy.SmallTalkAutoSend && scope.Kind == "group" && !decision.Fallback &&
		(decision.State == "casual_reply" || smallTalkQuestion.MatchString(text))
	return responseDecision{State: "chat_draft", SmallTalkAutoSend: autoSend}, nil
}
