package testkit

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/env"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/google/uuid"
	"path/filepath"
	"testing"
)

func Sandbox(t *testing.T) env.Paths {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("API_SWITCH_SANDBOX_ROOT", dir)
	for _, k := range []string{"CODEX_HOME", "CLAUDE_HOME", "DSH_HOME", "API_SWITCH_DATA_DIR"} {
		t.Setenv(k, filepath.Join(dir, k))
	}
	p, err := env.Resolve()
	Must(t, err)
	for _, path := range []string{p.Codex, p.Claude, p.Credentials, p.Patch, p.Data} {
		Must(t, env.AssertSandbox(path))
	}
	return p
}
func Must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func Change(id protocol.ClientID) adapters.Change {
	c := protocol.ClientCapability{Client: id, Protocol: protocol.Responses, CanonicalBaseURL: "https://example.com/v1", AuthMode: protocol.OpenAIBearer, ModelID: "m"}
	if id == protocol.Claude {
		c.Protocol = protocol.Messages
		c.AuthMode = protocol.AnthropicBearer
	}
	return adapters.Change{ID: "fixture", Binding: c, SwitchActive: true, Secret: security.SecretPatch{Action: security.Set, Value: uuid.NewString()}}
}
