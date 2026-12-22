package service

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/adapters/claude"
	"github.com/NekoKlee/api-switch/internal/adapters/codex"
	"github.com/NekoKlee/api-switch/internal/adapters/dsh"
	"github.com/NekoKlee/api-switch/internal/backup"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/tx"
	"context"
	"errors"
	"sync"
)

type Input struct {
	Change   adapters.Change `json:"change"`
	Expected []string        `json:"expected"`
}
type Result struct {
	Warning  string                    `json:"warning,omitempty"`
	Client   protocol.ClientID         `json:"client"`
	Binding  protocol.ClientCapability `json:"binding"`
	BackupID string                    `json:"backupId"`
	Effect   string                    `json:"effect"`
	Error    string                    `json:"error"`
	Auth     probe.Layer               `json:"auth"`
	Models   probe.Layer               `json:"models"`
}
type Preview struct {
	Binding  protocol.ClientCapability `json:"binding"`
	Expected []string                  `json:"expected"`
	Diff     []string                  `json:"diff"`
}

func patch(before [][]byte, p adapters.Change) ([][]byte, error) {
	switch p.Binding.Client {
	case protocol.Codex:
		b, err := codex.Patch(before[0], p)
		return [][]byte{b}, err
	case protocol.Claude:
		b, err := claude.Patch(before[0], p)
		return [][]byte{b}, err
	case protocol.DSH:
		patch, auth, err := dsh.Patch(before[1], before[0], p)
		return [][]byte{auth, patch}, err
	}
	return nil, tx.ErrPlan
}

// A snapshot that cannot itself be restored must never be replaced by
// an apparently healthy payload. Empty patches have no plugin to validate.
func (s *Service) plan(ctx context.Context, before [][]byte, p adapters.Change) ([][]byte, error) {
	c := p.Binding.Client
	if c == protocol.DSH {
		present, err := dsh.HasPlugin(before[1])
		if err != nil {
			return nil, err
		}
		if present {
			if err = s.validate(ctx, c, before); err != nil {
				return nil, err
			}
		}
	}
	after, err := patch(before, p)
	if err != nil {
		return nil, err
	}
	return after, s.validate(ctx, c, after)
}

func (s *Service) Preview(ctx context.Context, p adapters.Change) (view Preview, err error) {
	err = s.engine.Locked(func() error {
		c := p.Binding.Client
		binding, err := p.Binding.ForWrite()
		if err != nil {
			return err
		}
		before, expected, err := s.engine.Read(c)
		if err != nil {
			return err
		}
		after, err := s.plan(ctx, before, p)
		if err != nil {
			return err
		}
		s.db.Secrets.Register(p.Secret.Value)
		view.Binding = binding
		view.Expected = expected
		for i, b := range before {
			view.Diff = append(view.Diff, backup.Diff(b, after[i], s.db.Secrets))
		}
		return nil
	})
	return view, err
}

var ErrUnverified = errors.New("ERR_AUTH_UNVERIFIED")
var ErrAuth = errors.New("ERR_AUTH_OR_PROTOCOL")

func (s *Service) preflight(ctx context.Context, in Input) (r Result, err error) {
	c := in.Change.Binding.Client
	r.Client = c
	p, err := in.Change.Validate(c)
	if err != nil {
		return r, err
	}
	r.Binding = p.Binding
	r.Auth.Status = probe.Unchecked
	r.Models.Status = probe.Unchecked
	if p.Secret.Action == security.Clear {
		return r, nil
	}
	key := p.Secret.Value
	if p.Secret.Action == security.Unchanged {
		if c != protocol.Claude {
			return r, nil
		}
		before, hashes, err := s.engine.Read(c)
		if err != nil {
			return r, err
		}
		if len(in.Expected) != 1 || hashes[0] != in.Expected[0] {
			return r, locking.ErrModified
		}
		state, err := claude.Read(before[0])
		if err != nil || state.Base != p.Binding.CanonicalBaseURL {
			return r, adapters.ErrConflict
		}
		key, err = claude.CurrentSecret(before[0], p.Binding.AuthMode)
		if err != nil {
			return r, err
		}
	}
	s.db.Secrets.Register(key)
	r.Auth, err = s.network.Auth(ctx, p.Binding, key)
	if err != nil {
		return r, err
	}
	if r.Auth.Status == probe.AuthFailed || r.Auth.Status == probe.NotFound {
		return r, ErrAuth
	}
	if c == protocol.Claude && r.Auth.Status != probe.Passed {
		return r, ErrUnverified
	}
	r.Models, _, err = s.network.FetchModels(ctx, p.Binding, key)
	if r.Models.Status == probe.AuthFailed && r.Auth.Status != probe.Passed {
		return r, ErrAuth
	}
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	if r.Auth.Status == probe.Passed && r.Models.Status == probe.Hit {
		r.Binding.Verification = "verified"
	}
	return r, nil
}

// Perform network probes separately for each selected client. Recheck all
// expected hashes and rebuild each payload inside its own serialized commit.
func (s *Service) Apply(ctx context.Context, inputs []Input) []Result {
	results := make([]Result, len(inputs))
	var wg sync.WaitGroup
	seen := map[protocol.ClientID]bool{}
	for i, in := range inputs {
		c := in.Change.Binding.Client
		if seen[c] {
			results[i] = Result{Client: c, Error: "ERR_DUPLICATE_CLIENT"}
			continue
		}
		seen[c] = true
		wg.Go(func() {
			r, err := s.preflight(ctx, in)
			r.Error = s.safeError(err)
			results[i] = r
		})
	}
	wg.Wait()
	for i, in := range inputs {
		r := &results[i]
		if r.Error != "" {
			continue
		}
		m, err := s.writer().Apply(tx.Request{Client: r.Client, Reason: "apply", Profile: in.Change.ID, Expected: in.Expected, Plan: func(before [][]byte) ([][]byte, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return s.plan(ctx, before, in.Change)
		}})
		if err != nil {
			r.Error = s.safeError(err)
			if errors.Is(err, tx.ErrRollback) {
				r.BackupID = m.ID
			}
			continue
		}
		r.BackupID = m.ID
		r.Warning = m.Warning
		switch r.Client {
		case protocol.Claude:
			r.Effect = "new_session"
		case protocol.DSH:
			r.Effect = "reopen_dsh"
		case protocol.Codex:
			r.Effect = "restart_client"
		}
		if in.Change.Secret.Action == security.Clear {
			r.Effect = "credential_cleared"
			if r.Client == protocol.DSH {
				r.Effect = "local_credential_cleared"
				r.Warning = "ENVIRONMENT_REFERENCE_RETAINED"
			}
		}
		if !in.Change.SwitchActive {
			r.Effect = "saved"
		}
	}
	return results
}

func (s *Service) Switch(ctx context.Context, id string, c protocol.ClientID, revision string, expected []string) (Result, error) {
	b, key, err := s.db.Binding(id, c, revision)
	if err != nil {
		return Result{}, err
	}
	change := adapters.Change{ID: id, Binding: b, SwitchActive: true, Secret: security.SecretPatch{Action: security.Set, Value: key}}
	return s.Apply(ctx, []Input{{change, expected}})[0], nil
}
