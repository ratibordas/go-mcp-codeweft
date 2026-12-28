package benchmark

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/citations"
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
	verified := citations.Check(result.Evidence, func(e core.Evidence) []string {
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
		if e.FileHash != "" && e.FileHash != manifest[e.Path].Hash {
			return nil
		}
		return lines
	})
	for i, e := range result.Evidence {
		if !verified[i] {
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
	has := func(path, symbol, role string) bool {
		for _, e := range valid {
			// An unlabelled baseline can prove a role with an explicit
			// declaration. A path alone never identifies the consumer.
			if role != "" && e.Role != role && (e.Role != "" || symbol == "") {
				continue
			}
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
		if !has(path, "", "") {
			score.MissingPaths = append(score.MissingPaths, path)
		}
	}
	for _, symbol := range q.ExpectedSymbols {
		if !has("", symbol, "") {
			score.MissingSymbols = append(score.MissingSymbols, symbol)
		}
	}
	for _, r := range q.ExpectedRoles {
		if !has(r.Path, r.Symbol, r.Role) {
			score.MissingRoles = append(score.MissingRoles, r.Role)
		}
	}
	score.Passed = len(valid) > 0 && score.complete()
	return score
}

func (s Score) complete() bool {
	return s.Stale == 0 && s.Duplicates == 0 && len(s.MissingPaths)+len(s.MissingSymbols)+len(s.MissingRoles) == 0 && !s.OverBudget
}
