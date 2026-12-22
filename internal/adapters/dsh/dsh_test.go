package dsh

import (
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/NekoKlee/api-switch/scripts"
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func TestMergeAndRealSchema(t *testing.T) {
	paths := testkit.Sandbox(t)
	p := testkit.Change(protocol.DSH)
	src := []byte(`# first
- id: mcp-manager # other
  config:
    servers: {}
- id: llm-pi-ai
  config:
    providers:
      fixture:
        apiKeyEnv: SAVED
        baseURL: https://example.com/v1
        models:
          - id: m
            contextWindow: 123 # original
            input: [text]
            maxTokens: 42
- id: agent-default-model
  config: {provider: previous, model: previous, reasoningEffort: minimal}
`)
	auth := []byte("version: 1\nrefs:\n  SAVED: before # keep\n  OTHER: untouched\n")
	wire := "high"
	p.Binding.ExtraModels = []protocol.ModelSpec{
		{ID: "m", Reasoning: "enabled", Efforts: map[string]*string{"high": &wire, "off": nil}},
		{ID: "n"}, {ID: "d", Reasoning: "disabled"},
	}
	out, refs, err := Patch(src, auth, p)
	testkit.Must(t, err)
	for _, part := range []string{"# first", "mcp-manager # other", "123 # original", "[text]", "maxTokens: 42", "reasoningEffort: high", "reasoningEfforts: false", "apiKeyEnv: SAVED"} {
		if !strings.Contains(string(out), part) {
			t.Fatal(part, string(out))
		}
	}
	if !bytes.Contains(refs, []byte("# keep")) || !bytes.Contains(refs, []byte("OTHER: untouched")) || bytes.Contains(refs, []byte("API_SWITCH_")) {
		t.Fatal("ref not reused")
	}
	if bytes.Count(out, []byte("reasoningEfforts:")) != 2 {
		t.Fatal("implicit model")
	}
	testkit.Must(t, fsx.Write(paths.Credentials, refs))
	if scripts.Available() {
		for _, valid := range []bool{true, false} {
			payload := out
			if !valid {
				payload = bytes.Replace(out, []byte("high: high"), []byte("illegal: high"), 1)
			}
			testkit.Must(t, fsx.Write(paths.Patch, payload))
			cmd := exec.Command("node", "../../../scripts/verify_dsh_schema.mjs", paths.Patch)
			log, err := cmd.CombinedOutput()
			t.Logf("node scripts/verify_dsh_schema.mjs <sandbox>/cordis.patch.yml valid=%v exit=%d %s", valid, cmd.ProcessState.ExitCode(), log)
			if valid != (err == nil) || !valid && cmd.ProcessState.ExitCode() != 4 {
				t.Fatal("schema gate")
			}
			if err = scripts.Verify(t.Context(), paths.Data, payload); (err == nil) != valid {
				t.Fatal("embedded verifier", err)
			}
		}
		pair := exec.Command("node", "../../../scripts/verify_dsh_schema.mjs", paths.Patch, "--credentials-stdin")
		testkit.Must(t, fsx.Write(paths.Patch, out))
		pair.Stdin = bytes.NewReader(refs)
		report, err := pair.CombinedOutput()
		testkit.Must(t, err)
		if !bytes.Contains(report, []byte(`"credentials":true`)) {
			t.Fatal("missing credentials receipt")
		}
		t.Logf("node scripts/verify_dsh_schema.mjs <sandbox>/cordis.patch.yml --credentials-stdin exit=%d %s", pair.ProcessState.ExitCode(), report)
	}
	p.Binding.ModelID = "n"
	p.Binding.ExtraModels = nil
	p.Secret = security.SecretPatch{Action: security.Unchanged}
	next, still, err := Patch(out, refs, p)
	testkit.Must(t, err)
	if bytes.Contains(next, []byte("reasoningEffort:")) || !bytes.Contains(next, []byte("high: high")) || !bytes.Equal(still, refs) {
		t.Fatal("switch lost attributes")
	}
	t.Setenv("DSH_INSTALL_DIR", paths.Sandbox)
	if scripts.Verify(t.Context(), paths.Data, out) != scripts.ErrUnavailable {
		t.Fatal("missing validator passed")
	}
}
func TestRejectAmbiguityAndIllegalEfforts(t *testing.T) {
	p := testkit.Change(protocol.DSH)
	if Reference("a-b") == Reference("a_b") {
		t.Fatal("collision")
	}
	for _, src := range []string{"{}", "- id: llm-pi-ai\n- id: llm-pi-ai", "- id: agent-default-model\n- id: agent-default-model", "- id: llm-pi-ai\n  config: {providers: {x: {}, x: {}}}", "[]\n---\n[]", "- id: llm-pi-ai\n  config: {providers: {fixture: {apiKeyEnv: X}, b: {apiKeyEnv: X}}}"} {
		if _, _, err := Patch([]byte(src), nil, p); err == nil {
			t.Fatal(src)
		}
	}
	if _, _, err := Patch(nil, []byte("version: 1\nrefs: {"+Reference(p.ID)+": occupied}"), p); err == nil {
		t.Fatal("reference collision")
	}
	wire := "v"
	for _, bad := range []map[string]*string{{}, {"off": nil}, {"unknown": &wire}, {"low": nil}} {
		p.Binding.ExtraModels = []protocol.ModelSpec{{ID: "m", Reasoning: "enabled", Efforts: bad}}
		if _, _, err := Patch(nil, nil, p); err == nil {
			t.Fatal("illegal effort")
		}
	}
}

func TestClearCannotMigrateFallbackReference(t *testing.T) {
	testkit.Sandbox(t)
	p := testkit.Change(protocol.DSH)
	patch, refs, err := Patch(nil, nil, p)
	testkit.Must(t, err)
	p.Binding.CanonicalBaseURL = "http://example.com/v1"
	for _, action := range []string{security.Clear, security.Unchanged, security.Set} {
		p.Secret.Action = action
		if action != security.Set {
			p.Secret.Value = ""
		} else {
			p.Secret.Value = testkit.Change(protocol.DSH).Secret.Value
		}
		if _, _, err := Patch(patch, refs, p); err != protocol.ErrCredentialOrigin {
			t.Fatal("migrated old ref", action, err)
		}
	}
}
