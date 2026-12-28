package graph

import (
	"cmp"
	"context"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

var managerAccess = regexp.MustCompile(`\b([A-Z][a-zA-Z0-9_]*)\.objects\b`)

// ModelHint follows repeated ORM references in the source file of a selected
// workflow. Require an unambiguous declaration and a unique most-used model.
func (g *Graph) ModelHint(origin core.Candidate) (core.Candidate, bool) {
	if origin.Language != "python" {
		return core.Candidate{}, false
	}
	body, ok := g.Lookup(origin.Path)
	if !ok || body.Type != "file" || body.FileHash != origin.FileHash {
		return core.Candidate{}, false
	}
	counts := map[string]int{}
	for _, m := range managerAccess.FindAllStringSubmatch(body.Content[:min(len(body.Content), 128<<10)], 128) {
		counts[m[1]]++
	}
	best, name := 1, ""
	for k, n := range counts {
		if n > best {
			best, name = n, k
		} else if n == best {
			name = ""
		}
	}
	model, ok := g.Lookup(name)
	if !ok || model.Type != "class" || name == "" {
		return core.Candidate{}, false
	}
	model.Direction, model.Relation, model.Resolution = Downstream, "file_model", "inferred"
	return model, true
}

// SpecSeeds ranks executable entry points separately from the lexical list.
// Never promote a declaration solely because it is central or exposes HTTP.
func (g *Graph) SpecSeeds(ctx context.Context, terms []string, hits []core.Evidence, excluded func(string) bool, models ...string) ([]core.Candidate, bool) {
	type seed struct {
		id, path                        string
		rank                            int
		boundary, view, job, constructs bool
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
	remaining := 8 << 20
	for i, id := range g.order[:min(limit, len(g.order))] {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, true
		}
		u := g.unitsByID[id]
		if (u.Kind != "method" && u.Kind != "function" && u.Kind != "route" && u.Kind != "component") || u.StartLine == 0 || excluded(u.Path) || u.Name == "__init__" {
			continue
		}
		name, file := strings.ToLower(u.Name), strings.ToLower(u.Path)
		rank := min(3, prior[id])
		base := path.Base(file)
		if base == "conftest.py" || strings.Contains(file, "_tests/") || strings.Contains(file, "/fixtures/") {
			continue
		}
		body := ""
		if remaining > 0 {
			prefix := u.Source[:min(len(u.Source), 4096, remaining)]
			remaining -= len(prefix)
			body = strings.ToLower(prefix)
		}
		matched := 0
		contextual := 0
		for _, term := range terms {
			if len(term) > 5 {
				term = strings.TrimSuffix(term, "s")
			}
			// Scope qualifiers often describe the actor or tenancy across many features.
			switch term {
			case "user", "tenant", "account", "workspace", "current", "organization", "scope":
				if len(terms) > 2 {
					if strings.Contains(name, term) || strings.Contains(base, term) {
						contextual++
					}
					continue
				}
			}
			if name == term {
				rank += 4
			}
			if strings.Contains(name, term) {
				rank += 4
			}
			if strings.Contains(file, term) {
				rank += 2
			}
			if strings.Contains(base, term) {
				rank += 3
				matched++
			}
			if strings.Contains(body, term) && (strings.Contains(file, term) || strings.Contains(name, term)) {
				rank += min(3, strings.Count(body, term))
			}
		}
		for _, model := range models {
			if strings.Contains(base, model) || strings.Contains(name, model) || strings.Contains(body, model) {
				rank += 10
			}
			for _, op := range g.http.byID[id] {
				if strings.Contains(strings.ToLower(op), model) {
					rank += 22
					break
				}
			}
		}
		if rank == 0 {
			continue
		}
		rank += min(2, contextual)
		if matched > 1 {
			rank += 5
		}
		view := u.Kind == "component" || (strings.HasSuffix(file, ".tsx") || strings.HasSuffix(file, ".jsx")) && strings.TrimSuffix(base, path.Ext(base)) == name
		job := base == "tasks.py" || strings.Contains(body, "@shared_task") || strings.Contains(body, "@celery.task")
		boundary := u.Kind == "route" || len(g.http.byID[id]) > 0
		constructs := false
		for dir, list := range [][]core.CodeEdge{g.in[id], g.out[id]} {
			n := 0
			for _, e := range list[:min(len(list), 64)] {
				if e.Relation == "calls" && e.Resolution == "local" {
					n++
					if dir == 1 && g.unitsByID[e.TargetID].Kind == "class" {
						constructs = true
					}
				}
			}
			rank += min(n, 7)
			if dir == 1 && n >= 4 {
				rank += 5
			}
		}
		for _, op := range g.http.byID[id] {
			if !strings.HasPrefix(op, "GET ") {
				rank += 2
				break
			}
		}
		if view && strings.Contains(file, "/pages/") && strings.Count(strings.SplitN(file, "/pages/", 2)[1], "/") <= 1 {
			rank += 10
		}
		if view && strings.EqualFold(path.Base(path.Dir(file)), strings.TrimSuffix(base, path.Ext(base))) {
			rank += 4
		}
		if constructs {
			rank += 3
		}
		choices = append(choices, seed{id, u.Path, rank, boundary, view, job, constructs})
	}
	slices.SortStableFunc(choices, func(a, b seed) int { return cmp.Compare(b.rank, a.rank) })
	// Keep the strongest hit, a boundary, a second file and the next best
	// implementation. A second method in the same file may own the actual write.
	var out []core.Candidate
	seen, paths := map[string]bool{}, map[string]bool{}
	pick := func(eligible func(seed) bool) {
		for _, s := range choices {
			if seen[s.id] || !eligible(s) {
				continue
			}
			seen[s.id], paths[s.path] = true, true
			out = append(out, candidate(g.unitsByID[s.id], ""))
			return
		}
	}
	anySeed := func(seed) bool { return true }
	if len(choices) == 0 {
		return nil, len(g.order) > limit
	}
	pick(anySeed)
	top := choices[0]
	if !top.boundary {
		pick(func(s seed) bool { return s.boundary })
	}
	if !top.view {
		pick(func(s seed) bool { return s.view })
	}
	if !top.job {
		pick(func(s seed) bool { return s.job })
	}
	if len(out) < 4 && !top.constructs {
		pick(func(s seed) bool { return s.constructs && !s.job && paths[s.path] })
	}
	if len(out) < 4 && len(paths) == 1 {
		pick(func(s seed) bool { return !paths[s.path] })
	}
	for len(out) < min(4, len(choices)) {
		pick(anySeed)
	}
	return out, len(g.order) > limit
}

// SpecNeighbors bounds the adjacency work before sorting. The original graph
// remains immutable. For a hub, keep the other direction and mark the gap.
func (g *Graph) SpecNeighbors(c core.Candidate) ([]core.Candidate, bool) {
	const capEdges = 1024
	in, out := len(g.in[c.ID]), len(g.out[c.ID])
	switch {
	case in > capEdges && out > capEdges:
		return nil, true
	case in > capEdges:
		return g.Impact(c.ID, Downstream, 1).Matches, true
	case out > capEdges:
		return g.Impact(c.ID, Upstream, 1).Matches, true
	default:
		return g.Impact(c.ID, Both, 1).Matches, false
	}
}
