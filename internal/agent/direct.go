package agent

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// A request checks one manifest snapshot and reads each selected file once.
// The root handle also contains symlink races during open.
type verification struct {
	index     Index
	root      *os.Root
	manifest  map[string]core.FileState
	pending   map[string]bool
	data      map[string]string
	remaining int64
	freshness core.Freshness
}

func inScope(p string, paths []string) bool {
	for _, scope := range paths {
		if p == scope || strings.HasPrefix(p, scope+"/") {
			return true
		}
	}
	return len(paths) == 0
}

// CheckScope rejects unsafe paths before a workspace starts any index work.
func CheckScope(root string, paths []string) error {
	cleaned, err := cleanPaths(paths)
	if err != nil {
		return err
	}
	return checkScope(root, cleaned)
}

func checkScope(projectRoot string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, p := range paths {
		for current := p; current != "."; current = path.Dir(current) {
			info, err := root.Lstat(current)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("invalid project-relative scope %q", p)
			}
		}
	}
	return nil
}

func (s *Service) verify(generation uint64, paths, pending []string) (*verification, error) {
	root, err := os.OpenRoot(s.cfg.Root)
	if err != nil {
		return nil, err
	}
	status := s.cfg.Index.Status()
	if status.ActiveGeneration != generation {
		root.Close()
		return nil, errors.New("index generation changed; repeat the query")
	}
	v := &verification{root: root, manifest: s.cfg.Index.Manifest(), pending: map[string]bool{}, data: map[string]string{}, remaining: 32 << 20,
		index:     s.cfg.Index,
		freshness: core.Freshness{Generation: generation, State: status.State}}
	for _, p := range slices.Concat(status.Pending, pending) {
		if inScope(p, paths) {
			v.markPending(p)
		}
	}
	return v, nil
}

func (v *verification) markPending(p string) {
	if v.pending[p] {
		return
	}
	v.pending[p] = true
	v.freshness.State = "pending"
	v.freshness.Pending = append(v.freshness.Pending, p)
}

func (v *verification) result() core.Freshness {
	slices.Sort(v.freshness.Pending)
	return v.freshness
}

func (v *verification) read(p string, state core.FileState) (string, bool) {
	if data, ok := v.data[p]; ok {
		return data, true
	}
	if state.Size > v.remaining || v.remaining <= 0 {
		return "", false
	}
	for current := p; current != "."; current = path.Dir(current) {
		info, err := v.root.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || current == p && !info.Mode().IsRegular() {
			return "", false
		}
	}
	file, err := v.root.Open(p)
	if err != nil {
		return "", false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, v.remaining+1))
	v.remaining -= int64(len(data))
	if err != nil || v.remaining < 0 || fmt.Sprintf("%x", sha256.Sum256(data)) != state.Hash {
		return "", false
	}
	content := strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	v.data[p] = content
	return content, true
}

func (v *verification) sourceCurrent(p, hash string) bool {
	state, ok := v.manifest[p]
	if !ok || state.Deleted || v.pending[p] || hash == "" || state.Hash != hash {
		return false
	}
	_, ok = v.read(p, state)
	return ok
}

func (v *verification) current(c core.Candidate) (string, bool) {
	p := c.Path
	clean, err := cleanPath(p)
	state, ok := v.manifest[p]
	if err != nil || clean != p || !ok || state.Deleted || v.pending[p] || state.Hash == "" || state.Hash != c.FileHash {
		return "", false
	}
	if c.Language == "python" && c.Type == "route" && !v.index.Graph().CheckRouteSources(c.ID, v.sourceCurrent) {
		return "", false
	}
	data, ok := v.read(p, state)
	if !ok || c.StartLine == 0 || c.EndLine < c.StartLine {
		return "", false
	}
	for line := uint32(1); line < c.StartLine; line++ {
		_, data, ok = strings.Cut(data, "\n")
		if !ok {
			return "", false
		}
	}
	rest := data
	for line := c.StartLine; line < c.EndLine; line++ {
		_, rest, ok = strings.Cut(rest, "\n")
		if !ok {
			return "", false
		}
	}
	last, _, _ := strings.Cut(rest, "\n")
	return data[:len(data)-len(rest)+len(last)], true
}

func (s *Service) directSearch(ctx context.Context, req core.SearchRequest, sink core.ProgressSink) (core.ContextResult, error) {
	started := time.Now()
	raw, err := s.cfg.Direct.Retrieve(ctx, req, sink)
	if err != nil {
		return core.ContextResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return core.ContextResult{}, err
	}
	var timing core.Timing
	if s.cfg.Refiner != nil && len(raw.Candidates) > 0 {
		var warning string
		raw.Candidates, timing, warning, err = s.refine(ctx, req, raw)
		if err != nil {
			return core.ContextResult{}, err
		}
		if warning != "" {
			raw.Warnings = append(raw.Warnings, warning)
		}
	}
	result, err := s.VerifySearch(ctx, req, raw, 32<<20)
	timing.Indexing, timing.Retrieval, timing.Total = raw.Indexing, raw.Retrieval, time.Since(started)
	result.Timing = timing
	return result, err
}

// VerifySearch validates direct candidates at publication, after all selected
// repositories have finished retrieval, with a share of the file read limit.
func (s *Service) VerifySearch(ctx context.Context, req core.SearchRequest, raw core.RetrievalResult, limit int64) (core.ContextResult, error) {
	v, err := s.verify(raw.Generation, req.Paths, raw.Pending)
	if err != nil {
		return core.ContextResult{}, err
	}
	defer v.root.Close()
	v.remaining = limit
	result := core.ContextResult{Summary: "Current project locations.", Evidence: []core.Evidence{}, Warnings: raw.Warnings}
	if req.IncludeHashes {
		result.ProjectID = s.cfg.ProjectID
	}
	seen := map[string]bool{}
	unverified := map[string]string{}
	for _, c := range raw.Candidates {
		if err := ctx.Err(); err != nil {
			return core.ContextResult{}, err
		}
		if !inScope(c.Path, req.Paths) {
			continue
		}
		key := locationKey(c.Path, c.Symbol, c.StartLine, c.EndLine)
		if seen[key] {
			continue
		}
		current, ok := v.current(c)
		if !ok {
			unverified[roleFor(c, c.Content)] = "pending"
			v.markPending(c.Path)
			continue
		}
		seen[key] = true
		item := core.Evidence{ID: fmt.Sprintf("C%d", len(result.Evidence)+1), Type: "code", Path: c.Path, Extension: c.Extension, Language: c.Language, Symbol: c.Symbol, Relation: c.Relation, Direction: c.Direction, Resolution: c.Resolution, StartLine: c.StartLine, EndLine: c.EndLine}
		if strings.EqualFold(c.Extension, ".md") {
			item.Type, item.Format, item.Heading = "documentation", "markdown", c.Heading
			item.ID = fmt.Sprintf("D%d", len(result.Evidence)+1)
			item.Quote = strings.TrimSpace(current)
		}
		if req.IncludeHashes {
			item.FileHash = c.FileHash
		}
		if req.Intent == "change" {
			item.Role = verifiedRole(c, current, unverified)
		}
		result.Evidence = append(result.Evidence, item)
	}
	result.Freshness = v.result()
	if s.cfg.Index.Status().ActiveGeneration != raw.Generation {
		return core.ContextResult{}, errors.New("index generation changed; repeat the query")
	}
	requested := requestedTokens(req.MaxTokens, s.cfg.MaxTokens)
	return BudgetContext(result, requested, req.Intent == "change", unverified), nil
}

func (s *Service) directImpact(ctx context.Context, req core.ImpactRequest, sink core.ProgressSink) (core.ImpactResult, error) {
	started := time.Now()
	result, err := s.cfg.Direct.ImpactCandidates(ctx, req, sink)
	if err != nil {
		return core.ImpactResult{}, err
	}
	v, err := s.verify(result.Generation, nil, result.Freshness.Pending)
	if err != nil {
		return core.ImpactResult{}, err
	}
	defer v.root.Close()
	if _, ok := v.current(result.Origin); !ok {
		return core.ImpactResult{}, fmt.Errorf("impact origin %q is pending", result.Origin.Path)
	}
	result.Origin = compactCandidate(result.Origin)
	matches := []core.Candidate{}
	seen := map[string]bool{}
	for _, item := range result.Matches {
		if err := ctx.Err(); err != nil {
			return core.ImpactResult{}, err
		}
		key := locationKey(item.Path, item.Symbol, item.StartLine, item.EndLine)
		if seen[key] {
			continue
		}
		if _, ok := v.current(item); !ok {
			v.markPending(item.Path)
			continue
		}
		seen[key] = true
		matches = append(matches, compactCandidate(item))
	}
	result.Matches, result.Budget = BudgetCandidates(result.Origin, matches, requestedTokens(req.MaxTokens, s.cfg.MaxTokens))
	if result.Budget.Used > result.Budget.Requested {
		return core.ImpactResult{}, errors.New("impact origin exceeds location budget")
	}
	fresh := v.result()
	result.Freshness = &fresh
	if s.cfg.Index.Status().ActiveGeneration != result.Generation {
		return core.ImpactResult{}, errors.New("index generation changed; repeat the query")
	}
	result.Timing.Total = time.Since(started)
	return result, nil
}

// VerifyLocations checks the final workspace snapshot after all project
// refreshes have settled. No source, hashes or internal IDs leave this step.
func (s *Service) VerifyLocations(ctx context.Context, id string, generation uint64, items []core.Candidate, limit int64) ([]core.Candidate, error) {
	v, err := s.verify(generation, nil, nil)
	if err != nil {
		return nil, err
	}
	defer v.root.Close()
	v.remaining = limit
	locations := make([]core.Candidate, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if item.Language == "python" && item.Type == "method" && !v.index.Graph().CheckHTTPSource(item.ID, v.sourceCurrent) {
			return nil, errors.New("workspace routing source pending")
		}
		key := locationKey(item.Path, item.Symbol, item.StartLine, item.EndLine)
		if seen[key] {
			continue
		}
		if _, ok := v.current(item); !ok {
			return nil, errors.New("workspace location pending")
		}
		seen[key] = true
		c := compactCandidate(item)
		c.FileHash = item.FileHash
		c.RepositoryID, c.Generation = id, generation
		locations = append(locations, c)
	}
	if s.cfg.Index.Status().ActiveGeneration != generation {
		return nil, errors.New("workspace generation changed")
	}
	return locations, nil
}

// The optional provider may order refs only. Resolve them against immutable
// originals, retain omissions, and recheck the files after the provider returns.
func (s *Service) refine(ctx context.Context, req core.SearchRequest, raw core.RetrievalResult) ([]core.Candidate, core.Timing, string, error) {
	v, err := s.verify(raw.Generation, req.Paths, raw.Pending)
	if err != nil {
		return nil, core.Timing{}, "", err
	}
	items := []core.Candidate{}
	byRef := map[string]core.Candidate{}
	for _, c := range raw.Candidates {
		if !inScope(c.Path, req.Paths) {
			continue
		}
		if ctx.Err() != nil {
			v.root.Close()
			return nil, core.Timing{}, "", ctx.Err()
		}
		if _, ok := v.current(c); !ok {
			continue
		}
		c.Ref = fmt.Sprintf("L%d", len(items)+1)
		items = append(items, c)
		byRef[c.Ref] = c
	}
	v.root.Close()
	if len(items) == 0 {
		return raw.Candidates, core.Timing{}, "", nil
	}
	deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	order, timing, err := s.cfg.Refiner.Refine(deadline, req.Question, items)
	if ctx.Err() != nil {
		return nil, timing, "", ctx.Err()
	}
	if err != nil || deadline.Err() != nil {
		return raw.Candidates, timing, "refinement unavailable; using direct results", nil
	}
	ranked := make([]core.Candidate, 0, len(raw.Candidates))
	used := map[string]bool{}
	for _, item := range order {
		original, ok := byRef[item.Ref]
		key := locationKey(original.Path, original.Symbol, original.StartLine, original.EndLine)
		if !ok || used[key] {
			return raw.Candidates, timing, "invalid refinement refs; using direct results", nil
		}
		used[key] = true
		ranked = append(ranked, original)
	}
	for _, c := range raw.Candidates {
		if !used[locationKey(c.Path, c.Symbol, c.StartLine, c.EndLine)] {
			ranked = append(ranked, c)
		}
	}
	// A model can omit an exact match or rank it below the budget cutoff.
	slices.SortStableFunc(ranked, func(a, b core.Candidate) int {
		if a.Exact() == b.Exact() {
			return 0
		}
		if a.Exact() {
			return -1
		}
		return 1
	})
	return ranked, timing, "", nil
}
