// Package store persists independent bindings and per-client DPAPI ciphertexts.
// Callers hold the global write lock. Profile is the only public read DTO.
package store

import (
	"github.com/NekoKlee/api-switch/internal/env"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
)

type Profile struct {
	Tags     []string                                        `json:"tags,omitempty"`
	ID       string                                          `json:"id"`
	Name     string                                          `json:"name"`
	Bindings map[protocol.ClientID]protocol.ClientCapability `json:"bindings"`
	Masks    map[protocol.ClientID]string                    `json:"masks,omitempty"`
}
type record struct {
	Profile Profile                      `json:"profile"`
	Keys    map[protocol.ClientID]string `json:"keys"`
}
type Catalog struct {
	Profiles []Profile `json:"profiles"`
	Revision string    `json:"revision"`
}
type Store struct {
	Paths   env.Paths
	Secrets *security.SecretRegistry
}

var ErrProfile = errors.New("ERR_PROFILE")

func (s Store) file() string { return filepath.Join(s.Paths.Data, "profiles.json") }
func (s Store) load() ([]record, string, error) {
	data, err := fsx.Read(s.file())
	if err != nil {
		return nil, "", err
	}
	var list []record
	if data != nil && json.Unmarshal(data, &list) != nil {
		return nil, "", ErrProfile
	}
	return list, locking.Hash(data), nil
}
func (s Store) List() (Catalog, error) {
	records, revision, err := s.load()
	if err != nil {
		return Catalog{}, err
	}
	result := Catalog{Revision: revision}
	for _, r := range records {
		p := r.Profile
		p.Masks = map[protocol.ClientID]string{}
		for client, cipher := range r.Keys {
			v, err := security.Unprotect(cipher)
			if err != nil {
				return Catalog{}, err
			}
			s.Secrets.Register(v)
			p.Masks[client] = security.Mask(v)
		}
		result.Profiles = append(result.Profiles, p)
	}
	return result, nil
}
func (s Store) Binding(id string, c protocol.ClientID, revision string) (protocol.ClientCapability, string, error) {
	rows, actual, err := s.load()
	if err != nil {
		return protocol.ClientCapability{}, "", err
	}
	if revision != actual {
		return protocol.ClientCapability{}, "", locking.ErrModified
	}
	for _, r := range rows {
		if r.Profile.ID == id && r.Keys[c] != "" {
			key, err := security.Unprotect(r.Keys[c])
			if err != nil {
				return protocol.ClientCapability{}, "", err
			}
			s.Secrets.Register(key)
			b, err := r.Profile.Bindings[c].ForWrite()
			if b.Client != c {
				return b, "", ErrProfile
			}
			return b, key, err
		}
	}
	return protocol.ClientCapability{}, "", ErrProfile
}

func (s Store) Save(p Profile, patches map[protocol.ClientID]security.SecretPatch, revision string, remove bool) error {
	if strings.TrimSpace(p.ID) == "" {
		return ErrProfile
	}
	list, actual, err := s.load()
	if err != nil {
		return err
	}
	if actual != revision {
		return locking.ErrModified
	}
	if !remove {
		if err := s.validateProfile(&p, patches, list); err != nil {
			return err
		}
	}
	row := record{Profile: p, Keys: map[protocol.ClientID]string{}}
	row.Profile.Masks = nil
	row.Profile.Bindings = make(map[protocol.ClientID]protocol.ClientCapability, len(p.Bindings))
	for i, r := range list {
		if r.Profile.ID == p.ID {
			for c, cipher := range r.Keys {
				if _, ok := p.Bindings[c]; ok {
					action := patches[c].Action
					if !remove && (action == "" || action == security.Unchanged) && !protocol.SameOrigin(r.Profile.Bindings[c].CanonicalBaseURL, p.Bindings[c].CanonicalBaseURL) {
						return protocol.ErrCredentialOrigin
					}
					row.Keys[c] = cipher
				}
			}
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if !remove {
		if len(p.Bindings) == 0 {
			return ErrProfile
		}
		for c, b := range p.Bindings {
			if b.Client != c {
				return ErrProfile
			}
			normalized, err := b.ForWrite()
			if err != nil {
				return err
			}
			row.Profile.Bindings[c] = normalized
		}
		for c, patch := range patches {
			if _, ok := p.Bindings[c]; !ok {
				return ErrProfile
			}
			if err := patch.Validate(); err != nil {
				return err
			}
			switch patch.Action {
			case security.Set:
				s.Secrets.Register(patch.Value)
				row.Keys[c], err = security.Protect(patch.Value)
				if err != nil {
					return err
				}
			case security.Clear:
				delete(row.Keys, c)
			}
		}
		list = append(list, row)
	}
	return s.commit(list, revision)
}
func (s Store) commit(list []record, revision string) error {
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return ErrProfile
	}
	if err = fsx.PrivateDir(s.Paths.Data); err != nil {
		return err
	}
	if err = locking.Check(s.file(), revision); err != nil {
		return err
	}
	return fsx.WriteChecked(s.file(), data, func() error { return locking.Check(s.file(), revision) })
}
