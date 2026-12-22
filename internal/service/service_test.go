package service

import (
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/store"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/NekoKlee/api-switch/scripts"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWizardSchemaPartialFailureDiffAndRecovery(t *testing.T) {
	if !scripts.Available() {
		t.Skip("DeepSeek Harness installation not found; set DSH_INSTALL_DIR to run live DSH wizard integration test")
	}
	paths := testkit.Sandbox(t)
	s := New(paths)
	ctx := t.Context()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/messages" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"data":[{"id":"m"}]}`))
	}))
	defer srv.Close()
	var inputs []Input
	for _, id := range []protocol.ClientID{protocol.Codex, protocol.DSH, protocol.Claude} {
		p := testkit.Change(id)
		p.Binding.CanonicalBaseURL = srv.URL
		v, err := s.Preview(ctx, p)
		testkit.Must(t, err)
		if strings.Contains(strings.Join(v.Diff, ""), p.Secret.Value) {
			t.Fatal("preview leak")
		}
		inputs = append(inputs, Input{p, v.Expected})
	}
	results := s.Apply(ctx, inputs)
	if results[0].Error != "" || results[1].Error != "" || results[2].Error != ErrAuth.Error() {
		t.Fatal("unexpected results", results)
	}
	if _, err := os.Stat(paths.Claude); !os.IsNotExist(err) {
		t.Fatal("failed client was written")
	}
	c := protocol.DSH
	if l := s.Local(ctx, c); l.Status != probe.Passed || !l.Private {
		t.Fatal(l)
	}
	if s.Local(ctx, protocol.Claude).Status != probe.Missing {
		t.Fatal("missing")
	}
	read, err := s.Read(c)
	testkit.Must(t, err)
	if read.State.Model != "m" || !read.State.Credential {
		t.Fatal("read")
	}
	m, err := s.Disable(ctx, c, results[1].BackupID, read.Expected)
	testkit.Must(t, err)
	diff, err := s.Diff(c, m.ID)
	testkit.Must(t, err)
	if strings.Contains(strings.Join(diff, ""), inputs[1].Change.Secret.Value) {
		t.Fatal("backup leaked")
	}
	off, err := s.Read(c)
	testkit.Must(t, err)
	if off.Expected[0] != "absent" || off.Expected[1] != "absent" {
		t.Fatal("not disabled")
	}
	_, err = s.Resume(ctx, c, m.ID, off.Expected)
	testkit.Must(t, err)
	testkit.Must(t, locking.Check(paths.Patch, read.Expected[1]))
	if _, err = s.Rollback(ctx, c, m.ID, off.Expected); err != locking.ErrModified {
		t.Fatal("stale rollback", err)
	}
	_, err = s.Rollback(ctx, c, results[1].BackupID, read.Expected)
	testkit.Must(t, err)
	testkit.Must(t, locking.Check(paths.Credentials, "absent"))
}
func TestEncryptedProfilesAndSwitch(t *testing.T) {
	paths := testkit.Sandbox(t)
	s := New(paths)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer server.Close()
	p := testkit.Change(protocol.Codex)
	p.Binding.CanonicalBaseURL = server.URL
	profile := store.Profile{ID: p.ID, Bindings: map[protocol.ClientID]protocol.ClientCapability{protocol.Codex: p.Binding}}
	testkit.Must(t, s.SaveProfile(profile, map[protocol.ClientID]security.SecretPatch{protocol.Codex: p.Secret}, "absent"))
	file := filepath.Join(paths.Data, "profiles.json")
	testkit.Must(t, fsx.VerifyPrivate(file))
	raw, err := fsx.Read(file)
	testkit.Must(t, err)
	if !bytes.Contains(raw, []byte("dpapi:")) || bytes.Contains(raw, []byte(p.Secret.Value)) {
		t.Fatal("storage")
	}
	list, err := s.Profiles()
	testkit.Must(t, err)
	encoded, _ := json.Marshal(list)
	if bytes.Contains(encoded, []byte(p.Secret.Value)) || bytes.Contains(encoded, []byte("dpapi:")) {
		t.Fatal("read DTO leak")
	}
	if err = s.SaveProfile(profile, nil, "absent"); err != locking.ErrModified {
		t.Fatal(err)
	}
	result, err := s.Switch(t.Context(), p.ID, protocol.Codex, list.Revision, []string{"absent"})
	testkit.Must(t, err)
	if result.Error != "" || result.Effect != "restart_client" {
		t.Fatal(result)
	}
	testkit.Must(t, s.DeleteProfile(p.ID, list.Revision))
	list, err = s.Profiles()
	testkit.Must(t, err)
	if len(list.Profiles) != 0 {
		t.Fatal("delete")
	}
}
