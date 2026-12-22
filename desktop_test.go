package main

import (
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/service"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/NekoKlee/api-switch/scripts"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func newTestApp(t *testing.T) *App {
	a := &App{core: service.New(testkit.Sandbox(t))}
	a.startup(t.Context())
	return a
}
func TestSettingsAndRecovery(t *testing.T) {
	a := newTestApp(t)
	d, err := a.Bootstrap()
	testkit.Must(t, err)
	if d.Settings.LastMode != "simple" || d.Settings.Theme != "light" || len(d.Clients) != 3 || d.Settings.SimpleOnboardingDone {
		t.Fatal("first run")
	}
	next := service.Settings{LastMode: "full", Theme: "dark", SimpleOnboardingDone: true}
	testkit.Must(t, a.SaveSettings(next))
	if a.SaveSettings(service.Settings{}) == nil {
		t.Fatal("invalid settings")
	}
	path := fsx.TempName(d.Clients[protocol.Codex].Snapshot.Paths[0], uuid.NewString())
	testkit.Must(t, fsx.Write(path, []byte("orphan")))
	d, err = a.Bootstrap()
	testkit.Must(t, err)
	if d.Settings != next || len(d.Pending.Orphans) != 1 || a.SaveSettings(next) == nil {
		t.Fatal("recovery lock")
	}
	testkit.Must(t, a.Recover("", false))
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("not recovered")
	}
}
func TestCancelFetch(t *testing.T) {
	a := newTestApp(t)
	start := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { start <- struct{}{}; <-r.Context().Done() }))
	defer srv.Close()
	p := testkit.Change(protocol.Codex)
	p.Binding.CanonicalBaseURL = srv.URL
	done := make(chan error)
	go func() { _, err := a.FetchModels("a", p.Binding, p.Secret.Value); done <- err }()
	<-start
	a.CancelFetch("b")
	if _, err := a.FetchModels("a", p.Binding, p.Secret.Value); err == nil {
		t.Fatal("duplicate")
	}
	a.CancelFetch("a")
	select {
	case err := <-done:
		if err == nil || err.Error() != "ERR_CANCELLED" {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel timeout")
	}
}
func TestDesktopLifecycle(t *testing.T) {
	for _, c := range []protocol.ClientID{protocol.Codex, protocol.DSH, protocol.Claude} {
		t.Run(string(c), func(t *testing.T) {
			if c == protocol.DSH && !scripts.Available() {
				t.Skip("DeepSeek Harness installation not found; set DSH_INSTALL_DIR to run live DSH lifecycle test")
			}
			a := newTestApp(t)
			p := testkit.Change(c)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "HEAD" && r.Header.Get("Authorization") != "Bearer "+p.Secret.Value {
					w.WriteHeader(403)
					return
				}
				switch r.URL.Path {
				case "/v1/models":
					fmt.Fprintf(w, `{"data":[{"id":"m"},{"id":%q}]}`, p.Secret.Value)
				case "/v1/messages":
					fmt.Fprint(w, `{"type":"message","id":"1","role":"assistant","content":[]}`)
				default:
					fmt.Fprint(w, `{"object":"response","id":"1","output":[]}`)
				}
			}))
			defer srv.Close()
			p.Binding.CanonicalBaseURL = srv.URL
			list, err := a.FetchModels("id", p.Binding, p.Secret.Value)
			testkit.Must(t, err)
			if len(list.IDs) != 1 {
				t.Fatal("models")
			}
			v, err := a.PreviewApply(p)
			testkit.Must(t, err)
			out, err := a.ApplySimple([]service.Input{{Change: p, Expected: v.Expected}}, "absent", true)
			testkit.Must(t, err)
			if out.SaveError != "" || out.Results[0].Error != "" || out.Results[0].Binding.Verification != probe.Manual {
				t.Fatal("apply", out.SaveError, out.Results[0].Error)
			}
			d, err := a.Bootstrap()
			testkit.Must(t, err)
			snapshot := d.Clients[c].Snapshot
			r, err := a.EditClient(c, snapshot.Expected, "edited", security.SecretPatch{Action: security.Unchanged})
			testkit.Must(t, err)
			if r.Error != "" {
				t.Fatal(r.Error)
			}
			if _, err = a.TestClient(c, snapshot.Expected); err == nil || err.Error() != locking.ErrModified.Error() {
				t.Fatal("stale")
			}
			d, err = a.Bootstrap()
			testkit.Must(t, err)
			next := d.Clients[c].Snapshot
			report, err := a.TestClient(c, next.Expected)
			testkit.Must(t, err)
			if report.L2.Status != probe.Passed || next.State.Model != "edited" {
				t.Fatal("credential not retained")
			}
			raw, _ := json.Marshal([]any{list, v, out, d, r, report})
			if strings.Contains(string(raw), p.Secret.Value) {
				t.Fatal("IPC leak")
			}
			testkit.Must(t, a.Restore(c, r.BackupID, next.Expected, "rollback"))
			d, err = a.Bootstrap()
			testkit.Must(t, err)
			if d.Clients[c].Snapshot.State.Model != "m" {
				t.Fatal("rollback")
			}
		})
	}
}

func TestSessionDraftAndMaskGuard(t *testing.T) {
	a := newTestApp(t)
	p := testkit.Change(protocol.Codex)
	d := service.Draft{Base: p.Binding.CanonicalBaseURL, Name: "local", Protocol: "auto"}
	testkit.Must(t, a.SaveDraft(d))
	if got := a.ReadDraft(); got != d {
		t.Fatal("draft lost")
	}
	if _, err := os.Stat(os.Getenv("API_SWITCH_DATA_DIR")); !os.IsNotExist(err) {
		t.Fatal("draft reached disk")
	}
	d.Base += "?token=unsafe"
	if a.SaveDraft(d) == nil {
		t.Fatal("unsafe draft")
	}
	p.Name = p.Secret.Value
	if _, err := a.PreviewApply(p); err == nil {
		t.Fatal("credential in name")
	}
	p.Name = ""
	p.Secret.Value = "****"
	if _, err := a.PreviewApply(p); err == nil {
		t.Fatal("mask accepted")
	}
	testkit.Must(t, a.SaveDraft(service.Draft{}))
	if a.ReadDraft().Base != "" {
		t.Fatal("session did not clear")
	}
}
