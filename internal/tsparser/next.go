package tsparser

import (
	"strconv"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"
)

// App handlers export HTTP methods. Page components and Pages API handlers
// use a default export. Pages API dispatches internally, so keep its URL bare.
func nextPath(file *syntaxFile) (url string, methods bool) {
	switch file.extension {
	case ".js", ".ts", ".jsx", ".tsx":
	default:
		return "", false
	}
	name := strings.TrimPrefix(strings.TrimSuffix(file.path, file.extension), "src/")
	if path, ok := strings.CutPrefix(name, "pages/"); ok {
		switch path {
		case "_app", "_document", "_error":
			return "", false
		}
		path = strings.TrimSuffix("/"+path, "/index")
		if strings.HasPrefix(name, "pages/api/") {
			return path, false
		}
		return "GET /" + strings.TrimPrefix(path, "/"), false
	}
	if !strings.HasPrefix(name, "app/") {
		return "", false
	}
	parts := strings.Split(name, "/")
	last := parts[len(parts)-1]
	if last != "route" && last != "page" {
		return "", false
	}
	var segments []string
	for _, segment := range parts[1 : len(parts)-1] {
		if strings.HasPrefix(segment, "(") && strings.HasSuffix(segment, ")") {
			continue
		}
		if strings.HasPrefix(segment, "_") || strings.HasPrefix(segment, "(") || strings.HasPrefix(segment, "@") {
			return "", false
		}
		segments = append(segments, segment)
	}
	url = "/" + strings.Join(segments, "/")
	if last == "page" {
		return "GET " + url, false
	}
	return url, true
}

func nextMethod(name string) bool {
	switch name {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD":
		return true
	}
	return false
}

func (c *catalog) nextRoutes(file *syntaxFile, out *fileOutput, req Request, hashes map[string]string) {
	url, methods := nextPath(file)
	if url == "" {
		return
	}
	register := func(name string, handler *declaration, node *ts.Node) {
		if handler == nil || !handler.callable && handler.kind != "handler" {
			return
		}
		symbol := url
		if methods {
			if !nextMethod(name) {
				return
			}
			symbol = name + " " + url
		} else if name != "default" {
			return
		}
		start, end := nodeLines(node)
		id := stableID(file.path, "route", "", symbol)
		out.addUnit(unitFor(file, req, hashes, &declaration{
			id: id, name: symbol, qualified: symbol, kind: "route",
			source: node.Utf8Text(file.source), start: start, end: end,
		}))
		out.addEdge(edgeFor(file, req, hashes, id, handler.id, "registers", start, end, "local"))
	}
	for _, handler := range c.declarations[file.path] {
		if handler.exported && handler.owner == "" {
			name := handler.name
			if handler.defaultExport {
				name = "default"
			}
			register(name, handler, handler.node)
		}
	}
	root := file.tree.RootNode()
	for i := uint(0); i < root.NamedChildCount(); i++ {
		node := root.NamedChild(i)
		if node.Kind() != "export_statement" || node.ChildByFieldName("declaration") != nil {
			continue
		}
		if value := node.ChildByFieldName("value"); value != nil && value.Kind() == "identifier" {
			register("default", c.symbol(file.path, value.Utf8Text(file.source), false, false), node)
		}
		for _, spec := range descendantsOfKind(node, "export_specifier") {
			name := fieldText(spec, "alias", file.source)
			if name == "" {
				name = fieldText(spec, "name", file.source)
			}
			register(name, c.exported(file.path, name, map[string]bool{}), spec)
		}
	}
}

func (out *fileOutput) handleFetch(file *syntaxFile, root, call *ts.Node, sourceID string, bindings map[string]importBinding, req Request, hashes map[string]string) bool {
	fn := call.ChildByFieldName("function")
	if fn == nil || fn.Kind() != "identifier" || fn.Utf8Text(file.source) != "fetch" {
		return false
	}
	if _, imported := bindings["fetch"]; imported || scopeContainsBinding(file.tree.RootNode(), "fetch", file.source) ||
		hoistedBindingContains(file.tree.RootNode(), "fetch", file.source) || shadowedCallableName(root, root.Id(), fn, file.source, bindings) {
		return false
	}
	start, end := nodeLines(call)
	target, ok := literalRequest(call.ChildByFieldName("arguments"), file.source)
	if !ok || target != "" && sourceID == moduleID(file.path) {
		name := "fetch"
		if !ok {
			name = "unresolved fetch"
		}
		id := stableID(file.path, "request", sourceID, strconv.FormatUint(uint64(call.StartByte()), 10))
		out.addUnit(unitFor(file, req, hashes, &declaration{id: id, name: name, qualified: name,
			kind: "request", source: call.Utf8Text(file.source), start: start, end: end}))
		resolution := "local"
		if !ok {
			resolution = "unresolved"
		}
		out.addEdge(edgeFor(file, req, hashes, sourceID, id, "calls", start, end, resolution))
		sourceID = id
	}
	if target != "" {
		// Resolve against the active endpoints on each graph publication.
		out.addEdge(edgeFor(file, req, hashes, sourceID, target, "fetches", start, end, "unresolved"))
	}
	return true
}

func literalRequest(args *ts.Node, source []byte) (string, bool) {
	first := firstNamedChild(args)
	if first == nil || first.Kind() != "string" && (first.Kind() != "template_string" || firstDescendant(first, "template_substitution") != nil) {
		return "", false
	}
	url := stringLiteral(first.Utf8Text(source))
	if !strings.HasPrefix(url, "/") || strings.HasPrefix(url, "//") {
		return "", true
	}
	if i := strings.IndexAny(url, "?#"); i >= 0 {
		url = url[:i]
	}
	method := "GET"
	if args.NamedChildCount() > 1 {
		options := args.NamedChild(1)
		if options.Kind() != "object" {
			return "", false
		}
		for i := uint(0); i < options.NamedChildCount(); i++ {
			pair := options.NamedChild(i)
			if pair.Kind() == "comment" {
				continue
			}
			if pair.Kind() == "shorthand_property_identifier" && pair.Utf8Text(source) != "method" {
				continue
			}
			key := pair.ChildByFieldName("key")
			if pair.Kind() != "pair" || key == nil || key.Kind() == "computed_property_name" {
				return "", false
			}
			if strings.Trim(key.Utf8Text(source), "'\"") == "method" {
				value := pair.ChildByFieldName("value")
				if value == nil || value.Kind() != "string" {
					return "", false
				}
				method = strings.ToUpper(stringLiteral(value.Utf8Text(source)))
			}
		}
	}
	return method + " " + url, true
}
