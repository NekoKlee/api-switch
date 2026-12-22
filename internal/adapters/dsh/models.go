package dsh

import (
	"github.com/NekoKlee/api-switch/internal/protocol"
	"errors"
	"slices"
	"strconv"
	"strings"
)

var levels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
var errEffort = errors.New("ERR_REASONING_EFFORT")

func enabled(model *node) ([]string, error) {
	n := get(model, "reasoningEfforts")
	if n == nil || n.ShortTag() == "!!bool" && strings.EqualFold(n.Value, "false") {
		return nil, nil
	}
	if n.Kind != mapping {
		return nil, errEffort
	}
	var keys []string
	active := false
	for i := 0; i < len(n.Content); i += 2 {
		key, v := n.Content[i].Value, n.Content[i+1]
		if !slices.Contains(levels, key) {
			return nil, errEffort
		}
		if key != "off" || v.ShortTag() != "!!null" {
			if v.ShortTag() != "!!str" || strings.TrimSpace(v.Value) == "" {
				return nil, errEffort
			}
		}
		if key != "off" {
			active = true
		}
		keys = append(keys, key)
	}
	if !active {
		return nil, errEffort
	}
	return keys, nil
}

func updateModel(m *node, spec protocol.ModelSpec) error {
	if spec.Name != "" {
		put(m, "name", str(spec.Name))
	}
	for _, field := range []struct {
		name   string
		number int
	}{{"contextWindow", spec.ContextWindow}, {"maxTokens", spec.MaxTokens}} {
		if field.number < 0 {
			return invalid
		}
		if field.number > 0 {
			put(m, field.name, &node{Kind: scalar, Tag: "!!int", Value: strconv.Itoa(field.number)})
		}
	}
	if spec.Input != nil {
		if len(spec.Input) == 0 {
			return invalid
		}
		input := &node{Kind: sequence}
		for _, modality := range spec.Input {
			input.Content = append(input.Content, str(modality))
		}
		put(m, "input", input)
	}
	if spec.Reasoning != "enabled" && spec.Efforts != nil {
		return errEffort
	}
	switch spec.Reasoning {
	case "", "unchanged":
	case "omit":
		remove(m, "reasoningEfforts")
	case "disabled":
		put(m, "reasoningEfforts", &node{Kind: scalar, Tag: "!!bool", Value: "false"})
	case "enabled":
		efforts := &node{Kind: mapping}
		for _, level := range levels {
			if v, ok := spec.Efforts[level]; ok {
				if v == nil {
					put(efforts, level, &node{Kind: scalar, Tag: "!!null", Value: "null"})
				} else {
					put(efforts, level, str(*v))
				}
			}
		}
		if len(efforts.Content) != 2*len(spec.Efforts) {
			return errEffort
		}
		put(m, "reasoningEfforts", efforts)
	default:
		return errEffort
	}
	_, err := enabled(m)
	return err
}

var ErrCompat = errors.New("ERR_DSH_PROTOCOL_COMPAT")

// Retain every existing compat option. On a protocol change only the common
// subset is portable. The installed plugin checks the full result separately.
func checkProtocolChange(provider *node, next protocol.ProtocolKind) error {
	if value(provider, "api") == string(next) {
		return nil
	}
	nodes := []*node{provider}
	if models := get(provider, "models"); models != nil {
		nodes = append(nodes, models.Content...)
	}
	for _, entry := range nodes {
		compat := get(entry, "compat")
		if compat == nil {
			continue
		}
		if compat.Kind != mapping {
			return ErrCompat
		}
		for i := 0; i < len(compat.Content); i += 2 {
			switch compat.Content[i].Value {
			case "supportsDeveloperRole", "supportsStrictMode", "promptCacheKeyMode", "supportsLongCacheRetention":
			default:
				return ErrCompat
			}
		}
	}
	return nil
}

var ErrCatalog = errors.New("ERR_DSH_INHERITED_CATALOG")

func checkCatalog(provider *node) error {
	overrides := get(provider, "modelOverrides")
	if overrides == nil {
		return nil
	}
	if overrides.Kind != mapping {
		return invalid
	}
	models := get(provider, "models")
	if len(overrides.Content) > 0 && models != nil && len(models.Content) > 0 {
		return ErrCatalog
	}
	return nil
}

func mergeModels(provider *node, c protocol.ClientCapability) (*node, string, error) {
	if err := checkCatalog(provider); err != nil {
		return nil, "", err
	}
	if overrides := get(provider, "modelOverrides"); overrides != nil && len(overrides.Content) > 0 {
		return nil, "", ErrCatalog
	}
	models, err := ensure(provider, "models", sequence)
	if err != nil {
		return nil, "", err
	}
	byID, err := index(models)
	if err != nil {
		return nil, "", err
	}
	seen := map[string]bool{}
	preferred := ""
	specs := slices.Clone(c.ExtraModels)
	if !slices.ContainsFunc(specs, func(s protocol.ModelSpec) bool { return s.ID == c.ModelID }) {
		specs = append(specs, protocol.ModelSpec{ID: c.ModelID})
	}
	for _, spec := range specs {
		if strings.TrimSpace(spec.ID) == "" || seen[spec.ID] {
			return nil, "", invalid
		}
		seen[spec.ID] = true
		m := byID[spec.ID]
		if m == nil {
			m = &node{Kind: mapping}
			put(m, "id", str(spec.ID))
			models.Content = append(models.Content, m)
			byID[spec.ID] = m
		}
		if err := updateModel(m, spec); err != nil {
			return nil, "", err
		}
		if spec.ID == c.ModelID {
			preferred = spec.Preferred
		}
	}
	return byID[c.ModelID], preferred, nil
}

func setDefault(cfg, model *node, id, preferred string) error {
	keys, err := enabled(model)
	if err != nil {
		return err
	}
	put(cfg, "provider", str(id))
	put(cfg, "model", str(value(model, "id")))
	if preferred != "" && !slices.Contains(keys, preferred) {
		return errEffort
	}
	if len(keys) == 0 {
		remove(cfg, "reasoningEffort")
		return nil
	}
	if preferred == "" {
		preferred = value(cfg, "reasoningEffort")
	}
	if !slices.Contains(keys, preferred) {
		for _, key := range keys {
			if key != "off" {
				preferred = key
				break
			}
		}
	}
	put(cfg, "reasoningEffort", str(preferred))
	return nil
}
