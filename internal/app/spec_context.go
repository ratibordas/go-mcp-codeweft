package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/retrieval"
)

// The public graph contains answer-local references only. A shared node can
// participate in multiple traces without duplicating its path or losing edges.
type SpecContext struct {
	Checks       []string               `json:"checks,omitempty"`
	Repositories []core.RepositoryState `json:"repositories"`
	Locations    []SpecLocation         `json:"locations"`
	Links        []SpecLink             `json:"links"`
	Coverage     *core.EvidenceCoverage `json:"coverage"`
	Budget       core.Budget            `json:"budget"`
}
type SpecLocation struct {
	Ref          string `json:"ref"`
	RepositoryID string `json:"repository_id"`
	Generation   uint64 `json:"generation"`
	Path         string `json:"path"`
	ReadPath     string `json:"read_path,omitempty"`
	Symbol       string `json:"symbol"`
	StartLine    uint32 `json:"start_line"`
	EndLine      uint32 `json:"end_line"`
	FileHash     string `json:"file_hash,omitempty"`
	Role         string `json:"role"`
}
type SpecLink struct {
	Origin     string `json:"origin"`
	Target     string `json:"target"`
	Direction  string `json:"direction"`
	Relation   string `json:"relation"`
	Resolution string `json:"resolution,omitempty"`
	Flow       string `json:"flow,omitempty"`
	Hops       int    `json:"hops,omitempty"`
	CallLine   uint32 `json:"call_line,omitempty"`
}

func (ws *Workspace) SpecContext(ctx context.Context, ids []string, question string, tokens int, hashes bool, sink core.ProgressSink) (SpecContext, error) {
	if len(question) > 4096 {
		return SpecContext{}, errors.New("question exceeds 4096 bytes")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	search, err := ws.search(ctx, ids, core.SearchRequest{Question: question, Intent: "change", IncludeHashes: true, MaxTokens: 12000}, sink, nil)
	if err != nil {
		return SpecContext{}, err
	}
	// Bound CPU and file work across concurrent requests after search has
	// released all repository gates. No graph step acquires a writer gate.
	select {
	case ws.slots <- struct{}{}:
		defer func() { <-ws.slots }()
	case <-ctx.Done():
		return SpecContext{}, ctx.Err()
	}
	projects, _ := ws.selectProjects(ids)
	var scopes []specScope
	for i, r := range projects {
		s := search.Repositories[i]
		if (s.State != "ready" && s.State != "degraded") || s.Generation == 0 || len(s.Pending) > 0 {
			continue
		}
		scopes = append(scopes, specScope{r, projGraph(r), s.Generation})
	}
	pack := newSpecPack(search.Repositories, workspaceTokens(tokens), hashes)
	pack.out.Budget.Truncated = search.Budget.Truncated
	ws.walkSpec(ctx, scopes, search.Evidence, retrieval.RecoveryTerms(question), pack)
	if ctx.Err() != nil {
		return SpecContext{}, ctx.Err()
	}
	// No per-origin refresh or database call. Verify all retained locations for
	// each repository together, with one shared allowance across the selection.
	for _, s := range scopes {
		r := s.repo
		_, err := r.app.Agent.VerifyLocations(ctx, r.id, s.generation, pack.verify[r.id], (32<<20)/int64(len(projects)))
		if ctx.Err() != nil {
			return SpecContext{}, ctx.Err()
		}
		if err != nil || !r.available() {
			return SpecContext{}, errors.New("spec evidence changed, refresh and retry")
		}
	}
	for _, s := range scopes {
		status := s.repo.app.Index.Status()
		if (status.State != "ready" && status.State != "degraded") || status.ActiveGeneration != s.generation || len(status.Pending) > 0 || projGraph(s.repo) != s.graph {
			return SpecContext{}, errors.New("workspace changed during spec walk, refresh and retry")
		}
	}
	return pack.finish(), ctx.Err()
}

type specScope struct {
	repo       *repository
	graph      *graph.Graph
	generation uint64
}

func (s specScope) label(c core.Candidate) core.Candidate {
	c.RepositoryID, c.Generation, c.ReadPath = s.repo.id, s.generation, s.repo.readPath(c.Path)
	return c
}

func (ws *Workspace) walkSpec(ctx context.Context, scopes []specScope, hits []core.Evidence, terms []string, p *specPack) {
	seeds := make([][]core.Candidate, len(scopes))
	var tests, other []core.Candidate
	var models []string
	local := make([][]core.Evidence, len(scopes))
	hints := make(map[string]core.Candidate)
	for i, s := range scopes {
		if s.graph == nil {
			continue
		}

		haveTest := false
		for _, h := range hits {
			if h.RepositoryID != s.repo.id || h.Type != "code" || h.Symbol == "" || h.Role == "mock" || h.Role == "test_setup" || h.Resolution == "inferred" || h.Resolution == "unresolved" {
				continue
			}
			c, ok := s.graph.Lookup(h.Path + "#" + h.Symbol)
			if !ok || c.Path != h.Path || c.FileHash != h.FileHash {
				continue
			}
			if h.Role == "test" {
				if !haveTest {
					tests = append(tests, s.label(c))
					haveTest = true
				}
				continue
			}
			if testLocation(h.Path) {
				continue
			}
			local[i] = append(local[i], h)
			other = append(other, s.label(c))
		}
		list, cut := s.graph.SpecSeeds(ctx, terms, local[i], testLocation)
		seeds[i] = list
		if len(list) > 0 {
			if m, ok := s.graph.ModelHint(list[0]); ok && !testLocation(m.Path) {
				hints[s.repo.id] = m
				name := m.Symbol[strings.LastIndex(m.Symbol, ".")+1:]
				models = append(models, strings.ToLower(name))
			}
		}
		p.out.Budget.Truncated = p.out.Budget.Truncated || cut
	}
	if len(models) > 0 {
		for i, s := range scopes {
			if s.graph == nil {
				continue
			}
			updated, _ := s.graph.SpecSeeds(ctx, terms, local[i], testLocation, models...)
			if _, keep := hints[s.repo.id]; !keep {
				seeds[i] = updated
				continue
			}
			primary := seeds[i][0]
			// Keep the source of the model hint even if its consumers outrank it.
			updated = slices.DeleteFunc(updated, func(c core.Candidate) bool { return c.ID == primary.ID })
			seeds[i] = append([]core.Candidate{primary}, updated[:min(3, len(updated))]...)
		}
	}
	type branch struct {
		ref       string
		neighbors []core.Candidate
	}
	var paths []branch
	for rank := range 4 {
		for i, s := range scopes {
			if ctx.Err() != nil {
				return
			}
			if rank >= len(seeds[i]) {
				continue
			}
			c := seeds[i][rank]
			if len(paths) >= 8 {
				p.out.Budget.Truncated = true
				continue
			}
			ref := p.add(s.label(c), "origin", "")
			if ref == "" {
				continue
			}
			var adjacent []core.Candidate
			if m, ok := hints[s.repo.id]; ok && rank == 0 {
				adjacent = append(adjacent, s.label(m))
			}
			for _, peer := range scopes {
				if peer.repo == s.repo || peer.graph == nil {
					continue
				}
				for _, m := range ws.cross(s.graph, peer.graph, s.repo.id, peer.repo.id, c, graph.Both) {
					if !testLocation(m.Path) {
						adjacent = append(adjacent, peer.label(m))
					}
				}
			}
			direct, cut := s.graph.SpecNeighbors(c)
			p.out.Budget.Truncated = p.out.Budget.Truncated || cut
			for _, m := range mergeFlow(append([]core.Candidate{c}, direct...), s.graph.FlowHints(ctx, c, 2))[1:] {
				if m.Resolution == "inferred" && testLocation(m.Path) {
					continue
				}
				if m.Symbol == "" || m.FileHash == "" || m.Type == "file" || m.Type == "package" || m.Relation == "contains" || m.Relation == "imports" || m.Resolution == "unresolved" {
					continue
				}
				adjacent = append(adjacent, s.label(m))
			}
			// Prefer verified call sites over incidental imports and type references.
			slices.SortStableFunc(adjacent, func(a, b core.Candidate) int {
				if diff := cmp.Compare(priority(b), priority(a)); diff != 0 {
					return diff
				}
				return cmp.Compare(b.CallLine, a.CallLine)
			})
			if len(adjacent) > 16 {
				adjacent = adjacent[:16]
				p.out.Budget.Truncated = true
			}
			paths = append(paths, branch{ref, adjacent})
		}
	}
	for _, t := range tests {
		p.add(t, "test", "")
	}
	// Round-robin keeps a large first fan-out from displacing all other traces.
	for rank := range 16 {
		for _, b := range paths {
			if rank < len(b.neighbors) {
				p.add(b.neighbors[rank], "related", b.ref)
			}
		}
	}
	for _, c := range other {
		p.add(c, "search", "")
	}
}

func priority(c core.Candidate) int {
	switch {
	case c.Resolution == "contract":
		return 9
	case c.Flow == "group_key":
		return 8
	case c.Relation == "file_model" || c.Relation == "http_candidate" || c.Resolution == "manual":
		return 7
	case testLocation(c.Path):
		return 1
	case c.Type == "class" && strings.HasPrefix(c.Flow, "returns_to:"):
		return 6
	case c.Type == "method" && c.CallLine > 0 && strings.HasPrefix(c.Flow, "receives_from:"):
		return 6
	case c.Flow != "":
		return 5
	case c.CallLine > 0 && c.Direction == graph.Upstream:
		return 5
	case c.CallLine > 0:
		return 4
	}
	return 2
}

type specPack struct {
	out      SpecContext
	hashes   bool
	refs     map[[2]string]string
	verify   map[string][]core.Candidate
	traces   []Trace
	origins  map[string]int
	evidence []core.Evidence
}

func newSpecPack(states []core.RepositoryState, tokens int, hashes bool) *specPack {
	return &specPack{out: SpecContext{Repositories: states, Locations: []SpecLocation{}, Links: []SpecLink{}, Budget: core.Budget{Requested: tokens}}, hashes: hashes, refs: map[[2]string]string{}, verify: map[string][]core.Candidate{}, origins: map[string]int{}}
}

// Charge an edge and its new endpoint atomically. Only admitted items may
// contribute to coverage. The wire estimate excludes status and coverage.
func (p *specPack) add(c core.Candidate, role, from string) string {
	k := [2]string{c.RepositoryID, c.ID}
	ref := p.refs[k]
	fresh := ref == ""
	if !fresh && from == "" {
		return ref
	}
	var loc SpecLocation
	size := 0
	if fresh {
		ref = fmt.Sprintf("N%d", len(p.out.Locations)+1)
		loc = SpecLocation{ref, c.RepositoryID, c.Generation, c.Path, c.ReadPath, c.Symbol, c.StartLine, c.EndLine, "", role}
		if p.hashes {
			loc.FileHash = c.FileHash
		}
		raw, _ := json.Marshal(loc)
		size += len(raw) + 1
	}
	var edge SpecLink
	if from != "" {
		edge = SpecLink{from, ref, c.Direction, c.Relation, c.Resolution, c.Flow, c.Hops, c.CallLine}
		if ref == from || slices.Contains(p.out.Links, edge) {
			return ref
		}
		raw, _ := json.Marshal(edge)
		size += len(raw) + 1
	}
	budget := &p.out.Budget
	cost := (size + 3) / 4
	if budget.Used+cost > budget.Requested {
		budget.Truncated = true
		return ""
	}
	budget.Used += cost
	if fresh {
		p.refs[k] = ref
		p.out.Locations = append(p.out.Locations, loc)
		p.verify[c.RepositoryID] = append(p.verify[c.RepositoryID], c)
		if role == "origin" {
			p.origins[ref] = len(p.traces)
			p.traces = append(p.traces, Trace{Decision: Decision{Name: ref, RepositoryID: c.RepositoryID, Symbol: c.Symbol}, Origin: c})
		} else if from == "" {
			p.evidence = append(p.evidence, core.Evidence{Type: "code", RepositoryID: c.RepositoryID, Generation: c.Generation, Path: c.Path, Symbol: c.Symbol, Role: role})
		}
	}
	if from != "" {
		p.out.Links = append(p.out.Links, edge)
		d := &p.traces[p.origins[from]]
		d.Related = append(d.Related, c)
	}
	return ref
}

func (p *specPack) finish() SpecContext {
	out := p.out
	out.Checks = specChecks(out.Links)
	out.Coverage = checkEvidence(out.Repositories, p.evidence, true, out.Budget.Truncated, p.traces, graph.Both)
	for _, s := range out.Repositories {
		if !slices.ContainsFunc(p.traces, func(t Trace) bool { return t.RepositoryID == s.RepositoryID }) {
			out.Coverage.Status = "incomplete"
			out.Coverage.Missing = append(out.Coverage.Missing, s.RepositoryID+"/origin")
		}
	}
	if out.Coverage.Status == "incomplete" {
		out.Coverage.Next = "Use read_path to inspect gaps, boundary calls, alternative paths, grouping keys and test assertions. Inferred links are hints."
	}
	return out
}

// Give clients a short reading order from retained references only. Never
// embed arbitrary repository text into the instructions or claim proof here.
func specChecks(links []SpecLink) []string {
	var checks []string
	find := func(match func(SpecLink) bool) string {
		for _, l := range links {
			if match(l) {
				return l.Origin + " / " + l.Target
			}
		}
		return ""
	}
	if pair := find(func(l SpecLink) bool { return l.Flow == "group_key" }); pair != "" {
		checks = append(checks, pair+": inspect and cite the grouping key. Which scope fields are missing in each branch? Check mixed groups before filtering.")
	}
	if pair := find(func(l SpecLink) bool { return l.Relation == "file_model" }); pair != "" {
		checks = append(checks, pair+": verify persisted fields and flags. Check callers that bypass the usual record selection, retries and final effects.")
	}
	if pair := find(func(l SpecLink) bool { return l.Relation == "http_candidate" || l.Relation == "fetches" }); pair != "" {
		checks = append(checks, pair+": verify client and handler, route, authorization and scope source.")
	}
	return checks
}
