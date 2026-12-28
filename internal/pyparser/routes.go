package pyparser

import (
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"
)

// A route either points to a handler or mounts a second set of routes.
// Keep the original location at each level of an include.
type route struct {
	module                                   string
	router, prefix, handler, include, method string
	location                                 int
}

func argument(call *ts.Node, index int, key string, source []byte) *ts.Node {
	args := call.ChildByFieldName("arguments")
	if args == nil {
		return nil
	}
	for i := uint(0); i < args.NamedChildCount(); i++ {
		arg := args.NamedChild(i)
		switch arg.Kind() {
		case "comment":
			continue
		case "keyword_argument":
			if name := arg.ChildByFieldName("name"); name != nil && name.Utf8Text(source) == key {
				return arg.ChildByFieldName("value")
			}
		default:
			if index == 0 {
				return arg
			}
			index--
		}
	}
	return nil
}

func (m *module) literal(n *ts.Node) (string, bool) {
	if n == nil || n.Kind() != "string" {
		return "", false
	}
	text := m.text(n)
	if len(text) < 2 || (text[0] != '\'' && text[0] != '"') || text[len(text)-1] != text[0] || strings.Contains(text, "\\") || strings.HasPrefix(text, strings.Repeat(text[:1], 3)) {
		return "", false
	}
	return text[1 : len(text)-1], true
}

func (m *module) local(n *ts.Node) string {
	name := m.text(n)
	first, _, _ := strings.Cut(name, ".")
	if alias, ok := m.aliases[first]; ok {
		if alias == "" {
			return ""
		}
		return alias + strings.TrimPrefix(name, first)
	}
	return m.name + "." + name
}

func (m *module) django(call *ts.Node) {
	if m.local(call.ChildByFieldName("function")) != "django.urls.path" {
		return
	}
	pattern, ok := m.literal(argument(call, 0, "route", m.source))
	view := argument(call, 1, "view", m.source)
	if !ok || view == nil {
		m.unresolved(call, m.Units[0].ID, "Django path")
		return
	}
	r := route{router: m.name, prefix: "/" + strings.TrimPrefix(pattern, "/"), location: len(m.Units)}
	if view.Kind() == "call" && m.local(view.ChildByFieldName("function")) == "django.urls.include" {
		r.include, ok = m.literal(argument(view, 0, "arg", m.source))
		if !ok {
			m.unresolved(call, m.Units[0].ID, "Django include")
			return
		}
		m.dependency(r.include, uint32(call.StartPosition().Row+1))
	} else if view.Kind() == "call" && strings.HasSuffix(m.text(view.ChildByFieldName("function")), ".as_view") {
		r.handler = m.ref(view.ChildByFieldName("function").ChildByFieldName("object"), "")
	} else if view.Kind() == "identifier" || view.Kind() == "attribute" {
		r.handler = m.ref(view, "")
	} else {
		m.unresolved(call, m.Units[0].ID, "Django view")
		return
	}
	m.unit(call, "route", r.prefix, r.prefix)
	m.routes = append(m.routes, r)
}

func (m *module) router(n *ts.Node) {
	value := n.ChildByFieldName("right")
	if value == nil || value.Kind() != "call" {
		return
	}
	switch m.local(value.ChildByFieldName("function")) {
	case "fastapi.APIRouter", "fastapi.FastAPI", "fastapi.routing.APIRouter":
		if prefix, ok := m.prefix(value); ok {
			m.routers[m.text(n.ChildByFieldName("left"))] = prefix
		} else {
			m.unresolved(value, m.Units[0].ID, "FastAPI prefix")
		}
	}
}

func (m *module) prefix(call *ts.Node) (string, bool) {
	prefix := argument(call, -1, "prefix", m.source)
	if prefix == nil {
		return "", true
	}
	return m.literal(prefix)
}

func (m *module) includeRouter(call *ts.Node) {
	f := call.ChildByFieldName("function")
	if f == nil || f.Kind() != "attribute" || m.text(f.ChildByFieldName("attribute")) != "include_router" {
		return
	}
	name := m.text(f.ChildByFieldName("object"))
	base, ok := m.routers[name]
	if !ok {
		return
	}
	prefix, ok := m.prefix(call)
	router := argument(call, 0, "router", m.source)
	if !ok || router == nil || (router.Kind() != "identifier" && router.Kind() != "attribute") {
		m.unresolved(call, m.Units[0].ID, "FastAPI include")
		return
	}
	target := m.ref(router, "")
	m.routes = append(m.routes, route{router: m.name + "." + name, prefix: base + prefix, include: target, location: len(m.Units)})
	m.unit(call, "registration", name+".include_router", m.name+"."+name+".include_router")
}

func (m *module) decorators(n *ts.Node) {
	def := n.ChildByFieldName("definition")
	if def == nil || def.Kind() != "function_definition" {
		return
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		dec := n.NamedChild(i)
		if dec.Kind() != "decorator" {
			continue
		}
		call := dec.NamedChild(0)
		if call == nil || call.Kind() != "call" {
			continue
		}
		f := call.ChildByFieldName("function")
		if f == nil || f.Kind() != "attribute" {
			continue
		}
		name := m.text(f.ChildByFieldName("object"))
		base, ok := m.routers[name]
		if !ok {
			continue
		}
		method := strings.ToUpper(m.text(f.ChildByFieldName("attribute")))
		switch method {
		case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "TRACE", "OPTIONS":
		default:
			continue
		}
		pattern, ok := m.literal(argument(call, 0, "path", m.source))
		if !ok {
			m.unresolved(dec, m.Units[0].ID, "FastAPI path")
			continue
		}
		prefix := base + pattern
		m.routes = append(m.routes, route{router: m.name + "." + name, prefix: prefix, method: method, handler: m.ref(def.ChildByFieldName("name"), ""), location: len(m.Units)})
		symbol := method + " " + prefix
		// An unprefixed include can share the decorator's URL. Give the
		// mounted registration the qualified lookup; keep this local name
		// available for direct decorators and as a fallback.
		m.unit(dec, "route", symbol, "")
	}
}

func (m *module) linkRoutes(c catalog, routes map[string][]route) {
	for _, start := range m.routes {
		at := m.Units[start.location]
		seen := map[string]bool{}
		remaining := 512
		var chain []string
		var visit func(route, string, int)
		visit = func(r route, prefix string, depth int) {
			if depth > 16 || remaining == 0 || seen[r.router] {
				return
			}
			remaining--
			if depth != 0 {
				chain = append(chain, moduleID+r.module)
				defer func() { chain = chain[:len(chain)-1] }()
			}
			current := strings.TrimSuffix(prefix, "/") + r.prefix
			if r.include != "" {
				seen[r.router] = true
				for _, child := range routes[c.resolve(r.include)] {
					if remaining == 0 {
						break
					}
					visit(child, current, depth+1)
				}
				delete(seen, r.router)
				return
			}
			target := c.symbols[c.resolve(r.handler)]
			if target == "" {
				return
			}
			unit := at
			if depth != 0 {
				if r.method != "" {
					current = r.method + " " + current
				}
				unit.ID += "/" + current
				unit.Name, unit.QualifiedName, unit.Kind = current, current, "route"
				m.Units = append(m.Units, unit)
				for _, dependency := range chain {
					m.edge(unit.ID, dependency, "route_source", at.StartLine)
				}
			}
			m.edge(unit.ID, target, "registers", at.StartLine)
		}
		visit(start, "", 0)
	}
}
