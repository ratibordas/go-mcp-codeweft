package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/retrieval"
)

// No probing, remote failover, or background jobs. A concurrent request
// uses direct ranking when another search is talking to the local model.
type adaptiveRanker struct {
	model      *agent.Reranker
	gate       sync.Mutex
	retryAfter time.Time
	timeout    time.Duration
}

func workspaceRanker(lookup func(string) (string, bool)) (*adaptiveRanker, error) {
	mode, _ := lookup("CODEWEFT_WORKSPACE_ADAPTIVE")
	if mode == "" || mode == "false" {
		return nil, nil
	}
	if mode != "true" {
		return nil, errors.New("CODEWEFT_WORKSPACE_ADAPTIVE requires true or false")
	}
	profile, err := config.ChatProfile(lookup)
	if err != nil {
		return nil, err
	}
	endpoint, err := url.Parse(profile.BaseURL)
	if err != nil || (endpoint.Hostname() != "localhost" && !net.ParseIP(endpoint.Hostname()).IsLoopback()) {
		return nil, errors.New("adaptive workspace ranking requires a loopback endpoint")
	}
	return &adaptiveRanker{model: agent.NewRefiner(profile), timeout: 4 * time.Second}, nil
}

func (a *adaptiveRanker) rank(ctx context.Context, req core.SearchRequest, out *core.ContextResult, requested int) {
	if a == nil || len(out.Evidence) < 2 || out.Freshness.State != "ready" || retrieval.LiteralRoute(req.Question) != "" {
		return
	}
	question := strings.TrimSpace(req.Question)
	pool := make([]core.Candidate, 0, len(out.Evidence))
	byRef := make(map[string]core.Evidence)
	size := 0
	for i, e := range out.Evidence {
		if e.Symbol == question || e.Path == question || strings.HasSuffix(e.Symbol, "."+question) {
			return
		}
		ref := fmt.Sprintf("R%d", i+1)
		byRef[ref] = e
		pool = append(pool, core.Candidate{Ref: ref, RepositoryID: e.RepositoryID, Path: e.Path, Symbol: e.Symbol, Type: e.Type, Relation: e.Relation, StartLine: e.StartLine, EndLine: e.EndLine})
		size += len(e.Path) + len(e.Symbol) + len(e.ReadPath) + 128
	}
	if req.Intent != "change" && !out.Budget.Truncated && size <= 4*requested {
		return
	}
	if !a.gate.TryLock() {
		out.Warnings = append(out.Warnings, "local ranking busy, using direct results")
		return
	}
	defer a.gate.Unlock()
	if time.Now().Before(a.retryAfter) {
		out.Warnings = append(out.Warnings, "local ranking cooling down, using direct results")
		return
	}
	deadline, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	ranked, timing, err := a.model.Refine(deadline, req.Question, pool)
	out.Timing = timing
	if err != nil || deadline.Err() != nil {
		if ctx.Err() == nil {
			a.retryAfter = time.Now().Add(time.Minute)
		}
		out.Warnings = append(out.Warnings, "local ranking unavailable, using direct results")
		return
	}
	for i, c := range ranked {
		out.Evidence[i] = byRef[c.Ref]
	}
}

// The ranking window can outlive a generation. Reject changed inputs even
// after a failed model call, and keep unaffected repositories available.
func recheckRanked(ctx context.Context, out *core.ContextResult, projects []*repository, req core.SearchRequest, raw []core.RetrievalResult) {
	for i, r := range projects {
		s := &out.Repositories[i]
		part, err := r.app.Agent.VerifySearch(ctx, req, raw[i], (32<<20)/int64(len(projects)))
		if err == nil && r.available() && part.Freshness.State == "ready" && len(part.Freshness.Pending) == 0 && part.Freshness.Generation == s.Generation {
			continue
		}
		s.State = "pending"
		s.Pending = part.Freshness.Pending
		out.Freshness.State = "partial"
		out.Evidence = slices.DeleteFunc(out.Evidence, func(e core.Evidence) bool { return e.RepositoryID == r.id })
	}
}
