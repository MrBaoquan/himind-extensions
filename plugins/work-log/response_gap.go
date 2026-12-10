package main

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"
	"time"
)

// 产品答疑缺口：人工判定（manual_review）时保留下来的问题分布。
// 只记录已开启产品答疑的会话，避免把未启用应答的群噪声算进缺口。
const (
	maxResponseGaps      = 500
	maxGapMessageIDs     = 20
	responseGapKeyPrefix = "gap-"
)

type responseGap struct {
	Key            string   `json:"key"`
	Question       string   `json:"question"`
	Count          int      `json:"count"`
	FirstSeenAt    string   `json:"first_seen_at"`
	LastSeenAt     string   `json:"last_seen_at"`
	ConversationID string   `json:"conversation_id"`
	Kind           string   `json:"kind"`
	Product        string   `json:"product,omitempty"`
	Version        string   `json:"version,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	MessageIDs     []string `json:"message_ids,omitempty"`
}

func responseGapKey(scope responseScope, normalized string) string {
	sum := sha256.Sum256([]byte(scope.Kind + "\x00" + scope.OrganizationID + "\x00" +
		scope.AccountID + "\x00" + scope.ConversationID + "\x00" + normalized))
	return responseGapKeyPrefix + hex.EncodeToString(sum[:8])
}

// recordResponseGap 在组织者完成一次 manual_review 后记录缺口。
// 同一 message_id 重投只保留一次；同一会话的相同问法聚合计数。
func recordResponseGap(root string, material *streamFeedbackMaterial, decision responseDecision) error {
	if material == nil || decision.State != "manual_review" {
		return nil
	}
	scope := responseScope{Kind: material.Kind, OrganizationID: material.OrganizationID,
		AccountID: material.AccountID, ConversationID: material.Message.ConversationID}
	policy, _, err := readResponseSettings(root, scope)
	if err != nil {
		return err
	}
	if !policy.ProductAnswer {
		return nil
	}
	question := strings.TrimSpace(conversationResponseText(material.Message.Text, material.Kind))
	normalized := normalizeResponseQuestion(question)
	if normalized == "" {
		return nil
	}
	key := responseGapKey(scope, normalized)

	unlock, err := lockRoot(root)
	if err != nil {
		return err
	}
	defer unlock()
	file, err := readWorkItems(root)
	if err != nil {
		return err
	}
	if file.Feedback.Gaps == nil {
		file.Feedback.Gaps = map[string]responseGap{}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	gap, exists := file.Feedback.Gaps[key]
	if exists && slices.Contains(gap.MessageIDs, material.Message.MessageID) {
		return nil
	}
	if !exists {
		gap = responseGap{
			Key: key, Question: question, ConversationID: scope.ConversationID, Kind: scope.Kind,
			Product: policy.Product, Version: policy.Version, FirstSeenAt: now,
		}
	}
	gap.Count++
	gap.LastSeenAt = now
	gap.Product, gap.Version, gap.Reason = policy.Product, policy.Version, decision.Reason
	if material.Message.MessageID != "" {
		gap.MessageIDs = append(gap.MessageIDs, material.Message.MessageID)
		if len(gap.MessageIDs) > maxGapMessageIDs {
			gap.MessageIDs = gap.MessageIDs[len(gap.MessageIDs)-maxGapMessageIDs:]
		}
	}
	file.Feedback.Gaps[key] = gap
	pruneResponseGaps(file.Feedback.Gaps)
	return writeWorkItems(root, file)
}

// pruneResponseGaps 在缺口数量超限时淘汰最久未出现的问题，避免本地文件无限增长。
func pruneResponseGaps(gaps map[string]responseGap) {
	if len(gaps) <= maxResponseGaps {
		return
	}
	rows := make([]responseGap, 0, len(gaps))
	for _, gap := range gaps {
		rows = append(rows, gap)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].LastSeenAt == rows[j].LastSeenAt {
			return rows[i].Key < rows[j].Key
		}
		return rows[i].LastSeenAt < rows[j].LastSeenAt
	})
	for _, gap := range rows[:len(rows)-maxResponseGaps] {
		delete(gaps, gap.Key)
	}
}

// responseGapView 是给桌面/CLI 读取的脱敏视图，不返回内部 message_id 列表。
type responseGapView struct {
	Key            string `json:"key"`
	Question       string `json:"question"`
	Count          int    `json:"count"`
	FirstSeenAt    string `json:"first_seen_at"`
	LastSeenAt     string `json:"last_seen_at"`
	ConversationID string `json:"conversation_id"`
	Kind           string `json:"kind"`
	Product        string `json:"product,omitempty"`
	Version        string `json:"version,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

func listResponseGaps(root string, limit int) (any, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	file, err := readWorkItems(root)
	if err != nil {
		return nil, err
	}
	all := make([]responseGap, 0, len(file.Feedback.Gaps))
	for _, gap := range file.Feedback.Gaps {
		all = append(all, gap)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Count == all[j].Count {
			return all[i].LastSeenAt > all[j].LastSeenAt
		}
		return all[i].Count > all[j].Count
	})
	rows := all
	if len(rows) > limit {
		rows = rows[:limit]
	}
	views := make([]responseGapView, 0, len(rows))
	for _, gap := range rows {
		views = append(views, responseGapView{
			Key: gap.Key, Question: gap.Question, Count: gap.Count,
			FirstSeenAt: gap.FirstSeenAt, LastSeenAt: gap.LastSeenAt,
			ConversationID: gap.ConversationID, Kind: gap.Kind,
			Product: gap.Product, Version: gap.Version, Reason: gap.Reason,
		})
	}
	return map[string]any{"total": len(all), "gaps": views}, nil
}
