package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	// maxPages 是单个数据源的翻页上限，避免一次采集把账号打爆。
	maxPages = 12
	// replyGrace 定义「紧接着回了」的时间窗。
	replyGrace = 10 * time.Minute
	// replyWorkers 控制会话历史回查的并发度，兼顾速度与限流。
	replyWorkers = 4
)

// collector 持有一次采集的共享状态：我的身份、告警与已见过的条目。
type collector struct {
	myName       string
	warnings     []string
	replyCommand func(...string) (map[string]any, error)
	replyLimit   string
	warningsMu   sync.Mutex
}

func (c *collector) warn(scope string, err error) {
	message := strings.TrimSpace(err.Error())
	if message == "" {
		return
	}
	c.warningsMu.Lock()
	defer c.warningsMu.Unlock()
	c.warnings = append(c.warnings, scope+": "+message)
}

// ---------- @我 ----------

func (c *collector) mentions(days int) []Item {
	start := startOfDayCST(days)
	end := endOfDayCST(0)
	cursor := "0"
	items := []Item{}

	for page := 0; page < maxPages; page++ {
		// 这个接口偶尔会返回一个「短页」：hasMore=true 但一条消息都没有。
		// 直接结束会让清单静默少掉一半，所以空页重试一次再放弃。
		var result map[string]any
		for attempt := 0; attempt < 2; attempt++ {
			payload, err := runDws(
				"chat", "message", "list-mentions",
				"--start", start,
				"--end", end,
				"--limit", "50",
				"--cursor", cursor,
			)
			if err != nil {
				c.warn("chat.mentions", err)
				return items
			}
			result, _ = asMap(payload["result"])
			if len(asSlice(result["conversationMessagesList"])) > 0 || !asBool(result, "hasMore") {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}

		for _, convRaw := range asSlice(result["conversationMessagesList"]) {
			conv, _ := asMap(convRaw)
			conversationID := asString(conv, "openConversationId")
			conversationTitle := asString(conv, "title")
			single := asBool(conv, "singleChat")

			for _, msgRaw := range asSlice(conv["messages"]) {
				msg, _ := asMap(msgRaw)
				content := strings.TrimSpace(asString(msg, "content"))
				messageID := asString(msg, "openMessageId")
				actor := asString(msg, "sender")

				signals := signalsOf(content)
				if reactedByMe(msg, c.myName) {
					signals = append(signals, "我已表态")
				}

				items = append(items, Item{
					ID:                "mention:" + firstNonEmpty(messageID, conversationID+":"+asString(msg, "createTime")),
					Source:            "mention",
					Label:             sourceLabel("mention"),
					Action:            actionFor(content),
					Title:             clipText(firstLine(content), 80),
					Excerpt:           clipText(content, 500),
					Actor:             actor,
					ActorID:           asString(msg, "senderOpenDingTalkId"),
					ConversationID:    conversationID,
					ConversationTitle: conversationTitle,
					SingleChat:        single,
					OccurredAt:        isoOrEmpty(msg["createTime"]),
					MessageID:         messageID,
					Signals:           signals,
				})
			}
		}

		if !asBool(result, "hasMore") {
			break
		}
		next := asString(result, "nextCursor")
		if next == "" || next == cursor {
			break
		}
		cursor = next
	}

	return items
}

func firstLine(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "@我（无正文）"
	}
	line := strings.SplitN(trimmed, "\n", 2)[0]
	return strings.TrimSpace(line)
}

func reactedByMe(msg map[string]any, myName string) bool {
	if myName == "" {
		return false
	}
	for _, reactionRaw := range asSlice(msg["emotionReplyList"]) {
		reaction, _ := asMap(reactionRaw)
		for _, user := range asSlice(reaction["replyUsers"]) {
			if text, ok := user.(string); ok && strings.Contains(text, myName) {
				return true
			}
		}
	}
	return false
}

// ---------- 我是否已经回过 ----------

type myMessage struct {
	quotedID string
	at       time.Time
	content  string
}

type conversationGroup struct {
	single       bool
	conversation string
	actorID      string
	earliest     time.Time
	indexes      []int
}

func (c *collector) enrichReplyState(items []Item) {
	groups := map[string]*conversationGroup{}
	order := []string{}

	for index := range items {
		item := &items[index]
		if item.Source != "mention" || item.MessageID == "" {
			continue
		}
		key := "group:" + item.ConversationID
		if item.SingleChat {
			key = "single:" + firstNonEmpty(item.ActorID, item.Actor)
		}
		group, exists := groups[key]
		if !exists {
			group = &conversationGroup{
				single:       item.SingleChat,
				conversation: item.ConversationID,
				actorID:      item.ActorID,
			}
			groups[key] = group
			order = append(order, key)
		}
		group.indexes = append(group.indexes, index)
		if moment, ok := parseTimeValue(item.OccurredAt); ok {
			if group.earliest.IsZero() || moment.Before(group.earliest) {
				group.earliest = moment
			}
		}
	}

	histories := make(map[string][]myMessage, len(groups))
	var mu sync.Mutex
	semaphore := make(chan struct{}, replyWorkers)
	var wait sync.WaitGroup

	for _, key := range order {
		group := groups[key]
		if group.earliest.IsZero() {
			continue
		}
		wait.Add(1)
		go func(key string, group *conversationGroup) {
			defer wait.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			history := c.fetchMyMessages(group)
			mu.Lock()
			histories[key] = history
			mu.Unlock()
		}(key, group)
	}
	wait.Wait()

	for _, key := range order {
		group := groups[key]
		history := histories[key]
		for _, index := range group.indexes {
			item := &items[index]
			mentionedAt, ok := parseTimeValue(item.OccurredAt)
			if !ok {
				item.ReplyState = "unknown"
				continue
			}

			replied := false
			for _, mine := range history {
				if mine.quotedID != "" && mine.quotedID == item.MessageID {
					item.ReplyState = "quoted_reply"
					item.MyReplyAt = formatCST(mine.at)
					item.MyReplyExcerpt = clipText(mine.content, 120)
					replied = true
					break
				}
			}
			if replied {
				continue
			}

			var earliestReply *myMessage
			for position := range history {
				mine := &history[position]
				if mine.at.After(mentionedAt) {
					if earliestReply == nil || mine.at.Before(earliestReply.at) {
						earliestReply = mine
					}
				}
			}
			if earliestReply != nil && earliestReply.at.Sub(mentionedAt) <= replyGrace {
				item.ReplyState = "after_message"
				item.MyReplyAt = formatCST(earliestReply.at)
				item.MyReplyExcerpt = clipText(earliestReply.content, 120)
				continue
			}
			item.ReplyState = "none"
		}
	}
}

func (c *collector) fetchMyMessages(group *conversationGroup) []myMessage {
	collected := []myMessage{}
	cursor := group.earliest.Add(-time.Minute)
	queryTime := cursor.In(cst).Format("2006-01-02 15:04:05")
	run := c.replyCommand
	if run == nil {
		run = runDws
	}

	for page := 0; page < 3; page++ {
		args := []string{"chat", "message", "list"}
		switch {
		case group.single && group.actorID != "":
			args = append(args, "--open-dingtalk-id", group.actorID)
		case !group.single && group.conversation != "":
			args = append(args, "--group", group.conversation)
		default:
			return collected
		}
		args = append(args, "--time", queryTime, "--direction", "newer", "--limit", firstNonEmpty(c.replyLimit, "100"))

		payload, err := run(args...)
		if err != nil {
			c.warn("chat.history", err)
			return collected
		}
		result, _ := asMap(payload["result"])
		messages := asSlice(result["messages"])
		if len(messages) == 0 {
			return collected
		}

		var lastTime time.Time
		for _, messageRaw := range messages {
			message, _ := asMap(messageRaw)
			moment, ok := parseTimeValue(message["createTime"])
			if !ok {
				continue
			}
			if moment.After(lastTime) {
				lastTime = moment
			}
			if !c.isMe(message) {
				continue
			}
			quoted, _ := asMap(message["quotedMessage"])
			collected = append(collected, myMessage{
				quotedID: asString(quoted, "openMessageId"),
				at:       moment,
				content:  strings.TrimSpace(asString(message, "content")),
			})
		}

		if !asBool(result, "hasMore") || lastTime.IsZero() {
			return collected
		}
		queryTime = lastTime.In(cst).Format("2006-01-02 15:04:05")
	}

	return collected
}

func (c *collector) isMe(message map[string]any) bool {
	openID := strings.TrimSpace(asString(message, "senderOpenDingTalkId"))
	if openID != "" && openID == strings.TrimSpace(myOpenID) {
		return true
	}
	return c.myName != "" && asString(message, "sender") == c.myName
}

// ---------- 钉钉待办 ----------

func (c *collector) todos() []Item {
	items := []Item{}
	for page := 1; page <= maxPages; page++ {
		payload, err := runDws(
			"todo", "task", "list",
			"--status", "false",
			"--size", "50",
			"--page", fmt.Sprintf("%d", page),
		)
		if err != nil {
			c.warn("todo.list", err)
			break
		}
		result, _ := asMap(payload["result"])
		cards := asSlice(result["todoCards"])
		for _, cardRaw := range cards {
			card, _ := asMap(cardRaw)
			subject := asString(card, "subject")
			priority := asInt(card, "priority", 0)
			signals := []string{}
			if priority >= 40 {
				signals = append(signals, "紧急优先级")
			}
			items = append(items, Item{
				ID:           "todo:" + asString(card, "taskId"),
				Source:       "todo",
				Label:        sourceLabel("todo"),
				Action:       "confirm",
				Title:        firstNonEmpty(subject, "(无标题待办)"),
				Excerpt:      subject,
				OccurredAt:   isoOrEmpty(card["createdTime"]),
				DueAt:        isoOrEmpty(card["dueTime"]),
				PriorityHint: priority,
				Signals:      signals,
			})
		}
		if !asBool(result, "hasMore") {
			break
		}
	}
	return items
}

// ---------- 待我审批 ----------

func (c *collector) approvals(days int) []Item {
	items := []Item{}
	for page := 1; page <= maxPages; page++ {
		payload, err := runDws(
			"oa", "approval", "list-pending",
			"--start", startOfDayCST(days),
			"--end", endOfDayCST(0),
			"--limit", "50",
			"--page", fmt.Sprintf("%d", page),
		)
		if err != nil {
			c.warn("oa.pending", err)
			break
		}
		result, _ := asMap(payload["result"])
		for _, instanceRaw := range asSlice(result["processInstanceList"]) {
			instance, _ := asMap(instanceRaw)
			title := firstString(instance, "title", "processInstanceTitle")
			items = append(items, Item{
				ID:         "approval:" + firstNonEmpty(asString(instance, "processInstanceId"), asString(instance, "businessId")),
				Source:     "approval",
				Label:      sourceLabel("approval"),
				Action:     "decide",
				Title:      firstNonEmpty(title, "(审批单)"),
				Excerpt:    title,
				Actor:      firstString(instance, "originatorName", "staffName"),
				ActorID:    firstString(instance, "originatorUserId"),
				OccurredAt: isoOrEmpty(instance["createTime"]),
				DetailURL:  asString(instance, "url"),
				Signals:    []string{"审批待办"},
			})
		}
		if !asBool(result, "hasMore") {
			break
		}
	}
	return items
}

// ---------- 听记待办 ----------

func (c *collector) minutesTodos(days int) []Item {
	items := []Item{}
	payload, err := runDws(
		"minutes", "list", "mine",
		"--limit", "20",
		"--start", startOfDayCST(days),
		"--end", endOfDayCST(0),
	)
	if err != nil {
		c.warn("minutes.list", err)
		return items
	}
	result, _ := asMap(payload["result"])
	meetings := asSlice(result["itemList"])

	for index, meetingRaw := range meetings {
		if index >= 10 {
			break
		}
		meeting, _ := asMap(meetingRaw)
		taskUUID := firstString(meeting, "taskUuid", "task_uuid", "uuid")
		if taskUUID == "" {
			continue
		}
		todosPayload, todosErr := runDws("minutes", "get", "todos", "--id", taskUUID)
		if todosErr != nil {
			c.warn("minutes.todos", todosErr)
			continue
		}
		todosResult, _ := asMap(todosPayload["result"])
		entries := asSlice(todosResult["todos"])
		if len(entries) == 0 {
			entries = asSlice(todosResult["itemList"])
		}
		for _, entryRaw := range entries {
			entry, _ := asMap(entryRaw)
			content := firstString(entry, "content", "title")
			items = append(items, Item{
				ID:                "minutes:" + taskUUID + ":" + firstNonEmpty(firstString(entry, "id", "todoId"), content),
				Source:            "minutes",
				Label:             sourceLabel("minutes"),
				Action:            "confirm",
				Title:             firstNonEmpty(content, "(听记待办)"),
				Excerpt:           content,
				Actor:             asString(entry, "executorName"),
				ConversationTitle: firstString(meeting, "title"),
				OccurredAt:        isoOrEmpty(meeting["startTimeISO"]) + "",
				DueAt:             isoOrEmpty(entry["deadline"]),
				Signals:           []string{"会议产出"},
			})
		}
	}
	return items
}

// ---------- 收到的日志 ----------

func (c *collector) reportInbox(days int) []Item {
	items := []Item{}
	cursor := "0"
	for page := 0; page < maxPages; page++ {
		payload, err := runDws(
			"report", "inbox", "list",
			"--start", startOfDayCST(days),
			"--end", endOfDayCST(0),
			"--size", "20",
			"--cursor", cursor,
		)
		if err != nil {
			c.warn("report.inbox", err)
			break
		}
		for _, rowRaw := range asSlice(payload["result"]) {
			row, _ := asMap(rowRaw)
			title := firstString(row, "title", "reportName")
			items = append(items, Item{
				ID:         "report:" + firstNonEmpty(firstString(row, "reportId", "id"), title),
				Source:     "report",
				Label:      sourceLabel("report"),
				Action:     "read",
				Title:      firstNonEmpty(title, "(日志)"),
				Excerpt:    title,
				Actor:      firstString(row, "creatorName", "senderName"),
				OccurredAt: isoOrEmpty(row["createTime"]),
				DetailURL:  asString(row, "url"),
				Signals:    []string{"知会"},
			})
		}
		next := asString(payload, "nextCursor")
		if next == "" || next == cursor {
			break
		}
		cursor = next
	}
	return items
}

// ---------- 今日日程 ----------

func (c *collector) calendarToday() []Item {
	items := []Item{}
	payload, err := runDws(
		"calendar", "event", "list",
		"--start", startOfDayCST(0),
		"--end", endOfDayCST(0),
	)
	if err != nil {
		c.warn("calendar.today", err)
		return items
	}
	result, _ := asMap(payload["result"])
	for _, eventRaw := range asSlice(result["events"]) {
		event, _ := asMap(eventRaw)
		startField, _ := asMap(event["start"])
		endField, _ := asMap(event["end"])
		organizer, _ := asMap(event["organizer"])
		title := firstString(event, "summary", "title")
		items = append(items, Item{
			ID:         "calendar:" + firstNonEmpty(firstString(event, "id", "eventId"), title),
			Source:     "calendar",
			Label:      sourceLabel("calendar"),
			Action:     "attend",
			Title:      firstNonEmpty(title, "(日程)"),
			Excerpt:    asString(event, "description"),
			Actor:      firstString(organizer, "displayName"),
			OccurredAt: isoOrEmpty(firstNonEmpty(asString(startField, "dateTime"), asString(startField, "date"))),
			DueAt:      isoOrEmpty(firstNonEmpty(asString(endField, "dateTime"), asString(endField, "date"))),
			Signals:    []string{"占用时间"},
		})
	}
	return items
}
