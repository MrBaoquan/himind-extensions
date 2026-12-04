package main

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

// myOpenID 可显式指定自己的 openDingTalkId；不配时退化为按姓名判定「我」。
var myOpenID = strings.TrimSpace(os.Getenv("DINGTALK_MY_OPEN_ID"))

var (
	askPattern        = regexp.MustCompile(`[?？]|吗|呢|吧|是否|能否|可不可以|怎么|如何|什么|哪个|什么时候|进度|确认一下|帮忙|麻烦|需要我|要不要`)
	urgentPattern     = regexp.MustCompile(`今天|今日|明天|后天|上午|下午|中午|今晚|本周|这周|下周|周[一二三四五六日]|本月|尽快|马上|立刻|截止|ddl|急|下班前|之前完成`)
	decidePattern     = regexp.MustCompile(`确认|决定|审批|同意|签字|拍板|选择|是否同意|审核|把关|异议|意见|行不行|有没有问题`)
	noisePattern      = regexp.MustCompile(`^(ok|ok的|收到|好的|好|嗯|赞|点赞|谢谢|感谢)[。！!.\s]*$`)
	attachmentPattern = regexp.MustCompile(`\[(图片|文件|视频|语音|链接)消息\]`)
	botPattern        = regexp.MustCompile(`小爱同学|HiMind|机器人|通知助手|资源更新`)
	broadcastPattern  = regexp.MustCompile(`@所有人`)
	mediaMarker       = regexp.MustCompile(`\[(图片|文件|视频|语音|链接)消息\](\([^)]*\))?`)
	atMention         = regexp.MustCompile(`@\S+`)
)

// signalsOf 只做确定性标注，供模型判断时参考，不代替判断。
func signalsOf(text string) []string {
	body := strings.TrimSpace(text)
	signals := []string{}
	if askPattern.MatchString(body) {
		signals = append(signals, "含提问")
	}
	if urgentPattern.MatchString(body) {
		signals = append(signals, "含时间压力")
	}
	if decidePattern.MatchString(body) {
		signals = append(signals, "需决策/确认")
	}
	if attachmentPattern.MatchString(body) {
		signals = append(signals, "附媒体待看")
	}
	if runes := []rune(body); len(runes) > 0 && len(runes) < 8 {
		signals = append(signals, "几乎只有@")
	}
	if noisePattern.MatchString(body) {
		signals = append(signals, "寒暄")
	}
	return signals
}

func actionFor(text string) string {
	if decidePattern.MatchString(text) {
		return "confirm"
	}
	return "reply"
}

func hasSignal(item Item, signal string) bool {
	for _, existing := range item.Signals {
		if existing == signal {
			return true
		}
	}
	return false
}

func stripNoise(text string) string {
	cleaned := mediaMarker.ReplaceAllString(text, "")
	cleaned = atMention.ReplaceAllString(cleaned, "")
	cleaned = strings.Join(strings.Fields(cleaned), "")
	return strings.TrimSpace(cleaned)
}

// classify 给出分诊篮子与热度。
//
// 篮子含义：
//
//	now      近两天内，或带明确时间压力
//	week     是待办性质，但不急于今天
//	stale    超过 7 天仍未回，需要确认是否已线下解决
//	notify   机器通知，不需要逐条回
//	fragment 去掉 @ 与媒体占位后几乎没有正文，需回看上文
//	done     我已回过
func classify(items []Item) {
	now := nowCST()
	for index := range items {
		item := &items[index]
		text := strings.TrimSpace(item.Actor + " " + item.Excerpt)
		item.IsBot = botPattern.MatchString(text)
		item.IsBroadcast = broadcastPattern.MatchString(item.Excerpt)

		if moment, ok := parseTimeValue(item.OccurredAt); ok {
			age := int(now.Sub(moment).Hours() / 24)
			if age < 0 {
				age = 0
			}
			item.AgeDays = &age
		}

		core := stripNoise(item.Excerpt)
		actionable := hasSignal(*item, "含提问") || hasSignal(*item, "含时间压力") || hasSignal(*item, "需决策/确认")
		hasAttachment := hasSignal(*item, "附媒体待看")
		item.IsFragment = len([]rune(core)) < 12 && !actionable && !hasAttachment && !item.IsBroadcast

		switch {
		case item.ReplyState == "quoted_reply" || item.ReplyState == "after_message":
			item.Triage = "done"
		case item.IsBot:
			item.Triage = "notify"
		case item.IsFragment:
			item.Triage = "fragment"
		case item.AgeDays == nil:
			item.Triage = "week"
		case *item.AgeDays > 7:
			item.Triage = "stale"
		case *item.AgeDays <= 2 || hasSignal(*item, "含时间压力"):
			item.Triage = "now"
		default:
			item.Triage = "week"
		}

		base, ok := map[string]int{
			"now": 80, "week": 50, "stale": 30, "notify": 10, "fragment": 5, "done": 0,
		}[item.Triage]
		if !ok {
			base = 40
		}
		if hasSignal(*item, "需决策/确认") {
			base += 10
		}
		if hasSignal(*item, "含时间压力") {
			base += 10
		}
		if hasSignal(*item, "几乎只有@") {
			base -= 15
		}
		if item.IsBroadcast {
			base -= 10
		}
		if base < 0 {
			base = 0
		}
		if base > 100 {
			base = 100
		}
		item.Heat = base
	}
}

func dedupe(items []Item) []Item {
	seen := map[string]struct{}{}
	result := make([]Item, 0, len(items))
	for _, item := range items {
		if item.ID == "" || strings.HasSuffix(item.ID, ":") {
			continue
		}
		if _, exists := seen[item.ID]; exists {
			continue
		}
		seen[item.ID] = struct{}{}
		result = append(result, item)
	}
	return result
}

func sortItems(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Heat != items[j].Heat {
			return items[i].Heat > items[j].Heat
		}
		return items[i].OccurredAt > items[j].OccurredAt
	})
}

func summarize(items []Item, warnings []string) Summary {
	summary := Summary{
		Total:        len(items),
		BySource:     map[string]int{},
		ByTriage:     map[string]int{},
		ByReplyState: map[string]int{},
		Warnings:     warnings,
		GeneratedAt:  formatCST(time.Now()),
	}
	for _, item := range items {
		summary.BySource[item.Source]++
		if item.Triage != "" {
			summary.ByTriage[item.Triage]++
		}
		if item.ReplyState != "" {
			summary.ByReplyState[item.ReplyState]++
		}
		if item.ReplyState == "none" {
			summary.PendingMention++
		}
	}
	return summary
}
