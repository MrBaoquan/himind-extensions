package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

var triageOrder = []string{"now", "week", "stale", "notify", "fragment"}

var triageMeta = map[string]struct {
	Title string
	Hint  string
}{
	"now":      {Title: "今天该回", Hint: "近两天内，或对方给了明确时间压力"},
	"week":     {Title: "本周跟进", Hint: "是待办性质，但不急于今天"},
	"stale":    {Title: "超期未回", Hint: "超过 7 天没回；很可能已线下解决，需要确认后关闭"},
	"notify":   {Title: "机器通知", Hint: "自动化推送，不需要逐条回复"},
	"fragment": {Title: "上下文碎片", Hint: "只有「可以了」「不是」这类短语，需回看上文，通常不需要动作"},
}

func cleanCell(text string) string {
	replaced := strings.ReplaceAll(text, "|", "\\|")
	return strings.Join(strings.Fields(replaced), " ")
}

func itemLocation(item Item) string {
	where := firstNonEmpty(item.ConversationTitle, "未知会话")
	if item.SingleChat {
		return where + "（单聊）"
	}
	return where
}

func renderItem(builder *strings.Builder, item Item) {
	bits := []string{}
	if len(item.OccurredAt) >= 16 {
		bits = append(bits, "`"+strings.Replace(item.OccurredAt[5:16], "T", " ", 1)+"`")
	}
	if item.Actor != "" {
		bits = append(bits, "**"+cleanCell(item.Actor)+"**")
	}
	bits = append(bits, "@"+cleanCell(itemLocation(item)))

	flags := []string{}
	if item.IsBroadcast {
		flags = append(flags, "群发")
	}
	if hasSignal(item, "含时间压力") {
		flags = append(flags, "有时间压力")
	}
	if hasSignal(item, "需决策/确认") {
		flags = append(flags, "需决策")
	}
	if hasSignal(item, "附媒体待看") {
		flags = append(flags, "有图/附件")
	}
	if len(flags) > 0 {
		bits = append(bits, "〔"+strings.Join(flags, "、")+"〕")
	}

	builder.WriteString("- " + strings.Join(bits, " · ") + "\n")
	builder.WriteString("  > " + clipText(cleanCell(item.Excerpt), 160) + "\n")
	if item.MyReplyExcerpt != "" {
		builder.WriteString("  - 我的回应：" + clipText(cleanCell(item.MyReplyExcerpt), 100) + "\n")
	}
}

// renderMarkdown 把一次采集结果排成人能读的清单；结论仍由技能与模型补充。
func renderMarkdown(stamp string, summary Summary, items []Item) string {
	var builder strings.Builder

	builder.WriteString("# 待我处理 · " + stamp + "\n\n")
	builder.WriteString("采集时间：" + summary.GeneratedAt + "　覆盖：近 30 天 @我 消息及其他待办源\n\n")

	builder.WriteString("## 概览\n\n")
	builder.WriteString("| 篮子 | 条数 | 含义 |\n| --- | --- | --- |\n")
	for _, key := range triageOrder {
		meta := triageMeta[key]
		builder.WriteString(fmt.Sprintf("| %s | %d | %s |\n", meta.Title, summary.ByTriage[key], meta.Hint))
	}
	builder.WriteString(fmt.Sprintf("| 我已回过 | %d | 有直接引用回复或紧接回应 |\n\n", summary.ByTriage["done"]))

	sources := make([]string, 0, len(summary.BySource))
	for key, count := range summary.BySource {
		sources = append(sources, fmt.Sprintf("%s %d", key, count))
	}
	sort.Strings(sources)
	if len(sources) > 0 {
		builder.WriteString("数据源：" + strings.Join(sources, "；") + "。\n\n")
	}

	pending := make([]Item, 0, len(items))
	byConversation := map[string]int{}
	for _, item := range items {
		if item.Triage == "done" {
			continue
		}
		pending = append(pending, item)
		byConversation[itemLocation(item)]++
	}
	conversations := make([]string, 0, len(byConversation))
	for name := range byConversation {
		conversations = append(conversations, name)
	}
	sort.Slice(conversations, func(i, j int) bool {
		if byConversation[conversations[i]] != byConversation[conversations[j]] {
			return byConversation[conversations[i]] > byConversation[conversations[j]]
		}
		return conversations[i] < conversations[j]
	})
	if len(conversations) > 0 {
		builder.WriteString("## 集中在哪些群\n\n")
		for index, name := range conversations {
			if index >= 8 {
				break
			}
			builder.WriteString(fmt.Sprintf("- %s　%d 条\n", name, byConversation[name]))
		}
		builder.WriteString("\n")
	}

	for _, key := range []string{"now", "week", "stale"} {
		group := make([]Item, 0)
		for _, item := range items {
			if item.Triage == key {
				group = append(group, item)
			}
		}
		meta := triageMeta[key]
		builder.WriteString(fmt.Sprintf("## %s（%d）\n\n", meta.Title, len(group)))
		if key == "stale" && len(group) > 0 {
			builder.WriteString("> 这些更可能是已经线下解决了，但聊天里没有收口。建议逐条确认后标成「已处理」，否则清单会一直被旧账占满。\n\n")
		}
		for _, item := range group {
			renderItem(&builder, item)
		}
		if len(group) == 0 {
			builder.WriteString("_无_\n")
		}
		builder.WriteString("\n")
	}

	notify := make([]Item, 0)
	fragments := make([]Item, 0)
	for _, item := range items {
		switch item.Triage {
		case "notify":
			notify = append(notify, item)
		case "fragment":
			fragments = append(fragments, item)
		}
	}
	if len(notify) > 0 {
		builder.WriteString(fmt.Sprintf("## %s（%d）\n\n", triageMeta["notify"].Title, len(notify)))
		for _, item := range notify {
			builder.WriteString("- " + clipText(cleanCell(item.Title), 100) + "\n")
		}
		builder.WriteString("\n")
	}
	if len(fragments) > 0 {
		builder.WriteString(fmt.Sprintf("## %s（%d）\n\n", triageMeta["fragment"].Title, len(fragments)))
		builder.WriteString("> " + triageMeta["fragment"].Hint + "\n\n")
		for _, item := range fragments {
			renderItem(&builder, item)
		}
		builder.WriteString("\n")
	}

	if len(summary.Warnings) > 0 {
		builder.WriteString("## 采集告警\n\n")
		for _, warning := range summary.Warnings {
			builder.WriteString("- " + warning + "\n")
		}
		builder.WriteString("\n")
	}

	return builder.String()
}

func dateStamp(moment time.Time) string {
	return moment.In(cst).Format("2006-01-02")
}
