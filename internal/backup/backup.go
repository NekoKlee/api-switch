// Package backup owns immutable preimages. Callers serialize operations under
// the same lock as the transaction that creates or consumes the snapshot.
package backup

import (
	"github.com/NekoKlee/api-switch/internal/env"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

type File struct {
	TargetPath string `json:"targetPath"`
	Orig       string `json:"origSha256"`
	Target     string `json:"targetSha256"`
}
type Meta struct {
	Warning   string            `json:"warning,omitempty"`
	ID        string            `json:"id"`
	TxID      string            `json:"txId"`
	Client    protocol.ClientID `json:"client"`
	Reason    string            `json:"reason"`
	CreatedAt string            `json:"createdAt"`
	Profile   string            `json:"appliedProfileId"`
	Files     []File            `json:"files"`
}

var ErrCorrupt = errors.New("ERR_SNAPSHOT_CORRUPT")
var seq atomic.Uint64
var idFormat = regexp.MustCompile(`^\d{8}-\d{6}\.\d{3}_\d{6,}_[0-9a-f]{8}$`)

func Paths(p env.Paths, c protocol.ClientID) []string {
	switch c {
	case protocol.DSH:
		return []string{p.Credentials, p.Patch}
	case protocol.Codex:
		return []string{p.Codex}
	case protocol.Claude:
		return []string{p.Claude}
	}
	return nil
}
func directory(p env.Paths, c protocol.ClientID, id string) (string, error) {
	if Paths(p, c) == nil || id != "" && !idFormat.MatchString(id) {
		return "", ErrCorrupt
	}
	dir := filepath.Join(p.Data, "backups", string(c), id)
	return dir, env.Check(dir)
}
func original(dir string, i int) string { return filepath.Join(dir, fmt.Sprintf("%d.orig", i)) }
func Create(p env.Paths, c protocol.ClientID, reason, profile string, before, after [][]byte) (Meta, error) {
	now := time.Now().UTC()
	m := Meta{TxID: uuid.NewString(), CreatedAt: now.Format(time.RFC3339Nano), Client: c, Reason: reason, Profile: profile}
	m.ID = fmt.Sprintf("%s_%06d_%s", now.Format("20060102-150405.000"), seq.Add(1), m.TxID[:8])
	dir, err := directory(p, c, m.ID)
	if err != nil {
		return m, err
	}
	if err = fsx.PrivateDir(filepath.Dir(dir)); err != nil {
		return m, err
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		return m, err
	}
	if err = fsx.PrivateDir(dir); err != nil {
		return m, err
	}
	for i, path := range Paths(p, c) {
		f := File{path, locking.Hash(before[i]), locking.Hash(after[i])}
		if before[i] != nil {
			name := original(dir, i)
			if err = fsx.Write(name, before[i]); err != nil {
				return m, err
			}
			if err = locking.Check(name, f.Orig); err != nil {
				return m, err
			}
		}
		m.Files = append(m.Files, f)
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return m, err
	}
	return m, fsx.Write(filepath.Join(dir, "meta.json"), b)
}
func Load(p env.Paths, c protocol.ClientID, id string) (Meta, error) {
	var m Meta
	dir, err := directory(p, c, id)
	if err != nil || id == "" {
		return m, ErrCorrupt
	}
	b, err := fsx.Read(filepath.Join(dir, "meta.json"))
	if err != nil {
		return m, err
	}
	paths := Paths(p, c)
	if json.Unmarshal(b, &m) != nil || m.ID != id || m.Client != c || len(m.Files) != len(paths) || uuid.Validate(m.TxID) != nil {
		return m, ErrCorrupt
	}
	for i, path := range paths {
		if m.Files[i].TargetPath != path {
			return m, ErrCorrupt
		}
	}
	return m, nil
}
func Originals(p env.Paths, m Meta) ([][]byte, error) {
	dir, err := directory(p, m.Client, m.ID)
	if err != nil {
		return nil, err
	}
	var data [][]byte
	for i, f := range m.Files {
		b, err := fsx.Read(original(dir, i))
		if err != nil {
			return nil, err
		}
		if locking.Hash(b) != f.Orig {
			return nil, ErrCorrupt
		}
		data = append(data, b)
	}
	return data, nil
}
func List(p env.Paths, c protocol.ClientID) ([]Meta, error) {
	dir, err := directory(p, c, "")
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []Meta{}, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Meta
	for _, e := range entries {
		if !e.IsDir() || !idFormat.MatchString(e.Name()) {
			continue
		}
		// A crash while creating a snapshot can leave an unpublished directory.
		path := filepath.Join(dir, e.Name(), "meta.json")
		if err := env.Check(path); err != nil {
			return nil, err
		}
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		}
		m, err := Load(p, c, e.Name())
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID > list[j].ID })
	return list, nil
}
func Prune(p env.Paths, c protocol.ClientID, keep int) error {
	list, err := List(p, c)
	if err != nil {
		return err
	}
	if keep <= 0 {
		keep = 20
	}
	for i := keep; i < len(list); i++ {
		m := list[i]
		dir, err := directory(p, c, m.ID)
		if err != nil {
			return err
		}
		// Remove only objects belonging to this snapshot.
		for _, f := range []string{"meta.json", "0.orig", "1.orig"} {
			path := filepath.Join(dir, f)
			if err = env.Check(path); err != nil {
				return err
			}
			if err = os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if err = os.Remove(dir); err != nil {
			return err
		}
	}
	return nil
}
