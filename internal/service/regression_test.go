package service

import (
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"github.com/NekoKlee/api-switch/internal/tx"
	"github.com/NekoKlee/api-switch/scripts"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRestoreWithoutOriginalDSHProvider(t *testing.T) {
	if !scripts.Available() {
		t.Skip("DeepSeek Harness installation not found; set DSH_INSTALL_DIR to run live DSH restore tests")
	}
	for name, original := range map[string]string{
		"empty":            "",
		"sequence":         "[]\n",
		"other":            "# retained\n- id: mcp-manager\n  config: {servers: {}}\n",
		"plugin_defaults":  "- id: llm-pi-ai\n  config: {}\n",
		"plugin_no_config": "- id: llm-pi-ai\n",
	} {
		t.Run(name, func(t *testing.T) {
			paths := testkit.Sandbox(t)
			s := New(paths)
			ctx := t.Context()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"object":"response","id":"test","output":[]}`)
			}))
			defer server.Close()
			p := testkit.Change(protocol.DSH)
			p.Binding.CanonicalBaseURL = server.URL
			testkit.Must(t, fsx.Write(paths.Patch, []byte(original)))
			view, err := s.Read(protocol.DSH)
			testkit.Must(t, err)
			result := s.Apply(ctx, []Input{{p, view.Expected}})[0]
			if result.Error != "" {
				t.Fatal(result.Error)
			}
			active, err := s.Read(protocol.DSH)
			testkit.Must(t, err)
			disabled, err := s.Disable(ctx, protocol.DSH, result.BackupID, active.Expected)
			testkit.Must(t, err)
			testkit.Must(t, locking.Check(paths.Patch, view.Expected[1]))
			testkit.Must(t, locking.Check(paths.Credentials, "absent"))
			_, err = s.Resume(ctx, protocol.DSH, disabled.ID, view.Expected)
			testkit.Must(t, err)
			_, err = s.Rollback(ctx, protocol.DSH, result.BackupID, active.Expected)
			testkit.Must(t, err)
			testkit.Must(t, locking.Check(paths.Patch, view.Expected[1]))
		})
	}
}

func TestClaudeProtocolAdmission(t *testing.T) {
	for _, tc := range []struct {
		name           string
		status         int
		want, evidence string
	}{
		{"authenticated_validation", 400, "", "messages_validation_after_auth"},
		{"token_count", 422, "", "messages_count_tokens"},
		{"ambiguous", 400, ErrUnverified.Error(), ""},
		{"unrelated_success", 200, ErrUnverified.Error(), ""},
		{"message", 200, "", "protocol_response"},
		{"enumeration_denied", 200, "", "protocol_response"},
		{"denied", 403, ErrAuth.Error(), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths := testkit.Sandbox(t)
			s := New(paths)
			p := testkit.Change(protocol.Claude)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/messages":
					if r.Header.Get("Authorization") == "" && tc.name == "authenticated_validation" {
						w.WriteHeader(401)
						return
					}
					w.WriteHeader(tc.status)
					switch tc.name {
					case "unrelated_success":
						fmt.Fprint(w, "<html>login</html>")
					case "message", "enumeration_denied":
						fmt.Fprint(w, `{"id":"fixture","type":"message","role":"assistant","content":[]}`)
					default:
						fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error"}}`)
					}
				case "/v1/messages/count_tokens":
					if tc.name != "token_count" {
						w.WriteHeader(404)
						return
					}
					var payload struct {
						Model    string
						Messages []map[string]string
					}
					if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Model != p.Binding.ModelID || len(payload.Messages) != 1 || r.Header.Get("Authorization") != "Bearer "+p.Secret.Value {
						t.Error("counter request")
					}
					fmt.Fprint(w, `{"input_tokens":4}`)
				case "/v1/models":
					if tc.name == "enumeration_denied" {
						w.WriteHeader(403)
						return
					}
					fmt.Fprint(w, `{"data":[{"id":"m"}]}`)
				default:
					t.Error("unexpected route")
				}
			}))
			defer server.Close()
			p.Binding.CanonicalBaseURL = server.URL
			r := s.Apply(t.Context(), []Input{{p, []string{"absent"}}})[0]
			if r.Error != tc.want || r.Auth.Evidence != tc.evidence {
				t.Fatalf("error=%q status=%s evidence=%s", r.Error, r.Auth.Status, r.Auth.Evidence)
			}
			if tc.want != "" {
				testkit.Must(t, locking.Check(paths.Claude, "absent"))
			} else if tc.name == "enumeration_denied" {
				if r.Models.Status != probe.AuthFailed || r.BackupID == "" || r.Binding.Verification != probe.Manual {
					t.Fatal("incorrect enumeration handling")
				}
			} else if r.Auth.Status != probe.Passed || r.Models.Status != probe.Hit || r.BackupID == "" {
				t.Fatal("no successful apply")
			}
		})
	}
}
func TestColdReadDoesNotEchoURLSecrets(t *testing.T) {
	paths := testkit.Sandbox(t)
	s := New(paths)
	testkit.Must(t, fsx.Write(paths.Claude, []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://example.com/?key=private"}}`)))
	v, err := s.Read(protocol.Claude)
	testkit.Must(t, err)
	if v.State.Base != "****" {
		t.Fatal("unsafe imported URL")
	}
}
func TestRollbackErrorTakesPriority(t *testing.T) {
	s := New(testkit.Sandbox(t))
	if s.safeError(errors.Join(locking.ErrModified, tx.ErrRollback)) != "ERR_ROLLBACK_FAILED" {
		t.Fatal("rollback failure obscured")
	}
}
