package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/retrieval"
)

type Workspace struct {
	ranker     *adaptiveRanker
	operations map[string][]graph.Operation
	contracts  []contract
	projects   map[string]*repository
	slots      chan struct{}
}

type repository struct {
	id        string
	directory string
	cfg       config.Config
	dir       os.FileInfo
	gate      chan struct{}
	app       *App
}

var validID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$")

// OpenWorkspace loads authority only from the operator's explicit launch file.
// Opening stores and refreshing are deferred until after selection.
func OpenWorkspace(path string, lookup func(string) (string, bool)) (*Workspace, error) {
	var spec struct {
		Repositories []struct{ ID, Root, SCIP, OpenAPI string }
		Contracts    []contract
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return nil, err
	}
	if decoder.Decode(new(any)) != io.EOF || len(spec.Repositories) == 0 || len(spec.Repositories) > 8 {
		return nil, errors.New("expected a workspace with 1 to 8 repositories")
	}
	mode, _ := lookup("CODEWEFT_MODE")
	vectors, _ := lookup("CODEWEFT_CODE_VECTORS")
	if mode != "direct" || vectors != "" {
		return nil, errors.New("workspace requires direct mode without vectors")
	}
	ws := &Workspace{projects: map[string]*repository{}, slots: make(chan struct{}, 2)}
	ws.operations = map[string][]graph.Operation{}
	ws.ranker, err = workspaceRanker(lookup)
	if err != nil {
		return nil, err
	}
	for _, entry := range spec.Repositories {
		if entry.OpenAPI != "" {
			ops, err := loadOperations(entry.OpenAPI)
			if err != nil {
				return nil, err
			}
			ws.operations[entry.ID] = ops
		}
		if !validID.MatchString(entry.ID) || ws.projects[entry.ID] != nil || !filepath.IsAbs(entry.Root) {
			return nil, errors.New("expected unique repository ID and absolute root")
		}
		root, err := filepath.EvalSymlinks(entry.Root)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return nil, errors.New("invalid workspace root")
		}
		for _, other := range ws.projects {
			if os.SameFile(info, other.dir) || nested(root, other.cfg.ProjectRoot) || nested(other.cfg.ProjectRoot, root) {
				return nil, errors.New("overlapping workspace roots")
			}
		}
		if policy, err := os.Lstat(filepath.Join(root, ".codeweft.yaml")); err == nil && !policy.Mode().IsRegular() || err != nil && !os.IsNotExist(err) {
			return nil, errors.New("unsafe repository policy file")
		}
		cfg, err := config.Load([]string{"--project", root}, lookup)
		if err != nil {
			return nil, err
		}
		if cfg.SCIPPath != "" || entry.SCIP != "" && !filepath.IsAbs(entry.SCIP) {
			return nil, errors.New("workspace SCIP must be an absolute path per repository")
		}
		cfg.SCIPPath = entry.SCIP
		ws.projects[entry.ID] = &repository{id: entry.ID, cfg: cfg, dir: info, gate: make(chan struct{}, 1)}
	}
	setSiblingDirectories(ws.projects)
	if len(spec.Contracts) > 128 {
		return nil, errors.New("too many workspace contracts")
	}
	for _, c := range spec.Contracts {
		if !c.validHandler() || ws.projects[c.Consumer] == nil || ws.projects[c.Provider] == nil || c.Consumer == c.Provider || retrieval.LiteralRoute(c.endpoint()) != c.endpoint() || strings.HasPrefix(c.Route, "//") {
			return nil, errors.New("invalid workspace contract")
		}
	}
	ws.contracts = spec.Contracts
	return ws, nil
}

// Only expose unambiguous sibling paths. Repository IDs are aliases, not directories.
func setSiblingDirectories(projects map[string]*repository) {
	var parent string
	for _, r := range projects {
		root := r.cfg.ProjectRoot
		dir := filepath.Base(root)
		if !fs.ValidPath(dir) || dir == "." || strings.ContainsAny(dir, "\\:") {
			return
		}
		if parent != "" && parent != filepath.Dir(root) {
			return
		}
		parent = filepath.Dir(root)
	}
	for _, r := range projects {
		r.directory = filepath.Base(r.cfg.ProjectRoot)
	}
}

func (r *repository) readPath(p string) string {
	if r.directory == "" || p == "" {
		return ""
	}
	return r.directory + "/" + p
}

// RepositoryPath translates a returned read_path without changing authority.
func (ws *Workspace) RepositoryPath(id, readPath string) (string, error) {
	r := ws.projects[id]
	dir, p, ok := strings.Cut(readPath, "/")
	if r == nil || r.directory == "" || !ok || dir != r.directory || !fs.ValidPath(p) || p == "." || strings.ContainsAny(p, "\\:\x00") || p != strings.TrimSpace(p) {
		return "", errors.New("copy read_path from the origin repository or use its exact repository-relative path")
	}
	return p, nil
}

func nested(root, other string) bool {
	rel, err := filepath.Rel(root, other)
	return err == nil && filepath.IsLocal(rel)
}

func (ws *Workspace) Close() {
	for _, r := range ws.projects {
		r.gate <- struct{}{}
		if r.app != nil {
			r.app.Close()
		}
		<-r.gate
	}
}

func (ws *Workspace) selectProjects(ids []string) ([]*repository, error) {
	if len(ids) == 0 || len(ids) > len(ws.projects) {
		return nil, errors.New("select one or more configured repository IDs")
	}
	ids = slices.Sorted(slices.Values(ids))
	projects := make([]*repository, len(ids))
	for i, id := range ids {
		if ws.projects[id] == nil || i > 0 && id == ids[i-1] {
			return nil, errors.New("unknown or repeated repository ID")
		}
		projects[i] = ws.projects[id]
	}
	return projects, nil
}

func (r *repository) available() bool {
	dir, err := os.Lstat(r.cfg.ProjectRoot)
	return err == nil && os.SameFile(dir, r.dir)
}

// Limit work across all clients. A queued call on a busy project holds no
// shared slot. Each job accesses one root and never waits on another writer.
func (ws *Workspace) run(ctx context.Context, projects []*repository, timeout time.Duration, sink core.ProgressSink, fn func(context.Context, int, *App, core.ProgressSink) error) []error {
	errs := make([]error, len(projects))
	var group sync.WaitGroup
	for i, r := range projects {
		group.Go(func() {
			job, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			select {
			case r.gate <- struct{}{}:
				defer func() { <-r.gate }()
			case <-job.Done():
				errs[i] = job.Err()
				return
			}
			select {
			case ws.slots <- struct{}{}:
				defer func() { <-ws.slots }()
			case <-job.Done():
				errs[i] = job.Err()
				return
			}
			if !r.available() || job.Err() != nil {
				errs[i] = errors.New("repository unavailable")
				return
			}
			var progress core.ProgressSink
			if sink != nil {
				progress = func(c context.Context, p core.Progress) {
					p.Phase = r.id + " " + p.Phase
					sink(c, p)
				}
				progress(job, core.Progress{Phase: "selected"})
			}
			if r.app == nil {
				r.app, errs[i] = Open(job, r.cfg)
				if errs[i] != nil {
					return
				}
			}
			errs[i] = fn(job, i, r.app, progress)
			if job.Err() != nil {
				errs[i] = job.Err()
			}
		})
	}
	group.Wait()
	return errs
}

type IndexReport struct {
	Repositories []RepositoryReport `json:"repositories"`
}

type RepositoryReport struct {
	RepositoryID string            `json:"repository_id"`
	State        string            `json:"state"`
	Status       *core.IndexStatus `json:"status,omitempty"`
	Refresh      *core.SyncResult  `json:"refresh,omitempty"`
}

// An empty mode requests status only. The MCP refresh handler requires an explicit mode.
func (ws *Workspace) Index(ctx context.Context, ids []string, mode indexer.Mode, sink core.ProgressSink) (IndexReport, error) {
	projects, err := ws.selectProjects(ids)
	if err != nil {
		return IndexReport{}, err
	}
	reports := make([]RepositoryReport, len(projects))
	timeout := 15 * time.Second
	if mode != "" {
		timeout = 5 * time.Minute
	}
	errs := ws.run(ctx, projects, timeout, sink, func(ctx context.Context, i int, a *App, sink core.ProgressSink) error {
		if mode != "" {
			sync, err := a.Agent.Refresh(ctx, mode, sink)
			if err != nil {
				return err
			}
			reports[i].Refresh = &sync
		}
		status, err := a.Agent.Status(ctx, nil)
		reports[i].State = status.State
		reports[i].Status = &status
		return err
	})
	for i, e := range errs {
		reports[i].RepositoryID = projects[i].id
		if e != nil {
			reports[i].State = "unavailable"
		}
	}
	return IndexReport{Repositories: reports}, ctx.Err()
}

func (ws *Workspace) Search(ctx context.Context, ids []string, req core.SearchRequest, sink core.ProgressSink) (core.ContextResult, error) {
	return ws.search(ctx, ids, req, sink, ws.ranker)
}

func (ws *Workspace) search(ctx context.Context, ids []string, req core.SearchRequest, sink core.ProgressSink, ranker *adaptiveRanker) (core.ContextResult, error) {
	start := time.Now()
	projects, err := ws.selectProjects(ids)
	if err != nil {
		return core.ContextResult{}, err
	}
	req, err = agent.NormalizeSearch(req)
	if err != nil {
		return core.ContextResult{}, err
	}
	for _, r := range projects {
		if r.available() && agent.CheckScope(r.cfg.ProjectRoot, req.Paths) != nil {
			return core.ContextResult{}, errors.New("invalid workspace path scope")
		}
	}
	requested := workspaceTokens(req.MaxTokens)
	raw := make([]core.RetrievalResult, len(projects))
	errs := ws.run(ctx, projects, 15*time.Second, sink, func(ctx context.Context, i int, a *App, sink core.ProgressSink) error {
		var e error
		raw[i], e = a.Retrieval.RetrieveShare(ctx, req, sink, len(projects), a.Store.SearchShare(len(projects)))
		if e == nil && len(raw[i].Pending) == 0 {
			raw[i].Candidates = recoverEvidence(ctx, a.Index.Graph(), req, raw[i].Candidates)
		}
		return e
	})
	if ctx.Err() != nil {
		return core.ContextResult{}, ctx.Err()
	}
	out := core.ContextResult{Summary: "Selected repository locations.", Freshness: core.Freshness{State: "ready"}}
	gaps := map[string]string{}
	change := req.Intent == "change"
	longest := 0
	parts := make([]core.ContextResult, len(projects))
	for i, r := range projects {
		id := r.id
		if errs[i] != nil || !r.available() {
			out.Repositories = append(out.Repositories, core.RepositoryState{RepositoryID: id, State: "unavailable"})
			out.Freshness.State = "partial"
			continue
		}
		part, e := r.app.Agent.VerifySearch(ctx, req, raw[i], (32<<20)/int64(len(projects)))
		state := core.RepositoryState{RepositoryID: id, ProjectID: part.ProjectID, Generation: part.Freshness.Generation, State: part.Freshness.State, Pending: part.Freshness.Pending}
		if e != nil || r.app.Index.Status().ActiveGeneration != raw[i].Generation {
			state.State = "pending"
		}
		out.Repositories = append(out.Repositories, state)
		if state.State == "unavailable" || state.State == "pending" {
			out.Freshness.State = "partial"
			continue
		}
		parts[i] = part
		for _, gap := range part.Gaps {
			change = true
			if gaps[gap.Role] == "" || gap.Reason != "missing" {
				gaps[gap.Role] = gap.Reason
			}
		}
		out.Budget.Truncated = out.Budget.Truncated || part.Budget.Truncated
		longest = max(longest, len(part.Evidence))
	}
	// Interleave per-project ranks with a stable ID tie break.
	for rank := range longest {
		for i, part := range parts {
			if rank < len(part.Evidence) {
				e := part.Evidence[rank]
				e.RepositoryID, e.Generation = projects[i].id, part.Freshness.Generation
				e.ReadPath = projects[i].readPath(e.Path)
				out.Evidence = append(out.Evidence, e)
			}
		}
	}
	if len(parts) > 1 {
		retrieval.PrioritizeWorkspace(req.Question, out.Evidence)
	}
	ranker.rank(ctx, req, &out, requested)
	if out.Timing.ModelTurns > 0 {
		recheckRanked(ctx, &out, projects, req, raw)
	}
	if change {
		reserveTests(out.Evidence)
	}
	reserveRepositories(out.Evidence)
	for i := range out.Evidence {
		e := &out.Evidence[i]
		e.ID = fmt.Sprintf("%s%d", strings.TrimRight(e.ID, "0123456789"), i+1)
	}
	out = agent.BudgetContext(out, requested, change, gaps)
	out.Coverage = checkEvidence(out.Repositories, out.Evidence, change, out.Budget.Truncated, nil, "")
	out.Timing.Total = time.Since(start)
	return out, ctx.Err()
}

// Keep the first hit from each selected repository before repeated hits.
func reserveRepositories(items []core.Evidence) {
	seen := map[string]bool{}
	n := 0
	for i, e := range items {
		if seen[e.RepositoryID] {
			continue
		}
		seen[e.RepositoryID] = true
		copy(items[n+1:i+1], items[n:i])
		items[n] = e
		n++
	}
}
