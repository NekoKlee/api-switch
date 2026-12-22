package main

import (
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/service"
	"github.com/NekoKlee/api-switch/internal/store"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/NekoKlee/api-switch/scripts"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func revision(t *testing.T, a *App) string {
	t.Helper()
	d, e := a.Profiles()
	testkit.Must(t, e)
	return d.Revision
}
func TestProfilePatchAndPortableManifest(t *testing.T) {
	a := newTestApp(t)
	v := testkit.Change(protocol.Codex)
	p := store.Profile{ID: v.ID, Name: "alpha", Tags: []string{"test"}, Bindings: map[protocol.ClientID]protocol.ClientCapability{protocol.Codex: v.Binding}}
	save := func(k security.SecretPatch) error {
		return a.SaveProfile(p, map[protocol.ClientID]security.SecretPatch{protocol.Codex: k}, revision(t, a))
	}
	cipher := func() string {
		raw, err := fsx.Read(filepath.Join(os.Getenv("API_SWITCH_DATA_DIR"), "profiles.json"))
		testkit.Must(t, err)
		var rows []struct{ Keys map[string]string }
		testkit.Must(t, json.Unmarshal(raw, &rows))
		return rows[0].Keys["codex"]
	}
	testkit.Must(t, save(v.Secret))
	first := cipher()
	p.Name = "beta"
	unchanged := security.SecretPatch{Action: security.Unchanged}
	testkit.Must(t, save(unchanged))
	if first == "" || cipher() != first {
		t.Fatal("unchanged re-encrypted")
	}
	p.Tags = []string{v.Secret.Value}
	if save(unchanged) == nil {
		t.Fatal("key in tags")
	}
	p.Tags = []string{"test"}
	if save(security.SecretPatch{Action: security.Set, Value: security.Mask(v.Secret.Value)}) == nil {
		t.Fatal("mask")
	}
	v.Secret.Value = uuid.NewString()
	testkit.Must(t, save(v.Secret))
	if cipher() == first {
		t.Fatal("rotation")
	}
	raw, err := a.ExportManifest()
	testkit.Must(t, err)
	for _, bad := range []string{v.Secret.Value, "dpapi:", "****", "masks", "keys", "effectiveReqUrl"} {
		if strings.Contains(raw, bad) {
			t.Fatal("nonportable field")
		}
	}
	rev := revision(t, a)
	if a.ImportManifest(raw, rev) == nil {
		t.Fatal("duplicate ID")
	}
	for _, broken := range []string{raw + "{}", strings.Replace(raw, "{", "{\"version\":1,", 1), strings.Replace(raw, "{", "{\"keys\":{},", 1), strings.Replace(raw, "beta", v.Secret.Value, 1), strings.Replace(raw, "openai-bearer", "x", 1), strings.Replace(raw, "https", "file", 1), strings.Replace(raw, "fixture", "../", 1)} {
		if a.ImportManifest(strings.ReplaceAll(broken, "fixture", "newid"), rev) == nil || revision(t, a) != rev {
			t.Fatal("invalid manifest committed")
		}
	}
	testkit.Must(t, save(security.SecretPatch{Action: security.Clear}))
	if cipher() != "" {
		t.Fatal("clear")
	}
	testkit.Must(t, a.DeleteProfile(p.ID, revision(t, a)))
	testkit.Must(t, a.ImportManifest(raw, revision(t, a)))
	d, err := a.Profiles()
	testkit.Must(t, err)
	if len(d.Profiles) != 1 || d.Profiles[0].Name != "beta" || len(d.Profiles[0].Masks) != 0 {
		t.Fatal("import")
	}
}
func TestLocalHealthOnSyntaxError(t *testing.T) {
	a := newTestApp(t)
	path := filepath.Join(os.Getenv("CLAUDE_HOME"), "settings.json")
	testkit.Must(t, fsx.Write(path, []byte("{")))
	d, e := a.Bootstrap()
	testkit.Must(t, e)
	r, e := a.Diagnostics("claude", d.Clients["claude"].Snapshot.Expected)
	testkit.Must(t, e)
	if r.L4.Status != "syntax_error" || r.L2.Status != "unchecked" {
		t.Fatal("syntax not reported")
	}
}
func TestDSHMatrixAndCustomInstallation(t *testing.T) {
	liveInstall := os.Getenv("DSH_INSTALL_DIR")
	t.Setenv("DSH_INSTALL_DIR", "")
	a := newTestApp(t)
	v := testkit.Change(protocol.DSH)
	p := store.Profile{ID: v.ID, Bindings: map[protocol.ClientID]protocol.ClientCapability{}}
	save := func() error {
		p.Bindings["dsh"] = v.Binding
		return a.SaveProfile(p, map[protocol.ClientID]security.SecretPatch{"dsh": v.Secret}, "absent")
	}
	m := protocol.ModelSpec{ID: v.Binding.ModelID, Reasoning: "enabled", Efforts: map[string]*string{"off": nil}, ContextWindow: 32768, MaxTokens: 4096}
	v.Binding.ExtraModels = []protocol.ModelSpec{m}
	if save() == nil {
		t.Fatal("off alone")
	}
	high := "high"
	m.Efforts[high] = &high
	testkit.Must(t, save())
	d, e := a.Bootstrap()
	testkit.Must(t, e)
	d.Settings.DSHInstall = filepath.Join(os.Getenv("API_SWITCH_SANDBOX_ROOT"), "missing-install")
	testkit.Must(t, a.SaveSettings(d.Settings))
	q := service.Selection{Client: "dsh", ID: v.ID, Revision: d.Catalog.Revision}
	if _, e = a.PreviewSelection(q); e == nil || e.Error() != "ERR_DSH_SCHEMA_UNAVAILABLE" {
		t.Fatal("ignored installation", e)
	}
	if liveInstall == "" {
		liveInstall = scripts.DefaultInstallDir()
	}
	if liveInstall == "" {
		t.Skip("DeepSeek Harness installation not found; set DSH_INSTALL_DIR to run live DSH preview test")
	}
	d.Settings.DSHInstall = liveInstall
	testkit.Must(t, a.SaveSettings(d.Settings))
	prev, e := a.PreviewSelection(q)
	testkit.Must(t, e)
	if !strings.Contains(prev.Diff[1], "reasoningEfforts") || strings.Contains(prev.Diff[0], v.Secret.Value) {
		t.Fatal("matrix preview")
	}
}
func TestPreviewApplyHistoryAndRetention(t *testing.T) {
	a := newTestApp(t)
	d, e := a.Bootstrap()
	testkit.Must(t, e)
	s := d.Settings
	if s.BackupKeep != 20 {
		t.Fatal("default")
	}
	s.BackupKeep = 2
	s.ReducedMotion = true
	s.Theme = "system"
	testkit.Must(t, a.SaveSettings(s))
	s.BackupKeep = -1
	if a.SaveSettings(s) == nil {
		t.Fatal("keep")
	}
	v := testkit.Change(protocol.Codex)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "HEAD" && r.Header.Get("Authorization") != "Bearer "+v.Secret.Value {
			w.WriteHeader(403)
			return
		}
		if r.Method == "GET" {
			fmt.Fprint(w, `{"data":[{"id":"m"}]}`)
			return
		}
		fmt.Fprint(w, `{"id":"1","object":"response","output":[]}`)
	}))
	defer site.Close()
	v.Binding.CanonicalBaseURL = site.URL
	var first string
	for i, model := range []string{"m", "n", "o"} {
		v.Binding.ModelID = model
		testkit.Must(t, a.SaveProfile(store.Profile{ID: v.ID, Bindings: map[protocol.ClientID]protocol.ClientCapability{"codex": v.Binding}}, map[protocol.ClientID]security.SecretPatch{"codex": v.Secret}, revision(t, a)))
		q := service.Selection{Client: "codex", ID: v.ID, Revision: revision(t, a)}
		prev, e := a.PreviewSelection(q)
		testkit.Must(t, e)
		if strings.Contains(strings.Join(prev.Diff, ""), v.Secret.Value) {
			t.Fatal("preview secret")
		}
		r, e := a.ApplySelection(q, prev.Expected)
		testkit.Must(t, e)
		if r.Error != "" {
			t.Fatal(r.Error)
		}
		if i == 1 {
			first = r.BackupID
		}
	}
	d, e = a.Bootstrap()
	testkit.Must(t, e)
	c := d.Clients["codex"]
	if len(c.Backups) != 2 || d.Settings.BackupKeep != 2 || !d.Settings.ReducedMotion {
		t.Fatal("retention")
	}
	diff, e := a.HistoryDiff("codex", first)
	testkit.Must(t, e)
	if len(diff) == 0 || strings.Contains(diff[0], v.Secret.Value) {
		t.Fatal("history")
	}
	if e = a.RestoreSnapshot("codex", first, []string{"absent"}); e == nil || e.Error() != locking.ErrModified.Error() {
		t.Fatal("stale")
	}
	testkit.Must(t, a.RestoreSnapshot("codex", first, c.Snapshot.Expected))
	d, e = a.Bootstrap()
	testkit.Must(t, e)
	c = d.Clients["codex"]
	if c.Snapshot.State.Model != "m" || len(c.Backups) != 2 || c.Backups[0].Reason != "rollback" || d.Pending.Journal != nil {
		t.Fatal("restore")
	}
	report, e := a.Diagnostics("codex", c.Snapshot.Expected)
	testkit.Must(t, e)
	if report.L1.Status != "passed" || report.L2.Status != "passed" || report.L3.Status != "matched" || report.L4.Status != "passed" || report.L1.URL != "" {
		t.Fatal("layers")
	}
}
func TestCodexExplicitAuthChoices(t *testing.T) {
	a := newTestApp(t)
	v := testkit.Change(protocol.Codex)
	testkit.Must(t, a.SaveProfile(store.Profile{ID: v.ID, Bindings: map[protocol.ClientID]protocol.ClientCapability{"codex": v.Binding}}, map[protocol.ClientID]security.SecretPatch{"codex": v.Secret}, "absent"))
	file := filepath.Join(os.Getenv("CODEX_HOME"), "config.toml")
	testkit.Must(t, fsx.Write(file, []byte("[model_providers.fixture]\nbase_url='https://example.com/v1'\nenv_key='EXAMPLE_ENV'\nwire_api='chat'\n")))
	q := service.Selection{Client: "codex", ID: v.ID, Revision: revision(t, a)}
	if _, e := a.PreviewSelection(q); e == nil {
		t.Fatal("wire_api")
	}
	q.ConfirmProtocol = true
	if _, e := a.PreviewSelection(q); e == nil {
		t.Fatal("env conflict")
	}
	q.CodexAuth = "replace"
	v1, e := a.PreviewSelection(q)
	testkit.Must(t, e)
	if !strings.Contains(v1.Diff[0], "env_key") {
		t.Fatal("env removal")
	}
	q.CodexAuth = "env"
	prev, e := a.PreviewSelection(q)
	testkit.Must(t, e)
	r, e := a.ApplySelection(q, prev.Expected)
	testkit.Must(t, e)
	b, e := fsx.Read(file)
	testkit.Must(t, e)
	if r.Error != "" || !strings.Contains(string(b), "EXAMPLE_ENV") || strings.Contains(string(b), v.Secret.Value) {
		t.Fatal("env lost")
	}
}
func TestDiagnosticLocalWithoutCredential(t *testing.T) {
	a := newTestApp(t)
	r, e := a.Diagnostics("dsh", []string{"absent", "absent"})
	testkit.Must(t, e)
	if r.L1.Status != "unchecked" || r.L4.Status != "missing" {
		t.Fatal("local skipped")
	}
}
