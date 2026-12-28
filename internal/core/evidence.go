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
			return url == e.Symbol && next.MatchesExport(body, "default")
		}
		method, route, _ := strings.Cut(e.Symbol, " ")
		return next.Method(method) && route == url && next.MatchesExport(body, method)
	}
	tokens := strings.FieldsFunc(body, func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	name := e.Symbol[strings.LastIndex(e.Symbol, ".")+1:]
	if slices.Contains(tokens, name) {
		return true
	}
	if !strings.HasSuffix(e.Path, ".go") || len(tokens) == 0 {
		return false
	}
	// Focused registrations and wiring cite statements inside the declaration.
	// Use the syntax tree to bound them to the named function or method.
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, e.Path, strings.Join(lines, "\n"), parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != name || fn.Body == nil {
			continue
		}
		owner := file.Name.Name
		if fn.Recv != nil {
			if len(fn.Recv.List) != 1 {
				continue
			}
			receiver := strings.TrimPrefix(types.ExprString(fn.Recv.List[0].Type), "*")
			base, _, _ := strings.Cut(receiver, "[")
			owner += "." + base
		}
		if e.Symbol != name && e.Symbol != owner+"."+name {
			continue
		}
		if set.PositionFor(fn.Body.Pos(), false).Line <= int(e.StartLine) && int(e.EndLine) <= set.PositionFor(fn.Body.End(), false).Line {
			return true
		}
	}
	return false
}
