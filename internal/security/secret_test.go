package security_test

import (
	. "github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestDPAPISecretPatchRegistry(t *testing.T) {
	testkit.Sandbox(t)
	v := uuid.NewString()
	cipher, err := Protect(v)
	testkit.Must(t, err)
	if !strings.HasPrefix(cipher, "dpapi:") || strings.Contains(cipher, v) {
		t.Fatal("clear storage")
	}
	plain, err := Unprotect(cipher)
	if err != nil || plain != v {
		t.Fatal("DPAPI roundtrip")
	}
	if _, err = Unprotect(cipher[:len(cipher)-5]); err == nil {
		t.Fatal("truncated")
	}
	for _, p := range []SecretPatch{{Set, ""}, {Set, "ab****1234"}, {Set, "••••"}, {Clear, v}, {Unchanged, v}, {"", v}, {Set, "x\ny"}} {
		if p.Validate() == nil {
			t.Fatal("secret accepted")
		}
	}
	var r SecretRegistry
	r.Register(v[:8])
	r.Register(v)
	for _, input := range []string{"log " + v, "Authorization: Bearer " + v, "refs:\n  x: " + v, "{\"ANTHROPIC_API_KEY\":\"" + v + "\"}"} {
		if strings.Contains(r.Redact(input), v[8:]) {
			t.Fatal("secret escaped")
		}
	}
	r.Reset()
	if strings.Contains(r.Redact("x-api-key: "+v), v) {
		t.Fatal("field redaction")
	}
}
