package dsh

import "github.com/NekoKlee/api-switch/internal/adapters"

// CurrentSecret follows the active local reference only, after Read validated
// the patch and credential pair. It is never exposed by a binding.
func CurrentSecret(patch, creds []byte) (string, error) {
	state, err := Read(patch, creds)
	if err != nil {
		return "", err
	}
	rows, err := parse(patch, sequence)
	if err != nil {
		return "", err
	}
	auth, err := parse(creds, mapping)
	if err != nil {
		return "", err
	}
	entries, flat, err := composition(rows)
	if err != nil {
		return "", err
	}
	providers := get(get(entries["llm-pi-ai"], "config"), "providers")
	provider := activeProvider(flat, providers, state.Provider)
	key := value(get(auth, "refs"), value(provider, "apiKeyEnv"))
	if key == "" {
		return "", adapters.ErrConflict
	}
	return key, nil
}
