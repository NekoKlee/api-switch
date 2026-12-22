package store

import (
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestManifestProfileLimit(t *testing.T) {
	src := Store{Paths: testkit.Sandbox(t), Secrets: new(security.SecretRegistry)}
	binding := testkit.Change(protocol.Codex).Binding
	rows := make([]record, maxManifestProfiles+1)
	for i := range rows {
		rows[i].Profile = Profile{ID: fmt.Sprintf("site-%d", i), Bindings: map[protocol.ClientID]protocol.ClientCapability{protocol.Codex: binding}}
	}
	testkit.Must(t, src.commit(rows[:maxManifestProfiles], "absent"))
	raw, err := src.Export()
	testkit.Must(t, err)
	catalog, err := src.List()
	testkit.Must(t, err)
	testkit.Must(t, src.commit(rows, catalog.Revision))
	if data, err := src.Export(); err != ErrManifestLimit || data != "" {
		t.Fatal("oversized export was not rejected", err)
	}

	dst := Store{Paths: testkit.Sandbox(t), Secrets: new(security.SecretRegistry)}
	var m manifest
	testkit.Must(t, json.Unmarshal([]byte(raw), &m))
	if len(m.Profiles) != maxManifestProfiles {
		t.Fatal("export truncated")
	}
	extra := m.Profiles[0]
	extra.ID = "extra"
	m.Profiles = append(m.Profiles, extra)
	oversized, err := json.Marshal(m)
	testkit.Must(t, err)
	if err := dst.Import(string(oversized), "absent"); err != ErrManifestLimit {
		t.Fatal("oversized import was not rejected", err)
	}
	testkit.Must(t, dst.Import(raw, "absent"))
	roundTrip, err := dst.Export()
	testkit.Must(t, err)
	if roundTrip != raw {
		t.Fatal("manifest changed at the profile limit")
	}
}

func TestSaveConflictDuringSharingRetry(t *testing.T) {
	s := Store{Paths: testkit.Sandbox(t), Secrets: new(security.SecretRegistry)}
	p := testkit.Change(protocol.Codex)
	profile := Profile{ID: p.ID, Bindings: map[protocol.ClientID]protocol.ClientCapability{protocol.Codex: p.Binding}}
	patches := map[protocol.ClientID]security.SecretPatch{protocol.Codex: p.Secret}
	testkit.Must(t, s.Save(profile, patches, "absent", false))
	catalog, err := s.List()
	testkit.Must(t, err)
	// Open without FILE_SHARE_DELETE. Readers remain allowed during retries.
	f, err := os.OpenFile(s.file(), os.O_RDWR, 0)
	testkit.Must(t, err)
	defer f.Close()
	done := make(chan error, 1)
	profile.Name = "edited"
	go func() { done <- s.Save(profile, nil, catalog.Revision, false) }()
	deadline := time.Now().Add(4 * time.Second)
	for {
		files, err := filepath.Glob(filepath.Join(s.Paths.Data, ".profiles.json.apiswitch.*.tmp"))
		testkit.Must(t, err)
		if len(files) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("staging timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	testkit.Must(t, f.Truncate(0))
	_, err = f.WriteAt([]byte("[]"), 0)
	testkit.Must(t, err)
	testkit.Must(t, f.Sync())
	testkit.Must(t, f.Close())
	if err = <-done; !errors.Is(err, locking.ErrModified) {
		t.Fatal("expected revision conflict", err)
	}
	b, err := fsx.Read(s.file())
	testkit.Must(t, err)
	if string(b) != "[]" {
		t.Fatal("external edit overwritten")
	}
}
func TestNoImplicitCrossOriginReuse(t *testing.T) {
	s := Store{Paths: testkit.Sandbox(t), Secrets: new(security.SecretRegistry)}
	p := testkit.Change(protocol.DSH)
	profile := Profile{ID: p.ID, Bindings: map[protocol.ClientID]protocol.ClientCapability{protocol.DSH: p.Binding}}
	testkit.Must(t, s.Save(profile, map[protocol.ClientID]security.SecretPatch{protocol.DSH: p.Secret}, "absent", false))
	catalog, err := s.List()
	testkit.Must(t, err)
	p.Binding.CanonicalBaseURL = "http://example.com"
	profile.Bindings[protocol.DSH] = p.Binding
	if err = s.Save(profile, nil, catalog.Revision, false); err != protocol.ErrCredentialOrigin {
		t.Fatal("cross origin reuse", err)
	}
}
