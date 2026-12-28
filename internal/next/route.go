// Package next maps Next.js filenames to their public route symbols.
package next

import (
	"path"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"
	js "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// App handlers export HTTP methods. Page components and Pages API handlers
// use a default export. Pages API dispatches internally, so keep its URL bare.
func Path(file string) (url string, methods bool) {
	ext := path.Ext(file)
	switch ext {
	case ".js", ".ts", ".jsx", ".tsx":
	default:
		return "", false
	}
	name := strings.TrimPrefix(strings.TrimSuffix(file, ext), "src/")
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

func Method(name string) bool {
	switch name {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD":
		return true
	}
	return false
}

func Language(ext string) *ts.Language {
	switch strings.ToLower(ext) {
	case ".tsx":
		return ts.NewLanguage(typescript.LanguageTSX())
	case ".ts", ".d.ts":
		return ts.NewLanguage(typescript.LanguageTypescript())
	case ".js", ".jsx", ".mjs", ".cjs":
		return ts.NewLanguage(js.Language())
	}
	return nil
}

func DefaultExport(n *ts.Node) bool {
	for i := uint(0); i < n.ChildCount(); i++ {
		if n.Child(i).Kind() == "default" {
			return true
		}
	}
	return false
}

func ExportName(n *ts.Node, data []byte) string {
	for _, key := range []string{"alias", "name"} {
		if child := n.ChildByFieldName(key); child != nil {
			return child.Utf8Text(data)
		}
	}
	return ""
}

// MatchesExport checks a complete top-level statement at the cited lines.
// Parsing the full file keeps commented-out exports out of the result.
func MatchesExport(file string, lines []string, start, end uint32, name string) bool {
	lang := Language(path.Ext(file))
	if lang == nil {
		return false
	}
	p := ts.NewParser()
	defer p.Close()
	if p.SetLanguage(lang) != nil {
		return false
	}
	data := []byte(strings.Join(lines, "\n"))
	tree := p.Parse(data, nil)
	if tree == nil {
		return false
	}
	defer tree.Close()
	root := tree.RootNode()
	for i := uint(0); i < root.NamedChildCount(); i++ {
		n := root.NamedChild(i)
		if n.Kind() != "export_statement" || n.HasError() || uint32(n.StartPosition().Row+1) < start || uint32(n.EndPosition().Row+1) > end {
			continue
		}
		if DefaultExport(n) {
			if name == "default" {
				return true
			}
			continue
		}
		if d := n.ChildByFieldName("declaration"); d != nil {
			if d.Kind() == "function_declaration" && ExportName(d, data) == name {
				return true
			}
			for j := uint(0); j < d.NamedChildCount(); j++ {
				item := d.NamedChild(j)
				if item.Kind() == "variable_declarator" && ExportName(item, data) == name {
					if v := item.ChildByFieldName("value"); v != nil {
						switch v.Kind() {
						case "arrow_function", "function_expression", "call_expression", "generator_function":
							return true
						}
					}
				}
			}
		}
		for j := uint(0); j < n.NamedChildCount(); j++ {
			clause := n.NamedChild(j)
			if clause.Kind() != "export_clause" {
				continue
			}
			for k := uint(0); k < clause.NamedChildCount(); k++ {
				item := clause.NamedChild(k)
				if item.Kind() == "export_specifier" && ExportName(item, data) == name {
					return true
				}
			}
		}
	}
	return false
}
