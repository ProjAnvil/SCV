package main

import (
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
)

// Only direct module-level bindings are evidence of a FastAPI router.
func (s *source) findRouters(root *ts.Node) {
	constructors := map[string]bool{}
	s.routers = map[string]bool{}
	for n := range children(root) {
		switch n.Type(s.lang) {
		case "import_from_statement":
			if s.get(n, "module_name") == "fastapi" {
				for name := range children(n) {
					if text := s.text(name); text == "FastAPI" || text == "APIRouter" {
						constructors[text] = true
					}
				}
			}
		case "assignment", "expression_statement":
			assign := n
			if n.Type(s.lang) == "expression_statement" {
				assign = s.child(n, "assignment")
			}
			right := s.field(assign, "right")
			if right != nil && right.Type(s.lang) == "call" && constructors[s.get(right, "function")] {
				s.routers[s.get(assign, "left")] = true
			}
		}
	}
}

func (s *source) route(n *ts.Node, sym props) {
	parent := n.Parent()
	if parent == nil || parent.Type(s.lang) != "decorated_definition" {
		return
	}
	for decorator := range children(parent) {
		if decorator.Type(s.lang) != "decorator" {
			continue
		}
		call := s.child(decorator, "call")
		router, verb, _ := strings.Cut(s.get(call, "function"), ".")
		if !s.routers[router] || !slices.Contains([]string{"get", "put", "post", "patch", "delete", "options", "head"}, verb) {
			continue
		}
		args := s.field(call, "arguments")
		if args == nil || args.NamedChildCount() == 0 {
			continue
		}
		arg := args.NamedChild(0)
		if arg.Type(s.lang) != "string" {
			continue
		}
		path := strings.Trim(s.text(arg), `"'`)
		if !strings.HasPrefix(path, "/") {
			continue
		}
		sym["route"] = strings.ToUpper(verb) + " " + path
		sym["framework"] = "fastapi"
		s.routes = true
		return
	}
}
