package dsh

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/NekoKlee/api-switch/scripts"
	"bytes"
	"fmt"
	"testing"
)

func TestProtocolChangeRetainsEveryCompatOption(t *testing.T) {
	for _, tc := range []struct {
		old, next protocol.ProtocolKind
		option    string
	}{
		{protocol.Responses, protocol.Completions, "supportsMaxOutputTokens"},
		{protocol.Completions, protocol.Responses, "supportsStore"},
	} {
		for _, level := range []string{"route", "secondary_model"} {
			t.Run(string(tc.old)+"/"+level, func(t *testing.T) {
				paths := testkit.Sandbox(t)
				p := testkit.Change(protocol.DSH)
				p.Binding.Protocol = tc.next
				route, model := "", ""
				if level == "route" {
					route = "        compat: {" + tc.option + ": true}\n"
				} else {
					model = "            compat: {" + tc.option + ": true}\n"
				}
				src := []byte(fmt.Sprintf(`- id: llm-pi-ai
  config:
    providers:
      fixture:
        api: %s
        apiKeyEnv: SAVED
        baseURL: https://example.com/v1
%s        models:
          - id: m
          - id: secondary
%s`, tc.old, route, model))
				auth := []byte("version: 1\nrefs: {SAVED: preserved}\n")
				testkit.Must(t, fsx.Write(paths.Patch, src))
				testkit.Must(t, fsx.Write(paths.Credentials, auth))
				hashes := []string{locking.Hash(src), locking.Hash(auth)}
				if scripts.Available() {
					testkit.Must(t, scripts.VerifyPair(t.Context(), paths.Data, src, auth))
				}
				if a, b, err := Patch(src, auth, p); err != ErrCompat || a != nil || b != nil {
					t.Fatal("protocol conflict was lost", err)
				}
				invalid := bytes.Replace(src, []byte(tc.old), []byte(tc.next), 1)
				if scripts.Available() {
					if scripts.VerifyPair(t.Context(), paths.Data, invalid, auth) != scripts.ErrInvalid {
						t.Fatal("runtime accepted incompatible profile")
					}
				}
				testkit.Must(t, locking.Check(paths.Patch, hashes[0]))
				testkit.Must(t, locking.Check(paths.Credentials, hashes[1]))
				portable := bytes.Replace(src, []byte(tc.option), []byte("supportsDeveloperRole"), 1)
				out, creds, err := Patch(portable, auth, p)
				testkit.Must(t, err)
				if !bytes.Contains(out, []byte("supportsDeveloperRole")) {
					t.Fatal("portable setting lost")
				}
				if scripts.Available() {
					testkit.Must(t, scripts.VerifyPair(t.Context(), paths.Data, out, creds))
				}
			})
		}
	}
}
func TestStandaloneShadowsDictionary(t *testing.T) {
	testkit.Sandbox(t)
	p := testkit.Change(protocol.DSH)
	src := []byte("- id: other\n  name: '@deepseek-ai/dsh-llm-pi-ai/provider'\n  config: {provider: fixture}\n")
	if _, _, err := Patch(src, nil, p); err != adapters.ErrConflict {
		t.Fatal("shadowed target")
	}
}
