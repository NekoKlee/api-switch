package codex

import "github.com/NekoKlee/api-switch/internal/adapters"

// CurrentSecret reads only the literal credential for an active connection.
// Never resolve arbitrary environment variable names from an imported file.
func CurrentSecret(src []byte) (string, error) {
	r, err := read(src, "")
	if err != nil {
		return "", err
	}
	key, _ := r[1][token].(string)
	if key == "" || r[1]["env_key"] != nil {
		return "", adapters.ErrConflict
	}
	return key, nil
}
