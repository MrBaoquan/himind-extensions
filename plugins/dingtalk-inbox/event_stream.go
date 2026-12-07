package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MrBaoquan/himind-extensions/internal/channelstream"
)

const (
	dwsMentionEvent   = "user_im_message_receive_at"
	dwsDirectEvent    = "user_im_message_receive_o2o"
	dwsAllDirectEvent = "user_im_message_receive_o2o_all"
	streamRecordLimit = 256 * 1024
)

type dwsEventEnvelope struct {
	Type      string `json:"type"`
	EventType string `json:"event_type"`
	Data      string `json:"data"`
	CorpID    string `json:"event_corp_id"`
}

type dwsIMEvent struct {
	Subject struct {
		SelfLoop bool `json:"isSelfLoop"`
	} `json:"subject"`
	Payload struct {
		Body struct {
			ConversationID string          `json:"openConversationId"`
			MessageID      string          `json:"openMessageId"`
			SenderID       string          `json:"senderOpenDingTalkId"`
			Sender         string          `json:"sender"`
			Content        string          `json:"content"`
			Created        json.RawMessage `json:"createTime"`
			SingleChat     *bool           `json:"singleChat"`
			QuotedMessage  *struct {
				ConversationID string `json:"openConversationId"`
				MessageID      string `json:"openMessageId"`
				SenderID       string `json:"senderOpenDingTalkId"`
				Content        string `json:"content"`
			} `json:"quotedMessage"`
		} `json:"body"`
	} `json:"payload"`
}

func streamEventKey(scope channelstream.Scope) string {
	if scope.AccountDirect {
		return dwsAllDirectEvent
	}
	if scope.Kind == channelstream.Direct {
		return dwsDirectEvent
	}
	return dwsMentionEvent
}

func normalizeStreamEvent(line []byte, scope channelstream.Scope, verifyGroup func(string) bool) (*channelstream.Event, error) {
	var envelope dwsEventEnvelope
	if err := json.Unmarshal(line, &envelope); err != nil {
		return nil, errors.New("钉钉事件外层格式无效")
	}
	if envelope.Type != "event" || envelope.EventType != streamEventKey(scope) {
		return nil, nil
	}
	if envelope.CorpID != "" && envelope.CorpID != scope.OrganizationID {
		return nil, nil
	}
	var incoming dwsIMEvent
	if err := json.Unmarshal([]byte(envelope.Data), &incoming); err != nil {
		return nil, errors.New("钉钉消息事件内容格式无效")
	}
	body := incoming.Payload.Body
	direct := scope.Kind == channelstream.Direct
	if incoming.Subject.SelfLoop ||
		(body.SingleChat != nil && *body.SingleChat != direct) ||
		!scope.Allows(body.ConversationID, body.SenderID) ||
		!channelstream.ValidIdentifier(body.ConversationID) ||
		!channelstream.ValidIdentifier(body.SenderID) || !channelstream.ValidIdentifier(body.MessageID) {
		return nil, nil
	}
	if scope.AccountMentions && body.SingleChat == nil && (verifyGroup == nil || !verifyGroup(body.ConversationID)) {
		return nil, nil
	}
	content := strings.TrimSpace(body.Content)
	if content == "" {
		return nil, nil
	}
	// Never treat truncated text as an actionable command. The host can use the
	// bounded original for review when the creation timestamp is absent.
	var timestamp *time.Time
	if utf8.RuneCountInString(content) <= 16000 {
		timestamp = streamCreationTime(body.Created)
	} else {
		content = clipText(content, 15999)
	}
	var quote *channelstream.Quote
	if quoted := body.QuotedMessage; quoted != nil && quoted.ConversationID == body.ConversationID &&
		quoted.MessageID != body.MessageID && channelstream.ValidIdentifier(quoted.MessageID) &&
		channelstream.ValidIdentifier(quoted.SenderID) && strings.TrimSpace(quoted.Content) != "" {
		quote = &channelstream.Quote{MessageID: quoted.MessageID, SenderID: quoted.SenderID, Text: clipText(quoted.Content, 1200)}
	}
	return &channelstream.Event{
		Kind: scope.Kind, ConversationID: body.ConversationID, MessageID: body.MessageID,
		// An open message ID stays stable when the platform changes the push ID.
		EventID: body.MessageID, SenderID: body.SenderID, Sender: clipText(body.Sender, 128),
		Text: content, OccurredAt: timestamp, Quote: quote,
	}, nil
}

func streamCreationTime(raw json.RawMessage) *time.Time {
	var value any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if dec.Decode(&value) != nil {
		return nil
	}
	parsed, ok := parseTimeValue(value)
	if !ok || parsed.Unix() <= 0 {
		return nil
	}
	utc := parsed.UTC()
	return &utc
}

func runChannelStream(input io.Reader, output io.Writer) error {
	requests := bufio.NewReaderSize(input, streamRecordLimit)
	line, err := requests.ReadSlice('\n')
	if err != nil {
		return errors.New("读取通道订阅配置失败")
	}
	var scope channelstream.Scope
	decoder := json.NewDecoder(strings.NewReader(string(line)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&scope) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return errors.New("通道订阅配置格式无效")
	}
	if err := scope.Validate(); err != nil {
		return err
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		// EOF is the supervisor's stop command. Additional input is invalid.
		_, _ = requests.ReadByte()
		stop()
	}()
	identity, err := probeAuthArgs(ctx, "--profile", scope.OrganizationID)
	if err != nil || !identity.Authenticated || identity.CorpID != scope.OrganizationID || identity.UserID != scope.AccountID {
		return errors.New("DINGTALK_STREAM_IDENTITY_MISMATCH")
	}
	prefix, err := dwsCommand()
	if err != nil {
		return err
	}
	if scope.AccountDirect {
		schema, err := runDwsWithPrefix(ctx, prefix, "event", "schema", dwsAllDirectEvent)
		if err != nil || asString(schema, "event_key") != dwsAllDirectEvent {
			return errors.New("DINGTALK_ACCOUNT_DIRECT_REQUIRES_DWS_1_0_71")
		}
	}
	return consumeDwsStream(ctx, prefix, scope, output)
}

func consumeDwsStream(ctx context.Context, prefix []string, scope channelstream.Scope, output io.Writer) error {
	eventKey := streamEventKey(scope)
	args := append([]string{}, prefix[1:]...)
	args = append(args, "event", "consume", eventKey, "--profile", scope.OrganizationID, "--format", "ndjson")
	if scope.Kind == channelstream.Direct && !scope.AccountDirect {
		args = append(args, "--user", scope.PeerID)
	}
	cmd := exec.Command(prefix[0], args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.New("DINGTALK_STREAM_START_FAILED")
	}
	done := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
		case <-stop:
		case <-done:
			return
		}
		// The dws consumer closes its own subscription when this pipe closes.
		_ = stdin.Close()
		timer := time.NewTimer(8 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			_ = cmd.Process.Kill()
		}
	}()
	verifyGroup := func(conversation string) bool {
		payload, err := runDwsWithPrefix(ctx, prefix, "chat", "conversation-info", "--conversation-id", conversation, "--profile", scope.OrganizationID)
		return err == nil && verifiedGroupConversation(payload, conversation)
	}
	err = forwardDwsEvents(ctx, stdout, stderr, eventKey, scope, output, verifyGroup)
	close(stop)
	// Wait is kept after the readers so buffered final messages are not lost.
	waitErr := cmd.Wait()
	close(done)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	if waitErr != nil {
		return errors.New("DINGTALK_STREAM_ENDED")
	}
	return nil
}

func verifiedGroupConversation(payload map[string]any, conversation string) bool {
	result, _ := asMap(payload["result"])
	info, _ := asMap(result["conversationInfo"])
	single, present := info["singleChat"].(bool)
	return present && !single && asString(info, "openConversationId") == conversation
}

func forwardDwsEvents(ctx context.Context, stdout, stderr io.Reader, eventKey string, scope channelstream.Scope, output io.Writer, verifyGroup func(string) bool) error {
	ready := make(chan bool, 1)
	go func() {
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 4096), streamRecordLimit)
		sent := false
		prefix := "[event] ready event_key=" + eventKey
		for scanner.Scan() {
			line := scanner.Text()
			if !sent && (line == prefix || strings.HasPrefix(line, prefix+" ")) {
				ready <- true
				sent = true
			}
		}
		_, _ = io.Copy(io.Discard, stderr)
		if !sent {
			ready <- false
		}
	}()
	timer := time.NewTimer(40 * time.Second)
	defer timer.Stop()
	select {
	case isReady := <-ready:
		if !isReady {
			return errors.New("DINGTALK_STREAM_NOT_READY")
		}
	case <-timer.C:
		return errors.New("DINGTALK_STREAM_READY_TIMEOUT")
	case <-ctx.Done():
		return ctx.Err()
	}
	encoder := json.NewEncoder(output)
	if err := encoder.Encode(channelstream.Record{Version: channelstream.Version, Type: "ready"}); err != nil {
		return err
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), streamRecordLimit)
	for scanner.Scan() {
		event, err := normalizeStreamEvent(scanner.Bytes(), scope, verifyGroup)
		if err != nil {
			return err
		}
		if event != nil {
			if err := encoder.Encode(channelstream.Record{Version: channelstream.Version, Type: "event", Event: event}); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}
