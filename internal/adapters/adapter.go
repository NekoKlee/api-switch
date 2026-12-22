package adapters

import (
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"errors"
	"strings"
	"unicode"
)

var ErrSyntax = errors.New("ERR_CONFIG_SYNTAX_OR_DUPLICATE")
var ErrConflict = errors.New("ERR_AMBIGUOUS_CONFIG")

type Change struct {
	ID             string                    `json:"id"`
	Name           string                    `json:"name"`
	Binding        protocol.ClientCapability `json:"binding"`
	Secret         security.SecretPatch      `json:"secret"`
	SwitchActive   bool                      `json:"switchActive"`
	ChangeProtocol bool                      `json:"changeProtocol"`
	ReplaceEnvKey  bool                      `json:"replaceEnvKey"`
	ChangeAuth     bool                      `json:"changeAuth"`
}

func (p Change) Validate(client protocol.ClientID) (Change, error) {
	if p.Binding.Client != client || strings.TrimSpace(p.ID) == "" || strings.IndexFunc(p.ID, unicode.IsControl) >= 0 {
		return p, ErrConflict
	}
	if err := p.Secret.Validate(); err != nil {
		return p, err
	}
	c, err := p.Binding.ForWrite()
	p.Binding = c
	return p, err
}

type State struct {
	Provider   string            `json:"provider"`
	Model      string            `json:"model"`
	Base       string            `json:"base"`
	Protocol   string            `json:"protocol"`
	Credential bool              `json:"credential"`
	AuthMode   protocol.AuthMode `json:"authMode"`
	Conflict   bool              `json:"conflict"`
}
