package dsh

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"bytes"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type node = yaml.Node

const (
	mapping  = yaml.MappingNode
	sequence = yaml.SequenceNode
	scalar   = yaml.ScalarNode
)

var invalid = adapters.ErrSyntax
var validRef = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")

func get(n *node, key string) *node {
	if n == nil || n.Kind != mapping {
		return nil
	}
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}
func value(n *node, key string) string {
	if v := get(n, key); v != nil {
		return v.Value
	}
	return ""
}
func str(s string) *node { return &node{Kind: scalar, Tag: "!!str", Value: s} }
func put(n *node, key string, v *node) {
	if old := get(n, key); old != nil {
		v.HeadComment = old.HeadComment
		v.FootComment = old.FootComment
		v.LineComment = old.LineComment
		if old.Kind == v.Kind && old.Tag == v.Tag {
			v.Style = old.Style
		}
		*old = *v
		return
	}
	n.Content = append(n.Content, str(key), v)
}
func remove(n *node, key string) {
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
			return
		}
	}
}
func ensure(n *node, key string, kind yaml.Kind) (*node, error) {
	if n == nil || n.Kind != mapping {
		return nil, invalid
	}
	if v := get(n, key); v != nil {
		if v.Kind != kind {
			return nil, invalid
		}
		return v, nil
	}
	child := &node{Kind: kind}
	put(n, key, child)
	return child, nil
}
func check(n *node) error {
	// Alias mutation or YAML merge inheritance would affect multiple owners.
	if n.Kind == yaml.AliasNode {
		return adapters.ErrConflict
	}
	seen := map[string]bool{}
	for i, v := range n.Content {
		if n.Kind == mapping && i%2 == 0 {
			if v.Kind != scalar || v.ShortTag() != "!!str" || seen[v.Value] {
				return invalid
			}
			seen[v.Value] = true
		}
		if err := check(v); err != nil {
			return err
		}
	}
	return nil
}
func parse(b []byte, kind yaml.Kind) (*node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	var doc node
	err := dec.Decode(&doc)
	if err == io.EOF {
		n := &node{Kind: kind, HeadComment: strings.TrimSpace(string(b))}
		if kind == mapping {
			put(n, "version", &node{Kind: scalar, Tag: "!!int", Value: "1"})
			put(n, "refs", &node{Kind: mapping})
		}
		return n, nil
	}
	if err != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != kind || dec.Decode(new(node)) != io.EOF {
		return nil, invalid
	}
	root := doc.Content[0]
	if err := check(root); err != nil {
		return nil, err
	}
	if kind == mapping {
		if len(root.Content) == 0 {
			put(root, "version", &node{Kind: scalar, Tag: "!!int", Value: "1"})
		}
		if value(root, "version") != "1" || get(root, "version").ShortTag() != "!!int" {
			return nil, invalid
		}
		refs, err := ensure(root, "refs", mapping)
		if err != nil {
			return nil, invalid
		}
		for i := 0; i < len(refs.Content); i += 2 {
			val := refs.Content[i+1]
			if !validRef.MatchString(refs.Content[i].Value) || val.ShortTag() != "!!str" || val.Value == "" {
				return nil, invalid
			}
		}
	}
	return root, nil
}
func index(n *node) (map[string]*node, error) {
	result := map[string]*node{}
	if n == nil {
		return result, nil
	}
	if n.Kind != sequence {
		return nil, invalid
	}
	for _, entry := range n.Content {
		id := get(entry, "id")
		if id == nil || id.ShortTag() != "!!str" || id.Value == "" || result[id.Value] != nil {
			return nil, invalid
		}
		result[id.Value] = entry
	}
	return result, nil
}
func plugin(rows *node, entries map[string]*node, id string) (*node, error) {
	row := entries[id]
	if row == nil {
		row = &node{Kind: mapping}
		put(row, "id", str(id))
		put(row, "name", str("@deepseek-ai/dsh-"+id))
		rows.Content = append(rows.Content, row)
		entries[id] = row
	}
	return ensure(row, "config", mapping)
}
func encode(n *node) ([]byte, error) {
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if enc.Encode(n) != nil || enc.Close() != nil {
		return nil, invalid
	}
	return out.Bytes(), nil
}
