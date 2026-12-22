package service

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/adapters/claude"
	"github.com/NekoKlee/api-switch/internal/adapters/codex"
	"github.com/NekoKlee/api-switch/internal/adapters/dsh"
	"github.com/NekoKlee/api-switch/internal/backup"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/store"
	"github.com/NekoKlee/api-switch/internal/tx"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Settings struct {
	ReducedMotion        bool   `json:"reducedMotion"`
	BackupKeep           int    `json:"backupKeep"`
	DSHInstall           string `json:"dshInstall"`
	LastMode             string `json:"lastMode"`
	Theme                string `json:"theme"`
	SimpleOnboardingDone bool   `json:"simpleOnboardingDone"`
}

// Draft is session-only. Even a reload can never retrieve a key via IPC.
type Draft struct {
	Base     string `json:"base"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Auth     string `json:"auth"`
	KeepRoot bool   `json:"keepRoot"`
}

func (s *Service) SaveDraft(d Draft) error {
	if d.Base == "" {
		s.draft.Store(nil)
		return nil
	}
	if _, err := protocol.Build(d.Base, protocol.Responses, true); err != nil {
		return err
	}
	if d.Protocol != "auto" && d.Protocol != string(protocol.Messages) && d.Protocol != string(protocol.Responses) && d.Protocol != string(protocol.Completions) {
		return tx.ErrPlan
	}
	if d.Auth != "" && d.Auth != string(protocol.AnthropicBearer) && d.Auth != string(protocol.AnthropicAPIKey) {
		return tx.ErrPlan
	}
	d.Name = s.db.Secrets.Redact(d.Name)
	d.Base = s.db.Secrets.Redact(d.Base)
	s.draft.Store(&d)
	return nil
}
func (s *Service) ReadDraft() Draft {
	if d := s.draft.Load(); d != nil {
		return *d
	}
	return Draft{Protocol: "auto"}
}

func (p Settings) valid() bool {
	mode := p.LastMode == "simple" || p.LastMode == "full"
	theme := p.Theme == "light" || p.Theme == "dark" || p.Theme == "system"
	dir := p.DSHInstall
	local := dir == "" || filepath.IsAbs(dir) && len(filepath.VolumeName(dir)) == 2 && !strings.ContainsAny(dir[2:], ":\x00")
	// Zero is the legacy default, also handled by backup.Prune.
	return mode && theme && local && p.BackupKeep >= 0 && p.BackupKeep <= 500
}
func (s *Service) settingsPath() string { return filepath.Join(s.engine.Paths.Data, "settings.json") }
func (s *Service) Preferences() Settings {
	var p Settings
	data, err := fsx.Read(s.settingsPath())
	if err != nil || json.Unmarshal(data, &p) != nil || !p.valid() {
		return Settings{LastMode: "simple", Theme: "light", BackupKeep: 20}
	}
	return p
}
func (s *Service) SaveSettings(p Settings) error {
	if !p.valid() {
		return errors.New("ERR_SETTINGS")
	}
	return s.engine.Locked(func() error {
		if err := s.engine.Paths.CheckIsolation(); err != nil {
			return err
		}
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if err = fsx.PrivateDir(s.engine.Paths.Data); err != nil {
			return err
		}
		return fsx.Write(s.settingsPath(), data)
	})
}
func (s *Service) PublicError(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(s.safeError(err))
}

type ClientView struct {
	Snapshot Snapshot      `json:"snapshot"`
	Error    string        `json:"error,omitempty"`
	Backups  []backup.Meta `json:"backups"`
}
type Desktop struct {
	Overrides    map[string]bool                  `json:"overrides"`
	DataPath     string                           `json:"dataPath"`
	Settings     Settings                         `json:"settings"`
	Pending      tx.Pending                       `json:"pending"`
	Catalog      store.Catalog                    `json:"catalog"`
	CatalogError string                           `json:"catalogError,omitempty"`
	Clients      map[protocol.ClientID]ClientView `json:"clients"`
}

func (s *Service) Bootstrap() (Desktop, error) {
	d := Desktop{Settings: s.Preferences(), Clients: map[protocol.ClientID]ClientView{}}
	d.DataPath = s.engine.Paths.Data
	d.Overrides = map[string]bool{}
	for _, name := range []string{"CODEX_HOME", "DSH_HOME", "CLAUDE_HOME", "API_SWITCH_DATA_DIR", "DSH_INSTALL_DIR"} {
		d.Overrides[name] = os.Getenv(name) != ""
	}
	var err error
	d.Pending, err = s.Startup()
	if err != nil {
		return d, tx.ErrRecovery
	}
	if d.Pending.Journal != nil || len(d.Pending.Orphans) > 0 {
		return d, nil
	}
	d.Catalog, err = s.Profiles()
	d.CatalogError = s.safeError(err)
	for _, c := range []protocol.ClientID{protocol.Codex, protocol.DSH, protocol.Claude} {
		view, err := s.Read(c)
		if err != nil {
			view.Paths = backup.Paths(s.engine.Paths, c)
		}
		list, e := s.Backups(c)
		if err == nil {
			err = e
		}
		d.Clients[c] = ClientView{view, s.safeError(err), list}
	}
	return d, nil
}

// No URL, provider, authentication mode or existing key supplied by the
// renderer may redirect a local credential. Reconstruct from the exact
// snapshot the user saw and release the lock before doing network I/O.
func (s *Service) current(c protocol.ClientID, expected []string, secret bool) (change adapters.Change, key string, err error) {
	err = locking.With(s.engine.Paths.Data, func(bool) error {
		data, hashes, e := s.engine.Read(c)
		if e != nil {
			return e
		}
		if !slices.Equal(hashes, expected) {
			return locking.ErrModified
		}
		state, e := parse(c, data)
		if e != nil {
			return e
		}
		if state.Conflict {
			return adapters.ErrConflict
		}
		id := state.Provider
		if c == protocol.Claude {
			id = "claude"
		}
		kind := protocol.ProtocolKind(state.Protocol)
		if c == protocol.Codex && kind == "" {
			kind = protocol.Responses
		}
		if id == "" || state.Base == "" || state.AuthMode == "" {
			return adapters.ErrConflict
		}
		change = adapters.Change{ID: id, SwitchActive: true, Binding: protocol.ClientCapability{
			Client: c, CanonicalBaseURL: state.Base, KeepRoot: true, ModelID: state.Model, AuthMode: state.AuthMode, Protocol: kind,
		}}
		if !secret {
			return nil
		}
		switch c {
		case protocol.Claude:
			key, e = claude.CurrentSecret(data[0], state.AuthMode)
		case protocol.Codex:
			key, e = codex.CurrentSecret(data[0])
		case protocol.DSH:
			key, e = dsh.CurrentSecret(data[1], data[0])
		}
		return e
	})
	return
}
func (s *Service) TestCurrent(ctx context.Context, c protocol.ClientID, expected []string) (probe.Report, error) {
	p, key, err := s.current(c, expected, true)
	if err != nil {
		return probe.Report{}, err
	}
	report, err := s.Diagnose(ctx, p.Binding, key)
	report.Models = nil
	return report, err
}
func (s *Service) EditCurrent(ctx context.Context, c protocol.ClientID, expected []string, model string, patch security.SecretPatch) (Result, error) {
	p, _, err := s.current(c, expected, false)
	if err != nil {
		return Result{}, err
	}
	switch patch.Action {
	case security.Unchanged:
		p.Binding.ModelID = model
	case security.Set:
		if model != "" {
			return Result{}, adapters.ErrConflict
		}
	default:
		return Result{}, adapters.ErrConflict
	}
	p.Secret = patch
	if err = CheckDraft(p); err != nil {
		return Result{}, err
	}
	return s.Apply(ctx, []Input{{p, expected}})[0], nil
}
func (s *Service) RestoreLatest(ctx context.Context, c protocol.ClientID, id string, expected []string, action string) error {
	list, err := s.Backups(c)
	if err != nil {
		return err
	}
	if len(list) == 0 || list[0].ID != id || len(list[0].Files) != len(expected) {
		return locking.ErrModified
	}
	for i, f := range list[0].Files {
		if f.Target != expected[i] {
			return locking.ErrModified
		}
	}
	switch action {
	case "rollback":
		_, err = s.Rollback(ctx, c, id, expected)
	case "disable":
		_, err = s.Disable(ctx, c, id, expected)
	case "resume":
		_, err = s.Resume(ctx, c, id, expected)
	default:
		return tx.ErrPlan
	}
	return err
}

func CheckDraft(p adapters.Change) error {
	if _, err := p.Validate(p.Binding.Client); err != nil {
		return err
	}
	if k := p.Secret.Value; k != "" {
		// Reject accidental credential pastes into visible or persisted fields.
		for _, v := range []string{p.ID, p.Name, p.Binding.CanonicalBaseURL, p.Binding.ModelID} {
			if v == k || len(k) >= 6 && strings.Contains(v, k) {
				return security.ErrMasked
			}
		}
		for _, m := range p.Binding.ExtraModels {
			if m.ID == k || len(k) >= 6 && strings.Contains(m.ID, k) {
				return security.ErrMasked
			}
		}
	}
	return nil
}
func (s *Service) CheckEndpoint(ctx context.Context, b protocol.ClientCapability, key string) (probe.Layer, error) {
	s.db.Secrets.Register(key)
	return s.network.Auth(ctx, b, key)
}

type Outcome struct {
	Results   []Result `json:"results"`
	SaveError string   `json:"saveError,omitempty"`
}

// Apply only the selected clients. Save successful bindings independently
// of the client transactions, so a stale catalog cannot hide a committed edit.
func (s *Service) ApplySimple(ctx context.Context, inputs []Input, revision string, manual bool) (Outcome, error) {
	if len(inputs) == 0 || len(inputs) > 3 {
		return Outcome{}, tx.ErrPlan
	}
	first := inputs[0].Change
	profile := store.Profile{ID: first.ID, Name: first.Name, Bindings: map[protocol.ClientID]protocol.ClientCapability{}}
	patches := map[protocol.ClientID]security.SecretPatch{}
	for _, in := range inputs {
		p := in.Change
		if p.ID != first.ID || p.Name != first.Name || p.Secret.Action != security.Set || !p.SwitchActive {
			return Outcome{}, tx.ErrPlan
		}
		if err := CheckDraft(p); err != nil {
			return Outcome{}, err
		}
	}
	out := Outcome{Results: s.Apply(ctx, inputs)}
	for i, r := range out.Results {
		if r.Error != "" {
			continue
		}
		if manual {
			out.Results[i].Binding.Verification = probe.Manual
		}
		profile.Bindings[r.Client] = r.Binding
		patches[r.Client] = inputs[i].Change.Secret
	}
	if len(patches) > 0 {
		// A retry may contain only the previously failed clients. Preserve
		// bindings already committed by the first attempt, including keys.
		catalog, err := s.Profiles()
		if err != nil {
			out.SaveError = s.safeError(err)
			return out, nil
		}
		for _, old := range catalog.Profiles {
			if old.ID != profile.ID {
				continue
			}
			profile.Tags = old.Tags
			for c, b := range old.Bindings {
				if _, exists := profile.Bindings[c]; !exists {
					profile.Bindings[c] = b
				}
			}
		}
		out.SaveError = s.safeError(s.SaveProfile(profile, patches, revision))
	}
	return out, nil
}
