package probe

import (
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

type Layer struct {
	Status   string `json:"status"`
	HTTP     int    `json:"http"`
	Millis   int64  `json:"millis"`
	URL      string `json:"url"`
	Private  bool   `json:"private"`
	Evidence string `json:"evidence,omitempty"`
	Loopback bool   `json:"loopback"`
}
type Report struct {
	L1     Layer    `json:"l1"`
	L2     Layer    `json:"l2"`
	L3     Layer    `json:"l3"`
	L4     Layer    `json:"l4"`
	Models []string `json:"models"`
}
type Engine struct {
	Transport http.RoundTripper
}

const (
	Passed      = "passed"
	Failed      = "failed"
	Missing     = "missing"
	Unchecked   = "unchecked"
	AuthFailed  = "auth_failed"
	Rejected    = "parameter_rejected"
	NotFound    = "endpoint_not_found"
	Hit         = "matched"
	Manual      = "manual_unverified"
	Unavailable = "list_unavailable"
)

func (e Engine) request(ctx context.Context, method, target string, mode protocol.AuthMode, key string, payload []byte) (Layer, []byte) {
	result := Layer{Status: Failed, URL: target}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
	if err != nil {
		return result, nil
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if mode != protocol.OpenAIBearer && method != http.MethodHead {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	if key != "" {
		if mode == protocol.AnthropicAPIKey {
			req.Header.Set("x-api-key", key)
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	stripped := false
	client := http.Client{Transport: e.Transport, Timeout: 10 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || r.URL.User != nil || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" ||
			(r.URL.Scheme != "http" && r.URL.Scheme != "https") {
			return errors.New("redirect rejected")
		}
		if !strings.EqualFold(r.URL.Host, req.URL.Host) || r.URL.Scheme != req.URL.Scheme {
			stripped = true
		}
		if stripped {
			for _, name := range []string{"Authorization", "x-api-key", "api-key", "Proxy-Authorization", "Cookie", "Referer"} {
				r.Header.Del(name)
			}
		}
		return nil
	}}
	start := time.Now()
	resp, err := client.Do(req)
	result.Millis = time.Since(start).Milliseconds()
	if err != nil {
		return result, nil
	}
	defer resp.Body.Close()
	result.HTTP = resp.StatusCode
	if method == http.MethodHead {
		result.Status = Passed
		return result, nil
	}
	if stripped || resp.Request.Method != method {
		result.Status = Unchecked
		return result, nil
	}
	switch resp.StatusCode {
	case 401, 403:
		result.Status = AuthFailed
	case 400, 422:
		result.Status = Rejected
	case 404, 405:
		result.Status = NotFound
	default:
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			result.Status = Passed
		}
	}
	if result.Status != Passed && result.Status != Rejected {
		return result, nil
	}
	const limit = 4 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) > limit {
		result.Status = Unavailable
		return result, nil
	}
	if !strings.Contains(resp.Request.URL.String(), key) {
		result.URL = resp.Request.URL.String()
	}
	return result, b
}
func validate(c protocol.ClientCapability, key string) (protocol.URLBuilder, error) {
	if _, err := c.Normalize(); err != nil {
		return protocol.URLBuilder{}, err
	}
	if err := (security.SecretPatch{Action: security.Set, Value: key}).Validate(); err != nil {
		return protocol.URLBuilder{}, err
	}
	return protocol.Build(c.CanonicalBaseURL, c.Protocol, c.KeepRoot)
}

func (e Engine) Auth(ctx context.Context, c protocol.ClientCapability, key string) (Layer, error) {
	b, err := validate(c, key)
	if err != nil {
		return Layer{Status: Unchecked}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// A validation-only POST checks the actual business route without generating.
	l, data := e.request(ctx, http.MethodPost, b.Effective, c.AuthMode, key, []byte("{}"))
	if l.Status == Passed {
		if !protocolResponse(c.Protocol, data) {
			l.Status = Unchecked
		} else {
			l.Evidence = "protocol_response"
		}
	} else if l.Status == Rejected && c.Protocol == protocol.Messages {
		l = e.confirmMessages(ctx, c, key, b, l, data)
	}
	l.Loopback = b.Loopback
	return l, nil
}
func (e Engine) FetchModels(ctx context.Context, c protocol.ClientCapability, key string) (Layer, []string, error) {
	b, err := validate(c, key)
	if err != nil {
		return Layer{Status: Unchecked}, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var l Layer
	for _, target := range b.Models {
		var data []byte
		l, data = e.request(ctx, http.MethodGet, target, c.AuthMode, key, nil)
		l.Loopback = b.Loopback
		if l.Status == AuthFailed {
			return l, nil, nil
		}
		if l.Status != Passed {
			continue
		}
		var list struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(data, &list) != nil {
			continue
		}
		var ids []string
		seen := map[string]bool{}
		for _, row := range list.Data {
			if strings.TrimSpace(row.ID) == "" || seen[row.ID] || strings.Contains(row.ID, key) {
				continue
			}
			seen[row.ID] = true
			ids = append(ids, row.ID)
		}
		if len(ids) == 0 {
			continue
		}
		l.Status = Manual
		if seen[c.ModelID] {
			l.Status = Hit
		}
		return l, ids, nil
	}
	l.Status = Unavailable
	return l, nil, ctx.Err()
}

func (e Engine) Diagnose(ctx context.Context, c protocol.ClientCapability, key string, local func() Layer) (Report, error) {
	r := Report{L4: local()}
	b, err := validate(c, key)
	if err != nil {
		return r, err
	}
	r.L1, _ = e.request(ctx, http.MethodHead, b.Base, c.AuthMode, "", nil)
	r.L1.Loopback = b.Loopback
	r.L2, err = e.Auth(ctx, c, key)
	if err != nil {
		return r, err
	}
	r.L3, r.Models, err = e.FetchModels(ctx, c, key)
	return r, err
}
