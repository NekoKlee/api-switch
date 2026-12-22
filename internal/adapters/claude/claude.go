package claude

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	token = "ANTHROPIC_AUTH_TOKEN"
	key   = "ANTHROPIC_API_KEY"
)

type object map[string]json.RawMessage

func unique(d *json.Decoder) bool {
	t, err := d.Token()
	if err != nil {
		return false
	}
	delim, container := t.(json.Delim)
	if !container {
		return true
	}
	seen := map[string]bool{}
	for d.More() {
		if delim == '{' {
			name, err := d.Token()
			k, ok := name.(string)
			if err != nil || !ok || seen[k] {
				return false
			}
			seen[k] = true
		}
		if !unique(d) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

func decode(src []byte) (object, object, error) {
	root, env := object{}, object{}
	if len(bytes.TrimSpace(src)) == 0 {
		return root, env, nil
	}
	d := json.NewDecoder(bytes.NewReader(src))
	d.UseNumber()
	if !utf8.Valid(src) || !unique(d) {
		return nil, nil, adapters.ErrSyntax
	}
	if _, err := d.Token(); err != io.EOF || json.Unmarshal(src, &root) != nil || root == nil {
		return nil, nil, adapters.ErrSyntax
	}
	if v, ok := root["env"]; ok && (json.Unmarshal(v, &env) != nil || env == nil) {
		return nil, nil, adapters.ErrSyntax
	}
	return root, env, nil
}
func Read(src []byte) (s adapters.State, err error) {
	_, e, err := decode(src)
	if err != nil {
		return s, err
	}
	json.Unmarshal(e["ANTHROPIC_MODEL"], &s.Model)
	json.Unmarshal(e["ANTHROPIC_BASE_URL"], &s.Base)
	s.Protocol = string(protocol.Messages)
	s.Credential = e[key] != nil || e[token] != nil
	s.Conflict = e[key] != nil && e[token] != nil
	if e[token] != nil {
		s.AuthMode = protocol.AnthropicBearer
	} else if e[key] != nil {
		s.AuthMode = protocol.AnthropicAPIKey
	}
	return s, nil
}

// CurrentSecret is backend-only and never part of a read DTO.
func CurrentSecret(src []byte, mode protocol.AuthMode) (string, error) {
	_, e, err := decode(src)
	if err != nil {
		return "", err
	}
	field := token
	if mode == protocol.AnthropicAPIKey {
		field = key
	}
	var v string
	if json.Unmarshal(e[field], &v) != nil || v == "" {
		return "", adapters.ErrConflict
	}
	return v, nil
}

func Patch(src []byte, p adapters.Change) ([]byte, error) {
	p, err := p.Validate(protocol.Claude)
	if err != nil {
		return nil, err
	}
	root, e, err := decode(src)
	if err != nil {
		return nil, err
	}
	var base string
	json.Unmarshal(e["ANTHROPIC_BASE_URL"], &base)
	same := protocol.SameOrigin(base, p.Binding.CanonicalBaseURL)
	if !same && p.Secret.Action == security.Unchanged && (e[token] != nil || e[key] != nil) {
		return nil, protocol.ErrCredentialOrigin
	}
	if root["apiKeyHelper"] != nil {
		return nil, protocol.ErrHeaderConflict
	}
	for name, raw := range e {
		upper := strings.ToUpper(name)
		switch upper {
		case token, key, "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL":
			if upper != name {
				return nil, adapters.ErrConflict
			}
		case "ANTHROPIC_CUSTOM_HEADERS":
			var headers string
			if json.Unmarshal(raw, &headers) != nil || !same {
				return nil, protocol.ErrHeaderConflict
			}
			for _, line := range strings.Split(headers, "\n") {
				if strings.TrimSpace(line) == "" {
					continue
				}
				field, _, ok := strings.Cut(line, ":")
				if !ok || protocol.CredentialHeader(field) {
					return nil, protocol.ErrHeaderConflict
				}
			}
		}
	}
	primary, other := token, key
	if p.Binding.AuthMode == protocol.AnthropicAPIKey {
		primary, other = other, primary
	}
	switch p.Secret.Action {
	case security.Set:
		e[primary], _ = json.Marshal(p.Secret.Value)
		delete(e, other)
	case security.Clear:
		delete(e, primary)
		delete(e, other)
	case security.Unchanged:
		if e[other] != nil {
			return nil, errors.New("ERR_CONFIRM_AUTH_MODE")
		}
	}
	e["ANTHROPIC_BASE_URL"], _ = json.Marshal(p.Binding.CanonicalBaseURL)
	e["ANTHROPIC_MODEL"], _ = json.Marshal(p.Binding.ModelID)
	if p.SwitchActive {
		root["model"] = e["ANTHROPIC_MODEL"]
	}
	root["env"], err = json.Marshal(e)
	if err != nil {
		return nil, adapters.ErrSyntax
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, adapters.ErrSyntax
	}
	return append(out, '\n'), nil
}
