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
	"reflect"
	"strings"

	"github.com/google/uuid"
)

type Pending struct {
	Journal *Journal `json:"journal"`
	Current []string `json:"current"`
	Orphans []string `json:"orphans"`
}

// Never trust target or temporary paths from a log. Reconstruct the allowlist
// from the current environment and require an identical backup manifest.
func (e Engine) inspect() (p Pending, err error) {
	b, err := fsx.Read(e.journalPath())
	if err != nil {
		return p, err
	}
	owned := map[string]bool{}
	if b != nil {
		var j Journal
		if json.Unmarshal(b, &j) != nil {
			return p, ErrRecovery
		}
		m, err := backup.Load(e.Paths, j.Snapshot.Client, j.Snapshot.ID)
		if err != nil || !reflect.DeepEqual(m, j.Snapshot) || len(j.Temps) != len(m.Files) {
			return p, ErrRecovery
		}
		for i, f := range m.Files {
			if j.Temps[i] != fsx.TempName(f.TargetPath, m.TxID) {
				return p, ErrRecovery
			}
			owned[j.Temps[i]] = true
		}
		if j.State == committed {
			if err = e.finish(j); err != nil {
				return p, err
			}
		} else {
			p.Journal = &j
			_, p.Current, err = e.Read(m.Client)
			if err != nil {
				return p, err
			}
		}
	}
	for _, path := range []string{e.Paths.Codex, e.Paths.Claude, e.Paths.Patch, e.Paths.Credentials, e.journalPath(), filepath.Join(e.Paths.Data, "profiles.json")} {
		if err = env.Check(path); err != nil {
			return p, err
		}
		dir := filepath.Dir(path)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return p, err
		}
		prefix := "." + filepath.Base(path) + ".apiswitch."
		for _, f := range entries {
			name := f.Name()
			if f.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".tmp") {
				continue
			}
			id := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".tmp")
			tmp := filepath.Join(dir, name)
			if len(id) == 36 && uuid.Validate(id) == nil && !owned[tmp] {
				p.Orphans = append(p.Orphans, tmp)
			}
		}
	}
	return p, nil
}
func (e Engine) Startup() (p Pending, err error) {
	err = locking.With(e.Paths.Data, func(bool) error {
		var loadErr error
		p, loadErr = e.inspect()
		return loadErr
	})
	return p, err
}

// Resolve requires the same transaction the user inspected. Keeping the live
// version is an explicit decision, never the default on startup.
func (e Engine) Resolve(txID string, keep bool) error {
	return locking.With(e.Paths.Data, func(bool) error {
		p, err := e.inspect()
		if err != nil {
			return err
		}
		if p.Journal != nil {
			if txID != p.Journal.Snapshot.TxID {
				return ErrRecovery
			}
			if keep {
				err = e.finish(*p.Journal)
			} else {
				err = e.rollback(p.Journal)
			}
			if err != nil {
				return err
			}
		} else if txID != "" {
			return ErrRecovery
		}
		return cleanTemps(Journal{Temps: p.Orphans})
	})
}
func (e Engine) rollback(j *Journal) (err error) {
	if err = e.record(j, rolling); err != nil {
		return errors.Join(ErrRollback, err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(ErrRollback, err, e.record(j, failed))
		}
	}()
	orig, err := backup.Originals(e.Paths, j.Snapshot)
	if err != nil {
		return err
	}
	var conflict error
	for i := len(orig) - 1; i >= 0; i-- {
		f := j.Snapshot.Files[i]
		now, readErr := fsx.Read(f.TargetPath)
		if readErr != nil {
			return readErr
		}
		if locking.Hash(now) == f.Orig {
			continue
		}
		// A third hash is an external edit. It must survive even failed recovery.
		if locking.Hash(now) != f.Target {
			conflict = locking.ErrModified
			continue
		}
		if orig[i] != nil {
			// A prior restore may have died during Write or Flush. Rebuild
			// only the exact UUID path already matched against this journal.
			if err = cleanTemps(Journal{Temps: []string{j.Temps[i]}}); err != nil {
				return err
			}
			if err = fsx.Stage(j.Temps[i], orig[i]); err != nil {
				return err
			}
		}
		f.Orig, f.Target = f.Target, f.Orig
		if err = replace(f, j.Temps[i]); err != nil {
			return err
		}
		e.step(fmt.Sprintf("RESTORED_%d", i))
	}
	if conflict != nil {
		return conflict
	}
	for _, f := range j.Snapshot.Files {
		if err = locking.Check(f.TargetPath, f.Orig); err != nil {
			return err
		}
	}
	return e.finish(*j)
}

func (e Engine) Backups(c protocol.ClientID) (list []backup.Meta, err error) {
	err = locking.With(e.Paths.Data, func(bool) error {
		var listErr error
		list, listErr = backup.List(e.Paths, c)
		return listErr
	})
	return list, err
}
