package backup

import (
	"github.com/NekoKlee/api-switch/internal/security"
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

// Only show owned field names. Unknown values, comments, credential references
// and continuation lines may themselves contain secrets not in the registry.
var owned = regexp.MustCompile(`^\s*[- ]*["']?(model_provider|model|name|wire_api|base_url|experimental_bearer_token|requires_openai_auth|env_key|ANTHROPIC_(?:AUTH_TOKEN|API_KEY|BASE_URL|MODEL)|apiKeyEnv|baseURL|displayName|api|provider|id|reasoningEffort[s]?|input|contextWindow|maxTokens)["']?\s*[:=]`)

func Diff(old, next []byte, registry *security.SecretRegistry) string {
	var out strings.Builder
	lines := func(src []byte) [][]byte {
		if src == nil {
			return nil
		}
		return bytes.Split(src, []byte("\n"))
	}
	a, b := lines(old), lines(next)
	show := func(sign string, index int, line []byte) {
		field := "…"
		if match := owned.FindSubmatch(line); match != nil {
			field = string(match[1])
		}
		fmt.Fprintf(&out, "%s%d %s ****\n", sign, index+1, field)
	}
	for i := 0; i < max(len(a), len(b)); i++ {
		if i < len(a) && i < len(b) && bytes.Equal(a[i], b[i]) {
			continue
		}
		if i < len(a) {
			show("-", i, a[i])
		}
		if i < len(b) {
			show("+", i, b[i])
		}
	}
	return registry.Redact(out.String())
}
