package protocol

import "testing"

func TestURLBuilder(t *testing.T) {
	for _, tc := range []struct {
		kind              ProtocolKind
		raw, base, suffix string
		keep              bool
	}{
		{Responses, "", "/v1", "/responses", false},
		{Completions, "/", "", "/chat/completions", true},
		{Responses, "/prefix/v1///", "/prefix/v1", "/responses", false},
		{Messages, "/prefix/v1/", "/prefix", "/v1/messages", false},
		{Messages, "/v1", "", "/v1/messages", false},
	} {
		origin := "http://[::1]:8080"
		b, err := Build(origin+tc.raw, tc.kind, tc.keep)
		if err != nil || b.Base != origin+tc.base || b.Effective != b.Base+tc.suffix || !b.Loopback {
			t.Fatal(tc, b, err)
		}
	}
	for _, raw := range []string{"ftp://example.com", "file:///x", "data:text/plain,x", "http://user@example.com", "https://:80", "https://example.com:99999", "https://example.com?", "https://example.com#x", "https://example.com/v1/%6dodels", "https://example.com/../x", "http://example.com/v1/v1", "https://example.com/chat/completions", "http://example.com/responses/", "http://example.com/v1/messages", "http://example.com/models"} {
		if _, err := Build(raw, Responses, false); err == nil {
			t.Fatal(raw)
		}
	}
}
func TestCapabilityMatrix(t *testing.T) {
	for _, client := range []ClientID{Codex, DSH, Claude, "?"} {
		for _, kind := range []ProtocolKind{Responses, Completions, Messages, "?"} {
			for _, auth := range []AuthMode{OpenAIBearer, AnthropicAPIKey, AnthropicBearer, ""} {
				want := ((client == DSH || client == Codex) && (kind == Responses || kind == Completions) && auth == OpenAIBearer) || (client == Claude && kind == Messages && (auth == AnthropicBearer || auth == AnthropicAPIKey))
				c, err := (ClientCapability{Client: client, Protocol: kind, AuthMode: auth, CanonicalBaseURL: "https://example.com", ModelID: "m", Compatible: true}).ForWrite()
				if (err == nil) != want || c.Compatible != want || !want && c.BlockReason == "" {
					t.Fatal(c, err)
				}
			}
		}
	}
}
