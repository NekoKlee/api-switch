package env_test

import (
	"github.com/NekoKlee/api-switch/internal/env"
	"github.com/NekoKlee/api-switch/internal/service"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZeroRealHomeAccess(t *testing.T) {
	p := testkit.Sandbox(t)
	for _, key := range []string{"CODEX_HOME", "CLAUDE_HOME", "DSH_HOME", "API_SWITCH_DATA_DIR"} {
		original := os.Getenv(key)
		for _, v := range []string{"", p.Sandbox + "-sibling", filepath.Join(p.Sandbox, "..", "escaped"), "relative"} {
			t.Setenv(key, v)
			if _, err := env.Resolve(); err == nil {
				t.Fatal("accepted unsafe override", key)
			}
		}
		t.Setenv(key, original)
	}
	if err := env.AssertSandbox(p.Claude + ":stream"); err == nil {
		t.Fatal("ADS accepted")
	}
	t.Setenv("API_SWITCH_SANDBOX_ROOT", "")
	if env.AssertSandbox(p.Codex) == nil {
		t.Fatal("missing root")
	}
}

func TestClaudeSettingsIsolation(t *testing.T) {
	p := testkit.Sandbox(t)
	home := filepath.Dir(p.Claude)
	testkit.Must(t, os.MkdirAll(home, 0700))
	original := []byte(`{
  "env": {"CUSTOM": "keep"},
  "permissions": {"allow": ["Read"]},
  "hooks": {"Stop": []},
  "mcpServers": {"local": {"command": "example"}}
}` + "\r\n")
	testkit.Must(t, os.WriteFile(p.Claude, original, 0600))
	for name, data := range map[string]string{
		"same":   home,
		"case":   strings.ToLower(home),
		"parent": home + `\unused\..`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("API_SWITCH_DATA_DIR", data)
			if _, err := env.Resolve(); err != env.ErrEscape {
				t.Fatalf("resolve: %v", err)
			}
			// Even a caller supplying Paths directly cannot bypass the guard.
			unsafe := p
			unsafe.Data = data
			err := service.New(unsafe).SaveSettings(service.Settings{LastMode: "simple", Theme: "dark", SimpleOnboardingDone: true})
			if err != env.ErrEscape {
				t.Fatalf("save preferences: %v", err)
			}
			got, err := os.ReadFile(p.Claude)
			testkit.Must(t, err)
			if !bytes.Equal(got, original) {
				t.Fatal("Claude settings changed")
			}
		})
	}
}

func TestDataTreeIsolation(t *testing.T) {
	p := testkit.Sandbox(t)
	for _, target := range []string{p.Codex, p.Credentials, p.Patch, p.Claude} {
		t.Setenv("API_SWITCH_DATA_DIR", target)
		if _, err := env.Resolve(); err != env.ErrEscape {
			t.Fatalf("data at target %s: %v", target, err)
		}
	}
	t.Setenv("API_SWITCH_DATA_DIR", p.Data)
	for _, key := range []string{"CODEX_HOME", "DSH_HOME", "CLAUDE_HOME"} {
		t.Run(key, func(t *testing.T) {
			for _, dir := range []string{p.Data, filepath.Join(p.Data, "backups", "nested")} {
				t.Setenv(key, dir)
				if _, err := env.Resolve(); err != env.ErrEscape {
					t.Fatalf("client in private tree: %v", err)
				}
			}
			t.Setenv(key, p.Data+"-sibling")
			_, err := env.Resolve()
			testkit.Must(t, err)
		})
	}
}

func TestLinkedClientFile(t *testing.T) {
	p := testkit.Sandbox(t)
	testkit.Must(t, os.MkdirAll(p.Data, 0700))
	testkit.Must(t, os.MkdirAll(filepath.Dir(p.Codex), 0700))
	testkit.Must(t, os.WriteFile(p.Codex, []byte("# keep"), 0600))
	testkit.Must(t, os.Link(p.Codex, filepath.Join(p.Data, "profiles.json")))
	if _, err := env.Resolve(); err != env.ErrEscape {
		t.Fatalf("linked profile store: %v", err)
	}
}

func TestAliasedDataDirectory(t *testing.T) {
	p := testkit.Sandbox(t)
	home := filepath.Dir(p.Claude)
	testkit.Must(t, os.MkdirAll(home, 0700))
	if err := os.Symlink(home, p.Data); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	// Exercise production link resolution with all overrides still in t.TempDir.
	t.Setenv("API_SWITCH_SANDBOX_ROOT", "")
	if _, err := env.Resolve(); err != env.ErrEscape {
		t.Fatalf("aliased data directory before first save: %v", err)
	}
}
