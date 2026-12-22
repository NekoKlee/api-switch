package claude

import (
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"testing"
)

func TestCustomHeadersNeverFollowEndpointChange(t *testing.T) {
	paths := testkit.Sandbox(t)
	p := testkit.Change(protocol.Claude)
	for _, origin := range []string{"http://example.com", "https://example.com"} {
		src := []byte(`{"env":{"ANTHROPIC_BASE_URL":"` + origin + `","ANTHROPIC_CUSTOM_HEADERS":"aUtHoRiZaTiOn: preserved"}}`)
		hash := locking.Hash(src)
		testkit.Must(t, fsx.Write(paths.Claude, src))
		for _, patch := range []security.SecretPatch{p.Secret, {Action: security.Clear}, {Action: security.Unchanged}} {
			change := p
			change.Secret = patch
			if b, err := Patch(src, change); err != protocol.ErrHeaderConflict || b != nil {
				t.Fatal("unsafe headers", err)
			}
			testkit.Must(t, locking.Check(paths.Claude, hash))
		}
	}
}
