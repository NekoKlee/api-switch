package dsh

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/NekoKlee/api-switch/scripts"
	"bytes"
	"fmt"
	"testing"
)

func TestSharedCredentialIsReadOnly(t *testing.T) {
	for _, tc := range []struct{ name, ref, other, extra string }{
		{"second_provider", "SAVED", "", "      second: {apiKeyEnv: SAVED, api: openai-responses, baseURL: https://example.com/v1, models: [{id: n}]}\n"},
		{"plugin", "SAVED", "- id: sibling\n  config: {apiKeyEnv: SAVED}\n", ""},
		{"nested", "SAVED", "- id: sibling\n  config: {options: [{fetchApiKeyEnv: SAVED}]}\n", ""},
		{"nested_insert", "OPENAI_API_KEY", `- id: parent
  insert:
    - id: nested
      group: true
      config:
        - id: child
          name: '@deepseek-ai/dsh-llm-pi-ai/provider'
          config: {provider: openai}
`, ""},
		{"root_insert", "OPENAI_API_KEY", `- insert:
    - id: route
      name: '@deepseek-ai/dsh-llm-pi-ai/provider'
      config: {provider: openai}
`, ""},
		{"standalone", "OPENAI_API_KEY", "- id: independent\n  name: '@deepseek-ai/dsh-llm-pi-ai/provider'\n  config: {provider: openai}\n", ""},
		{"implicit_catalog", "OPENAI_API_KEY", "", "      openai: {}\n"},
		{"implicit_builtin", "DEEPSEEK_API_KEY", "", ""},
		{"case_alias", "SAVED", "- id: sibling\n  config: {searchApiKeyEnv: saved}\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths := testkit.Sandbox(t)
			p := testkit.Change(protocol.DSH)
			src := []byte(fmt.Sprintf(`- id: llm-pi-ai
  config:
    providers:
      fixture:
        api: openai-responses
        baseURL: https://example.com/v1
        apiKeyEnv: %s
        models: [{id: m}]
%s%s`, tc.ref, tc.extra, tc.other))
			creds := []byte("version: 1\nrefs:\n  " + tc.ref + ": preserved\n")
			before := bytes.Clone(creds)
			expected := []string{locking.Hash(src), locking.Hash(creds)}
			testkit.Must(t, fsx.Write(paths.Patch, src))
			testkit.Must(t, fsx.Write(paths.Credentials, creds))
			if scripts.Available() {
				testkit.Must(t, scripts.VerifyPair(t.Context(), paths.Data, src, creds))
			}
			for _, patch := range []security.SecretPatch{p.Secret, {Action: security.Clear}} {
				p.Secret = patch
				if a, b, err := Patch(src, creds, p); err != adapters.ErrConflict || a != nil || b != nil {
					t.Fatal("expected ownership conflict", err)
				}
				if !bytes.Equal(creds, before) {
					t.Fatal("credential modified")
				}
			}
			p.Secret = security.SecretPatch{Action: security.Unchanged}
			p.Binding.ModelID = "fresh"
			out, unchanged, err := Patch(src, creds, p)
			testkit.Must(t, err)
			if !bytes.Equal(before, unchanged) {
				t.Fatal("credential changed on model switch")
			}
			if scripts.Available() {
				testkit.Must(t, scripts.VerifyPair(t.Context(), paths.Data, out, unchanged))
			}
			testkit.Must(t, locking.Check(paths.Patch, expected[0]))
			testkit.Must(t, locking.Check(paths.Credentials, expected[1]))
		})
	}
}
