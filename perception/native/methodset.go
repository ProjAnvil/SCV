package main

import (
	"maps"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
)

type goMethod struct {
	signature string
	pointer   bool
}

type goType struct {
	pkg                                string
	iface, unknown, visiting, complete bool
	embeds                             map[string]bool
	methods                            map[string]goMethod
}

func (s *source) goDeclaration(key, kind string, n *ts.Node) {
	t := &goType{pkg: s.module, iface: kind == "interface", embeds: map[string]bool{}, methods: map[string]goMethod{}}
	s.goTypes[key] = t
	if !t.iface {
		n = s.child(n, "field_declaration_list")
	}
	for c := range children(n) {
		switch c.Type(s.lang) {
		case "field_declaration":
			if s.field(c, "name") != nil {
				continue
			}
		case "type_elem":
		default:
			continue
		}
		name, pointer := strings.CutPrefix(s.text(c), "*")
		target := s.typeKey(name)
		t.embeds[target] = pointer
		s.link(key, target, "EXTENDS", props{"kind": "declared"})
	}
}

// Compute method sets from source declarations only. Unknown embeds and
// ambiguous promotions cannot prove interface satisfaction.
func (b *builder) expand(t *goType) {
	if t.complete {
		return
	}
	t.visiting = true
	promoted := map[string]goMethod{}
	for key, pointer := range t.embeds {
		base := b.goTypes[key]
		if base == nil || base.visiting {
			t.unknown = true
			continue
		}
		b.expand(base)
		t.unknown = t.unknown || base.unknown
		for name, m := range base.methods {
			if _, direct := t.methods[name]; direct {
				continue
			}
			if pointer {
				m.pointer = false
			}
			if prev, dup := promoted[name]; dup && (!t.iface || prev != m) {
				t.unknown = true
				m = goMethod{}
			}
			promoted[name] = m
		}
	}
	maps.Copy(t.methods, promoted)
	t.visiting = false
	t.complete = true
}

func (b *builder) goRelations() int {
	if len(b.goTypes) == 0 {
		return 0
	}
	for _, n := range b.Nodes {
		if n.Label != "Method" || n.Props["lang"] != "go" {
			continue
		}
		owner, _ := n.Props["owner"].(string)
		if t := b.goTypes[owner]; t != nil {
			_, sig, _ := strings.Cut(n.Key, "#")
			t.methods[n.Props["name"].(string)] = goMethod{sig + n.Props["returns"].(string), n.Props["receiver"] == "pointer"}
		}
	}
	keys := slices.Sorted(maps.Keys(b.goTypes))
	interfaces := map[string][]string{}
	for _, key := range keys {
		t := b.goTypes[key]
		b.expand(t)
		if t.iface && !t.unknown && len(t.methods) > 0 {
			interfaces[t.pkg] = append(interfaces[t.pkg], key)
		}
	}
	unknown := 0
	for _, key := range keys {
		t := b.goTypes[key]
		if t.iface {
			continue
		}
		for _, target := range interfaces[t.pkg] {
			receiver := "value"
			for name, want := range b.goTypes[target].methods {
				got := t.methods[name]
				if got.signature != want.signature {
					receiver = ""
					break
				}
				if got.pointer {
					receiver = "pointer"
				}
			}
			if receiver != "" {
				b.link(key, target, "IMPLEMENTS", props{"kind": "method-set", "receiver": receiver})
			} else if t.unknown {
				unknown++
			}
		}
	}
	return unknown
}
