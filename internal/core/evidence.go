package core

import (
	"slices"
	"strings"
	"unicode"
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
	name := e.Symbol[strings.LastIndex(e.Symbol, ".")+1:]
	tokens := strings.FieldsFunc(body, func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return slices.Contains(tokens, name)
}
