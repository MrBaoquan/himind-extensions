package main

import (
	"strings"
	"testing"
	"time"
)

func itemAt(source, excerpt string, daysAgo int) Item {
	moment := nowCST().AddDate(0, 0, -daysAgo)
	return Item{
		ID:         source + ":" + excerpt,
		Source:     source,
		Excerpt:    excerpt,
		OccurredAt: formatCST(moment),
	}
}

func TestSignalsOfClassifiesIntent(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		want     []string
		wantNone bool
	}{
		{name: "问句", text: "这个平台需要我们创建什么信息吗@马宝全", want: []string{"含提问"}},
		{name: "时间压力", text: "上午给个回复，做不出来下午我就让脚本改平面", want: []string{"含时间压力"}},
		{name: "需决策", text: "看看有没有异议？", want: []string{"含提问", "需决策/确认"}},
		{name: "媒体", text: "[图片消息](mediaId=@abc)这个怎么弄", want: []string{"含提问", "附媒体待看"}},
		{name: "寒暄", text: "收到", want: []string{"几乎只有@", "寒暄"}},
		{name: "普通陈述", text: "项目群已绑定完成，通知会发到这个群里，后续提交都能看到", wantNone: true},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			signals := signalsOf(testCase.text)
			if testCase.wantNone {
				if len(signals) != 0 {
					t.Fatalf("expected no signal, got %v", signals)
				}
				return
			}
			for _, want := range testCase.want {
				found := false
				for _, signal := range signals {
					if signal == want {
						found = true
					}
				}
				if !found {
					t.Fatalf("expected signal %q in %v", want, signals)
				}
			}
		})
	}
}

func TestStripNoiseRemovesMentionsAndMedia(t *testing.T) {
	cleaned := stripNoise("@马宝全 [图片消息](mediaId=@abc) 可以了")
	if cleaned != "可以了" {
		t.Fatalf("unexpected cleaned text: %q", cleaned)
	}
}

func TestClassifyAssignsTriageBuckets(t *testing.T) {
	cases := []struct {
		name string
		item Item
		want string
	}{
		{
			name: "已引用回复",
			item: Item{ID: "mention:1", Source: "mention", Excerpt: "这个平台要填什么吗", ReplyState: "quoted_reply", OccurredAt: formatCST(nowCST())},
			want: "done",
		},
		{
			name: "机器通知",
			item: Item{ID: "mention:2", Source: "mention", Actor: "小爱同学", Excerpt: "### 资源更新通知 项目名称 河北_神经网络", OccurredAt: formatCST(nowCST())},
			want: "notify",
		},
		{
			name: "上下文碎片",
			item: itemAt("mention", "@马宝全 可以了", 0),
			want: "fragment",
		},
		{
			name: "今天该回",
			item: itemAt("mention", "@马宝全 项目谁创建，我创建标识个人", 0),
			want: "now",
		},
		{
			name: "超期未回",
			item: itemAt("mention", "@马宝全 后台看下是不是雷达问题，现场反馈触摸识别不了", 12),
			want: "stale",
		},
		{
			name: "本周跟进",
			item: itemAt("mention", "@马宝全 记得同步手环展项终端与当前手环系统的兼容", 5),
			want: "week",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			items := []Item{testCase.item}
			classify(items)
			if items[0].Triage != testCase.want {
				t.Fatalf("expected triage %q, got %q (signals=%v)", testCase.want, items[0].Triage, items[0].Signals)
			}
		})
	}
}

func TestClassifyFlagsBroadcastAndBot(t *testing.T) {
	items := []Item{{ID: "mention:b", Source: "mention", Excerpt: "@所有人 屯昌的电脑已经到了，老展项可以装机了", Actor: "周子祥", OccurredAt: formatCST(nowCST())}}
	classify(items)
	if !items[0].IsBroadcast {
		t.Fatalf("expected broadcast flag")
	}
	if items[0].Triage != "now" {
		t.Fatalf("expected now, got %q", items[0].Triage)
	}
}

func TestCapItemsDropsDoneByDefault(t *testing.T) {
	items := []Item{
		{ID: "a", Triage: "now"},
		{ID: "b", Triage: "done"},
		{ID: "c", Triage: "week"},
	}

	capped, truncated := capItems(items, 10, false)
	if truncated {
		t.Fatalf("did not expect truncation")
	}
	if len(capped) != 2 {
		t.Fatalf("expected done items dropped, got %d", len(capped))
	}

	withDone, _ := capItems(items, 10, true)
	if len(withDone) != 3 {
		t.Fatalf("expected done items kept, got %d", len(withDone))
	}

	limited, wasTruncated := capItems(items, 1, false)
	if !wasTruncated || len(limited) != 1 {
		t.Fatalf("expected truncation to 1, got %d (truncated=%v)", len(limited), wasTruncated)
	}
}

func TestRenderMarkdownHasSections(t *testing.T) {
	items := []Item{
		{ID: "a", Source: "mention", Actor: "陈勇", ConversationTitle: "深圳市少年宫调试群", Excerpt: "麻烦有时间把体验版后端服务切到测试", Triage: "now", OccurredAt: formatCST(nowCST()), Signals: []string{"含提问"}},
		{ID: "b", Source: "todo", Title: "考勤确认单", Triage: "week", OccurredAt: formatCST(nowCST().AddDate(0, 0, -3))},
	}
	classify(items)
	summary := summarize(items, nil)

	markdown := renderMarkdown("2026-12-04", summary, items)
	for _, want := range []string{"# 待我处理 · 2026-12-04", "## 概览", "今天该回", "本周跟进", "深圳市少年宫调试群"} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("markdown missing %q:\n%s", want, markdown)
		}
	}
}

func TestSummarizeCountsByTriageAndReplyState(t *testing.T) {
	items := []Item{
		{ID: "a", Source: "mention", Triage: "now", ReplyState: "none"},
		{ID: "b", Source: "mention", Triage: "now", ReplyState: "quoted_reply"},
		{ID: "c", Source: "todo", Triage: "week"},
	}
	summary := summarize(items, []string{"chat.history: timeout"})

	if summary.Total != 3 || summary.ByTriage["now"] != 2 || summary.BySource["mention"] != 2 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if summary.PendingMention != 1 {
		t.Fatalf("expected 1 pending mention, got %d", summary.PendingMention)
	}
	if len(summary.Warnings) != 1 {
		t.Fatalf("expected warning carried through")
	}
}

func TestParseTimeValueHandlesDwsShapes(t *testing.T) {
	cases := []any{
		"2026-12-03 16:42:04",
		"2026-12-03T16:42:04+08:00",
		float64(time.Now().UnixMilli()),
	}
	for _, value := range cases {
		if _, ok := parseTimeValue(value); !ok {
			t.Fatalf("failed to parse %v", value)
		}
	}
}
