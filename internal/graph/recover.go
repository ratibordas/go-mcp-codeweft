package graph

import (
	"context"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// Recover searches declaration metadata once in stable order. Callers still
// verify the chosen ranges against the active files before publication.
func (g *Graph) Recover(ctx context.Context, terms, paths []string, accept func(core.Candidate) bool) (core.Candidate, bool) {
	var best core.Candidate
	score := 0
	for i, id := range g.order[:min(len(g.order), 50000)] {
		if i%128 == 0 && ctx.Err() != nil {
			return core.Candidate{}, false
		}
		u := g.unitsByID[id]
		switch u.Kind {
		case "function", "method", "class", "type", "struct", "route", "interface":
		default:
			continue
		}
		if len(paths) > 0 {
			ok := false
			for _, p := range paths {
				if u.Path == p || strings.HasPrefix(u.Path, p+"/") {
					ok = true
					break
				}
			}
			if !ok {
				continue
			}
		}
		c := candidate(u, "")
		if !accept(c) {
			continue
		}
		name, file := strings.ToLower(u.Name), strings.ToLower(u.Path)
		n := 0
		for _, term := range terms {
			if strings.Contains(name, term) {
				n += 3
			}
			if strings.Contains(file, term) {
				n++
			}
		}
		if n > score {
			best, score = c, n
		}
	}
	return best, score > 0
}
