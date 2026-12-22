package protocol

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

type ClientID string
type ProtocolKind string
type AuthMode string

const (
	Codex           ClientID     = "codex"
	DSH             ClientID     = "dsh"
	Claude          ClientID     = "claude"
	Responses       ProtocolKind = "openai-responses"
	Completions     ProtocolKind = "openai-completions"
	Messages        ProtocolKind = "anthropic-messages"
	OpenAIBearer    AuthMode     = "openai-bearer"
	AnthropicBearer AuthMode     = "anthropic-bearer"
	AnthropicAPIKey AuthMode     = "anthropic-api-key"
)

type ModelSpec struct {
	ID            string             `json:"id"`
	Name          string             `json:"name,omitempty"`
	Reasoning     string             `json:"reasoning,omitempty"` // unchanged, omit, disabled, enabled
	Efforts       map[string]*string `json:"efforts,omitempty"`
	Preferred     string             `json:"preferred,omitempty"`
	Input         []string           `json:"input,omitempty"`
	ContextWindow int                `json:"contextWindow,omitempty"`
	MaxTokens     int                `json:"maxTokens,omitempty"`
}

type ClientCapability struct {
	Client           ClientID     `json:"client"`
	Compatible       bool         `json:"compatible"`
	BlockReason      string       `json:"blockReason,omitempty"`
	Protocol         ProtocolKind `json:"protocol"`
	CanonicalBaseURL string       `json:"canonicalBaseUrl"`
	EffectiveReqURL  string       `json:"effectiveReqUrl"`
	AuthMode         AuthMode     `json:"authMode"`
	ModelID          string       `json:"modelId"`
	ExtraModels      []ModelSpec  `json:"extraModels,omitempty"`
	Verification     string       `json:"verification"`
	KeepRoot         bool         `json:"keepRoot"`
}

type URLBuilder struct {
	Base, Effective string
	Models          [2]string
	Loopback        bool
}

var ErrHeaderConflict = errors.New("ERR_AUTH_HEADER_CONFLICT")

func CredentialHeader(name string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), "_", "-"))
	for _, field := range []string{"authorization", "api-key", "apikey", "access-key", "auth-token", "token", "secret", "cookie", "credential", "signature"} {
		if strings.Contains(normalized, field) {
			return true
		}
	}
	return normalized == "host" || normalized == "x-auth"
}

var ErrCredentialOrigin = errors.New("ERR_CONFIRM_CREDENTIAL_ORIGIN")

// Changing origin requires a fresh secret or an explicit clear.
func SameOrigin(previous, next string) bool {
	a, ea := url.Parse(previous)
	b, eb := url.Parse(next)
	return ea == nil && eb == nil && a.User == nil && b.User == nil && a.Host != "" && strings.EqualFold(a.Host, b.Host) && a.Scheme == b.Scheme
}

var ErrURL = errors.New("ERR_INVALID_BASE_URL")

func Build(raw string, kind ProtocolKind, keepRoot bool) (URLBuilder, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.ContainsAny(raw, "?#\\") ||
		(u.Scheme != "http" && u.Scheme != "https") || strings.HasSuffix(u.Host, ":") || u.RawPath != "" || strings.ContainsAny(u.Path, "\\%?#") || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
		return URLBuilder{}, ErrURL
	}
	if port := u.Port(); port != "" {
		v, e := strconv.ParseUint(port, 10, 16)
		if e != nil || v == 0 {
			return URLBuilder{}, ErrURL
		}
	}
	u.Path = strings.TrimRight(u.Path, "/")
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			return URLBuilder{}, ErrURL
		}
	}
	if strings.Contains(u.Path, "//") || strings.HasSuffix(u.Path, "/v1/v1") {
		return URLBuilder{}, ErrURL
	}
	prefix := strings.TrimSuffix(u.Path, "/v1")
	for _, r := range []string{"/responses", "/chat/completions", "/messages", "/models"} {
		if strings.HasSuffix(strings.ToLower(prefix), r) {
			return URLBuilder{}, errors.New("ERR_RESOURCE_PATH")
		}
	}
	suffix := ""
	switch kind {
	case Messages:
		u.Path = prefix
		suffix = "/v1/messages"
	case Responses, Completions:
		if u.Path == "" && !keepRoot {
			u.Path = "/v1"
		}
		suffix = "/responses"
		if kind == Completions {
			suffix = "/chat/completions"
		}
	default:
		return URLBuilder{}, errors.New("ERR_PROTOCOL")
	}
	base := u.String()
	u.Path = prefix
	host := strings.TrimSuffix(u.Hostname(), ".")
	return URLBuilder{base, base + suffix, [2]string{u.String() + "/v1/models", u.String() + "/models"}, strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()}, nil
}

// Normalize rebuilds derived fields even for persisted or IPC-supplied input.
func (c ClientCapability) Normalize() (ClientCapability, error) {
	b, err := Build(c.CanonicalBaseURL, c.Protocol, c.KeepRoot)
	c.Compatible = false
	c.Verification = "incompatible"
	c.BlockReason = ""
	c.EffectiveReqURL = ""
	if err == nil {
		switch c.Client {
		case Codex, DSH:
			if c.Protocol == Messages || c.AuthMode != OpenAIBearer {
				err = errors.New("ERR_EXPECTED_OPENAI_BEARER")
			}
		case Claude:
			if c.Protocol != Messages || (c.AuthMode != AnthropicBearer && c.AuthMode != AnthropicAPIKey) {
				err = errors.New("ERR_EXPECTED_ANTHROPIC_AUTH")
			}
		default:
			err = errors.New("ERR_UNKNOWN_CLIENT")
		}
	}
	if err != nil {
		c.BlockReason = err.Error()
		return c, err
	}
	c.CanonicalBaseURL = b.Base
	c.EffectiveReqURL = b.Effective
	c.Compatible = true
	c.Verification = "manual_unverified"
	return c, nil
}

func (c ClientCapability) ForWrite() (ClientCapability, error) {
	c, err := c.Normalize()
	if err == nil && (strings.TrimSpace(c.ModelID) == "" || strings.IndexFunc(c.ModelID, unicode.IsControl) >= 0 || c.Client != DSH && len(c.ExtraModels) > 0) {
		return c, errors.New("ERR_MODEL")
	}
	return c, err
}
