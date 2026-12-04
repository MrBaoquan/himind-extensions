package productfeedback

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

const Capability = "dingtalk.feedback.collect"
const ReplyCapability = "dingtalk.feedback.reply"

type ReplyRequest struct {
	OrganizationID string `json:"organization_id"`
	AccountID      string `json:"account_id"`
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
	SenderID       string `json:"sender_id"`
	Text           string `json:"text"`
}

type ReplyReceipt struct {
	MessageID string `json:"message_id,omitempty"`
	Sent      bool   `json:"sent"`
}

type Request struct {
	ConversationID string `json:"conversation_id"`
	Days           int    `json:"days,omitempty"`
	OrganizationID string `json:"organization_id,omitempty"`
	AccountID      string `json:"account_id,omitempty"`
}

type Message struct {
	Platform       string   `json:"platform"`
	OrganizationID string   `json:"organization_id"`
	Organization   string   `json:"organization,omitempty"`
	AccountID      string   `json:"account_id"`
	Account        string   `json:"account,omitempty"`
	ConversationID string   `json:"conversation_id"`
	Conversation   string   `json:"conversation,omitempty"`
	MessageID      string   `json:"message_id"`
	OriginalURL    string   `json:"original_url,omitempty"`
	Sender         string   `json:"sender,omitempty"`
	SenderID       string   `json:"sender_id,omitempty"`
	OccurredAt     string   `json:"occurred_at,omitempty"`
	Text           string   `json:"text,omitempty"`
	Kind           string   `json:"kind"`
	Title          string   `json:"title"`
	Missing        []string `json:"missing,omitempty"`
	ReplyState     string   `json:"reply_state,omitempty"`
	ReplyExcerpt   string   `json:"reply_excerpt,omitempty"`
}

func (m Message) Key() string {
	identity, _ := json.Marshal([]string{m.Platform, m.OrganizationID, m.ConversationID, m.MessageID})
	digest := sha256.Sum256(identity)
	return hex.EncodeToString(digest[:16])
}

func (m Message) ValidFor(conversationID string) bool {
	return m.Platform == "dingtalk" && m.ConversationID == conversationID &&
		strings.TrimSpace(m.OrganizationID) != "" && strings.TrimSpace(m.AccountID) != "" &&
		strings.TrimSpace(m.MessageID) != "" && m.Title != "" &&
		(m.Kind == "bug" || m.Kind == "requirement")
}

type Response struct {
	OrganizationID string    `json:"organization_id"`
	AccountID      string    `json:"account_id"`
	Messages       []Message `json:"messages"`
	Warnings       []string  `json:"warnings,omitempty"`
}
