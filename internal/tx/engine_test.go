package tx

import (
	"github.com/NekoKlee/api-switch/internal/backup"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func fixture(t *testing.T) (Engine, Request) {
	p := testkit.Sandbox(t)
	e := Engine{Paths: p}
	testkit.Must(t, fsx.Write(p.Credentials, []byte("original")))
	testkit.Must(t, fsx.Write(p.Patch, []byte{}))
	_, expected, err := e.Read(protocol.DSH)
	testkit.Must(t, err)
	return e, Request{Client: protocol.DSH, Expected: expected, Reason: "test", Plan: func([][]byte) ([][]byte, error) { return [][]byte{[]byte("changed"), []byte("new")}, nil }}
}

func interrupt(t *testing.T, e Engine, r Request, at string) {
	t.Helper()
	e.boundary = func(step string) {
		if step == at {
			panic(at)
		}
	}
	defer func() {
		if recover() != at {
			t.Fatal("boundary not reached", at)
		}
	}()
	_, err := e.Apply(r)
	if err != nil {
		t.Error(err)
	}
}
func TestWALCrashBoundaries(t *testing.T) {
	for _, at := range []string{"STAGED_0", "STAGED_1", prepared, committing, "REPLACED_0", "REPLACED_1", "VERIFIED_0", "VERIFIED_1", committed, rolling, "RESTORED_1", "RESTORED_0"} {
		t.Run(at, func(t *testing.T) {
			e, r := fixture(t)
			if at == rolling || at == "RESTORED_1" || at == "RESTORED_0" {
				interrupt(t, e, r, "REPLACED_1")
				pending, err := e.Startup()
				testkit.Must(t, err)
				func() {
					defer func() {
						if recover() != at {
							t.Fatal("missing rollback crash")
						}
					}()
					crash := e
					crash.boundary = func(step string) {
						if step == at {
							panic(step)
						}
					}
					crash.Resolve(pending.Journal.Snapshot.TxID, false)
				}()
			} else {
				interrupt(t, e, r, at)
			}
			restarted := Engine{Paths: e.Paths}
			pending, err := restarted.Startup()
			testkit.Must(t, err)
			if at != committed {
				if _, err = e.Apply(r); !errors.Is(err, ErrRecovery) {
					t.Fatal("missing write gate", err)
				}
				id := ""
				if pending.Journal != nil {
					id = pending.Journal.Snapshot.TxID
				}
				testkit.Must(t, restarted.Resolve(id, false))
				for i, path := range backup.Paths(e.Paths, protocol.DSH) {
					testkit.Must(t, locking.Check(path, r.Expected[i]))
				}
			} else {
				testkit.Must(t, locking.Check(e.Paths.Patch, locking.Hash([]byte("new"))))
			}
			pending, err = e.Startup()
			if err != nil || pending.Journal != nil || len(pending.Orphans) > 0 {
				t.Fatal("dirty restart")
			}
		})
	}
}
func TestExternalHashAndRollbackFailure(t *testing.T) {
	e, r := fixture(t)
	r.Expected[0] = "stale"
	if _, err := e.Apply(r); !errors.Is(err, locking.ErrModified) {
		t.Fatal(err)
	}
	_, r.Expected, _ = e.Read(protocol.DSH)
	interrupt(t, e, r, "REPLACED_0")
	p, err := e.Startup()
	testkit.Must(t, err)
	testkit.Must(t, fsx.Write(e.Paths.Credentials, []byte("external")))
	if err = e.Resolve(p.Journal.Snapshot.TxID, false); !errors.Is(err, ErrRollback) {
		t.Fatal(err)
	}
	p, err = e.Startup()
	testkit.Must(t, err)
	if p.Journal.State != failed {
		t.Fatal("failed not recorded")
	}
	testkit.Must(t, e.Resolve(p.Journal.Snapshot.TxID, true))
	testkit.Must(t, locking.Check(e.Paths.Credentials, locking.Hash([]byte("external"))))
}
func TestConcurrentTransactionsAndFIFO(t *testing.T) {
	e, r := fixture(t)
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			for {
				_, hashes, err := e.Read(protocol.DSH)
				if err != nil {
					t.Error(err)
					return
				}
				req := r
				req.Expected = hashes
				_, err = e.Apply(req)
				if errors.Is(err, locking.ErrModified) {
					continue
				}
				if err != nil {
					t.Error(err)
				}
				return
			}
		})
	}
	wg.Wait()
	list, err := e.Backups(protocol.DSH)
	testkit.Must(t, err)
	if len(list) != 20 {
		t.Fatal(len(list))
	}
	for _, m := range list {
		testkit.Must(t, fsx.VerifyPrivate(filepath.Join(e.Paths.Data, "backups", "dsh", m.ID)))
		if _, err = backup.Originals(e.Paths, m); err != nil {
			t.Fatal(err)
		}
	}
}
func TestOriginallyAbsentAndCorruptBackup(t *testing.T) {
	e, r := fixture(t)
	testkit.Must(t, os.Remove(e.Paths.Patch))
	_, r.Expected, _ = e.Read(protocol.DSH)
	interrupt(t, e, r, "REPLACED_1")
	p, err := e.Startup()
	testkit.Must(t, err)
	testkit.Must(t, e.Resolve(p.Journal.Snapshot.TxID, false))
	testkit.Must(t, locking.Check(e.Paths.Patch, "absent"))
	interrupt(t, e, r, "REPLACED_0")
	p, err = e.Startup()
	testkit.Must(t, err)
	m := p.Journal.Snapshot
	testkit.Must(t, fsx.Write(filepath.Join(e.Paths.Data, "backups", "dsh", m.ID, "0.orig"), []byte("modified")))
	if !errors.Is(e.Resolve(m.TxID, false), ErrRollback) {
		t.Fatal("damaged original accepted")
	}
}

func TestCommittedMaintenanceWarning(t *testing.T) {
	e, r := fixture(t)
	// A damaged older manifest makes pruning fail after the new durable commit.
	older := filepath.Join(e.Paths.Data, "backups", "dsh", "20000101-000000.000_000001_00000000", "meta.json")
	testkit.Must(t, fsx.Write(older, []byte("invalid")))
	m, err := e.Apply(r)
	testkit.Must(t, err)
	if m.Warning != "COMMITTED_PRUNE_PENDING" {
		t.Fatal("maintenance failure not distinguished")
	}
	testkit.Must(t, locking.Check(e.Paths.Patch, locking.Hash([]byte("new"))))
}

func TestPartialRollbackTempRebuilt(t *testing.T) {
	e, r := fixture(t)
	interrupt(t, e, r, "REPLACED_0")
	pending, err := e.Startup()
	testkit.Must(t, err)
	j := pending.Journal
	testkit.Must(t, e.record(j, rolling))
	testkit.Must(t, fsx.Stage(j.Temps[0], []byte("part")))
	restart := Engine{Paths: e.Paths}
	testkit.Must(t, restart.Resolve(j.Snapshot.TxID, false))
	testkit.Must(t, locking.Check(e.Paths.Credentials, r.Expected[0]))
}
