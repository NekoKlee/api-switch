package store

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/adapters/dsh"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Only user-editable fields cross the interchange boundary. In particular no
// credential, mask, verification status, local path or derived URL is portable.
type manifest struct {
	Version  int     `json:"version"`
	Profiles []entry `json:"profiles"`
}
type entry struct {
	ID       string                         `json:"id"`
	Name     string                         `json:"name"`
	Tags     []string                       `json:"tags,omitempty"`
	Bindings map[protocol.ClientID]endpoint `json:"bindings"`
}
type endpoint struct {
	Base     string                `json:"base"`
	Model    string                `json:"model"`
	Protocol protocol.ProtocolKind `json:"protocol"`
	Auth     protocol.AuthMode     `json:"authMode"`
	KeepRoot bool                  `json:"keepRoot,omitempty"`
	Models   []protocol.ModelSpec  `json:"models,omitempty"`
}

const (
	maxManifestProfiles = 1000
	maxManifestBytes    = 4 << 20
)

var ErrConflict = errors.New("ERR_PROFILE_CONFLICT")
var ErrManifest = errors.New("ERR_MANIFEST")
var ErrManifestLimit = errors.New("ERR_MANIFEST_LIMIT")
var safeID = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

func (s Store) register(list []record) error {
	for _, r := range list {
		for _, cipher := range r.Keys {
			key, err := security.Unprotect(cipher)
			if err != nil {
				return err
			}
			s.Secrets.Register(key)
		}
	}
	return nil
}

func (s Store) validateProfile(p *Profile, patches map[protocol.ClientID]security.SecretPatch, list []record) error {
	if err := s.register(list); err != nil {
		return err
	}
	for _, v := range patches {
		if err := v.Validate(); err != nil {
			return err
		}
		s.Secrets.Register(v.Value)
	}
	if !safeID.MatchString(p.ID) || len(p.Bindings) == 0 || len(p.Tags) > 64 {
		return ErrProfile
	}
	fields := []string{p.ID, p.Name}
	for i, tag := range p.Tags {
		if strings.TrimSpace(tag) == "" || slices.Contains(p.Tags[:i], tag) {
			return ErrProfile
		}
		fields = append(fields, tag)
	}
	for c, b := range p.Bindings {
		if b.Client != c || len(b.ExtraModels) > 512 {
			return ErrProfile
		}
		norm, err := b.ForWrite()
		if err != nil {
			return err
		}
		fields = append(fields, b.CanonicalBaseURL, norm.CanonicalBaseURL, b.ModelID)
		if c == protocol.DSH {
			for _, m := range b.ExtraModels {
				fields = append(fields, m.ID, m.Name)
				if m.Preferred != "" {
					if _, ok := m.Efforts[m.Preferred]; !ok {
						return ErrProfile
					}
				}
				for k, v := range m.Efforts {
					if v != nil && (*v != k || k == "off") {
						return ErrProfile
					}
				}
				for _, v := range m.Input {
					if v != "text" && v != "image" {
						return ErrProfile
					}
				}
			}
			// Exercise the same model matrix on an empty in-memory document.
			_, _, err = dsh.Patch(nil, nil, adapters.Change{ID: p.ID, Binding: norm, SwitchActive: true, Secret: security.SecretPatch{Action: security.Set, Value: uuid.NewString()}})
			if err != nil {
				return err
			}
		}
	}
	for _, v := range fields {
		if len(v) > 4096 || strings.IndexFunc(v, unicode.IsControl) >= 0 || strings.Contains(strings.ToLower(v), "dpapi:") || s.Secrets.Redact(v) != v {
			return security.ErrMasked
		}
	}
	return nil
}
func (s Store) Export() (string, error) {
	list, _, err := s.load()
	if err != nil {
		return "", err
	}
	if len(list) > maxManifestProfiles {
		return "", ErrManifestLimit
	}
	if err = s.register(list); err != nil {
		return "", err
	}
	m := manifest{1, []entry{}}
	for _, r := range list {
		p := r.Profile
		if err = s.validateProfile(&p, nil, nil); err != nil {
			return "", err
		}
		e := entry{p.ID, p.Name, p.Tags, map[protocol.ClientID]endpoint{}}
		for c, b := range p.Bindings {
			e.Bindings[c] = endpoint{b.CanonicalBaseURL, b.ModelID, b.Protocol, b.AuthMode, b.KeepRoot, b.ExtraModels}
		}
		m.Profiles = append(m.Profiles, e)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if len(data) > maxManifestBytes {
		return "", ErrManifestLimit
	}
	return string(data), err
}

// Decode with exact names and reject duplicate properties, including escaped
// spellings. Comparing the typed round trip also rejects unexpected nulls.
func unique(d *json.Decoder, depth int) bool {
	if depth > 16 {
		return false
	}
	t, err := d.Token()
	if err != nil {
		return false
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return true
	}
	seen := map[string]bool{}
	for d.More() {
		if t == json.Delim('{') {
			k, err := d.Token()
			name, ok := k.(string)
			if err != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
		}
		if !unique(d, depth+1) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}
func (s Store) Import(raw, revision string) error {
	var m manifest
	if len(raw) > maxManifestBytes {
		return ErrManifestLimit
	}
	if !utf8.ValidString(raw) || !unique(json.NewDecoder(strings.NewReader(raw)), 0) || json.Unmarshal([]byte(raw), &m) != nil || m.Version != 1 || m.Profiles == nil {
		return ErrManifest
	}
	if len(m.Profiles) > maxManifestProfiles {
		return ErrManifestLimit
	}
	data, err := json.Marshal(m)
	var a, b any
	if err != nil || json.Unmarshal(data, &a) != nil || json.Unmarshal([]byte(raw), &b) != nil || !reflect.DeepEqual(a, b) {
		return ErrManifest
	}
	list, rev, err := s.load()
	if err != nil {
		return err
	}
	if rev != revision {
		return locking.ErrModified
	}
	if err = s.register(list); err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, r := range list {
		ids[r.Profile.ID] = true
	}
	for _, e := range m.Profiles {
		if ids[e.ID] {
			return ErrConflict
		}
		ids[e.ID] = true
		p := Profile{ID: e.ID, Name: e.Name, Tags: e.Tags, Bindings: map[protocol.ClientID]protocol.ClientCapability{}}
		for c, v := range e.Bindings {
			cap, err := (protocol.ClientCapability{Client: c, ModelID: v.Model, CanonicalBaseURL: v.Base, AuthMode: v.Auth, Protocol: v.Protocol, ExtraModels: v.Models, KeepRoot: v.KeepRoot}).ForWrite()
			if err != nil {
				return err
			}
			p.Bindings[c] = cap
		}
		if err = s.validateProfile(&p, nil, nil); err != nil {
			return err
		}
		list = append(list, record{p, map[protocol.ClientID]string{}})
	}
	return s.commit(list, rev)
}
