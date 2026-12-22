package scripts

import (
	"github.com/NekoKlee/api-switch/internal/adapters/dsh"
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/locking"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Read one model name from this installation only. Do not persist a model
// choice, catalog or endpoint in source, logs or product defaults.
func TestRejectUntrustedExecutableWithoutResources(t *testing.T) {
	t.Setenv("DSH_INSTALL_DIR", "")
	dir := t.TempDir()
	fakeExe := dir + string(os.PathSeparator) + "DeepSeek Harness.exe"
	testkit.Must(t, os.WriteFile(fakeExe, []byte("not-electron"), 0o600))
	if got := findExecutable(dir); got != "" {
		t.Fatalf("accepted untrusted executable without resources layout: %s", got)
	}
}

func TestInstalledCatalogOverridesProtected(t *testing.T) {
	if !Available() {
		t.Skip("DeepSeek Harness installation not found; set DSH_INSTALL_DIR to run live DSH schema integration tests")
	}
	paths := testkit.Sandbox(t)
	cmd := exec.CommandContext(t.Context(), executable(), "--expose-internals", "-e", `
 const base = require('path').join(require('path').dirname(process.execPath),'resources');
 const fs = require('fs');
 for(const layout of ['app.asar','app.asar.unpacked','app']){
   const file = require('path').join(base,layout,'dsh/node_modules/@earendil-works/pi-ai/dist/models.generated.js');
   if(!fs.existsSync(file)) continue;
   const id = Object.keys(require(file).MODELS.openai)[0];
   if(id) { process.stdout.write(JSON.stringify(id)); break; }
 }`)
	cmd.Env = append(os.Environ(), "ELECTRON_RUN_AS_NODE=1")
	id, err := cmd.Output()
	testkit.Must(t, err)
	var model string
	if json.Unmarshal(id, &model) != nil || model == "" {
		t.Fatal("installed catalog unavailable")
	}
	src := []byte(fmt.Sprintf(`- id: llm-pi-ai
  config:
    providers:
      openai:
        baseURL: https://example.com/v1
        apiKeyEnv: SOLO
        modelOverrides:
          %s:
            maxTokens: 64
`, id))
	creds := []byte("version: 1\nrefs: {SOLO: preserved}\n")
	testkit.Must(t, fsx.Write(paths.Patch, src))
	testkit.Must(t, fsx.Write(paths.Credentials, creds))
	expected := []string{locking.Hash(src), locking.Hash(creds)}
	testkit.Must(t, VerifyPair(t.Context(), paths.Data, src, creds))
	change := testkit.Change(protocol.DSH)
	change.ID = "openai"
	change.Binding.ModelID = model
	if a, b, err := dsh.Patch(src, creds, change); err != dsh.ErrCatalog || a != nil || b != nil {
		t.Fatal("inherited catalog was replaced", err)
	}
	conflict := append(src, []byte(fmt.Sprintf("        models: [{id: %s}]\n", id))...)
	if _, err := dsh.Read(conflict, creds); err != dsh.ErrCatalog {
		t.Fatal("conflict not detected")
	}
	if VerifyPair(t.Context(), paths.Data, conflict, creds) != ErrInvalid {
		t.Fatal("conflicting models passed")
	}
	testkit.Must(t, locking.Check(paths.Patch, expected[0]))
	testkit.Must(t, locking.Check(paths.Credentials, expected[1]))
}

func TestCredentialsParserRejectsBadDocuments(t *testing.T) {
	if !Available() {
		t.Skip("DeepSeek Harness installation not found; set DSH_INSTALL_DIR to run live DSH schema integration tests")
	}
	paths := testkit.Sandbox(t)
	src := []byte("- id: llm-pi-ai\n  config: {}\n")
	for _, bad := range []string{"refs: {key: ''}", "refs: {bad-name: invalid}", "records: {malformed: 1}"} {
		creds := []byte(strings.Join([]string{"version: 1", bad, ""}, "\n"))
		if VerifyPair(t.Context(), paths.Data, src, creds) != ErrInvalid {
			t.Fatal("invalid credentials accepted")
		}
	}
}
