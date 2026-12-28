// Package pyparser builds a graph from captured source bytes. It never invokes
// a Python interpreter or resolves imports through the host environment.
package pyparser

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/syntax"
	ts "github.com/tree-sitter/go-tree-sitter"
	python "github.com/tree-sitter/tree-sitter-python/bindings/go"
)

type module struct {
	core.IndexedFile
	name    string
	source  []byte
	aliases map[string]string
	imports map[string]uint32
	calls   []reference
	routes  []route
	routers map[string]string
}

type reference struct {
	caller, target string
	line           uint32
}

type catalog struct {
	aliases map[string]string
	symbols map[string]string
}

func moduleName(file string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(file, "src/"), ".py")
	return strings.ReplaceAll(strings.TrimSuffix(name, "/__init__"), "/", ".")
}

func (s Snapshot) Parse(ctx context.Context, sources map[string][]byte, deleted []string) (map[string]core.IndexedFile, error) {
	parser := ts.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(ts.NewLanguage(python.Language())); err != nil {
		return nil, err
	}
	modules := []*module{}
	c := catalog{map[string]string{}, map[string]string{}}
	paths := map[string]string{}
	for file := range s.sources {
		paths[moduleName(file)] = file
	}
	for _, file := range deleted {
		delete(paths, moduleName(file))
	}
	queue := slices.Sorted(maps.Keys(sources))
	for _, file := range queue {
		paths[moduleName(file)] = file
	}
	queued := map[string]bool{}
	for _, file := range queue {
		queued[file] = true
	}
	for head := 0; head < len(queue); head++ {
		file := queue[head]
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, changed := sources[file]
		if !changed {
			data = []byte(s.sources[file])
		}
		m := &module{name: moduleName(file), source: data, aliases: map[string]string{}, routers: map[string]string{}, imports: map[string]uint32{}}
		m.File.Path = file
		tree, err := syntax.Parse(ctx, parser, m.source)
		if err != nil {
			return nil, err
		}
		if tree == nil {
			return nil, fmt.Errorf("could not parse %s", file)
		}
		m.unit(tree.RootNode(), "file", file, file)
		m.Units[0].ID = moduleID + m.name
		m.Units[0].StartLine = 1
		m.Units[0].Source = string(m.source)
		m.Units[0].EndLine = uint32(1 + strings.Count(strings.TrimSuffix(m.Units[0].Source, "\n"), "\n"))
		if tree.RootNode().HasError() {
			m.Warnings = append(m.Warnings, file+": incomplete Python syntax")
		}
		m.walk(tree.RootNode(), m.Units[0].ID, "")
		tree.Close()
		for _, name := range slices.Sorted(maps.Keys(m.imports)) {
			target := paths[name]
			m.edge(m.Units[0].ID, moduleID+name, "imports", m.imports[name])
			if target == "" {
				m.Edges[len(m.Edges)-1].Resolution = "unresolved"
				continue
			}
			if !queued[target] {
				queue = append(queue, target)
				queued[target] = true
			}
		}
		modules = append(modules, m)
		for key, value := range m.aliases {
			c.aliases[m.name+"."+key] = value
		}
		for _, u := range m.Units {
			if _, exists := c.symbols[u.QualifiedName]; exists {
				c.symbols[u.QualifiedName] = ""
			} else {
				c.symbols[u.QualifiedName] = u.ID
			}
		}
	}
	routes := map[string][]route{}
	for _, m := range modules {
		for _, r := range m.routes {
			r.module = m.name
			routes[r.router] = append(routes[r.router], r)
		}
	}
	files := map[string]core.IndexedFile{}
	for _, m := range modules {
		if _, changed := sources[m.File.Path]; !changed {
			continue
		}
		m.linkRoutes(c, routes)
		for _, call := range m.calls {
			if target := c.symbols[c.resolve(call.target)]; target != "" {
				m.edge(call.caller, target, "calls", call.line)
			}
		}
		files[m.File.Path] = m.IndexedFile
	}
	return files, nil
}

// Follow package re-exports as well as direct aliases. Bound cyclic imports.
func (c catalog) resolve(name string) string {
	for range 32 {
		prefix := name
		for prefix != "" {
			if binding, ok := c.aliases[prefix]; ok {
				name = binding + strings.TrimPrefix(name, prefix)
				break
			}
			dot := strings.LastIndexByte(prefix, '.')
			if dot < 0 {
				return name
			}
			prefix = prefix[:dot]
		}
	}
	return ""
}

func (m *module) text(n *ts.Node) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(m.source)
}

func (m *module) unit(n *ts.Node, kind, name, qualified string) string {
	id := fmt.Sprintf("py:%s:%d:%s", m.File.Path, n.StartByte(), qualified)
	m.Units = append(m.Units, core.CodeUnit{ID: id, Name: name, QualifiedName: qualified, Kind: kind, Language: "python", Extension: ".py", Path: m.File.Path, Source: m.text(n), StartLine: uint32(n.StartPosition().Row + 1), EndLine: uint32(n.EndPosition().Row + 1), Weight: 1})
	return id
}

func (m *module) edge(source, target, relation string, line uint32) {
	m.Edges = append(m.Edges, core.CodeEdge{SourceID: source, TargetID: target, Relation: relation, Resolution: "local", Path: m.File.Path, StartLine: line, EndLine: line})
}

func (m *module) unresolved(n *ts.Node, caller, reason string) {
	symbol := "unresolved " + reason
	id := m.unit(n, "unresolved", symbol, symbol)
	line := uint32(n.StartPosition().Row + 1)
	m.Edges = append(m.Edges, core.CodeEdge{SourceID: caller, TargetID: id, Relation: "unresolved", Resolution: "unresolved", Path: m.File.Path, StartLine: line, EndLine: line})
}

func (m *module) walk(n *ts.Node, caller, class string) {
	line := uint32(n.StartPosition().Row + 1)
	switch n.Kind() {
	case "assignment":
		m.router(n)
	case "decorated_definition":
		m.decorators(n)
	case "import_statement", "import_from_statement":
		m.bind(n)
		return
	case "function_definition", "class_definition":
		// Function-local imports shadow outer aliases and must not be
		// exported to sibling functions or other modules.
		parent := m.aliases
		m.aliases = maps.Clone(parent)
		defer func() { m.aliases = parent }()
		if params := n.ChildByFieldName("parameters"); params != nil {
			for i := uint(0); i < params.NamedChildCount(); i++ {
				param := params.NamedChild(i)
				if id := param.ChildByFieldName("name"); id != nil {
					param = id
				}
				for param != nil && param.Kind() != "identifier" {
					param = param.NamedChild(0)
				}
				if param != nil {
					// A parameter hides both imported and module-level names.
					m.aliases[m.text(param)] = ""
				}
			}
		}
		name := m.text(n.ChildByFieldName("name"))
		kind, owner := "function", m.name
		if class != "" {
			kind, owner = "method", class
		}
		if n.Kind() == "class_definition" {
			kind = "class"
			class = owner + "." + name
		}
		next := m.unit(n, kind, name, owner+"."+name)
		m.edge(caller, next, "contains", line)
		caller = next
	case "call":
		f := n.ChildByFieldName("function")
		if m.text(f) == "__import__" || m.local(f) == "importlib.import_module" {
			if _, ok := m.literal(argument(n, 0, "name", m.source)); !ok {
				m.unresolved(n, caller, "dynamic import")
			}
			return
		}
		m.django(n)
		m.includeRouter(n)
		if target := m.ref(n.ChildByFieldName("function"), class); target != "" {
			m.calls = append(m.calls, reference{caller, target, line})
		}
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		m.walk(n.NamedChild(i), caller, class)
	}
}

func (m *module) ref(n *ts.Node, class string) string {
	if n == nil {
		return ""
	}
	switch n.Kind() {
	case "identifier":
		name := m.text(n)
		if name == "self" || name == "cls" {
			return class
		}
		return m.local(n)
	case "attribute":
		if base := m.ref(n.ChildByFieldName("object"), class); base != "" {
			return base + "." + m.text(n.ChildByFieldName("attribute"))
		}
	case "call":
		return m.ref(n.ChildByFieldName("function"), class)
	}
	return ""
}

func (m *module) bind(n *ts.Node) {
	prefix := m.text(n.ChildByFieldName("module_name"))
	if strings.HasPrefix(prefix, ".") {
		pkg := strings.Split(m.name, ".")
		if path.Base(m.File.Path) != "__init__.py" {
			pkg = pkg[:len(pkg)-1]
		}
		rest := strings.TrimLeft(prefix, ".")
		up := len(prefix) - len(rest) - 1
		if up >= len(pkg) {
			return
		}
		prefix = strings.Join(pkg[:len(pkg)-up], ".")
		if rest != "" {
			prefix += "." + rest
		}
	}
	cursor := n.Walk()
	defer cursor.Close()
	for _, item := range n.ChildrenByFieldName("name", cursor) {
		name := m.text(&item)
		line := uint32(item.StartPosition().Row + 1)
		local, _, _ := strings.Cut(name, ".")
		if item.Kind() == "aliased_import" {
			local = m.text(item.ChildByFieldName("alias"))
			name = m.text(item.ChildByFieldName("name"))
		}
		if prefix != "" {
			m.dependency(prefix, line)
			name = prefix + "." + name
		}
		m.dependency(name, line)
		if item.Kind() != "aliased_import" && prefix == "" {
			name = local
		}
		if name != m.name+"."+local {
			m.aliases[local] = name
		}
	}
}
