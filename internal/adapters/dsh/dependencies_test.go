package dsh

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/NekoKlee/api-switch/scripts"
	"testing"
)

func TestCredentialDependenciesAndNativeAdapters(t *testing.T) {
	for _, tc := range []struct {
		name, before, id string
		want             error
	}{
		{"credentials_disabled", "- id: credentials\n  disabled: true\n", "fixture", ErrDisabled},
		{"credentials_replaced", "- id: credentials\n  name: other\n", "fixture", ErrIdentity},
		{"redirect_path", "- id: credentials\n  config: {path: alternate}\n", "fixture", ErrIdentity},
		{"redirect_home", "- id: credentials\n  config: {dshHome: alternate}\n", "fixture", ErrIdentity},
		{"missing_llm", "- id: llm\n  disabled: true\n", "fixture", ErrDisabled},
		{"disabled_parent", "- id: group\n  group: true\n  disabled: true\n  config:\n    - id: route\n      name: '@deepseek-ai/dsh-llm-pi-ai/provider'\n      config: {provider: openai}\n", "fixture", ErrDisabled},
		{"native_adapter", "", "deepseek-official", adapters.ErrConflict},
		{"native_account", "", "deepseek-account", adapters.ErrConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths := testkit.Sandbox(t)
			p := testkit.Change(protocol.DSH)
			p.ID = tc.id
			original := []byte(tc.before + `- id: llm-pi-ai
  config:
    providers:
      kept:
        baseURL: https://example.com/v1
        api: openai-responses
        models: [{id: existing}]
        apiKeyEnv: SAVED
`)
			refs := []byte("version: 1\nrefs: {SAVED: preserved}\n")
			testkit.Must(t, fsx.Write(paths.Patch, original))
			testkit.Must(t, fsx.Write(paths.Credentials, refs))
			h := []string{locking.Hash(original), locking.Hash(refs)}
			if a, b, err := Patch(original, refs, p); err != tc.want || a != nil || b != nil {
				t.Fatal("invalid activation", err)
			}
			candidate := original
			if tc.id != "fixture" {
				candidate = append(candidate, []byte("      "+tc.id+": {}\n")...)
			}
			if scripts.Available() {
				if scripts.VerifyPair(t.Context(), paths.Data, candidate, refs) != scripts.ErrInvalid {
					t.Fatal("unsafe composition accepted")
				}
			}
			testkit.Must(t, locking.Check(paths.Patch, h[0]))
			testkit.Must(t, locking.Check(paths.Credentials, h[1]))
		})
	}
}

func TestSameOriginCredentialHeaderRejected(t *testing.T) {
	testkit.Sandbox(t)
	p := testkit.Change(protocol.DSH)
	auth := []byte("version: 1\nrefs: {SAVED: preserved}\n")
	for _, header := range []string{"Authorization", "aUtHoRiZaTiOn", "X-API-Key", "Cookie"} {
		src := []byte(`- id: llm-pi-ai
  config:
    providers:
      fixture:
        api: openai-responses
        baseURL: https://example.com/v1
        apiKeyEnv: SAVED
        models: [{id: m}]
        headers: {` + header + `: preserved}
`)
		for _, patch := range []security.SecretPatch{p.Secret, {Action: security.Clear}} {
			change := p
			change.Secret = patch
			if a, b, err := Patch(src, auth, change); err != protocol.ErrHeaderConflict || a != nil || b != nil {
				t.Fatal("existing header accepted", err)
			}
		}
	}
}
