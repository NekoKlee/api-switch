package service

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"context"
	"errors"
	"github.com/pelletier/go-toml/v2"
)

func (s *Service) ExportManifest() (string, error) { return s.db.Export() }
func (s *Service) ImportManifest(raw, revision string) error {
	return s.engine.Locked(func() error { return s.db.Import(raw, revision) })
}

type Selection struct {
	ID              string            `json:"id"`
	Client          protocol.ClientID `json:"client"`
	Revision        string            `json:"revision"`
	ConfirmProtocol bool              `json:"confirmProtocol"`
	CodexAuth       string            `json:"codexAuth"`
}

// Resolve the destination and its credential together in the backend. The
// renderer can select a saved binding but cannot supply a new destination.
func (s *Service) selected(q Selection) (adapters.Change, error) {
	p := adapters.Change{ID: q.ID, SwitchActive: true, ChangeProtocol: q.ConfirmProtocol}
	if q.Client == protocol.Codex && q.CodexAuth == "env" {
		catalog, err := s.Profiles()
		if err != nil {
			return p, err
		}
		if catalog.Revision != q.Revision {
			return p, locking.ErrModified
		}
		for _, row := range catalog.Profiles {
			if row.ID == q.ID {
				p.Binding = row.Bindings[q.Client]
			}
		}
		if p.Binding.Client != q.Client {
			return p, adapters.ErrConflict
		}
		data, _, err := s.engine.Read(q.Client)
		if err != nil {
			return p, err
		}
		var cfg struct {
			Providers map[string]map[string]any `toml:"model_providers"`
		}
		if toml.Unmarshal(data[0], &cfg) != nil {
			return p, adapters.ErrSyntax
		}
		provider := cfg.Providers[q.ID]
		ref, _ := provider["env_key"].(string)
		if ref == "" || provider["experimental_bearer_token"] != nil {
			return p, errors.New("ERR_ENV_REQUIRED")
		}
		p.Secret.Action = security.Unchanged
	} else {
		if q.CodexAuth != "" {
			if q.Client != protocol.Codex || q.CodexAuth != "replace" {
				return p, adapters.ErrConflict
			}
			p.ChangeAuth = true
			p.ReplaceEnvKey = true
		}
		b, key, err := s.db.Binding(q.ID, q.Client, q.Revision)
		if err != nil {
			return p, err
		}
		p.Binding = b
		p.Secret = security.SecretPatch{Action: security.Set, Value: key}
	}
	return p, CheckDraft(p)
}
func (s *Service) PreviewSelection(ctx context.Context, q Selection) (Preview, error) {
	p, err := s.selected(q)
	if err != nil {
		return Preview{}, err
	}
	return s.Preview(ctx, p)
}
func (s *Service) ApplySelection(ctx context.Context, q Selection, expected []string) (Result, error) {
	p, err := s.selected(q)
	if err != nil {
		return Result{}, err
	}
	return s.Apply(ctx, []Input{{p, expected}})[0], nil
}

func (s *Service) Diagnostics(ctx context.Context, c protocol.ClientID, expected []string) (probe.Report, error) {
	p, key, err := s.current(c, expected, true)
	if errors.Is(err, locking.ErrModified) {
		return probe.Report{}, err
	}
	if err != nil {
		var r probe.Report
		r.L4 = s.Local(ctx, c)
		r.L1.Status = probe.Unchecked
		r.L2.Status = probe.Unchecked
		r.L3.Status = probe.Unchecked
		if p.Binding.CanonicalBaseURL != "" {
			r.L1 = s.network.Reach(ctx, p.Binding)
		}
		return r, nil
	}
	r, err := s.Diagnose(ctx, p.Binding, key)
	// Never forward server-controlled redirect URLs or model lists to reports.
	r.Models = nil
	for _, l := range []*probe.Layer{&r.L1, &r.L2, &r.L3} {
		l.URL = ""
		if l.Status == "" {
			l.Status = probe.Unchecked
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		err = nil
	}
	return r, err
}
