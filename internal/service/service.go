// Package service provides UI-independent operations. Wails can bind DTOs
// without receiving config bytes, credential plaintext or raw parser errors.
package service

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/adapters/claude"
	"github.com/NekoKlee/api-switch/internal/adapters/codex"
	"github.com/NekoKlee/api-switch/internal/adapters/dsh"
	"github.com/NekoKlee/api-switch/internal/backup"
	"github.com/NekoKlee/api-switch/internal/env"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/store"
	"github.com/NekoKlee/api-switch/internal/tx"
	"github.com/NekoKlee/api-switch/scripts"
	"context"
	"errors"
	"strings"
	"sync/atomic"
)

type Service struct {
	engine  tx.Engine
	db      store.Store
	network probe.Engine
	draft   atomic.Pointer[Draft]
}

func New(paths env.Paths) *Service {
	return &Service{engine: tx.Engine{Paths: paths}, db: store.Store{Paths: paths, Secrets: new(security.SecretRegistry)}}
}
func (s *Service) Startup() (tx.Pending, error)       { return s.engine.Startup() }
func (s *Service) Recover(id string, keep bool) error { return s.engine.Resolve(id, keep) }
func (s *Service) Profiles() (store.Catalog, error)   { return s.db.List() }
func (s *Service) SaveProfile(p store.Profile, patches map[protocol.ClientID]security.SecretPatch, revision string) error {
	return s.engine.Locked(func() error { return s.db.Save(p, patches, revision, false) })
}
func (s *Service) DeleteProfile(id, revision string) error {
	return s.engine.Locked(func() error { return s.db.Save(store.Profile{ID: id}, nil, revision, true) })
}

type Snapshot struct {
	State    adapters.State `json:"state"`
	Expected []string       `json:"expected"`
	Paths    []string       `json:"paths"`
}

func parse(c protocol.ClientID, data [][]byte) (adapters.State, error) {
	switch c {
	case protocol.DSH:
		return dsh.Read(data[1], data[0])
	case protocol.Claude:
		return claude.Read(data[0])
	case protocol.Codex:
		return codex.Read(data[0])
	}
	return adapters.State{}, tx.ErrPlan
}
func (s *Service) Read(c protocol.ClientID) (view Snapshot, err error) {
	err = locking.With(s.engine.Paths.Data, func(bool) error {
		data, hashes, err := s.engine.Read(c)
		if err != nil {
			return err
		}
		view.Expected = hashes
		state, err := parse(c, data)
		if err != nil {
			return err
		}
		if state.Base != "" {
			if _, err := protocol.Build(state.Base, protocol.Responses, true); err != nil {
				state.Base = "****"
			} else {
				state.Base = s.db.Secrets.Redact(state.Base)
			}
		}
		state.Protocol = s.db.Secrets.Redact(state.Protocol)
		state.Model = s.db.Secrets.Redact(state.Model)
		state.Provider = s.db.Secrets.Redact(state.Provider)
		view = Snapshot{state, hashes, backup.Paths(s.engine.Paths, c)}
		return nil
	})
	return view, err
}
func (s *Service) FetchModels(ctx context.Context, c protocol.ClientCapability, key string) (probe.Layer, []string, error) {
	s.db.Secrets.Register(key)
	return s.network.FetchModels(ctx, c, key)
}
func (s *Service) validate(ctx context.Context, c protocol.ClientID, data [][]byte) error {
	if _, err := parse(c, data); err != nil {
		return err
	}
	if c == protocol.DSH && data[1] != nil {
		return scripts.VerifyPairAt(ctx, s.engine.Paths.Data, data[1], data[0], s.Preferences().DSHInstall)
	}
	return nil
}

func (s *Service) Local(ctx context.Context, c protocol.ClientID) probe.Layer {
	result := probe.Layer{Status: "syntax_error", Private: true}
	err := locking.With(s.engine.Paths.Data, func(bool) error {
		data, _, err := s.engine.Read(c)
		if err != nil {
			return err
		}
		for i, path := range backup.Paths(s.engine.Paths, c) {
			if data[i] == nil {
				result.Status = probe.Missing
				result.Private = false
				return nil
			}
			if fsx.VerifyPrivate(path) != nil {
				result.Private = false
			}
		}
		if c == protocol.DSH {
			if present, parseErr := dsh.HasPlugin(data[1]); parseErr == nil && !present {
				if _, err = dsh.Read(data[1], data[0]); err == nil {
					result.Status = "not_configured"
				}
				return nil
			}
		}
		err = s.validate(ctx, c, data)
		switch {
		case err == nil:
			result.Status = probe.Passed
		case errors.Is(err, dsh.ErrDisabled):
			result.Status = "plugin_disabled"
		case errors.Is(err, dsh.ErrIdentity):
			result.Status = "plugin_conflict"
		case errors.Is(err, scripts.ErrUnavailable):
			result.Status = "schema_unavailable"
		case errors.Is(err, scripts.ErrInvalid):
			result.Status = "schema_invalid"
		}
		return nil
	})
	if err != nil {
		result.Status = "read_failed"
	}
	return result
}
func (s *Service) Diagnose(ctx context.Context, c protocol.ClientCapability, key string) (probe.Report, error) {
	s.db.Secrets.Register(key)
	return s.network.Diagnose(ctx, c, key, func() probe.Layer { return s.Local(ctx, c.Client) })
}

func (s *Service) Backups(c protocol.ClientID) ([]backup.Meta, error) { return s.engine.Backups(c) }
func (s *Service) Diff(c protocol.ClientID, id string) (diff []string, err error) {
	err = locking.With(s.engine.Paths.Data, func(bool) error {
		m, err := backup.Load(s.engine.Paths, c, id)
		if err != nil {
			return err
		}
		orig, err := backup.Originals(s.engine.Paths, m)
		if err != nil {
			return err
		}
		now, _, err := s.engine.Read(c)
		if err != nil {
			return err
		}
		for i, b := range orig {
			diff = append(diff, backup.Diff(b, now[i], s.db.Secrets))
		}
		return nil
	})
	return diff, err
}

func (s *Service) writer() tx.Engine { e := s.engine; e.Keep = s.Preferences().BackupKeep; return e }

func (s *Service) restore(ctx context.Context, c protocol.ClientID, id, reason string, expected []string) (backup.Meta, error) {
	return s.writer().Apply(tx.Request{Client: c, Reason: reason, Expected: expected, Plan: func(before [][]byte) ([][]byte, error) {
		m, err := backup.Load(s.engine.Paths, c, id)
		if err != nil {
			return nil, err
		}
		if reason != "rollback" {
			if (reason == "resume") != (m.Reason == "disable") {
				return nil, adapters.ErrConflict
			}
			for i, b := range before {
				if locking.Hash(b) != m.Files[i].Target {
					return nil, locking.ErrModified
				}
			}
		}
		orig, err := backup.Originals(s.engine.Paths, m)
		if err != nil {
			return nil, err
		}
		if c == protocol.DSH {
			present, err := dsh.HasPlugin(orig[1])
			if err != nil {
				return nil, err
			}
			if !present {
				_, err = parse(c, orig)
				return orig, err
			}
		}
		if err = s.validate(ctx, c, orig); err != nil {
			return nil, err
		}
		return orig, nil
	}})
}
func (s *Service) Rollback(ctx context.Context, c protocol.ClientID, id string, expected []string) (backup.Meta, error) {
	return s.restore(ctx, c, id, "rollback", expected)
}

// Disable restores the exact pre-activation snapshot. Resume reverses that
// transaction. Neither operation discards later edits made by another app.
func (s *Service) Disable(ctx context.Context, c protocol.ClientID, id string, expected []string) (backup.Meta, error) {
	return s.restore(ctx, c, id, "disable", expected)
}
func (s *Service) Resume(ctx context.Context, c protocol.ClientID, id string, expected []string) (backup.Meta, error) {
	return s.restore(ctx, c, id, "resume", expected)
}

func (s *Service) safeError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, tx.ErrRollback) {
		return tx.ErrRollback.Error()
	}
	if errors.Is(err, tx.ErrRecovery) {
		return tx.ErrRecovery.Error()
	}
	reason := err.Error()
	if !strings.HasPrefix(reason, "ERR_") {
		return "ERR_OPERATION_FAILED"
	}
	return s.db.Secrets.Redact(strings.SplitN(reason, "\n", 2)[0])
}
