package codex

import (
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"strings"
	"testing"
)

func TestSpanFidelityAndThreeStates(t *testing.T) {
	testkit.Sandbox(t)
	p := testkit.Change(protocol.Codex)
	src := `# header
model_provider  = 'before' # root
model = "old"
model_catalog_json = 'file'
notes = """
[model_providers.fixture]
model = 'fake'
"""
[model_providers.'fixture']  # table
base_url  = 'https://example.com/old'   # url
wire_api = 'responses'
requires_openai_auth = true
http_headers = { unknown = "x" }
experimental_bearer_token = 'before' # inline

[mcp_servers.a]
args = ["x", "y"]
[[other]]
v = 2
`
	src = strings.ReplaceAll(src, "\n", "\r\n")
	want := strings.NewReplacer("'before' # root", `"fixture" # root`, `"old"`, `"m"`, "'https://example.com/old'   # url", `"https://example.com/v1"   # url`, "'before' # inline", literal(p.Secret.Value)+" # inline").Replace(src)
	out, err := Patch([]byte(src), p)
	testkit.Must(t, err)
	if string(out) != want {
		t.Fatal("non-owned bytes changed")
	}
	p.Secret = security.SecretPatch{Action: security.Unchanged}
	again, err := Patch(out, p)
	testkit.Must(t, err)
	if string(again) != want {
		t.Fatal("unchanged lost")
	}
	p.Secret.Action = security.Clear
	got, err := Patch(out, p)
	testkit.Must(t, err)
	if strings.Contains(string(got), token) || !strings.Contains(string(got), "requires_openai_auth = true") {
		t.Fatal("clear failed")
	}
}
func TestCodexAmbiguityAndAuth(t *testing.T) {
	p := testkit.Change(protocol.Codex)
	for _, src := range []string{"model='a'\nmodel='b'", "model_providers={fixture={}}", "[model_providers.fixture]\nname='a'\nname='b'", "[model_providers.fixture]\n[model_providers.fixture]", "model_providers.fixture.name='a'", "[broken"} {
		if out, err := Patch([]byte(src), p); err == nil || out != nil {
			t.Fatal(src)
		}
	}
	src := []byte("model='stay'\n[model_providers.fixture]\nenv_key='REF'\nwire_api='chat'")
	if _, err := Patch(src, p); err == nil {
		t.Fatal("protocol conflict")
	}
	p.ChangeProtocol = true
	if _, err := Patch(src, p); err == nil {
		t.Fatal("env_key conflict")
	}
	p.ReplaceEnvKey = true
	p.SwitchActive = false
	out, err := Patch(src, p)
	testkit.Must(t, err)
	if strings.Contains(string(out), "env_key") || !strings.HasPrefix(string(out), "model='stay'") {
		t.Fatal("ownership")
	}
	p.ID = "a.b"
	_, err = Patch(nil, p)
	testkit.Must(t, err)
}

func TestClearCannotMigrateEnvOrHeaders(t *testing.T) {
	testkit.Sandbox(t)
	p := testkit.Change(protocol.Codex)
	p.Secret = security.SecretPatch{Action: security.Clear}
	src := []byte("[model_providers.fixture]\nbase_url='http://example.com'\nenv_key='REF'\n")
	if _, err := Patch(src, p); err != protocol.ErrCredentialOrigin {
		t.Fatal("environment reference migrated", err)
	}
	p.ReplaceEnvKey = true
	b, err := Patch(src, p)
	testkit.Must(t, err)
	if strings.Contains(string(b), "env_key") {
		t.Fatal("explicit removal failed")
	}
	if _, err := Patch(append(src, []byte("env_http_headers={ extra='REF' }")...), p); err != protocol.ErrCredentialOrigin {
		t.Fatal("extended header migrated")
	}
}
