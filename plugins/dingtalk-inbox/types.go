package main

// Item 是一条「与我相关、可能需要我处理」的候选记录。
// 采集层只负责把异构数据源压成同一个形状，是否真的需要处理由技能与模型判断。
type Item struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Label   string `json:"source_label,omitempty"`
	Action  string `json:"action,omitempty"`
	Title   string `json:"title"`
	Excerpt string `json:"excerpt,omitempty"`
	Actor   string `json:"actor,omitempty"`
	ActorID string `json:"actor_id,omitempty"`

	ConversationID    string `json:"conversation_id,omitempty"`
	ConversationTitle string `json:"conversation_title,omitempty"`
	SingleChat        bool   `json:"single_chat,omitempty"`

	OccurredAt string `json:"occurred_at,omitempty"`
	DueAt      string `json:"due_at,omitempty"`
	MessageID  string `json:"message_id,omitempty"`
	DetailURL  string `json:"detail_url,omitempty"`

	PriorityHint any `json:"priority_hint,omitempty"`

	// Signals 是确定性标注，不下结论：含提问 / 含时间压力 / 需决策确认 / 附媒体待看 等。
	Signals []string `json:"signals,omitempty"`

	// 我已回过的判定结果：quoted_reply / after_message / none / unknown。
	ReplyState     string `json:"reply_state,omitempty"`
	MyReplyAt      string `json:"my_reply_at,omitempty"`
	MyReplyExcerpt string `json:"my_reply_excerpt,omitempty"`

	IsBot       bool `json:"is_bot,omitempty"`
	IsBroadcast bool `json:"is_broadcast,omitempty"`
	IsFragment  bool `json:"is_fragment,omitempty"`
	AgeDays     *int `json:"age_days,omitempty"`

	// Triage 是分诊篮子：now / week / stale / notify / fragment / done。
	Triage string `json:"triage,omitempty"`
	Heat   int    `json:"heat,omitempty"`
}

// Summary 是一次采集的计数与告警，供上层判断数据是否可信。
type Summary struct {
	Total          int            `json:"total"`
	BySource       map[string]int `json:"by_source"`
	ByTriage       map[string]int `json:"by_triage"`
	ByReplyState   map[string]int `json:"by_reply_state"`
	PendingMention int            `json:"pending_mentions"`
	Warnings       []string       `json:"warnings,omitempty"`
	GeneratedAt    string         `json:"generated_at"`
}

// sourceSpec 描述一个可开关的数据源。
type sourceSpec struct {
	Key   string
	Label string
}

var allSources = []sourceSpec{
	{Key: "mention", Label: "@我消息"},
	{Key: "todo", Label: "钉钉待办"},
	{Key: "approval", Label: "待我审批"},
	{Key: "minutes", Label: "听记待办"},
	{Key: "report", Label: "收到的日志"},
	{Key: "calendar", Label: "今日日程"},
}

func sourceLabel(key string) string {
	for _, spec := range allSources {
		if spec.Key == key {
			return spec.Label
		}
	}
	return key
}

func knownSource(key string) bool {
	for _, spec := range allSources {
		if spec.Key == key {
			return true
		}
	}
	return false
}
