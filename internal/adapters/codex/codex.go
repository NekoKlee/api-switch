package codex

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"errors"
	"reflect"

	"github.com/pelletier/go-toml/v2"
)

const token = "experimental_bearer_token"

func read(src []byte, id string) ([2]map[string]any, error) {
	var r [2]map[string]any
	if toml.Unmarshal(src, &r[0]) != nil {
		return r, adapters.ErrSyntax
	}
	if id == "" {
		id, _ = r[0]["model_provider"].(string)
	}
	if raw, ok := r[0]["model_providers"]; ok {
		providers, ok := raw.(map[string]any)
		if !ok {
			return r, adapters.ErrConflict
		}
		if v, found := providers[id]; found {
			r[1], ok = v.(map[string]any)
			if !ok {
				return r, adapters.ErrConflict
			}
		}
	}
	return r, nil
}
func Read(src []byte) (s adapters.State, err error) {
	r, err := read(src, "")
	if err != nil {
		return s, err
	}
	s.Provider, _ = r[0]["model_provider"].(string)
	s.Model, _ = r[0]["model"].(string)
	switch r[1]["wire_api"] {
	case "chat":
		s.Protocol = string(protocol.Completions)
	case "responses":
		s.Protocol = string(protocol.Responses)
	}
	s.Base, _ = r[1]["base_url"].(string)
	s.Credential = r[1][token] != nil || r[1]["env_key"] != nil
	s.Conflict = r[1][token] != nil && r[1]["env_key"] != nil
	s.AuthMode = protocol.OpenAIBearer
	return s, nil
}

func Patch(src []byte, p adapters.Change) ([]byte, error) {
	p, err := p.Validate(protocol.Codex)
	if err != nil {
		return nil, err
	}
	values, err := read(src, p.ID)
	if err != nil {
		return nil, err
	}
	old := values[1]
	// Extended headers and environment references can carry credentials even
	// after the literal token is removed. Never move those to a new origin.
	previous, _ := old["base_url"].(string)
	if old != nil && !protocol.SameOrigin(previous, p.Binding.CanonicalBaseURL) {
		retainsToken := p.Secret.Action == security.Unchanged && old[token] != nil
		retainsEnv := old["env_key"] != nil && (!p.ReplaceEnvKey || p.Secret.Action == security.Unchanged)
		retainsHeaders := old["http_headers"] != nil || old["env_http_headers"] != nil || old["query_params"] != nil
		retainsAuth := old["requires_openai_auth"] == true && !p.ChangeAuth
		if retainsToken || retainsEnv || retainsHeaders || retainsAuth {
			return nil, protocol.ErrCredentialOrigin
		}
	}
	for _, key := range []string{"http_headers", "env_http_headers", "query_params"} {
		if raw, ok := old[key]; ok {
			headers, ok := raw.(map[string]any)
			if !ok {
				return nil, adapters.ErrConflict
			}
			for header := range headers {
				if protocol.CredentialHeader(header) {
					return nil, protocol.ErrHeaderConflict
				}
			}
		}
	}
	root := map[string]any{}
	if p.SwitchActive {
		root["model_provider"] = p.ID
		root["model"] = p.Binding.ModelID
	}
	fields := map[string]any{"base_url": p.Binding.CanonicalBaseURL}
	if p.Name != "" {
		fields["name"] = p.Name
	} else if old == nil {
		fields["name"] = p.ID
	}
	wire := "responses"
	if p.Binding.Protocol == protocol.Completions {
		wire = "chat"
	}
	if old != nil && old["wire_api"] == nil && wire == "chat" && !p.ChangeProtocol {
		return nil, errors.New("ERR_CONFIRM_PROTOCOL")
	}
	if old["wire_api"] != nil && old["wire_api"] != wire && !p.ChangeProtocol {
		return nil, errors.New("ERR_CONFIRM_PROTOCOL")
	}
	if old["wire_api"] != wire && (old == nil || old["wire_api"] != nil || p.ChangeProtocol) {
		fields["wire_api"] = wire
	}
	switch p.Secret.Action {
	case security.Set:
		if old["env_key"] != nil {
			if !p.ReplaceEnvKey {
				return nil, errors.New("ERR_CONFIRM_ENV_KEY")
			}
			fields["env_key"] = nil
		}
		fields[token] = p.Secret.Value
	case security.Clear:
		if old["env_key"] != nil {
			if !p.ReplaceEnvKey {
				return nil, errors.New("ERR_CONFIRM_ENV_KEY")
			}
			fields["env_key"] = nil
		}
		fields[token] = nil
	}
	if (old == nil && p.Secret.Action == security.Set) || p.ChangeAuth || p.ReplaceEnvKey && p.Secret.Action == security.Set {
		fields["requires_openai_auth"] = false
	}
	changes := [2]map[string]any{root, fields}
	out, err := render(src, p.ID, values, changes)
	if err != nil {
		return nil, err
	}
	after, err := read(out, p.ID)
	if err != nil {
		return nil, err
	}
	for i, group := range changes {
		for key, want := range group {
			got, ok := after[i][key]
			if ok != (want != nil) || !reflect.DeepEqual(got, want) {
				return nil, adapters.ErrConflict
			}
		}
	}
	return out, nil
}
