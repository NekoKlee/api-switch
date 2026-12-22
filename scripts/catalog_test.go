package scripts

import (
	"github.com/NekoKlee/api-switch/internal/testkit"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"testing"
)

func TestInheritedReasoningFromInstalledCatalog(t *testing.T) {
	if !Available() {
		t.Skip("DeepSeek Harness installation not found; set DSH_INSTALL_DIR to run live DSH catalog integration tests")
	}
	paths := testkit.Sandbox(t)
	cmd := exec.CommandContext(t.Context(), executable(), "--expose-internals", "-e", `
 const path=require('path')
 const fs=require('fs')
 for(const layout of ['app.asar','app.asar.unpacked','app']){
   const file=path.join(path.dirname(process.execPath),'resources',layout,'dsh/node_modules/@earendil-works/pi-ai/dist/providers/all.js')
   if(!fs.existsSync(file))continue
   const models=require(file).getBuiltinModels('openai').filter(m=>m.reasoning)
   process.stdout.write(JSON.stringify([models.find(m=>m.thinkingLevelMap?.off===null)?.id,
     models.find(m=>m.thinkingLevelMap?.off!==null)?.id]))
   break
 }`)
	cmd.Env = append(os.Environ(), "ELECTRON_RUN_AS_NODE=1")
	output, err := cmd.Output()
	testkit.Must(t, err)
	var ids []string
	if json.Unmarshal(output, &ids) != nil || len(ids) != 2 || ids[0] == "" || ids[1] == "" {
		t.Fatal("missing catalog coverage")
	}
	for _, tc := range []struct {
		name, id, override string
		want               error
	}{
		{"forbidden_off", ids[0], "", ErrInvalid},
		{"explicit_false", ids[0], "\n            reasoningEfforts: false", nil},
		{"supported_off", ids[1], "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			quoted, _ := json.Marshal(tc.id)
			src := []byte(fmt.Sprintf(`- id: llm-pi-ai
  config:
    providers:
      openai:
        api: openai-responses
        reasoning: off
        models:
          - id: %s%s
- id: agent-default-model
  config: {provider: openai, model: %s}
`, quoted, tc.override, quoted))
			if err := VerifyPair(t.Context(), paths.Data, src, []byte("version: 1\nrefs: {}")); err != tc.want {
				t.Fatal("inherited capability mismatch", err)
			}
		})
	}
}
