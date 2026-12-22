package security

import (
	"bytes"
	"errors"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

type SecretPatch struct {
	Action string `json:"action"`
	Value  string `json:"value,omitempty"`
}

const (
	Set       = "set"
	Clear     = "clear"
	Unchanged = "unchanged"
)

var ErrMasked = errors.New("ERR_MASKED_SECRET_REJECTED")

func (p SecretPatch) Validate() error {
	switch p.Action {
	case Unchanged, Clear:
		if p.Value == "" {
			return nil
		}
	case Set:
		if p.Value == "" || strings.Contains(p.Value, "****") || strings.Contains(p.Value, "••••") || strings.IndexFunc(p.Value, func(r rune) bool { return r > 126 || unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
			return ErrMasked
		}
		return nil
	}
	return errors.New("ERR_SECRET_ACTION")
}

type SecretRegistry struct {
	mu     sync.RWMutex
	values [][]byte
}

func Mask(v string) string {
	r := []rune(v)
	if len(r) < 10 {
		return "****"
	}
	return string(r[:2]) + "****" + string(r[len(r)-4:])
}
func (s *SecretRegistry) Register(v string) {
	if v == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.values {
		if string(x) == v {
			return
		}
	}
	s.values = append(s.values, []byte(v))
	sort.Slice(s.values, func(i, j int) bool { return len(s.values[i]) > len(s.values[j]) })
}
func (s *SecretRegistry) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.values {
		clear(v)
	}
	s.values = nil
}

var field = regexp.MustCompile(`(?i)["']?(authorization|x-api-key|api[-_]?key|experimental_bearer_token|anthropic_auth_token|anthropic_api_key|refs(?:\.[\w-]+)?|password|secret|token)["']?\s*[:=]`)
var fallback = regexp.MustCompile(`(?i)(bearer\s+\S+|(?:sk-|dpapi:)[a-z0-9_+/=-]{6,})`)

// Unknown multiline field values may span the remainder of a record.
// Never emit the tail of an untrusted record containing a secret field.
func (s *SecretRegistry) Redact(v string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if pos := field.FindStringIndex(v); pos != nil {
		v = v[:pos[1]] + " ****"
	}
	b := []byte(v)
	for _, x := range s.values {
		b = bytes.ReplaceAll(b, x, []byte(Mask(string(x))))
	}
	return fallback.ReplaceAllString(string(b), "****")
}
