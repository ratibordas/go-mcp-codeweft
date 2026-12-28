package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"unicode"

	"github.com/ratibordas/go-mcp-codeweft/internal/next"
)

// MatchesRange checks the cited name or Markdown quote in normalized source lines.
func (e Evidence) MatchesRange(lines []string) bool {
	if e.StartLine == 0 || e.EndLine < e.StartLine || int(e.EndLine) > len(lines) {
		return false
	}
	body := strings.Join(lines[e.StartLine-1:e.EndLine], "\n")
	if e.Type == "documentation" {
		return strings.TrimSpace(e.Quote) != "" && strings.Contains(body, e.Quote)
	}
	if e.Symbol == "" || e.Symbol == e.Path {
		return strings.TrimSpace(body) != ""
	}
	if strings.HasPrefix(e.Symbol, "/") || strings.Contains(e.Symbol, " /") {
		url, methods := next.Path(e.Path)
		if !methods {
			return url == e.Symbol && next.MatchesExport(e.Path, lines, e.StartLine, e.EndLine, "default")
		}
		method, route, _ := strings.Cut(e.Symbol, " ")
		return next.Method(method) && route == url && next.MatchesExport(e.Path, lines, e.StartLine, e.EndLine, method)
	}
	tokens := strings.FieldsFunc(body, func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	name := e.Symbol[strings.LastIndex(e.Symbol, ".")+1:]
	if !strings.HasSuffix(e.Path, ".go") {
		return slices.Contains(tokens, name)
	}
	if len(tokens) == 0 {
		return false
	}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, e.Path, strings.Join(lines, "\n"), parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	owns := func(n ast.Node, owner, id string) bool {
		return (e.Symbol == id || e.Symbol == owner+"."+id) &&
			set.PositionFor(n.Pos(), false).Line <= int(e.StartLine) &&
			int(e.EndLine) <= set.PositionFor(n.End(), false).Line
	}
	for _, decl := range file.Decls {
		owner := file.Name.Name
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil {
				if len(d.Recv.List) != 1 {
					continue
				}
				receiver := strings.TrimPrefix(types.ExprString(d.Recv.List[0].Type), "*")
				base, _, _ := strings.Cut(receiver, "[")
				owner += "." + base
			}
			// Wiring evidence can be a statement inside the named function.
			if owns(d, owner, d.Name.Name) {
				return true
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch v := spec.(type) {
				case *ast.TypeSpec:
					if owns(v, owner, v.Name.Name) {
						return true
					}
				case *ast.ValueSpec:
					for _, id := range v.Names {
						if owns(v, owner, id.Name) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}
