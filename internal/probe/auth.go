package probe

import (
	"github.com/NekoKlee/api-switch/internal/protocol"
	"context"
	"encoding/json"
	"net/http"
)

// Reject captive portals, HTML success pages and unrelated JSON APIs.
func protocolResponse(kind protocol.ProtocolKind, data []byte) bool {
	var msg struct {
		Type    string
		ID      string
		Role    string
		Object  string
		Content []json.RawMessage
		Choices []json.RawMessage
		Output  []json.RawMessage
	}
	if json.Unmarshal(data, &msg) != nil || msg.ID == "" {
		return false
	}
	switch kind {
	case protocol.Messages:
		return msg.Type == "message" && msg.Role == "assistant" && msg.Content != nil
	case protocol.Responses:
		return msg.Object == "response" && msg.Output != nil
	case protocol.Completions:
		return msg.Object == "chat.completion" && msg.Choices != nil
	}
	return false
}

// Validation errors alone prove neither authentication nor failure. For a
// typed Messages error, compare with the identical unauthenticated request.
// For gateways validating before auth, use the non-generating token counter.
func (e Engine) confirmMessages(ctx context.Context, c protocol.ClientCapability, key string, b protocol.URLBuilder, l Layer, data []byte) Layer {
	var envelope struct {
		Type  string
		Error struct{ Type string }
	}
	if json.Unmarshal(data, &envelope) == nil && envelope.Type == "error" && envelope.Error.Type == "invalid_request_error" {
		control, _ := e.request(ctx, http.MethodPost, b.Effective, c.AuthMode, "", []byte("{}"))
		l.Millis += control.Millis
		if control.Status == AuthFailed {
			l.Status = Passed
			l.Evidence = "messages_validation_after_auth"
			return l
		}
	}
	if c.ModelID == "" {
		return l
	}
	body, _ := json.Marshal(map[string]any{
		"model":    c.ModelID,
		"messages": []map[string]string{{"role": "user", "content": "."}},
	})
	check, response := e.request(ctx, http.MethodPost, b.Effective+"/count_tokens", c.AuthMode, key, body)
	l.Millis += check.Millis
	if check.Status == AuthFailed {
		check.Millis = l.Millis
		return check
	}
	var usage struct {
		Input *int `json:"input_tokens"`
	}
	if check.Status == Passed && json.Unmarshal(response, &usage) == nil && usage.Input != nil && *usage.Input > 0 {
		l.Status = Passed
		l.Evidence = "messages_count_tokens"
	}
	return l
}
