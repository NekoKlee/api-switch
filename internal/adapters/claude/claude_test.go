package claude

import (
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"bytes"
	"testing"
)

func TestRawUnknownAndDualAuth(t *testing.T) {
	testkit.Sandbox(t)
	p := testkit.Change(protocol.Claude)
	b := []byte(`{"env":{"other":12345678901234567890,"ANTHROPIC_API_KEY":"x"},"hooks":[{"a":1}],"permissions":{"rule":true},"mcpServers":{},"enabledPlugins":{},"statusLine":{}}`)
	for _, mode := range []protocol.AuthMode{protocol.AnthropicBearer, protocol.AnthropicAPIKey} {
		p.Binding.AuthMode = mode
		out, err := Patch(b, p)
		testkit.Must(t, err)
		s, err := Read(out)
		testkit.Must(t, err)
		if s.Conflict || s.AuthMode != mode || s.Base != "https://example.com" {
			t.Fatal(s)
		}
		for _, key := range []string{"hooks", "permissions", "mcpServers", "enabledPlugins", "statusLine", "12345678901234567890"} {
			if !bytes.Contains(out, []byte(key)) {
				t.Fatal(key)
			}
		}
		b = out
	}
	p.Secret = security.SecretPatch{Action: security.Unchanged}
	p.Binding.AuthMode = protocol.AnthropicBearer
	if _, err := Patch(b, p); err == nil {
		t.Fatal("mode change without secret")
	}
	p.Secret.Action = security.Clear
	b, err := Patch(b, p)
	testkit.Must(t, err)
	if bytes.Contains(b, []byte(key)) {
		t.Fatal("clear failed")
	}
}
func TestDuplicateReject(t *testing.T) {
	for _, src := range []string{`{"env":{},"env":{}}`, `{"env":{"a":1,"\u0061":2}}`, `{"x":[{"a":1,"a":2}]}`, `{"env":null}`, `{}{}`, `null`} {
		if _, err := Read([]byte(src)); err == nil {
			t.Fatal(src)
		}
	}
}
