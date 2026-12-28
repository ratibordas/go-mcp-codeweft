package app

import (
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/retrieval"
)

type contract struct {
	Consumer, Provider, Method, Route string
	Handler                           string `json:"handler,omitempty"`
	FileHash                          string `json:"file_hash,omitempty"`
}

func (c contract) validHandler() bool {
	if c.Handler == "" {
		return c.FileHash == ""
	}
	hash, err := hex.DecodeString(c.FileHash)
	return err == nil && len(hash) == 32 && strings.TrimSpace(c.Handler) == c.Handler
}

// Dynamic routers may need a human-reviewed declaration. Its hash binds the
// declaration, not the routing configuration. Never label this edge parsed.
func (c contract) target(g *graph.Graph) (core.Candidate, string, bool) {
	if c.Handler != "" {
		item, ok := g.Lookup(c.Handler)
		return item, "manual", ok && (item.Type == "function" || item.Type == "method") && item.FileHash == c.FileHash
	}
	item, ok := g.Lookup(c.endpoint())
	return item, "contract", ok && item.Type == "route" && item.Symbol == c.endpoint()
}

func (c contract) endpoint() string { return c.Method + " " + c.Route }

func workspaceTokens(requested int) int {
	if requested == 0 {
		return 3500
	}
	return min(12000, max(256, requested))
}

func (ws *Workspace) Impact(ctx context.Context, ids []string, origin string, req core.ImpactRequest, sink core.ProgressSink) (core.ImpactResult, error) {
	return ws.impact(ctx, ids, origin, req, sink, false)
}

func (ws *Workspace) impact(ctx context.Context, ids []string, origin string, req core.ImpactRequest, sink core.ProgressSink, hashes bool) (core.ImpactResult, error) {
	start := time.Now()
	projects, err := ws.selectProjects(ids)
	if err != nil {
		return core.ImpactResult{}, err
	}
	if !slices.Contains(ids, origin) {
		return core.ImpactResult{}, errors.New("select one origin_repository_id")
	}
	if (strings.TrimSpace(req.Symbol) == "") == (strings.TrimSpace(req.Path) == "") || req.Depth < 1 || req.Depth > 2 || (req.Direction != graph.Both && req.Direction != graph.Upstream && req.Direction != graph.Downstream) {
		return core.ImpactResult{}, errors.New("expected one symbol or path, depth 1 or 2 and a valid direction")
	}
	if req.Path != "" && agent.CheckScope(ws.projects[origin].cfg.ProjectRoot, []string{req.Path}) != nil {
		return core.ImpactResult{}, errors.New("invalid origin path")
	}

	var local core.ImpactResult
	states := make([]core.RepositoryState, len(projects))
	source := slices.IndexFunc(projects, func(r *repository) bool { return r.id == origin })
	errs := ws.run(ctx, projects, 15*time.Second, sink, func(ctx context.Context, i int, a *App, sink core.ProgressSink) error {
		id := projects[i].id
		if id == origin {
			var e error
			local, e = a.Retrieval.ImpactCandidates(ctx, req, sink)
			if e != nil {
				return e
			}
		} else {
			_, e := a.Index.EnsureFresh(ctx, nil, sink)
			var pending *indexer.FreshnessError
			if e != nil && !errors.As(e, &pending) {
				return e
			}
		}
		s := a.Index.Status()
		states[i] = core.RepositoryState{RepositoryID: id, State: s.State, Generation: s.ActiveGeneration, Pending: s.Pending}
		if len(s.Pending) > 0 {
			states[i].State = "pending"
		}
		return nil
	})
	if ctx.Err() != nil {
		return core.ImpactResult{}, ctx.Err()
	}
	for i, e := range errs {
		if e != nil {
			states[i] = core.RepositoryState{RepositoryID: projects[i].id, State: "unavailable"}
		}
	}
	if e := errs[source]; e != nil {
		switch {
		case errors.Is(e, context.DeadlineExceeded):
			return core.ImpactResult{}, errors.New("impact deadline exceeded: finish refresh_index before retrying")
		case errors.Is(e, retrieval.ErrAmbiguousOrigin), errors.Is(e, retrieval.ErrMissingOrigin):
			return core.ImpactResult{}, e
		default:
			return core.ImpactResult{}, errors.New("impact origin unavailable: check index_status and repository access")
		}
	}
	if states[source].State == "pending" || states[source].Generation != local.Generation {
		return core.ImpactResult{}, errors.New("impact index pending: retry after refresh_index")
	}
	out := core.ImpactResult{Repositories: states, Generation: local.Generation, Freshness: local.Freshness, Timing: local.Timing}
	var crossings, nearby []core.Candidate
	for i, r := range projects {
		state := &states[i]
		if state.State == "unavailable" || state.State == "pending" {
			continue
		}
		var items []core.Candidate
		if i == source {
			items = append([]core.Candidate{local.Origin}, local.Matches...)
			if req.Direction != graph.Upstream {
				items = mergeFlow(items, projGraph(r).FlowHints(ctx, local.Origin, req.Depth))
			}
		} else {
			items = ws.cross(projGraph(projects[source]), projGraph(r), origin, r.id, local.Origin, req.Direction)
		}
		locations, e := r.app.Agent.VerifyLocations(ctx, r.id, state.Generation, items, (32<<20)/int64(len(projects)))
		if e != nil || !r.available() {
			if i == source {
				return core.ImpactResult{}, errors.New("impact origin or local graph pending")
			}
			state.State = "pending"
			continue
		}
		for j := range locations {
			locations[j].ReadPath = r.readPath(locations[j].Path)
			if !hashes {
				locations[j].FileHash = ""
			}
		}
		if i == source {
			out.Origin, nearby = locations[0], locations[1:]
		} else {
			crossings = append(crossings, locations...)
		}
	}
	requested := workspaceTokens(req.MaxTokens)
	out.Matches, out.Budget = agent.BudgetCandidates(out.Origin, append(crossings, nearby...), requested)
	if out.Budget.Used > requested {
		return core.ImpactResult{}, errors.New("impact origin exceeds location budget")
	}
	trace := Trace{Decision: Decision{Name: "impact", RepositoryID: origin}, Origin: out.Origin, Related: out.Matches, Truncated: out.Budget.Truncated}
	out.Coverage = checkEvidence(states, nil, false, false, []Trace{trace}, req.Direction)
	out.Timing.Total = time.Since(start)
	return out, ctx.Err()
}

func projGraph(r *repository) *graph.Graph { return r.app.Index.Graph() }

// Only the selected origin can initiate a crossing. Match both parsed ends
// exactly, keeping local direction and never inferring edges from names.
func (ws *Workspace) cross(src, dst *graph.Graph, origin, peer string, c core.Candidate, direction string) []core.Candidate {
	var matches []core.Candidate
	for _, m := range ws.contracts {
		endpoint := m.endpoint()
		switch {
		case m.Consumer == origin && m.Provider == peer && direction != graph.Upstream:
			if !slices.ContainsFunc(src.Fetchers(endpoint), func(v core.Candidate) bool { return v.ID == c.ID }) {
				continue
			}
			if target, resolution, ok := m.target(dst); ok {
				target.Direction, target.Relation, target.Resolution = graph.Downstream, "fetches", resolution
				matches = append(matches, target)
			}
		case m.Provider == origin && m.Consumer == peer && direction != graph.Downstream:
			target, resolution, ok := m.target(src)
			if !ok || target.ID != c.ID {
				continue
			}
			for _, caller := range dst.Fetchers(endpoint) {
				caller.Direction, caller.Resolution = graph.Upstream, resolution
				matches = append(matches, caller)
			}
		}
	}
	// Explicit mappings win when the same declaration is reached twice.
	return append(matches, src.InferHTTP(dst, c, direction, ws.operations[peer], ws.operations[origin])...)
}

// Preserve stronger graph provenance and direct call sites on overlap.
func mergeFlow(items, hints []core.Candidate) []core.Candidate {
	if len(hints) == 0 {
		return items
	}
	byID := map[string]int{}
	for i, c := range items {
		byID[c.ID] = i
	}
	for _, h := range hints {
		if i, ok := byID[h.ID]; ok {
			if items[i].Flow == "" || h.Flow == "group_key" {
				items[i].Flow = h.Flow
			}
		} else {
			byID[h.ID] = len(items)
			items = append(items, h)
		}
	}
	// Keep at most one key ahead of other neighbors in small responses.
	for i, c := range items {
		if i > 1 && c.Flow == "group_key" {
			copy(items[2:i+1], items[1:i])
			items[1] = c
			break
		}
	}
	return items
}
