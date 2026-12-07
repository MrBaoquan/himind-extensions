package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/MrBaoquan/himind-extensions/internal/channelstream"
)

func fixtureStreamScope(kind string) channelstream.Scope {
	scope := channelstream.Scope{
		Version: channelstream.Version, Kind: kind, OrganizationID: "test-org", AccountID: "test-account",
		Routes: []channelstream.Route{{ConversationID: "cid-selected", SenderIDs: []string{"allowed-sender"}}},
	}
	if kind == channelstream.Direct {
		scope.PeerID = "peer-directory-id"
	}
	return scope
}

func fixtureDwsEvent(t *testing.T, key, group, sender, message, text string, self, direct bool, created any) []byte {
	t.Helper()
	body := map[string]any{
		"openConversationId": group, "senderOpenDingTalkId": sender, "openMessageId": message,
		"content": text, "singleChat": direct, "createTime": created,
	}
	nested, err := json.Marshal(map[string]any{
		"event_id": "push-delivery-id", "payload": map[string]any{"body": body},
		"subject": map[string]bool{"isSelfLoop": self},
	})
	if err != nil {
		t.Fatal(err)
	}
	line, err := json.Marshal(dwsEventEnvelope{Type: "event", EventType: key, Data: string(nested)})
	if err != nil {
		t.Fatal(err)
	}
	return line
}

func TestDwsStreamFiltersConversationSenderAndOwnMessages(t *testing.T) {
	scope := fixtureStreamScope(channelstream.Group)
	const line = "请上传测试体验版，并收集一个建议"
	for _, tc := range []struct {
		label, eventKey, group, sender, message string
		self, direct, allowed                   bool
	}{
		{"exact mention", dwsMentionEvent, "cid-selected", "allowed-sender", "m1", false, false, true},
		{"unknown group", dwsMentionEvent, "cid-other", "allowed-sender", "m1", false, false, false},
		{"unknown sender", dwsMentionEvent, "cid-selected", "other-sender", "m1", false, false, false},
		{"self loop", dwsMentionEvent, "cid-selected", "allowed-sender", "m1", true, false, false},
		{"direct is separate", dwsMentionEvent, "cid-selected", "allowed-sender", "m1", false, true, false},
		{"forged event key", dwsDirectEvent, "cid-selected", "allowed-sender", "m1", false, false, false},
		{"missing message ID", dwsMentionEvent, "cid-selected", "allowed-sender", "", false, false, false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			raw := fixtureDwsEvent(t, tc.eventKey, tc.group, tc.sender, tc.message, line, tc.self, tc.direct, 1796462000000)
			event, err := normalizeStreamEvent(raw, scope, nil)
			if err != nil || (event != nil) != tc.allowed {
				t.Fatalf("event=%+v err=%v", event, err)
			}
			if event != nil && (event.EventID != "m1" || event.Text != line || event.OccurredAt == nil || event.OccurredAt.UnixMilli() != 1796462000000) {
				t.Fatalf("lost stable identity or creation time: %+v", event)
			}
		})
	}
}

func TestDwsStreamQuoteRequiresSameConversation(t *testing.T) {
	scope := fixtureStreamScope(channelstream.Group)
	for _, conversation := range []string{"cid-selected", "cid-other", ""} {
		body := map[string]any{
			"openConversationId": "cid-selected", "senderOpenDingTalkId": "allowed-sender",
			"openMessageId": "m-new", "content": "@本人 周末好", "singleChat": false,
			"createTime": 1796462000000,
			"quotedMessage": map[string]string{"openConversationId": conversation,
				"openMessageId": "m-old", "senderOpenDingTalkId": "another-speaker", "content": "周末去看展"},
		}
		nested, _ := json.Marshal(map[string]any{"payload": map[string]any{"body": body}})
		line, _ := json.Marshal(dwsEventEnvelope{Type: "event", EventType: dwsMentionEvent, Data: string(nested)})
		event, err := normalizeStreamEvent(line, scope, nil)
		if err != nil || event == nil || (event.Quote != nil) != (conversation == "cid-selected") {
			t.Fatalf("conversation %q: event=%+v err=%v", conversation, event, err)
		}
		if event.Quote != nil && event.Quote.SenderID != "another-speaker" {
			t.Fatal("lost quoted speaker identity")
		}
	}
}

func TestDwsDirectStreamKeepsOnlySelectedPeerAndOriginalTime(t *testing.T) {
	scope := fixtureStreamScope(channelstream.Direct)
	raw := fixtureDwsEvent(t, dwsDirectEvent, "cid-selected", "allowed-sender", "m2", "请确认进度", false, true, nil)
	event, err := normalizeStreamEvent(raw, scope, nil)
	if err != nil || event == nil || event.Kind != channelstream.Direct || event.OccurredAt != nil {
		t.Fatalf("direct event without creation time: %+v %v", event, err)
	}
	raw = fixtureDwsEvent(t, dwsDirectEvent, "cid-selected", "different-peer", "m3", "私聊", false, true, nil)
	if event, err = normalizeStreamEvent(raw, scope, nil); err != nil || event != nil {
		t.Fatalf("direct peer escaped the allowlist: %+v %v", event, err)
	}
	raw = fixtureDwsEvent(t, dwsDirectEvent, "cid-selected", "allowed-sender", "m4", strings.Repeat("长", 16001), false, true, 1796462000000)
	if event, err = normalizeStreamEvent(raw, scope, nil); err != nil || event == nil || event.OccurredAt != nil {
		t.Fatalf("truncated text must remain review-only: %v", err)
	}
}

func TestDwsAccountMentionScopeReceivesUnregisteredGroupOnly(t *testing.T) {
	scope := fixtureStreamScope(channelstream.Group)
	scope.Routes = nil
	scope.AccountMentions = true
	if err := scope.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		key                    string
		direct, self, expected bool
	}{
		{dwsMentionEvent, false, false, true},
		{dwsMentionEvent, true, false, false},
		{dwsMentionEvent, false, true, false},
		{dwsDirectEvent, false, false, false},
	} {
		raw := fixtureDwsEvent(t, test.key, "cid-unregistered", "unknown-sender", "m1", "今天可以调试演示展项吗", test.self, test.direct, 1796604827000)
		item, err := normalizeStreamEvent(raw, scope, nil)
		if err != nil || (item != nil) != test.expected {
			t.Fatalf("%+v: item=%+v err=%v", test, item, err)
		}
	}
}

func TestDwsAccountDirectReceivesUnregisteredPeer(t *testing.T) {
	scope := fixtureStreamScope(channelstream.Direct)
	scope.AccountDirect, scope.PeerID, scope.Routes = true, "", nil
	if err := scope.Validate(); err != nil {
		t.Fatal(err)
	}
	raw := fixtureDwsEvent(t, dwsAllDirectEvent, "cid-unregistered", "unknown-sender", "m1", "请核对材料", false, true, 1796604827000)
	event, err := normalizeStreamEvent(raw, scope, nil)
	if err != nil || event == nil || event.Kind != channelstream.Direct || event.SenderID != "unknown-sender" {
		t.Fatalf("unregistered peer: %+v %v", event, err)
	}
	raw = fixtureDwsEvent(t, dwsAllDirectEvent, "cid-unregistered", "unknown-sender", "m1", "请核对材料", true, true, 1796604827000)
	if event, err := normalizeStreamEvent(raw, scope, nil); err != nil || event != nil {
		t.Fatalf("self-loop escaped: %+v %v", event, err)
	}
}

func TestDwsAccountMentionWithoutChatTypeRequiresVerifiedGroup(t *testing.T) {
	scope := fixtureStreamScope(channelstream.Group)
	scope.Routes, scope.AccountMentions = nil, true
	line := fixtureDwsEvent(t, dwsMentionEvent, "cid-unregistered", "unknown-sender", "m1", "请核对记录", false, false, 1796604827000)
	var envelope dwsEventEnvelope
	if err := json.Unmarshal(line, &envelope); err != nil {
		t.Fatal(err)
	}
	envelope.Data = strings.ReplaceAll(envelope.Data, `,"singleChat":false`, "")
	line, _ = json.Marshal(envelope)
	for _, tc := range []struct {
		name, response string
		want           bool
	}{
		{"verified group", `{"result":{"conversationInfo":{"openConversationId":"cid-unregistered","singleChat":false}}}`, true},
		{"private", `{"result":{"conversationInfo":{"openConversationId":"cid-unregistered","singleChat":true}}}`, false},
		{"missing type", `{"result":{"conversationInfo":{"openConversationId":"cid-unregistered"}}}`, false},
		{"different conversation", `{"result":{"conversationInfo":{"openConversationId":"other","singleChat":false}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var response map[string]any
			if err := json.Unmarshal([]byte(tc.response), &response); err != nil {
				t.Fatal(err)
			}
			event, err := normalizeStreamEvent(line, scope, func(id string) bool { return verifiedGroupConversation(response, id) })
			if err != nil || (event != nil) != tc.want {
				t.Fatalf("unexpected event=%t err=%v", event != nil, err)
			}
		})
	}
}

func TestDwsStreamSubprocessLiteralScopeAndGracefulStop(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("fixture requires Node")
	}
	scope := fixtureStreamScope(channelstream.Direct)
	line := fixtureDwsEvent(t, dwsDirectEvent, "cid-selected", "allowed-sender", "m5", "私聊资料", false, true, "2026-12-05T17:00:00+08:00")
	root := t.TempDir()
	receipt := filepath.Join(root, "argv.json")
	stopped := filepath.Join(root, "stopped")
	program := filepath.Join(root, "fixture.cjs")
	source := `const fs = require('fs');
fs.writeFileSync(process.argv[2], JSON.stringify(process.argv.slice(5)));
process.stderr.write('[event] ready event_key=user_im_message_receive_o2o bus_pid=42\n');
process.stdout.write(process.argv[4] + '\n');
process.stdin.resume();
process.stdin.on('end', () => { fs.writeFileSync(process.argv[3], 'stdin closed'); });`
	if err := os.WriteFile(program, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	var got []channelstream.Record
	output := streamTestWriter(func(content []byte) (int, error) {
		var record channelstream.Record
		if err := json.Unmarshal(content, &record); err != nil {
			return 0, err
		}
		got = append(got, record)
		if record.Type == "event" {
			stop()
		}
		return len(content), nil
	})
	if err := consumeDwsStream(ctx, []string{node, program, receipt, stopped, string(line)}, scope, output); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Type != "ready" || got[1].Event == nil || got[1].Event.SenderID != "allowed-sender" {
		t.Fatalf("wrong stream records: %+v", got)
	}
	rawArgs, err := os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	var args []string
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		t.Fatal(err)
	}
	want := []string{"event", "consume", dwsDirectEvent, "--profile", "test-org", "--format", "ndjson", "--user", "peer-directory-id"}
	if !reflect.DeepEqual(want, args) {
		t.Fatalf("unexpected dws argv: %v", args)
	}
	if result, err := os.ReadFile(stopped); err != nil || string(result) != "stdin closed" {
		t.Fatalf("dws did not receive graceful shutdown: %q %v", result, err)
	}
}

func TestDwsStreamRejectsMissingReadyAndMalformedInput(t *testing.T) {
	scope := fixtureStreamScope(channelstream.Group)
	var output bytes.Buffer
	if err := forwardDwsEvents(context.Background(), strings.NewReader("{}"), strings.NewReader("not ready"),
		dwsMentionEvent, scope, &output, nil); err == nil || output.Len() != 0 {
		t.Fatal("stream forwarded before dws was ready")
	}
	if _, err := normalizeStreamEvent([]byte(`{"type":"event","event_type":"user_im_message_receive_at","data":"broken"}`), scope, nil); err == nil {
		t.Fatal("malformed envelope accepted")
	}
	scope.OrganizationID = "corp-a,corp-b"
	if err := scope.Validate(); err == nil {
		t.Fatal("multi-profile scope accepted")
	}
}

type streamTestWriter func([]byte) (int, error)

func (write streamTestWriter) Write(value []byte) (int, error) {
	if len(value) == 0 {
		return 0, errors.New("empty stream record")
	}
	return write(value)
}
