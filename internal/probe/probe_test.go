package probe

import (
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProtocolHeadersLevelsFallbackAndCancellation(t *testing.T) {
	testkit.Sandbox(t)
	for _, mode := range []protocol.AuthMode{protocol.OpenAIBearer, protocol.AnthropicAPIKey, protocol.AnthropicBearer} {
		p := testkit.Change(protocol.Codex)
		endpoint := "/v1/responses"
		if mode != protocol.OpenAIBearer {
			p = testkit.Change(protocol.Claude)
			endpoint = "/v1/messages"
		}
		p.Binding.AuthMode = mode
		key := p.Secret.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != "" {
				t.Error("query sent")
			}
			auth, x := r.Header.Get("Authorization"), r.Header.Get("x-api-key")
			if r.Method == "HEAD" {
				if auth != "" || x != "" {
					t.Error("L1 authenticated")
				}
				w.WriteHeader(405)
				return
			}
			if mode == protocol.AnthropicAPIKey {
				if x != key || auth != "" {
					t.Error("wrong api key mode")
				}
			} else if auth != "Bearer "+key || x != "" {
				t.Error("wrong bearer mode")
			}
			if mode != protocol.OpenAIBearer && r.Header.Get("anthropic-version") == "" {
				t.Error("missing version")
			}
			switch r.URL.Path {
			case "/v1/messages/count_tokens":
				w.WriteHeader(404)
			case endpoint:
				w.WriteHeader(422)
			case "/v1/models":
				w.WriteHeader(404)
			case "/models":
				fmt.Fprintf(w, `{"data":[{"id":"m"},{"id":"m"},{"id":"%s"}]}`, key)
			default:
				t.Error(r.URL.Path)
			}
		}))
		p.Binding.CanonicalBaseURL = server.URL
		r, err := (Engine{}).Diagnose(t.Context(), p.Binding, key, func() Layer { return Layer{Status: Missing} })
		testkit.Must(t, err)
		if r.L1.Status != Passed || !r.L1.Loopback || r.L2.Status != Rejected || r.L3.Status != Hit || r.L3.URL != server.URL+"/models" || len(r.Models) != 1 || r.L4.Status != Missing {
			t.Fatal("layer conflation")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, _, err := (Engine{}).FetchModels(ctx, p.Binding, key); err == nil {
			t.Fatal("cancellation ignored")
		}
		server.Close()
	}
}
func TestRedirectNeverForwardsCredentials(t *testing.T) {
	testkit.Sandbox(t)
	count := 0
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" || r.URL.RawQuery != "" {
			t.Error("sensitive redirect")
		}
		fmt.Fprint(w, `{"data":[{"id":"m"}]}`)
	}))
	defer sink.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			http.Redirect(w, r, sink.URL+"?secret=blocked", 302)
			return
		}
		http.Redirect(w, r, sink.URL, 307)
	}))
	defer origin.Close()
	for _, c := range []protocol.ClientID{protocol.Codex, protocol.Claude} {
		p := testkit.Change(c)
		if c == protocol.Claude {
			p.Binding.AuthMode = protocol.AnthropicAPIKey
		}
		p.Binding.CanonicalBaseURL = origin.URL
		r, _, err := (Engine{}).FetchModels(t.Context(), p.Binding, p.Secret.Value)
		testkit.Must(t, err)
		if r.Status != Unavailable {
			t.Fatal("trusted redirected result")
		}
	}
	if count != 2 {
		t.Fatal(count)
	}
}
