package main

import (
	"maps"
	"slices"
	"strings"
)

type props = map[string]any
type node struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Props props  `json:"props"`
}
type edge struct {
	Src   string `json:"srcKey"`
	Dst   string `json:"dstKey"`
	Label string `json:"label"`
	Props props  `json:"props"`
}
type graph struct {
	Nodes      []node `json:"nodes"`
	Edges      []edge `json:"edges"`
	Unresolved int    `json:"unresolved"`
	Meta       props  `json:"meta"`
}

type callID struct {
	lang, scope, name string
	arity             int
}
type call struct {
	id   callID
	src  string
	line int
}
type builder struct {
	graph
	index                       map[string]node
	byLang                      map[string]map[string]int
	methods                     map[callID][]string
	calls                       []call
	links                       []edge
	types                       map[string][]string
	dropped, collisions, misses int
	spring                      bool
	fastAPI, routes             bool
	beans                       []bean
	sites                       []site
	goTypes                     map[string]*goType
}

func newBuilder() *builder {
	return &builder{index: map[string]node{}, byLang: map[string]map[string]int{}, methods: map[callID][]string{}, types: map[string][]string{}, goTypes: map[string]*goType{}}
}

func (b *builder) add(key, label string, p props) bool {
	if _, ok := b.index[key]; ok {
		b.collisions++
		return false
	}
	n := node{key, label, p}
	b.index[key] = n
	b.Nodes = append(b.Nodes, n)
	if label != "Bean" {
		l := p["lang"].(string)
		if b.byLang[l] == nil {
			b.byLang[l] = map[string]int{"files": 0, "types": 0, "methods": 0, "call_edges": 0}
		}
		b.byLang[l][strings.ToLower(label)+"s"]++
		if label == "Type" {
			id := l + ":" + p["name"].(string)
			b.types[id] = append(b.types[id], key)
		}
	}
	return true
}
func (b *builder) link(src, dst, label string, p props) {
	b.links = append(b.links, edge{src, dst, label, p})
}
func (b *builder) emit(e edge) {
	if b.index[e.Src].Key == "" || b.index[e.Dst].Key == "" {
		b.dropped++
		return
	}
	b.Edges = append(b.Edges, e)
}

func (b *builder) finish() graph {
	unknown := b.goRelations()
	for _, e := range b.links {
		switch e.Label {
		case "IMPLEMENTS", "EXTENDS":
			if b.index[e.Dst].Key == "" {
				keys := b.types[e.Dst]
				if len(keys) != 1 {
					b.misses++
					continue
				}
				e.Dst = keys[0]
			}
		case "IMPORTS":
			if n := b.index[e.Dst]; n.Label == "Type" {
				e.Dst = "file:" + n.Props["path"].(string)
			}
			if b.index[e.Dst].Key == "" {
				for _, suffix := range []string{".ts", ".tsx", ".js", ".jsx", "/index.ts", "/index.js", "/__init__.py"} {
					if b.index[e.Dst+suffix].Key != "" {
						e.Dst += suffix
						break
					}
				}
			}
		}
		b.emit(e)
	}
	for _, c := range b.calls {
		keys := b.methods[c.id]
		if len(keys) != 1 {
			b.misses++
			continue
		}
		b.emit(edge{c.src, keys[0], "CALLS", props{"line": c.line, "kind": "direct"}})
		b.byLang[c.id.lang]["call_edges"]++
	}
	var extensions []string
	if b.routes {
		extensions = append(extensions, "fastapi")
	}
	if b.spring && b.byLang["java"] != nil {
		extensions = append(extensions, "springboot")
		b.inject()
	}
	counts := props{"by_lang": b.byLang, "key_collisions": b.collisions, "dropped_edges": b.dropped, "unresolved_refs": b.misses, "go_unverifiable_satisfaction": unknown}
	for _, k := range []string{"files", "types", "methods", "call_edges"} {
		total := 0
		for _, slot := range b.byLang {
			total += slot[k]
		}
		counts[k] = total
	}
	imports, injections, ambiguous := 0, 0, 0
	for _, e := range b.Edges {
		switch e.Label {
		case "IMPORTS":
			imports++
		case "INJECTS":
			injections++
			if e.Props["ambiguous"] == true {
				ambiguous++
			}
		}
	}
	counts["import_edges"] = imports
	b.Meta = props{"engine": "gotreesitter", "languages": slices.Sorted(maps.Keys(b.byLang)), "extensions": extensions, "structure": counts, "beans": len(b.beans), "inject_edges": injections, "ambiguous": ambiguous}
	return b.graph
}
