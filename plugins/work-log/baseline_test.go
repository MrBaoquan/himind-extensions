package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestProductHelpBaselineSnapshot 记录主题包接入前的真实覆盖率。
// 这是一份“当前行为快照”：接入主题召回后，期望状态会变化，需要同步更新本用例。
func TestProductHelpBaselineSnapshot(t *testing.T) {
	cases := []struct {
		question   string
		wantState  string
		topicID    string
		topicTitle string
	}{
		{"怎么创建展项仓库", "product_reply", "svn.exhibit.create", "创建展项仓库"},
		{"展项仓库怎么建", "product_reply", "svn.exhibit.create", "创建展项仓库"},
		{"怎么提交展项资源", "product_reply", "svn.daily.commit", "更新和提交展项资源"},
		{"SVN 怎么提交资源", "product_reply", "svn.daily.commit", "更新和提交展项资源"},
		{"项目仓库还没就绪能建展项仓库吗", "manual_review", "svn.exhibit.create", "创建展项仓库"},
		{"检出展项工程时选哪个目录", "manual_review", "svn.exhibit.checkout", "检出展项工程到本机"},
		{"本机已有工程怎么关联到展项", "manual_review", "svn.exhibit.associate", "关联已有工程目录"},
		{"关联时提示仓库已有内容怎么办", "manual_review", "svn.exhibit.associate", "关联已有工程目录"},
		{"提交前要先更新吗", "manual_review", "svn.daily.commit", "更新和提交展项资源"},
		{"SVN 冲突怎么处理", "manual_review", "svn.conflict", "看不到同事提交或发生冲突"},
		{"SVN 提示登录失败", "manual_review", "svn.credentials", "SVN 提示凭据或服务错误"},
		{"SVN 账号状态不可用", "manual_review", "svn.credentials", "SVN 提示凭据或服务错误"},
		{"VS Code 怎么接 HiMind", "manual_review", "ai.vscode.connect", "在 VS Code 中使用组织 AI 服务"},
		{"@himind 没反应", "manual_review", "ai.vscode.connect", "在 VS Code 中使用组织 AI 服务"},
		{"没有可用 AI 接入", "manual_review", "ai.no-entitlement", "没有可用接入或提示额度不足"},
		{"返回 429 额度不足", "manual_review", "ai.no-entitlement", "没有可用接入或提示额度不足"},
		{"客户端一直显示待同步", "manual_review", "ai.client-sync", "客户端显示待同步或一直暂不可用"},
		{"Agent 显示未检测到", "manual_review", "agent.install-connect", "安装并连接 HiMind Agent"},
		{"代码备份按钮是灰色的", "manual_review", "backup.start", "开始代码备份前的准备"},
		{"备份失败怎么重试", "manual_review", "backup.failure", "代码备份失败或很慢"},
	}

	policy := responsePolicy{Product: "HiMind SVN", ProductAnswer: true}
	rows := []string{"index\tquestion\twant_state\tactual_state\ttopic_id\twant_topic\tactual_topic\toutcome"}
	hits, manual, noReply, wrong, unexpected := 0, 0, 0, 0, 0
	for index, item := range cases {
		decision, err := previewConversationResponse(policy, item.question)
		if err != nil {
			t.Fatalf("%q: %v", item.question, err)
		}
		actualTopic := ""
		if decision.Rule != nil {
			actualTopic = decision.Rule.Title
		}
		outcome := "manual"
		switch {
		case decision.State != item.wantState:
			outcome = "unexpected"
			unexpected++
			t.Errorf("%q: state = %s, want %s", item.question, decision.State, item.wantState)
		case decision.State == "product_reply":
			outcome = "hit"
			hits++
			if actualTopic != item.topicTitle {
				outcome = "wrong"
				wrong++
				t.Errorf("%q: topic = %q, want %q", item.question, actualTopic, item.topicTitle)
			}
		case decision.State == "manual_review":
			manual++
		case decision.State == "no_reply":
			outcome = "no_reply"
			noReply++
		}
		rows = append(rows, fmt.Sprintf("%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s",
			index+1, item.question, item.wantState, decision.State, item.topicID, item.topicTitle, actualTopic, outcome))
	}
	t.Logf("baseline total=%d hits=%d manual=%d no_reply=%d wrong=%d unexpected=%d",
		len(cases), hits, manual, noReply, wrong, unexpected)
	if path := os.Getenv("HIMIND_BASELINE_OUT"); path != "" {
		if err := os.WriteFile(path, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
			t.Fatalf("write baseline: %v", err)
		}
	}
}
