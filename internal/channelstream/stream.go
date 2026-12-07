// Package channelstream defines the local connector's supervised NDJSON stream.
// A subscriber selects the transport and supplies the scope. Event text never
// supplies an identity, workspace, instruction to execute, or authorization.
package channelstream

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	Version = 1
	Group   = "group"
	Direct  = "direct"
)

type Scope struct {
	Version         int     `json:"version"`
	Kind            string  `json:"kind"`
	OrganizationID  string  `json:"organization_id"`
	AccountID       string  `json:"account_id"`
	PeerID          string  `json:"peer_id,omitempty"`
	AccountMentions bool    `json:"account_mentions,omitempty"`
	AccountDirect   bool    `json:"account_direct,omitempty"`
	Routes          []Route `json:"routes"`
}

type Route struct {
	ConversationID string   `json:"conversation_id"`
	SenderIDs      []string `json:"sender_ids"`
}

type Event struct {
	Kind           string `json:"kind"`
	ConversationID string `json:"conversation_id"`
	EventID        string `json:"event_id"`
	MessageID      string `json:"message_id"`
	SenderID       string `json:"sender_id"`
	Sender         string `json:"sender,omitempty"`
	Text           string `json:"text"`
	Quote          *Quote `json:"quote,omitempty"`
	// Missing creation time means that the message is for review only.
	OccurredAt *time.Time `json:"occurred_at,omitempty"`
}

type Quote struct {
	MessageID string `json:"message_id"`
	SenderID  string `json:"sender_id"`
	Text      string `json:"text"`
}

type Record struct {
	Version int    `json:"version"`
	Type    string `json:"type"`
	Event   *Event `json:"event,omitempty"`
}

func ValidIdentifier(value string) bool {
	return value != "" && len(value) <= 512 && !strings.HasPrefix(value, "-") &&
		!strings.ContainsRune(value, ',') && strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}) == -1
}

func (s Scope) Validate() error {
	if s.Version != Version || !ValidIdentifier(s.OrganizationID) || !ValidIdentifier(s.AccountID) {
		return errors.New("channel stream organization or account is invalid")
	}
	if s.AccountMentions || s.AccountDirect {
		validKind := (s.Kind == Group && s.AccountMentions && !s.AccountDirect) ||
			(s.Kind == Direct && s.AccountDirect && !s.AccountMentions)
		if !validKind || s.PeerID != "" || len(s.Routes) != 0 {
			return errors.New("account stream scope cannot include conversation routes")
		}
		return nil
	}
	if (s.Kind != Group && s.Kind != Direct) || len(s.Routes) == 0 || len(s.Routes) > 64 {
		return errors.New("channel stream requires scoped conversation routes")
	}
	if (s.Kind == Direct && (!ValidIdentifier(s.PeerID) || len(s.Routes) != 1 || len(s.Routes[0].SenderIDs) != 1)) ||
		(s.Kind == Group && s.PeerID != "") {
		return errors.New("channel stream direct peer scope is invalid")
	}
	seen := make(map[string]bool, len(s.Routes))
	for _, route := range s.Routes {
		if !ValidIdentifier(route.ConversationID) || seen[route.ConversationID] || len(route.SenderIDs) == 0 || len(route.SenderIDs) > 64 {
			return errors.New("channel stream conversation scope is invalid")
		}
		seen[route.ConversationID] = true
		for _, sender := range route.SenderIDs {
			if !ValidIdentifier(sender) {
				return errors.New("channel stream sender scope is invalid")
			}
		}
	}
	return nil
}

func (s Scope) Allows(conversationID, senderID string) bool {
	return s.AccountMentions || s.AccountDirect || slices.ContainsFunc(s.Routes, func(route Route) bool {
		return route.ConversationID == conversationID && slices.Contains(route.SenderIDs, senderID)
	})
}
