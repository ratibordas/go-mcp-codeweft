package app

import (
	"context"
	"slices"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/retrieval"
)

// Try one complementary declaration, before the normal shared verification.
// A path or endpoint query must not silently widen to a related subject.
func recoverEvidence(ctx context.Context, g *graph.Graph, req core.SearchRequest, items []core.Candidate) []core.Candidate {
	if g == nil || retrieval.LiteralRoute(req.Question) != "" {
		return items
	}
	code, test := false, false
	for _, c := range items {
		if c.Symbol == "" || c.Type == "doc" || c.Type == "documentation" || c.Extension == ".md" || c.Resolution == "inferred" || c.Resolution == "unresolved" {
			continue
		}
		if testLocation(c.Path) {
			test = true
		} else {
			code = true
		}
	}
	if code && (test || req.Intent != "change") {
		return items
	}
	terms := retrieval.RecoveryTerms(req.Question)
	if len(terms) == 0 {
		return items
	}
	hit, ok := g.Recover(ctx, terms, req.Paths, func(c core.Candidate) bool {
		return code == testLocation(c.Path) && (!code || strings.HasPrefix(strings.ToLower(c.Symbol[strings.LastIndex(c.Symbol, ".")+1:]), "test") || strings.Contains(c.Path, ".test.") || strings.Contains(c.Path, ".spec."))
	})
	if !ok {
		return items
	}
	// Only the declaration location is needed. Verification reads the real range.
	hit.Content = ""
	hit.Relation = "recovered"
	index := 0
	if code && len(items) > 0 {
		index = 1
	}
	return slices.Insert(items, index, hit)
}

func reserveTests(es []core.Evidence) {
	seen := map[string]bool{}
	n := 0
	for i, e := range es {
		key := e.RepositoryID
		if e.Role == "test" {
			key += "/test"
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		copy(es[n+1:i+1], es[n:i])
		es[n] = e
		n++
	}
}
