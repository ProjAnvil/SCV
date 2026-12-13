package main

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	ts "github.com/odvcencio/gotreesitter"
)

type bean struct {
	key, typ string
	primary  bool
}
type site struct{ src, typ, via, qualifier, wraps, at string }

func (s *source) annotations(n *ts.Node) map[string]string {
	a := map[string]string{}
	for c := range children(s.child(n, "modifiers")) {
		switch c.Type(s.lang) {
		case "marker_annotation", "annotation":
			name := s.get(c, "name")
			if strings.Contains(name, ".") && !strings.HasPrefix(name, "org.springframework.") && !strings.HasPrefix(name, "jakarta.") && !strings.HasPrefix(name, "javax.") {
				continue
			}
			key := raw(name)
			if fqn := s.imports[key]; fqn != "" && !strings.HasPrefix(fqn, "org.springframework.") && !strings.HasPrefix(fqn, "jakarta.") && !strings.HasPrefix(fqn, "javax.") {
				continue
			}
			a[key] = s.get(c, "arguments")
		}
	}
	return a
}

func quoted(args string) string {
	_, tail, ok := strings.Cut(args, `"`)
	if !ok {
		return ""
	}
	v, _, _ := strings.Cut(tail, `"`)
	return v
}
func has(a map[string]string, k string) bool { _, ok := a[k]; return ok }
func wired(a map[string]string) bool {
	return has(a, "Autowired") || has(a, "Inject") || has(a, "Resource")
}

func (s *source) register(n *ts.Node, name, typ, kind string, a map[string]string) string {
	_, primary := a["Primary"]
	key := "bean:" + name
	p := s.symbol(n, name)
	p["beanName"], p["type"], p["stereotype"], p["primary"], p["source"] = name, typ, kind, primary, s.at(n)
	var conditions []string
	for k, v := range a {
		if k == "Profile" || strings.HasPrefix(k, "Conditional") {
			conditions = append(conditions, "@"+k+v)
		}
	}
	if len(conditions) > 0 {
		slices.Sort(conditions)
		p["conditions"] = strings.Join(conditions, "; ")
	}
	if !s.add(key, "Bean", p) {
		return ""
	}
	s.beans = append(s.beans, bean{key, typ, primary})
	return key
}

func (s *source) springType(n *ts.Node, key, name string) {
	a := s.annotations(n)
	owner := ""
	for _, kind := range []string{"RestController", "Controller", "Service", "Repository", "Component", "Configuration", "SpringBootApplication", "ConfigurationProperties"} {
		if !has(a, kind) {
			continue
		}
		r := []rune(name)
		if len(r) == 1 || !unicode.IsUpper(r[1]) {
			r[0] = unicode.ToLower(r[0])
		}
		id := string(r)
		if kind != "ConfigurationProperties" && kind != "SpringBootApplication" {
			id = cmp.Or(quoted(a[kind]), id)
		}
		owner = s.register(n, id, strings.TrimPrefix(key, "type:"), kind, a)
		break
	}
	if owner == "" {
		return
	}
	body := s.field(n, "body")
	ctors := 0
	for c := range children(body) {
		if c.Type(s.lang) == "constructor_declaration" {
			ctors++
		}
	}
	for c := range children(body) {
		ann := s.annotations(c)
		src, via := owner, ""
		switch c.Type(s.lang) {
		case "constructor_declaration":
			if ctors == 1 || wired(ann) {
				via = "constructor"
			}
		case "field_declaration":
			if wired(ann) {
				s.dependency(src, "field", c)
			} else if ctors == 0 && (has(a, "RequiredArgsConstructor") && strings.Contains(s.text(s.child(c, "modifiers")), "final") || has(a, "AllArgsConstructor")) {
				s.dependency(src, "constructor", c)
			}
		case "method_declaration":
			if has(ann, "Bean") {
				via = "beanMethod"
				name := cmp.Or(quoted(ann["Bean"]), s.get(c, "name"))
				typ := strings.TrimPrefix(s.typeKey(raw(s.get(c, "type"))), "type:")
				src = s.register(c, name, typ, "@Bean", ann)
			} else if wired(ann) {
				via = "setter"
			}
		}
		if via != "" && src != "" {
			for p := range children(s.field(c, "parameters")) {
				s.dependency(src, via, p)
			}
		}
	}
}

func (s *source) dependency(src, via string, n *ts.Node) {
	a := s.annotations(n)
	typ := s.get(n, "type")
	if typ == "" || has(a, "Value") {
		return
	}
	wrap := ""
	switch raw(typ) {
	case "Optional", "List", "Set", "Map", "Collection", "Provider", "ObjectProvider":
		if _, inner, ok := strings.Cut(typ, "<"); ok {
			wrap = raw(typ)
			if _, v, ok := strings.Cut(inner, ","); ok {
				inner = v
			}
			typ = strings.TrimSuffix(strings.TrimSpace(inner), ">")
		}
	}
	qualifier := cmp.Or(quoted(a["Qualifier"]), quoted(a["Resource"]))
	target := strings.TrimPrefix(s.typeKey(raw(typ)), "type:")
	s.sites = append(s.sites, site{src, target, via, qualifier, wrap, s.at(n)})
}

func (b *builder) inject() {
	bases := map[string][]string{}
	for _, e := range b.Edges {
		if e.Label == "IMPLEMENTS" || e.Label == "EXTENDS" {
			t := strings.TrimPrefix(e.Src, "type:")
			bases[t] = append(bases[t], strings.TrimPrefix(e.Dst, "type:"))
		}
	}
	providers := map[string][]bean{}
	for _, candidate := range b.beans {
		for _, typ := range append([]string{candidate.typ}, bases[candidate.typ]...) {
			providers[typ] = append(providers[typ], candidate)
		}
	}
	for _, dep := range b.sites {
		var matches, primaries []bean
		for _, candidate := range providers[dep.typ] {
			if dep.qualifier != "" && candidate.key != "bean:"+dep.qualifier {
				continue
			}
			if candidate.key == dep.src && dep.via == "beanMethod" {
				continue
			}
			matches = append(matches, candidate)
			if candidate.primary {
				primaries = append(primaries, candidate)
			}
		}
		many := slices.Contains([]string{"List", "Set", "Map", "Collection"}, dep.wraps)
		if !many && len(primaries) == 1 {
			matches = primaries
		}
		if len(matches) == 0 {
			b.Unresolved++
		}
		for _, target := range matches {
			p := props{"via": dep.via, "at": dep.at}
			if dep.wraps != "" {
				p["wraps"] = dep.wraps
			}
			if dep.qualifier != "" {
				p["qualifier"] = dep.qualifier
			}
			if !many && len(matches) > 1 {
				p["ambiguous"] = true
			}
			b.emit(edge{dep.src, target.key, "INJECTS", p})
		}
	}
}
