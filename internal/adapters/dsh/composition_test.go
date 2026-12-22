package dsh

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/NekoKlee/api-switch/scripts"
	"fmt"
	"testing"
)

func TestRejectInactiveAndShadowedPlugins(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		want      error
	}{
		{"disabled_adapter", "- id: llm-pi-ai\n  disabled: true\n", ErrDisabled},
		{"disabled_default", "- id: agent-default-model\n  disabled: true\n- id: llm-pi-ai\n", ErrDisabled},
		{"string_false", "- id: llm-pi-ai\n  disabled: 'false'\n", ErrIdentity},
		{"wrong_adapter", "- id: llm-pi-ai\n  name: wrong\n", ErrIdentity},
		{"wrong_default", "- id: agent-default-model\n  name: wrong\n- id: llm-pi-ai\n", ErrIdentity},
		{"nested_shadow", `- id: llm-pi-ai
  config:
    providers:
      fixture: {}
- id: parent
  insert:
    - id: child
      name: '@deepseek-ai/dsh-llm-pi-ai/provider'
      config: {provider: fixture}
`, adapters.ErrConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths := testkit.Sandbox(t)
			before := []byte(tc.raw)
			auth := []byte("version: 1\nrefs: {}\n")
			testkit.Must(t, fsx.Write(paths.Patch, before))
			testkit.Must(t, fsx.Write(paths.Credentials, auth))
			hashes := []string{locking.Hash(before), locking.Hash(auth)}
			if p, c, err := Patch(before, auth, testkit.Change(protocol.DSH)); err != tc.want || p != nil || c != nil {
				t.Fatal("unsafe plugin mutation", err)
			}
			if scripts.Available() {
				if scripts.VerifyPair(t.Context(), paths.Data, before, auth) != scripts.ErrInvalid {
					t.Fatal("inactive plugin admitted")
				}
			}
			testkit.Must(t, locking.Check(paths.Patch, hashes[0]))
			testkit.Must(t, locking.Check(paths.Credentials, hashes[1]))
		})
	}
}

func TestEffectiveReasoningFallback(t *testing.T) {
	paths := testkit.Sandbox(t)
	p := testkit.Change(protocol.DSH)
	p.Secret = security.SecretPatch{Action: security.Unchanged}
	auth := []byte("version: 1\nrefs: {SAVED: preserved}\n")
	config := func(effort, model string) []byte {
		return []byte(fmt.Sprintf(`- id: llm-pi-ai
  config:
    providers:
      fixture:
        api: openai-responses
        baseURL: https://example.com/v1
        apiKeyEnv: SAVED
        reasoning: %s
        models:
          - id: previous
            reasoningEfforts: {high: high, off: null}
          - id: m
            reasoningEfforts: false
          - id: n
- id: agent-default-model
  config: {provider: fixture, model: %s}
`, effort, model))
	}
	src := config("high", "previous")
	if scripts.Available() {
		testkit.Must(t, scripts.VerifyPair(t.Context(), paths.Data, src, auth))
	}
	testkit.Must(t, fsx.Write(paths.Patch, src))
	testkit.Must(t, fsx.Write(paths.Credentials, auth))
	for _, model := range []string{"m", "n"} {
		p.Binding.ModelID = model
		if a, b, err := Patch(src, auth, p); err != errEffort || a != nil || b != nil {
			t.Fatal("invalid inherited effort", err)
		}
		if scripts.Available() {
			if scripts.VerifyPair(t.Context(), paths.Data, config("high", model), auth) != scripts.ErrInvalid {
				t.Fatal("runtime mismatch not caught")
			}
		}
		out, refs, err := Patch(config("off", "previous"), auth, p)
		testkit.Must(t, err)
		if scripts.Available() {
			testkit.Must(t, scripts.VerifyPair(t.Context(), paths.Data, out, refs))
		}
	}
	testkit.Must(t, locking.Check(paths.Patch, locking.Hash(src)))
	testkit.Must(t, locking.Check(paths.Credentials, locking.Hash(auth)))
}
func TestReadNestedStandalone(t *testing.T) {
	testkit.Sandbox(t)
	src := []byte(`- insert:
    - id: route
      name: '@deepseek-ai/dsh-llm-pi-ai/provider'
      config: {provider: fixture, baseURL: https://example.com, apiKeyEnv: SAVED}
- id: agent-default-model
  config: {provider: fixture, model: m}
`)
	state, err := Read(src, []byte("version: 1\nrefs: {SAVED: preserved}\n"))
	testkit.Must(t, err)
	if state.Base != "https://example.com" || !state.Credential {
		t.Fatal("nested route ignored")
	}
}
