package codex

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"bytes"
	"encoding/json"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// An edit replaces only the raw token, or a complete assignment for Clear.
// The parser handles quoted/dotted keys, multiline values and inline comments.
type edit struct {
	start, end int
	value      string
}
type block struct {
	end    int
	found  bool
	tokens map[string]unstable.Range
}

func scan(src []byte, id string) ([2]block, error) {
	var blocks [2]block
	for i := range blocks {
		blocks[i] = block{len(src), i == 0, make(map[string]unstable.Range)}
	}
	current := 0
	var parser unstable.Parser
	parser.Reset(src)
	for parser.NextExpression() {
		n := parser.Expression()
		var keys []string
		var offset int
		for it := n.Key(); it.Next(); {
			if len(keys) == 0 {
				offset = int(it.Node().Raw.Offset)
			}
			keys = append(keys, string(it.Node().Data))
		}
		if n.Kind == unstable.Table || n.Kind == unstable.ArrayTable {
			if current >= 0 {
				blocks[current].end = bytes.LastIndexByte(src[:offset], '\n') + 1
			}
			current = -1
			if len(keys) == 2 && keys[0] == "model_providers" && keys[1] == id {
				if blocks[1].found || n.Kind != unstable.Table {
					return blocks, adapters.ErrConflict
				}
				current = 1
				blocks[1].found = true
			}
			continue
		}
		if current < 0 || n.Kind != unstable.KeyValue {
			continue
		}
		if current == 0 && keys[0] == "model_providers" {
			return blocks, adapters.ErrConflict
		}
		if len(keys) != 1 {
			continue
		}
		v := n.Value()
		if v.Kind == unstable.String || v.Kind == unstable.Bool {
			blocks[current].tokens[keys[0]] = v.Raw
		}
	}
	if parser.Error() != nil {
		return blocks, adapters.ErrSyntax
	}
	return blocks, nil
}

func literal(v any) string {
	// JSON strings and booleans are also valid TOML basic literals.
	data, _ := json.Marshal(v)
	return string(data)
}
func render(src []byte, id string, values [2]map[string]any, changes [2]map[string]any) ([]byte, error) {
	blocks, err := scan(src, id)
	if err != nil {
		return nil, err
	}
	if values[1] != nil && !blocks[1].found {
		return nil, adapters.ErrConflict
	}
	nl := "\n"
	if bytes.Contains(src, []byte("\r\n")) {
		nl = "\r\n"
	}
	var edits []edit
	for i, b := range blocks {
		var add strings.Builder
		if !b.found {
			add.WriteString("[model_providers." + literal(id) + "]" + nl)
		}
		var names []string
		for key := range changes[i] {
			names = append(names, key)
		}
		sort.Strings(names)
		for _, key := range names {
			v := changes[i][key]
			token, exists := b.tokens[key]
			if !exists {
				if _, ok := values[i][key]; ok {
					return nil, adapters.ErrConflict
				}
				if v != nil {
					add.WriteString(key + " = " + literal(v) + nl)
				}
				continue
			}
			start := int(token.Offset)
			end := start + int(token.Length)
			if v == nil {
				start = bytes.LastIndexByte(src[:start], '\n') + 1
				if next := bytes.IndexByte(src[end:], '\n'); next >= 0 {
					end += next + 1
				} else {
					end = len(src)
				}
				edits = append(edits, edit{start, end, ""})
			} else {
				edits = append(edits, edit{start, end, literal(v)})
			}
		}
		if add.Len() > 0 {
			edits = append(edits, edit{b.end, b.end, add.String()})
		}
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out bytes.Buffer
	pos := 0
	for _, e := range edits {
		if e.start < pos {
			return nil, adapters.ErrConflict
		}
		out.Write(src[pos:e.start])
		if e.start == e.end && out.Len() > 0 && out.Bytes()[out.Len()-1] != '\n' {
			out.WriteString(nl)
		}
		out.WriteString(e.value)
		pos = e.end
	}
	out.Write(src[pos:])
	return out.Bytes(), nil
}
