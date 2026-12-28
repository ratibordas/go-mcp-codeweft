package graph

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// SpecSeeds ranks executable entry points separately from the lexical list.
// Never promote a declaration solely because it is central or exposes HTTP.
func (g *Graph) SpecSeeds(ctx context.Context, terms []string, hits []core.Evidence, excluded func(string) bool) ([]core.Candidate, bool) {
	type seed struct {
		id, path string
		rank     int
		boundary bool
	}
	const limit = 50000
	var choices []seed
	prior := map[string]int{}
	for i, h := range hits {
		if c, ok := g.Lookup(h.Path + "#" + h.Symbol); ok && c.Path == h.Path && c.FileHash == h.FileHash {
			prior[c.ID] = max(prior[c.ID], max(1, 6-i))
		}
	}
	g.httpOnce.Do(g.buildHTTP)
	for i, id := range g.order[:min(limit, len(g.order))] {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, true
		}
		u := g.unitsByID[id]
		if (u.Kind != "method" && u.Kind != "function" && u.Kind != "route") || u.StartLine == 0 || excluded(u.Path) || u.Name == "__init__" {
			continue
		}
		name, file := strings.ToLower(u.Name), strings.ToLower(u.Path)
		rank := prior[id]
		for _, term := range terms {
			if len(term) > 5 {
				term = strings.TrimSuffix(term, "s")
			}
			if name == term {
				rank += 10
			}
			if strings.Contains(name, term) {
				rank += 4
			}
			if strings.Contains(file, term) {
				rank += 3
			}
		}
		if rank == 0 {
			continue
		}
		boundary := u.Kind == "route" || len(g.http.byID[id]) > 0
		for _, list := range [][]core.CodeEdge{g.in[id], g.out[id]} {
			n := 0
			for _, e := range list[:min(len(list), 64)] {
				if e.Relation == "calls" && e.Resolution == "local" {
					n++
				}
			}
			rank += min(n, 5)
		}
		for _, op := range g.http.byID[id] {
			if !strings.HasPrefix(op, "GET ") {
				rank += 2
				break
			}
		}
		choices = append(choices, seed{id, u.Path, rank, boundary})
	}
	slices.SortStableFunc(choices, func(a, b seed) int { return cmp.Compare(b.rank, a.rank) })
	// Keep the strongest hit, a boundary, a second file and the next best
	// implementation. A second method in the same file may own the actual write.
	var out []core.Candidate
	seen, paths := map[string]bool{}, map[string]bool{}
	pick := func(boundary, distinct bool) {
		for _, s := range choices {
			if seen[s.id] || boundary && !s.boundary || distinct && paths[s.path] {
				continue
			}
			seen[s.id], paths[s.path] = true, true
			out = append(out, candidate(g.unitsByID[s.id], ""))
			return
		}
	}
	pick(false, false)
	if len(choices) > 0 && !choices[0].boundary {
		pick(true, false)
	}
	pick(false, true)
	for len(out) < min(4, len(choices)) {
		pick(false, false)
	}
	return out, len(g.order) > limit
}
