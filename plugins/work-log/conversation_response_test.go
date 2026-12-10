package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/MrBaoquan/himind-extensions/sdk/jsonrpc"
)

var projectFormRule = responseRule{
	Title:        "演示项目 · 设计侧交接约定",
	Questions:    []string{"设计侧要填项目表吗", "设计要不要填项目表"},
	Answer:       "设计侧在网页创建展项仓库，制作并提交资源，无需填写项目表。提交流程沿用原方式。",
	ReferenceURL: "https://example.invalid/project/confirmed-handoff",
}

func TestConversationResponseSmallTalkFallback(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org-1", AccountID: "account-1", ConversationID: "conversation-1"}
	if _, err := saveResponsePolicy(root, scope, responsePolicy{
		Product: "HiMind SVN", ProductAnswer: true, SmallTalk: true, FallbackSmallTalk: true,
	}); err != nil {
		t.Fatal(err)
	}
	decision, err := planStreamResponse(root, gapMaterial("message-1", "SVN 报错打不开"))
	if err != nil || decision.State != "chat_draft" || !decision.Fallback || decision.SmallTalkAutoSend {
		t.Fatalf("fallback decision = %+v, err = %v", decision, err)
	}

	current, err := readResponsePolicy(root, scope)
	if err != nil {
		t.Fatal(err)
	}
	current.FallbackSmallTalk = false
	if _, err := saveResponsePolicy(root, scope, current); err != nil {
		t.Fatal(err)
	}
	decision, err = planStreamResponse(root, gapMaterial("message-2", "SVN 报错打不开"))
	if err != nil || decision.State != "manual_review" || decision.Fallback {
		t.Fatalf("manual decision = %+v, err = %v", decision, err)
	}
}

func TestConversationResponseReplay(t *testing.T) {
	policy := responsePolicy{
		Product: "HiMind SVN", Version: "1.2", ProductAnswer: true, Rules: []responseRule{projectFormRule},
	}
	for _, test := range []struct {
		question string
		state    string
		answer   string
		reason   string
	}{
		{"设计侧要填项目表吗？", "product_reply", "无需填写项目表", ""},
		{"  怎么提交展项资源？ ", "product_reply", "SVN Commit", ""},
		{"SVN 提交后钉钉没通知", "manual_review", "", "人工核对"},
		{"谁应该建项目仓库？", "manual_review", "", "人工核对"},
		{"平面选 Unity 还是 UE？", "manual_review", "", "人工核对"},
		{"设计侧要填项目表吗？通知送达了吗？", "manual_review", "", "人工核对"},
		{"2.0 怎么提交展项资源？", "manual_review", "", "版本"},
		{"你好！", "no_reply", "", "未开启闲聊"},
	} {
		t.Run(test.question, func(t *testing.T) {
			result, err := previewConversationResponse(policy, test.question)
			if err != nil || result.State != test.state || !strings.Contains(result.Answer, test.answer) ||
				!strings.Contains(result.Reason, test.reason) {
				t.Fatalf("decision = %+v, err = %v", result, err)
			}
			if result.State == "product_reply" && (result.Rule == nil || result.Rule.ReferenceURL == "") {
				t.Fatalf("rule reply lacks a source: %+v", result)
			}
			repeated, err := previewConversationResponse(policy, test.question)
			if err != nil || !reflect.DeepEqual(repeated, result) {
				t.Fatalf("replay differed: %+v, err = %v", repeated, err)
			}
		})
	}
	policy.SmallTalk = true
	for question, state := range map[string]string{"谢谢。": "casual_reply", "谢谢，提交后没通知": "manual_review", "这个版本怎么配置": "manual_review"} {
		result, err := previewConversationResponse(policy, question)
		if err != nil || result.State != state {
			t.Fatalf("%q: decision = %+v, err = %v", question, result, err)
		}
	}
}

func TestConversationResponseRuleScopeAndConflict(t *testing.T) {
	local := projectFormRule
	local.Version = "1.2"
	local.Questions = []string{"怎么创建展项仓库"}
	policy := responsePolicy{Product: "HiMind SVN", ProductAnswer: true, Rules: []responseRule{local}}
	for version, title := range map[string]string{"1.2": local.Title, "1.3": "创建展项仓库", "": "创建展项仓库"} {
		policy.Version = version
		result, err := previewConversationResponse(policy, local.Questions[0])
		if err != nil || result.Rule == nil || result.Rule.Title != title {
			t.Fatalf("version %q: decision = %+v, err = %v", version, result, err)
		}
	}
	policy.Version = "1.2"
	policy.Rules = append(policy.Rules, local)
	result, err := previewConversationResponse(policy, local.Questions[0])
	if err != nil || result.State != "manual_review" || !strings.Contains(result.Reason, "多条") {
		t.Fatalf("conflict: decision = %+v, err = %v", result, err)
	}
	policy.Product = "其他产品"
	policy.Rules = nil
	result, err = previewConversationResponse(policy, local.Questions[0])
	if err != nil || result.State != "manual_review" {
		t.Fatalf("unrelated product: decision = %+v, err = %v", result, err)
	}
	local.ReferenceURL = "http://example.invalid/"
	policy.Rules = []responseRule{local}
	if _, err := previewConversationResponse(policy, local.Questions[0]); err == nil {
		t.Fatal("unapproved source scheme accepted")
	}
}

func TestConversationResponsePolicyPersistsWithoutMessages(t *testing.T) {
	root := t.TempDir()
	group := responseScope{Kind: "group", OrganizationID: "org", AccountID: "account", ConversationID: smallTalkPilotConversationID}
	direct := group
	direct.Kind = "direct"
	file, err := readWorkItems(root)
	if err != nil {
		t.Fatal(err)
	}
	file.Feedback.Sources = map[string]feedbackSource{
		group.ConversationID: {OrganizationID: group.OrganizationID, AccountID: group.AccountID, Mode: "support"},
	}
	if err := writeWorkItems(root, file); err != nil {
		t.Fatal(err)
	}
	policy, err := saveResponsePolicy(root, group, responsePolicy{
		Product: "HiMind SVN", ProductAnswer: true, SmallTalk: true, SmallTalkAutoSend: true,
		Rules: []responseRule{projectFormRule},
	})
	if err != nil || policy.Revision != 1 {
		t.Fatalf("policy = %+v, err = %v", policy, err)
	}
	if _, err := saveResponsePolicy(root, direct, responsePolicy{SmallTalk: true}); err != nil {
		t.Fatal(err)
	}
	got, err := readResponsePolicy(root, group)
	if err != nil || !reflect.DeepEqual(got, policy) || !got.SmallTalk || !got.SmallTalkAutoSend {
		t.Fatalf("group = %+v, err = %v", got, err)
	}
	got, err = readResponsePolicy(root, direct)
	if err != nil || !got.SmallTalk || got.SmallTalkAutoSend || got.ProductAnswer || len(got.Rules) != 0 {
		t.Fatalf("private = %+v, err = %v", got, err)
	}
	group.AccountID = "other-account"
	got, err = readResponsePolicy(root, group)
	if err != nil || got.Revision != 0 {
		t.Fatalf("other account = %+v, err = %v", got, err)
	}
	group.AccountID = "account"
	group.OrganizationID = "other-org"
	got, err = readResponsePolicy(root, group)
	if err != nil || got.Revision != 0 {
		t.Fatalf("other organization = %+v, err = %v", got, err)
	}
	group.OrganizationID = "org"
	if _, err := saveResponsePolicy(root, group, responsePolicy{}); err == nil {
		t.Fatal("stale settings overwrote the active revision")
	}
	file, err = readWorkItems(root)
	if err != nil || len(file.Feedback.Messages) != 0 || len(file.Feedback.Replies) != 0 || len(file.Items) != 0 {
		t.Fatalf("policy became message material: %+v, err = %v", file.Feedback, err)
	}
}

func TestConversationAutoSendSettingRequiresGroupAndSmallTalk(t *testing.T) {
	root := t.TempDir()
	group := responseScope{Kind: "group", OrganizationID: "org", AccountID: "reader", ConversationID: smallTalkPilotConversationID}
	file, err := readWorkItems(root)
	if err != nil {
		t.Fatal(err)
	}
	file.Feedback.Sources = map[string]feedbackSource{
		group.ConversationID: {OrganizationID: group.OrganizationID, AccountID: group.AccountID, Mode: "support"},
		"other-group":        {OrganizationID: group.OrganizationID, AccountID: group.AccountID, Mode: "support"},
	}
	if err := writeWorkItems(root, file); err != nil {
		t.Fatal(err)
	}
	if _, err := saveResponsePolicy(root, group, responsePolicy{SmallTalk: true, SmallTalkAutoSend: true}); err != nil {
		t.Fatal(err)
	}
	private := group
	private.Kind = "direct"
	if _, err := saveResponsePolicy(root, private, responsePolicy{SmallTalk: true, SmallTalkAutoSend: true}); err == nil {
		t.Fatal("private scope accepted group automatic reply setting")
	}
	if _, err := saveResponsePolicy(root, group, responsePolicy{SmallTalkAutoSend: true}); err == nil {
		t.Fatal("automatic reply accepted while small talk is disabled")
	}
	for _, scope := range []responseScope{
		{Kind: "group", OrganizationID: group.OrganizationID, AccountID: group.AccountID, ConversationID: "other-group"},
		{Kind: "group", OrganizationID: "other-org", AccountID: group.AccountID, ConversationID: group.ConversationID},
		{Kind: "group", OrganizationID: group.OrganizationID, AccountID: "other-reader", ConversationID: group.ConversationID},
	} {
		if _, err := saveResponsePolicy(root, scope, responsePolicy{SmallTalk: true, SmallTalkAutoSend: true}); err == nil {
			t.Fatalf("automatic reply accepted outside the pilot scope: %+v", scope)
		}
	}
	material := &streamFeedbackMaterial{Kind: "group", OrganizationID: "org", AccountID: "reader"}
	material.Message.ConversationID = group.ConversationID
	material.Message.Text = "@我 周末过得怎么样？"
	decision, err := planStreamResponse(root, material)
	if err != nil || decision.State != "chat_draft" || !decision.SmallTalkAutoSend {
		t.Fatalf("automatic small-talk plan = %+v, error = %v", decision, err)
	}
	material.Message.Text = "@我 周末过得怎么样？请你把表发给我。"
	decision, err = planStreamResponse(root, material)
	if err != nil || decision.SmallTalkAutoSend {
		t.Fatalf("mixed request without product terms should not auto-send = %+v, error = %v", decision, err)
	}
	material.Message.Text = "@我 SVN 提交后没通知，周末过得怎么样？"
	decision, err = planStreamResponse(root, material)
	if err != nil || decision.State != "manual_review" || decision.SmallTalkAutoSend {
		t.Fatalf("mixed business intent should not auto-send = %+v, error = %v", decision, err)
	}
}

func TestGroupResponseAudienceIsAdditiveAndScoped(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org", AccountID: "account", ConversationID: smallTalkPilotConversationID}
	source := feedbackSource{ConversationID: scope.ConversationID, OrganizationID: scope.OrganizationID,
		AccountID: scope.AccountID, Label: "已登记群", Mode: "support", Product: "HiMind"}
	if _, err := saveFeedbackSource(root, source); err != nil {
		t.Fatal(err)
	}
	patch := feedbackSource{ConversationID: scope.ConversationID, OrganizationID: scope.OrganizationID, AccountID: scope.AccountID,
		GroupAudience: &feedbackGroupAudience{Mode: "all"}}
	got, err := saveFeedbackGroupAudience(root, patch)
	if err != nil || got.(feedbackSource).Product != source.Product || got.(feedbackSource).Label != source.Label {
		t.Fatalf("saved audience modified source details: %+v, %v", got, err)
	}
	if _, err := saveResponsePolicy(root, scope, responsePolicy{SmallTalk: true, SmallTalkAutoSend: true}); err != nil {
		t.Fatal(err)
	}
	message := &streamFeedbackMaterial{Kind: "group", OrganizationID: scope.OrganizationID, AccountID: scope.AccountID}
	message.Message.ConversationID, message.Message.Text, message.Message.SenderID = scope.ConversationID, "周末愉快", "another-member"
	if result, err := planStreamResponse(root, message); err != nil || !result.SmallTalkAutoSend {
		t.Fatalf("unlisted member rejected in all-members mode: %+v, %v", result, err)
	}
	for _, text := range []string{"hello@马宝全", "@马宝全 hello"} {
		message.Message.Text = text
		result, err := planStreamResponse(root, message)
		if err != nil || result.State != "chat_draft" || !result.SmallTalkAutoSend {
			t.Errorf("greeting with an attached DingTalk mention should remain auto-send eligible: text=%q decision=%+v error=%v", text, result, err)
		}
	}
	message.Message.Text = "周末愉快"
	patch.GroupAudience = &feedbackGroupAudience{Mode: "selected", SenderIDs: []string{"selected-member"}}
	if _, err := saveFeedbackGroupAudience(root, patch); err != nil {
		t.Fatal(err)
	}
	if result, err := planStreamResponse(root, message); err != nil || result.State != "no_reply" {
		t.Fatalf("unselected member received a response: %+v, %v", result, err)
	}
	message.Message.SenderID = "selected-member"
	if result, err := planStreamResponse(root, message); err != nil || !result.SmallTalkAutoSend {
		t.Fatalf("selected member rejected: %+v, %v", result, err)
	}
	patch.AccountID = "other-account"
	if _, err := saveFeedbackGroupAudience(root, patch); err == nil {
		t.Fatal("another account overwrote the group audience")
	}
	source.Label = "已改名"
	if _, err := saveFeedbackSource(root, source); err != nil {
		t.Fatal(err)
	}
	if result, err := planStreamResponse(root, message); err != nil || !result.SmallTalkAutoSend {
		t.Fatalf("source edit dropped its audience: %+v, %v", result, err)
	}
}

func TestGroupActionScopeCapabilityReturnsLiveAudienceOnlyForBoundSource(t *testing.T) {
	root := t.TempDir()
	scope := responseScope{Kind: "group", OrganizationID: "org", AccountID: "account", ConversationID: smallTalkPilotConversationID}
	source := feedbackSource{ConversationID: scope.ConversationID, OrganizationID: scope.OrganizationID,
		AccountID: scope.AccountID, GroupAudience: &feedbackGroupAudience{Mode: "selected", SenderIDs: []string{"sender-b", "sender-a"}}}
	if _, err := saveFeedbackSource(root, source); err != nil {
		t.Fatal(err)
	}
	if _, err := saveFeedbackGroupAudience(root, source); err != nil {
		t.Fatal(err)
	}
	audience, err := readActionAudience(root, scope)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(audience, feedbackGroupAudience{Mode: "selected", SenderIDs: []string{"sender-a", "sender-b"}}) {
		t.Fatalf("sorted selected audience mismatch: %+v", audience)
	}
	for _, field := range []string{"account", "organization", "conversation", "kind"} {
		other := scope
		switch field {
		case "account":
			other.AccountID = "another-account"
		case "organization":
			other.OrganizationID = "another-org"
		case "conversation":
			other.ConversationID = "another-group"
		case "kind":
			other.Kind = "direct"
		}
		if _, err := readActionAudience(root, other); err == nil {
			t.Fatalf("action scope must reject a different %s", field)
		}
	}
	source.GroupAudience = &feedbackGroupAudience{Mode: "all"}
	if _, err := saveFeedbackGroupAudience(root, source); err != nil {
		t.Fatal(err)
	}
	if audience, err := readActionAudience(root, scope); err != nil || audience.Mode != "all" || len(audience.SenderIDs) != 0 {
		t.Fatalf("changed live audience was not read back: %+v, %v", audience, err)
	}
	params, err := json.Marshal(map[string]any{"log_root": root, "response_scope": scope})
	if err != nil {
		t.Fatal(err)
	}
	request := jsonrpc.Request{Method: streamActionScopeCapability, Params: params}
	t.Setenv("HIMIND_CHANNEL_ORGANIZER", "")
	if _, rpcError := handleFeedback(request); rpcError == nil {
		t.Fatal("audience capability accepted a call without host organizer identity")
	}
	t.Setenv("HIMIND_CHANNEL_ORGANIZER", streamActionScopeCapability)
	if result, rpcError := handleFeedback(request); rpcError != nil || result.(feedbackGroupAudience).Mode != "all" {
		t.Fatalf("host audience capability failed: %+v, %+v", result, rpcError)
	}
}

func TestConversationResponseTextStripsCompactMentionOnlyFromKnownGreetings(t *testing.T) {
	for _, test := range []struct {
		kind string
		text string
		want string
	}{
		{kind: "group", text: "hello@马宝全", want: "hello"},
		{kind: "group", text: "你好@马宝全", want: "你好"},
		{kind: "group", text: "@马宝全 hello", want: "hello"},
		{kind: "group", text: "联系hello@example.com", want: "联系hello@example.com"},
		{kind: "direct", text: "hello@马宝全", want: "hello@马宝全"},
	} {
		if got := conversationResponseText(test.text, test.kind); got != test.want {
			t.Errorf("conversationResponseText(%q, %q) = %q, want %q", test.text, test.kind, got, test.want)
		}
	}
}

func TestLiveConversationResponseRoutesAndPrecedence(t *testing.T) {
	root := t.TempDir()
	material := &streamFeedbackMaterial{Kind: "direct", OrganizationID: "org", AccountID: "reader"}
	material.Message.ConversationID = "peer"
	for _, scope := range []responseScope{
		{Kind: "direct", OrganizationID: "org", AccountID: "reader", ConversationID: "peer"},
		{Kind: "group", OrganizationID: "org", AccountID: "reader", ConversationID: "room"},
	} {
		policy := responsePolicy{SmallTalk: true, ProductAnswer: true, Product: "HiMind SVN", Rules: []responseRule{projectFormRule}}
		if _, err := saveResponsePolicy(root, scope, policy); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct{ kind, account, conversation, text, want string }{
		{"direct", "reader", "peer", "周末去公园散步了。", "chat_draft"},
		{"direct", "reader", "peer", "你觉得我还会去第二次吗？", "chat_draft"},
		{"group", "reader", "room", "@接收人 好久不见，周末愉快！", "chat_draft"},
		{"group", "reader", "room", "@接收人 设计侧要填项目表吗？", "product_reply"},
		{"direct", "reader", "peer", "谢谢，SVN 提交后钉钉没通知。", "manual_review"},
		{"direct", "another", "peer", "你好。", "no_reply"},
		{"group", "reader", "peer", "你好。", "no_reply"},
	} {
		material.Kind, material.AccountID, material.Message.ConversationID, material.Message.Text =
			row.kind, row.account, row.conversation, row.text
		got, err := planStreamResponse(root, material)
		if err != nil || got.State != row.want {
			t.Fatalf("%q: got %v, want %q: %v", row.text, got, row.want, err)
		}
	}
}
