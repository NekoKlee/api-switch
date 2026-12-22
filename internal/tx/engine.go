// Package tx serializes read/plan/validate/backup/replace/readback. Nil file
// contents denote absence, distinct from a zero-byte file.
package tx

import (
	"github.com/NekoKlee/api-switch/internal/backup"
	"github.com/NekoKlee/api-switch/internal/env"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type Engine struct {
	Paths    env.Paths
	Keep     int
	boundary func(string)
}
type Journal struct {
	State    string      `json:"state"`
	Snapshot backup.Meta `json:"snapshot"`
	Temps    []string    `json:"temps"`
}
type Plan func(before [][]byte) ([][]byte, error)
type Request struct {
	Client          protocol.ClientID
	Reason, Profile string
	Expected        []string
	Plan            Plan
}

const (
	prepared   = "PREPARED"
	committing = "COMMITTING"
	committed  = "COMMITTED"
	rolling    = "ROLLING_BACK"
	failed     = "ROLLBACK_FAILED"
)

var ErrRecovery = errors.New("ERR_RECOVERY_REQUIRED")
var ErrRollback = errors.New("ERR_ROLLBACK_FAILED")
var ErrPlan = errors.New("ERR_INVALID_PLAN")

func (e Engine) journalPath() string { return filepath.Join(e.Paths.Data, "tx", "tx.json") }
func (e Engine) step(point string) {
	if e.boundary != nil {
		e.boundary(point)
	}
}
func (e Engine) record(j *Journal, state string) error {
	j.State = state
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	if err = fsx.Write(e.journalPath(), b); err != nil {
		return err
	}
	e.step(state)
	return nil
}
func (e Engine) Read(c protocol.ClientID) ([][]byte, []string, error) {
	paths := backup.Paths(e.Paths, c)
	if len(paths) == 0 {
		return nil, nil, ErrPlan
	}
	var data [][]byte
	var hashes []string
	for _, path := range paths {
		b, err := fsx.Read(path)
		if err != nil {
			return nil, nil, err
		}
		data = append(data, b)
		hashes = append(hashes, locking.Hash(b))
	}
	return data, hashes, nil
}
func (e Engine) Locked(fn func() error) error {
	return locking.With(e.Paths.Data, func(bool) error {
		pending, err := e.inspect()
		if err != nil {
			return err
		}
		if pending.Journal != nil || len(pending.Orphans) > 0 {
			return ErrRecovery
		}
		return fn()
	})
}
func (e Engine) Apply(req Request) (m backup.Meta, err error) {
	err = e.Locked(func() error {
		before, hashes, err := e.Read(req.Client)
		if err != nil {
			return err
		}
		if len(req.Expected) != len(hashes) {
			return locking.ErrModified
		}
		for i, h := range hashes {
			if h != req.Expected[i] {
				return locking.ErrModified
			}
		}
		// Never expose the byte slices used for backup to a planner.
		data := make([][]byte, len(before))
		for i, b := range before {
			if b != nil {
				data[i] = append([]byte{}, b...)
			}
		}
		after, err := req.Plan(data)
		if err != nil {
			return err
		}
		if len(after) != len(before) {
			return ErrPlan
		}
		for i, path := range backup.Paths(e.Paths, req.Client) {
			if err = locking.Check(path, hashes[i]); err != nil {
				return err
			}
		}
		if err = fsx.PrivateDir(filepath.Dir(e.journalPath())); err != nil {
			return err
		}
		m, err = backup.Create(e.Paths, req.Client, req.Reason, req.Profile, before, after)
		if err != nil {
			return err
		}
		j := Journal{Snapshot: m}
		for i, file := range m.Files {
			tmp := fsx.TempName(file.TargetPath, m.TxID)
			if after[i] != nil {
				if err = fsx.Stage(tmp, after[i]); err != nil {
					cleanTemps(j)
					return err
				}
			}
			j.Temps = append(j.Temps, tmp)
			e.step(fmt.Sprintf("STAGED_%d", i))
		}
		if err = e.record(&j, prepared); err != nil {
			cleanTemps(j)
			return err
		}
		if err = e.commit(&j); err != nil {
			if recovery := e.rollback(&j); recovery != nil {
				return errors.Join(err, recovery)
			}
			return err
		}
		// A durable COMMITTED record is authoritative. Maintenance errors
		// must not induce a second configuration write.
		if err = e.finish(j); err != nil {
			m.Warning = "COMMITTED_CLEANUP_PENDING"
		} else if err = backup.Prune(e.Paths, req.Client, e.Keep); err != nil {
			m.Warning = "COMMITTED_PRUNE_PENDING"
		}
		return nil
	})
	return m, err
}

func replace(file backup.File, tmp string) error {
	guard := func() error { return locking.Check(file.TargetPath, file.Orig) }
	if file.Target == "absent" {
		if err := guard(); err != nil {
			return err
		}
		if file.Orig == "absent" {
			return nil
		}
		return os.Remove(file.TargetPath)
	}
	if err := locking.Check(tmp, file.Target); err != nil {
		return err
	}
	return fsx.Replace(tmp, file.TargetPath, guard)
}
func (e Engine) commit(j *Journal) error {
	if err := e.record(j, committing); err != nil {
		return err
	}
	for i, file := range j.Snapshot.Files {
		if err := replace(file, j.Temps[i]); err != nil {
			return err
		}
		e.step(fmt.Sprintf("REPLACED_%d", i))
	}
	for i, f := range j.Snapshot.Files {
		if err := locking.Check(f.TargetPath, f.Target); err != nil {
			return err
		}
		e.step(fmt.Sprintf("VERIFIED_%d", i))
	}
	return e.record(j, committed)
}

func cleanTemps(j Journal) error {
	for _, tmp := range j.Temps {
		if err := env.Check(tmp); err != nil {
			return err
		}
		if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
func (e Engine) finish(j Journal) error {
	if err := cleanTemps(j); err != nil {
		return err
	}
	path := e.journalPath()
	if err := env.Check(path); err != nil {
		return err
	}
	return os.Remove(path)
}
