package dsh

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"errors"
	"slices"
	"strings"
)

var ErrDisabled = errors.New("ERR_DSH_PLUGIN_DISABLED")
var dependencies = map[string]string{
	"llm-pi-ai": "llm-pi-ai", "agent-default-model": "agent-default-model",
	"credentials": "credentials-local", "llm": "llm", "agent-loop": "agent-loop",
}
var ErrIdentity = errors.New("ERR_DSH_PLUGIN_IDENTITY")

func flag(n *node, key string) (bool, error) {
	v := get(n, key)
	if v == nil {
		return false, nil
	}
	if v.ShortTag() != "!!bool" {
		return false, ErrIdentity
	}
	return strings.EqualFold(v.Value, "true"), nil
}

// Cordis overlays have two namespaces: insert.id names the parent group,
// while the IDs of inserted children identify actual plugin instances.
// Preserve the original tree and collect pointers to every route consumer.
func composition(root *node) (map[string]*node, *node, error) {
	entries := map[string]*node{}
	flat := &node{Kind: sequence}
	var visit func(*node, bool, bool) error
	visit = func(list *node, nested, inactive bool) error {
		if list.Kind != sequence {
			return invalid
		}
		for _, row := range list.Content {
			if row.Kind != mapping {
				return invalid
			}
			id := value(row, "id")
			name := value(row, "name")
			if raw := get(row, "id"); raw != nil && (raw.ShortTag() != "!!str" || id == "") {
				return invalid
			}
			if children := get(row, "insert"); children != nil {
				if dependencies[id] != "" || get(row, "config") != nil || name != "" {
					return ErrIdentity
				}
				if err := visit(children, true, inactive); err != nil {
					return err
				}
				continue
			}
			if id == "" && !nested {
				return invalid
			}
			if id != "" {
				if entries[id] != nil {
					return invalid
				}
				entries[id] = row
			}
			flat.Content = append(flat.Content, row)
			if inactive && independent(row) {
				return ErrDisabled
			}
			for target, module := range dependencies {
				canonical := "@deepseek-ai/dsh-" + module
				if id != target && name != canonical {
					continue
				}
				if nested || id != target || get(row, "name") != nil && name != canonical {
					return ErrIdentity
				}
				disabled, err := flag(row, "disabled")
				if err != nil {
					return err
				}
				if disabled || inactive {
					return ErrDisabled
				}
				group, err := flag(row, "group")
				if err != nil || group {
					return ErrIdentity
				}
				cfg := get(row, "config")
				if cfg != nil && cfg.Kind != mapping {
					return invalid
				}
				if target == "credentials" && (get(cfg, "path") != nil || get(cfg, "dshHome") != nil) {
					return ErrIdentity
				}
			}
			cfg := get(row, "config")
			if cfg != nil && cfg.Kind == sequence {
				// A group patch may omit group:true if inherited from the base tree.
				if get(row, "group") != nil || name == "" || name == "group" {
					disabled, flagErr := flag(row, "disabled")
					if err := visit(cfg, true, inactive || disabled || flagErr != nil); err != nil {
						return err
					}
				} else {
					// A named plugin's ordinary list config is opaque unless it embeds
					// identifiable Cordis rows. Never silently overlook a nested route.
					for _, v := range cfg.Content {
						if independent(v) || get(v, "insert") != nil || get(v, "group") != nil {
							return ErrIdentity
						}
					}
				}
			}
		}
		return nil
	}
	err := visit(root, false, false)
	return entries, flat, err
}

func activeProvider(flat, providers *node, id string) *node {
	for _, row := range flat.Content {
		if independent(row) && value(get(row, "config"), "provider") == id {
			return get(row, "config")
		}
	}
	return get(providers, id)
}

// Match the request-time fallback: an absent agent effort inherits the
// provider default. Do not change that shared default to fix one model.
func checkEffective(cfg, provider *node) error {
	if cfg == nil || provider == nil {
		return nil
	}
	models, err := index(get(provider, "models"))
	if err != nil {
		return err
	}
	if len(models) == 0 {
		return nil
	}
	model := models[value(cfg, "model")]
	if model == nil {
		return adapters.ErrConflict
	}
	selected := value(cfg, "reasoningEffort")
	if selected == "" {
		selected = value(provider, "reasoning")
	}
	if selected == "" {
		return nil
	}
	keys, err := enabled(model)
	if err != nil {
		return err
	}
	if len(keys) == 0 && selected == "off" || slices.Contains(keys, selected) {
		return nil
	}
	return errEffort
}
