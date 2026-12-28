package graph

import (
	"slices"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// PageRank diffuses a query prior only within the already scoped candidate set.
// Omit large adjacency lists instead of favoring the first IDs in a hub.
func (g *Graph) PageRank(candidates, seeds []core.Candidate) map[string]float64 {
	if g == nil {
		return nil
	}
	var ids []string
	pos := map[string]int{}
	for _, c := range candidates {
		u, ok := g.unitsByID[c.ID]
		if !ok || u.Kind == "file" || u.Kind == "package" || u.Kind == "unresolved" || u.Path != c.Path || u.FileHash != c.FileHash {
			continue
		}
		if _, ok := pos[c.ID]; ok {
			continue
		}
		pos[c.ID] = len(ids)
		ids = append(ids, c.ID)
		if len(ids) == 256 {
			break
		}
	}
	prior := make([]float64, len(ids))
	sum := 0.0
	n := 0
	for _, seed := range seeds {
		i, ok := pos[seed.ID]
		if !ok || prior[i] != 0 {
			continue
		}
		n++
		prior[i] = 1 / float64(n)
		sum += prior[i]
		if n == 8 {
			break
		}
	}
	if sum == 0 {
		return nil
	}
	type link struct {
		to     int
		weight float64
	}
	adj := make([][]link, len(ids))
	hasEdges := false
	for i, id := range ids {
		prior[i] /= sum
		total := 0.0
		for dir, list := range [][]core.CodeEdge{g.out[id], g.in[id]} {
			if len(list) > 64 {
				continue
			}
			for _, e := range list {
				switch e.Relation {
				case "calls", "references", "implements", "embeds", "fetches":
				default:
					continue
				}
				target, w := e.TargetID, 1.0
				if dir == 1 {
					target, w = e.SourceID, .7
				}
				j, ok := pos[target]
				if !ok || j == i || e.Resolution == "unresolved" {
					continue
				}
				if e.Resolution == "inferred" {
					w *= .5
				}
				adj[i] = append(adj[i], link{j, w})
				total += w
				hasEdges = true
			}
		}
		for j := range adj[i] {
			adj[i][j].weight /= total
		}
	}
	if !hasEdges {
		return nil
	}
	const damping = .85
	scores, next := slices.Clone(prior), make([]float64, len(ids))
	for range 12 {
		clear(next)
		restart := 1 - damping
		for i, edges := range adj {
			if len(edges) == 0 {
				restart += damping * scores[i]
			}
			for _, e := range edges {
				next[e.to] += damping * scores[i] * e.weight
			}
		}
		for i := range prior {
			next[i] += restart * prior[i]
		}
		scores, next = next, scores
	}
	result := make(map[string]float64, len(ids))
	for i, id := range ids {
		result[id] = scores[i]
	}
	return result
}
