package benchmark

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// Role binds a required consumer to independently specified evidence.
// Each row must match a single location, even for roles with several consumers.
type Role struct {
	Role   string `json:"role"`
	Path   string `json:"path"`
	Symbol string `json:"symbol,omitempty"`
}

type Score struct {
	Passed         bool     `json:"passed"`
	MissingPaths   []string `json:"missing_paths,omitempty"`
	MissingSymbols []string `json:"missing_symbols,omitempty"`
	MissingRoles   []string `json:"missing_roles,omitempty"`
	Duplicates     int      `json:"duplicates"`
	Stale          int      `json:"stale"`
	OverBudget     bool     `json:"over_budget"`
}

func Evaluate(project string, q Query, result core.ContextResult, manifest map[string]core.FileState) Score {
	score := Score{OverBudget: result.Budget.Used > result.Budget.Requested || q.MaxTokens > 0 && result.Budget.Used > q.MaxTokens}
	root, err := os.OpenRoot(project)
	if err == nil {
		defer root.Close()
	}
	seen := map[string]bool{}
	files := map[string][]string{}
	var valid []core.Evidence
	for _, e := range result.Evidence {
		lines, ok := files[e.Path]
		if !ok {
			file := manifest[e.Path]
			if root != nil && !file.Deleted && file.Hash != "" && filepath.IsLocal(e.Path) && filepath.Clean(e.Path) == e.Path && !slices.Contains(result.Freshness.Pending, e.Path) {
				data, err := root.ReadFile(e.Path)
				if err == nil && fmt.Sprintf("%x", sha256.Sum256(data)) == file.Hash {
					text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
					lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
				}
			}
			files[e.Path] = lines
		}
		if !matchesRange(e, lines) {
			score.Stale++
			continue
		}
		key := fmt.Sprintf("%s:%d-%d:%s", e.Path, e.StartLine, e.EndLine, e.Symbol)
		if seen[key] {
			score.Duplicates++
			continue
		}
		seen[key] = true
		valid = append(valid, e)
	}
	has := func(path, symbol string) bool {
		for _, e := range valid {
			if path != "" && e.Path != path && !strings.HasPrefix(e.Path, strings.TrimSuffix(path, "/")+"/") {
				continue
			}
			if symbol == "" || symbol == e.Symbol || strings.HasSuffix(e.Symbol, "."+symbol) {
				return true
			}
		}
		return false
	}
	for _, path := range q.ExpectedPaths {
		if !has(path, "") {
			score.MissingPaths = append(score.MissingPaths, path)
		}
	}
	for _, symbol := range q.ExpectedSymbols {
		if !has("", symbol) {
			score.MissingSymbols = append(score.MissingSymbols, symbol)
		}
	}
	for _, r := range q.ExpectedRoles {
		if !has(r.Path, r.Symbol) {
			score.MissingRoles = append(score.MissingRoles, r.Role)
		}
	}
	score.Passed = len(valid) > 0 && score.Stale+score.Duplicates+len(score.MissingPaths)+len(score.MissingSymbols)+len(score.MissingRoles) == 0 && !score.OverBudget
	return score
}

func matchesRange(e core.Evidence, lines []string) bool {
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
