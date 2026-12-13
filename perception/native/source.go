package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"fmt"
	"iter"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	ts "github.com/odvcencio/gotreesitter"
)

type source struct {
	*builder
	lang                          *ts.Language
	data                          []byte
	name, path, file, module, sep string
	imports                       map[string]string
	routers                       map[string]bool
}

func children(n *ts.Node) iter.Seq[*ts.Node] {
	return func(yield func(*ts.Node) bool) {
		if n == nil {
			return
		}
		for i := range n.ChildCount() {
			if c := n.Child(i); c.IsNamed() && !yield(c) {
				return
			}
		}
	}
}
func (s *source) field(n *ts.Node, key string) *ts.Node {
	if n == nil {
		return nil
	}
	return n.ChildByFieldName(key, s.lang)
}
func (s *source) text(n *ts.Node) string {
	if n == nil {
		return ""
	}
	return n.Text(s.data)
}
func (s *source) get(n *ts.Node, key string) string { return s.text(s.field(n, key)) }
func (s *source) child(n *ts.Node, kinds ...string) *ts.Node {
	for c := range children(n) {
		if slices.Contains(kinds, c.Type(s.lang)) {
			return c
		}
	}
	return nil
}

var crateName = regexp.MustCompile(`(?m)^\s*name\s*=\s*["']([^"']+)["']`)

func (s *source) parse(root string, p *ts.Parser) error {
	tree, err := p.Parse(s.data)
	if err != nil {
		return err
	}
	defer tree.Release()
	n := tree.RootNode()
	s.imports = map[string]string{}
	s.module = strings.TrimSuffix(s.path, path.Ext(s.path))
	s.sep = "."
	switch s.name {
	case "java":
		s.module = strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(s.text(s.child(n, "package_declaration")), "package")), ";")
	case "go":
		s.module = strings.TrimSuffix(path.Dir(s.path), ".")
	case "python":
		s.module = strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(s.module, "src/"), "/__init__"), "/", ".")
	case "rust":
		s.sep = "::"
		if data, err := os.ReadFile(filepath.Join(root, "Cargo.toml")); err == nil {
			if m := crateName.FindSubmatch(data); m != nil {
				mod := strings.TrimPrefix(s.module, "src/")
				if mod == "lib" || mod == "main" {
					mod = ""
				}
				s.module = strings.TrimSuffix(string(m[1])+"::"+strings.ReplaceAll(strings.TrimSuffix(mod, "/mod"), "/", "::"), "::")
			}
		}
	case "javascript", "typescript":
		s.sep = "::"
	default:
		s.module = s.name + ":" + s.module
	}
	loc := bytes.Count(s.data, []byte("\n"))
	if len(s.data) > 0 && s.data[len(s.data)-1] != '\n' {
		loc++
	}
	s.add(s.file, "File", props{"name": path.Base(s.path), "lang": s.name, "language": s.name, "path": s.path, "loc": loc, "line": 1, "startByte": 0, "endByte": len(s.data), "sha256": fmt.Sprintf("%x", sha256.Sum256(s.data))})
	if s.name == "python" && s.fastAPI {
		s.findRouters(n)
	}
	s.walk(n, s.file)
	return nil
}

func (s *source) symbol(n *ts.Node, name string) props {
	body := s.field(n, "body")
	if body == nil {
		body = s.child(n, "class_body", "function_body", "declaration_list", "block", "body_statement", "field_declaration_list", "interface_body")
	}
	end := n.EndByte()
	if body != nil {
		end = body.StartByte()
	}
	line := n.StartPoint().Row + 1
	return props{"lang": s.name, "name": name, "path": s.path, "line": line, "loc": line, "signature": strings.TrimSpace(string(s.data[n.StartByte():end])), "startByte": n.StartByte(), "endByte": n.EndByte()}
}

func (s *source) typeKey(name string) string {
	if s.name == "java" {
		if target := s.imports[name]; target != "" {
			return "type:" + target
		}
		if s.module == "" {
			return "type:" + name
		}
	}
	return "type:" + s.module + s.sep + name
}

var typeKinds = map[string]string{
	"class_declaration": "class", "abstract_class_declaration": "class", "class_definition": "class", "class": "class", "record_declaration": "record",
	"interface_declaration": "interface", "enum_declaration": "enum", "annotation_type_declaration": "annotation",
	"type_spec": "type", "type_alias": "type_alias", "type_alias_declaration": "type_alias", "struct_declaration": "struct",
	"struct_item": "struct", "enum_item": "enum", "trait_item": "trait", "type_item": "type_alias", "trait_declaration": "trait", "module": "module", "object_declaration": "object",
}

func (s *source) walk(n *ts.Node, owner string) {
	k := n.Type(s.lang)
	if kind, ok := typeKinds[k]; ok && !(k == "module" && s.name == "python") {
		name := cmp.Or(s.get(n, "name"), s.text(s.child(n, "type_identifier", "identifier", "simple_identifier")))
		if name == "" {
			return
		}
		key := s.typeKey(name)
		if owner != s.file {
			key = owner + s.sep + name
		}
		sym := s.symbol(n, name)
		if k == "type_spec" {
			if typ := s.field(n, "type"); typ != nil {
				kind = strings.TrimSuffix(typ.Type(s.lang), "_type")
				if kind == "struct" || kind == "interface" {
					sym["signature"] = "type " + name + " " + kind
				}
			}
		}
		sym["kind"] = kind
		sym["modifiers"] = s.text(s.child(n, "modifiers"))
		if !s.add(key, "Type", sym) {
			return
		}
		s.link(owner, key, "CONTAINS", nil)
		owner = key
		if s.name == "go" && (kind == "interface" || kind == "struct") {
			s.goDeclaration(key, kind, s.field(n, "type"))
		}
		if s.name == "java" && s.spring {
			s.springType(n, key, name)
		}
		if s.name == "python" {
			for base := range children(s.field(n, "superclasses")) {
				s.base(key, s.text(base), "EXTENDS")
			}
		}
	}
	switch k {
	case "import_declaration", "import_statement", "import_from_statement":
		s.importFile(n)
		return
	case "superclass", "extends_interfaces", "extends_clause", "super_interfaces", "implements_clause", "extends_type_clause":
		label := "EXTENDS"
		if k == "super_interfaces" || k == "implements_clause" {
			label = "IMPLEMENTS"
		}
		list := cmp.Or(s.child(n, "type_list"), n)
		for base := range children(list) {
			if base.Type(s.lang) != "type_arguments" {
				s.base(owner, s.text(base), label)
			}
		}
		return
	case "impl_item":
		owner = s.typeKey(raw(s.get(n, "type")))
		if trait := s.get(n, "trait"); trait != "" {
			s.base(owner, trait, "IMPLEMENTS")
		}
	case "method_declaration", "method_definition", "method_signature", "method_elem", "constructor_declaration", "compact_constructor_declaration", "function_declaration", "function_definition", "function_item", "function_signature_item", "generator_function_declaration", "function_signature", "method", "singleton_method":
		s.method(n, owner, s.get(n, "name"))
		return
	case "variable_declarator":
		if v := s.field(n, "value"); v != nil && (v.Type(s.lang) == "arrow_function" || v.Type(s.lang) == "function_expression") {
			s.method(v, owner, s.get(n, "name"))
		}
		return
	}
	for c := range children(n) {
		s.walk(c, owner)
	}
}

func raw(name string) string {
	name, _, _ = strings.Cut(name, "<")
	if _, suffix, ok := strings.CutLast(name, "."); ok {
		name = suffix
	}
	return strings.TrimSpace(strings.TrimPrefix(name, ":"))
}

func (s *source) base(owner, name, label string) {
	name = raw(name)
	if name == "" || owner == s.file {
		return
	}
	target := s.name + ":" + name
	if s.name == "java" {
		target = s.typeKey(name)
	}
	s.link(owner, target, label, props{"kind": "declared"})
}

func (s *source) importFile(n *ts.Node) {
	var target string
	switch s.name {
	case "java":
		fqn := s.text(s.child(n, "scoped_identifier", "identifier"))
		if fqn == "" || s.child(n, "asterisk") != nil {
			return
		}
		s.imports[raw(fqn)] = fqn
		target = "type:" + fqn
	case "javascript", "typescript":
		spec := strings.Trim(s.get(n, "source"), `"'`)
		if !strings.HasPrefix(spec, ".") {
			return
		}
		target = "file:" + path.Join(path.Dir(s.path), spec)
	case "python":
		mod := cmp.Or(s.get(n, "module_name"), s.get(n, "name"))
		if mod == "" {
			return
		}
		if strings.HasPrefix(mod, ".") {
			mod = path.Join(path.Dir(s.path), strings.TrimPrefix(mod, "."))
		}
		target = "file:" + strings.ReplaceAll(mod, ".", "/") + ".py"
	default:
		return
	}
	s.link(s.file, target, "IMPORTS", nil)
}

func (s *source) params(n *ts.Node) []string {
	params := []string{}
	list := cmp.Or(s.field(n, "parameters"), s.child(n, "function_value_parameters"))
	if list == nil && s.field(n, "parameter") != nil {
		return []string{"?"}
	}
	for c := range children(list) {
		k := c.Type(s.lang)
		if k == "self_parameter" || strings.Contains(k, "comment") {
			continue
		}
		if s.name == "python" && len(params) == 0 && (s.text(c) == "self" || s.text(c) == "cls") {
			continue
		}
		t := s.get(c, "type")
		switch s.name {
		case "java", "typescript":
			t = raw(t)
		case "go":
			for i := 1; i < c.NamedChildCount()-1; i++ {
				params = append(params, t)
			}
		}
		params = append(params, cmp.Or(t, "?"))
	}
	return params
}

func (s *source) method(n *ts.Node, owner, name string) {
	if name == "" {
		name = s.text(s.child(n, "simple_identifier", "identifier"))
	}
	if name == "" {
		return
	}
	sym := s.symbol(n, name)
	receiver := ""
	if len(s.routers) > 0 {
		s.route(n, sym)
	}
	if s.name == "go" {
		if recv := s.field(n, "receiver"); recv != nil {
			param := recv.NamedChild(0)
			receiver = s.get(param, "name")
			t, _, _ := strings.Cut(s.get(param, "type"), "[")
			sym["receiver"] = "value"
			if strings.HasPrefix(t, "*") {
				sym["receiver"] = "pointer"
			}
			owner = s.typeKey(strings.TrimPrefix(t, "*"))
		}
	}
	params := s.params(n)
	var paramValue any = strings.Join(params, ",")
	if s.name == "python" || s.name == "javascript" {
		paramValue = len(params)
	}
	signature := fmt.Sprint(paramValue)
	if s.name == "java" {
		paramValue = params
	}
	scope := strings.TrimPrefix(owner, "type:")
	if owner == s.file {
		scope = s.module
	}
	key := "fn:" + scope + "#" + name + "(" + signature + ")"
	sym["owner"], sym["params"] = owner, paramValue
	sym["returns"] = strings.TrimSpace(strings.TrimPrefix(cmp.Or(s.get(n, "result"), s.get(n, "return_type"), s.get(n, "type")), ":"))
	if n.Type(s.lang) == "constructor_declaration" {
		sym["returns"] = name
	}
	words := strings.Fields(sym["signature"].(string))
	sym["static"] = slices.Contains(words, "static")
	sym["visibility"] = "public"
	r, _ := utf8.DecodeRuneInString(name)
	if slices.Contains(words, "private") || s.name == "go" && !unicode.IsUpper(r) || s.name == "python" && strings.HasPrefix(name, "_") {
		sym["visibility"] = "private"
	}
	if slices.Contains(words, "protected") {
		sym["visibility"] = "protected"
	}
	if !s.add(key, "Method", sym) {
		return
	}
	s.link(owner, key, "CONTAINS", nil)
	id := callID{s.name, scope, name, len(params)}
	s.methods[id] = append(s.methods[id], key)
	if body := cmp.Or(s.field(n, "body"), s.child(n, "function_body", "block", "body_statement")); body != nil {
		s.findCalls(body, key, scope, receiver)
	}
}

func (s *source) findCalls(n *ts.Node, key, scope, receiver string) {
	switch n.Type(s.lang) {
	case "call", "call_expression", "method_invocation":
		fn := s.field(n, "function")
		name := cmp.Or(s.get(n, "name"), s.get(n, "method"), s.text(fn))
		obj := s.get(n, "object")
		if prefix, suffix, ok := strings.CutLast(name, "."); ok {
			obj, name = prefix, suffix
		}
		target := scope
		if obj == "" && s.name != "java" && s.name != "csharp" {
			target = s.module
		}
		if obj == "" || obj == "self" || obj == "this" || obj == receiver {
			arity := 0
			if args := s.field(n, "arguments"); args != nil {
				arity = args.NamedChildCount()
			}
			s.calls = append(s.calls, call{callID{s.name, target, name, arity}, key, int(n.StartPoint().Row) + 1})
		} else {
			s.misses++
		}
	}
	for c := range children(n) {
		s.findCalls(c, key, scope, receiver)
	}
}

func (s *source) at(n *ts.Node) string { return s.path + ":" + strconv.Itoa(int(n.StartPoint().Row)+1) }
