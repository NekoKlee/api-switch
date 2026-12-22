package dsh

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
)

var nonAlnum = regexp.MustCompile("[^A-Z0-9]+")

func Reference(id string) string {
	slug := strings.Trim(nonAlnum.ReplaceAllString(strings.ToUpper(id), "_"), "_")
	sum := sha256.Sum256([]byte(id))
	return fmt.Sprintf("API_SWITCH_%s_%X", slug, sum[:3])
}

// DSH resolves credentials globally. Plugins can consume references in
// nested maps, custom fields, templates or implicit defaults. An ambiguous
// owner is grounds to refuse the edit, even for a same-origin change.
func sharedReference(rows, owner *node, ref string) bool {
	// Built-in LLM and web plugins default to this credential even if their
	// instance rows are absent. This is a deny rule, never a generated key.
	if strings.EqualFold(ref, "DEEPSEEK_API_KEY") {
		return true
	}
	var used func(*node) bool
	used = func(n *node) bool {
		if n == owner {
			return false
		}
		if n.Kind == scalar {
			raw := strings.TrimSpace(n.Value)
			if strings.EqualFold(raw, ref) {
				return true
			}
			// Include interpolated references such as environment substitutions.
			if strings.ContainsAny(raw, "${}%") && strings.Contains(strings.ToUpper(raw), strings.ToUpper(ref)) {
				return true
			}
		}
		for _, child := range n.Content {
			if used(child) {
				return true
			}
		}
		return false
	}
	return used(rows)
}

// With native credential discovery enabled an unqualified route can read
// arbitrary environment names via the global credential service. Only our
// per-provider namespaced reference has unambiguous ownership in that case.
func implicitConsumer(rows, providers, provider *node) bool {
	for _, row := range rows.Content {
		if independent(row) && value(get(row, "config"), "apiKeyEnv") == "" {
			return true
		}
	}
	for i := 1; i < len(providers.Content); i += 2 {
		other := providers.Content[i]
		if other != provider && value(other, "apiKeyEnv") == "" {
			return true
		}
	}
	return false
}

func independent(row *node) bool {
	return value(row, "name") == "@deepseek-ai/dsh-llm-pi-ai/provider"
}

// The last composed route wins. A dictionary patch cannot safely take
// ownership of a provider registered in an independent plugin row.
func validateRoutes(rows, providers *node, target string) error {
	// Native adapter registrations in dsh-base own these route IDs.
	// Reserve them even if the user has temporarily disabled an adapter.
	seen := map[string]bool{"deepseek-official": true, "deepseek-account": true}
	for id := range seen {
		if id == target || get(providers, id) != nil {
			return adapters.ErrConflict
		}
	}
	for _, row := range rows.Content {
		if !independent(row) {
			continue
		}
		if disabled, err := flag(row, "disabled"); err != nil || disabled {
			return ErrDisabled
		}
		cfg := get(row, "config")
		id := value(cfg, "provider")
		if id == "" || seen[id] || id == target || get(providers, id) != nil {
			return adapters.ErrConflict
		}
		seen[id] = true
		if err := checkCatalog(cfg); err != nil {
			return err
		}
	}
	return nil
}

func credentials(rows, flat, providers, provider, refs *node, p adapters.Change) error {
	ref := value(provider, "apiKeyEnv")
	if existing := get(provider, "apiKeyEnv"); existing != nil && (existing.ShortTag() != "!!str" || ref == "") {
		return invalid
	}
	if ref != "" && !validRef.MatchString(ref) {
		return invalid
	}
	if ref == "" {
		if p.Secret.Action != security.Set {
			return adapters.ErrConflict
		}
		ref = Reference(p.ID)
		if get(refs, ref) != nil {
			return adapters.ErrConflict
		}
		put(provider, "apiKeyEnv", str(ref))
	}
	if p.Secret.Action == security.Unchanged {
		return nil
	}
	if ref != Reference(p.ID) && implicitConsumer(flat, providers, provider) {
		return adapters.ErrConflict
	}
	if sharedReference(rows, get(provider, "apiKeyEnv"), ref) {
		return adapters.ErrConflict
	}
	for i := 0; i < len(refs.Content); i += 2 {
		name := refs.Content[i].Value
		if name != ref && strings.EqualFold(name, ref) {
			return adapters.ErrConflict
		}
	}
	if original := get(refs, ref); original != nil && original.ShortTag() != "!!str" {
		return adapters.ErrConflict
	}
	if p.Secret.Action == security.Clear {
		remove(refs, ref)
	} else {
		put(refs, ref, str(p.Secret.Value))
	}
	return nil
}

// HasPlugin distinguishes a pre-activation patch from a provider payload.
// Only a verified snapshot may be restored without an llm-pi-ai section.
func HasPlugin(patch []byte) (bool, error) {
	rows, err := parse(patch, sequence)
	if err != nil {
		return false, err
	}
	entries, _, err := composition(rows)
	return entries["llm-pi-ai"] != nil, err
}

func Read(patch, creds []byte) (s adapters.State, err error) {
	rows, err := parse(patch, sequence)
	if err != nil {
		return s, err
	}
	auth, err := parse(creds, mapping)
	if err != nil {
		return s, err
	}
	entries, flat, err := composition(rows)
	if err != nil {
		return s, err
	}
	cfg := get(entries["agent-default-model"], "config")
	s.Provider = value(cfg, "provider")
	s.Model = value(cfg, "model")
	providers := get(get(entries["llm-pi-ai"], "config"), "providers")
	if err := validateRoutes(flat, providers, ""); err != nil {
		return s, err
	}
	if providers != nil {
		if providers.Kind != mapping {
			return s, invalid
		}
		for i := 1; i < len(providers.Content); i += 2 {
			provider := providers.Content[i]
			if provider.Kind != mapping {
				return s, invalid
			}
			if ref := get(provider, "apiKeyEnv"); ref != nil && (ref.ShortTag() != "!!str" || !validRef.MatchString(ref.Value)) {
				return s, invalid
			}
			if err := checkCatalog(provider); err != nil {
				return s, err
			}
			models, err := index(get(provider, "models"))
			if err != nil {
				return s, err
			}
			for _, model := range models {
				if _, err := enabled(model); err != nil {
					return s, err
				}
			}
		}
	}
	active := activeProvider(flat, providers, s.Provider)
	if err := checkEffective(cfg, active); err != nil {
		return s, err
	}
	s.Base = value(active, "baseURL")
	s.Protocol = value(active, "api")
	s.AuthMode = protocol.OpenAIBearer
	s.Credential = value(get(auth, "refs"), value(active, "apiKeyEnv")) != ""
	return s, nil
}

func Patch(patch, creds []byte, p adapters.Change) ([]byte, []byte, error) {
	p, err := p.Validate(protocol.DSH)
	if err != nil {
		return nil, nil, err
	}
	rows, err := parse(patch, sequence)
	if err != nil {
		return nil, nil, err
	}
	auth, err := parse(creds, mapping)
	if err != nil {
		return nil, nil, err
	}
	entries, flat, err := composition(rows)
	if err != nil {
		return nil, nil, err
	}
	cfg, err := plugin(rows, entries, "llm-pi-ai")
	if err != nil {
		return nil, nil, err
	}
	providers, err := ensure(cfg, "providers", mapping)
	if err != nil {
		return nil, nil, err
	}
	if err = validateRoutes(flat, providers, p.ID); err != nil {
		return nil, nil, err
	}
	existing := get(providers, p.ID)
	provider, err := ensure(providers, p.ID, mapping)
	if err != nil {
		return nil, nil, err
	}
	// Even after clearing refs, DSH may resolve apiKeyEnv from the
	// environment. A different origin must use a distinct provider and ref.
	if (get(provider, "apiKeyEnv") != nil || get(provider, "headers") != nil) && !protocol.SameOrigin(value(provider, "baseURL"), p.Binding.CanonicalBaseURL) {
		return nil, nil, protocol.ErrCredentialOrigin
	}
	if headers := get(provider, "headers"); headers != nil {
		if headers.Kind != mapping {
			return nil, nil, adapters.ErrConflict
		}
		for i := 0; i < len(headers.Content); i += 2 {
			if protocol.CredentialHeader(headers.Content[i].Value) {
				return nil, nil, protocol.ErrHeaderConflict
			}
		}
	}
	if err = credentials(rows, flat, providers, provider, get(auth, "refs"), p); err != nil {
		return nil, nil, err
	}
	// An implicit catalog must not be replaced with a one-model allowlist.
	if existing != nil {
		models := get(provider, "models")
		if models == nil || len(models.Content) == 0 {
			return nil, nil, ErrCatalog
		}
	}
	if err = checkProtocolChange(provider, p.Binding.Protocol); err != nil {
		return nil, nil, err
	}
	if p.Name != "" {
		put(provider, "displayName", str(p.Name))
	}
	put(provider, "api", str(string(p.Binding.Protocol)))
	put(provider, "baseURL", str(p.Binding.CanonicalBaseURL))
	model, preferred, err := mergeModels(provider, p.Binding)
	if err != nil {
		return nil, nil, err
	}
	if p.SwitchActive {
		defaults, err := plugin(rows, entries, "agent-default-model")
		if err != nil {
			return nil, nil, err
		}
		if err = setDefault(defaults, model, p.ID, preferred); err != nil {
			return nil, nil, err
		}
	}
	out, err := encode(rows)
	if err != nil {
		return nil, nil, err
	}
	if p.Secret.Action != security.Unchanged {
		creds, err = encode(auth)
		if err != nil {
			return nil, nil, err
		}
	}
	if _, err = Read(out, creds); err != nil {
		return nil, nil, err
	}
	return out, creds, nil
}
