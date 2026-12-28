package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
)

var (
	ErrAmbiguousOrigin = errors.New("ambiguous impact origin: use symbol 'relative/path#symbol' or path alone")
	ErrMissingOrigin   = errors.New("impact origin not found: use a location returned by search_context")
)

type Freshener interface {
	EnsureFresh(context.Context, []string, core.ProgressSink) (core.SyncResult, error)
	Graph() *graph.Graph
	Manifest() map[string]core.FileState
	Status() core.IndexStatus
}

type SearchStore interface {
	SearchCode(context.Context, string, string, string, []string, int) ([]core.Candidate, error)
	SearchDocsFTS(context.Context, string, string, []string, int) ([]core.Candidate, error)
	SearchDocsVector(context.Context, string, []float32, []string, int) ([]core.Candidate, error)
}

type Config struct {
	DisablePageRank bool
	ProjectID       string
	Freshener       Freshener
	Store           SearchStore
	Embedder        core.Embedder
	CodeVectors     *indexer.CodeVectors
	GraphDepth      int
	MaxTokens       int
}

type Service struct{ cfg Config }

func New(cfg Config) *Service {
	if cfg.GraphDepth < 1 || cfg.GraphDepth > 2 {
		cfg.GraphDepth = 2
	}
	return &Service{cfg: cfg}
}

func (s *Service) Retrieve(ctx context.Context, req core.SearchRequest, sink core.ProgressSink) (core.RetrievalResult, error) {
	return s.RetrieveShare(ctx, req, sink, 1, nil)
}

// RetrieveShare partitions each lexical list and candidate envelope between
// selected repositories. Workspace retrieval disables all vector branches.
func (s *Service) RetrieveShare(ctx context.Context, req core.SearchRequest, sink core.ProgressSink, projects int, lexical SearchStore) (core.RetrievalResult, error) {
	if projects < 1 || projects > 50 {
		return core.RetrievalResult{}, errors.New("invalid project count")
	}
	started := time.Now()
	if strings.TrimSpace(req.Question) == "" {
		return core.RetrievalResult{}, errors.New("question is required")
	}
	if s == nil || s.cfg.Freshener == nil || s.cfg.Store == nil {
		return core.RetrievalResult{}, errors.New("retrieval service is not configured")
	}
	// Workspace calls supply a shared store even for a single selection.
	workspace := lexical != nil || projects > 1
	if lexical == nil {
		lexical = s.cfg.Store
	}
	paths, err := normalizePaths(req.Paths)
	if err != nil {
		return core.RetrievalResult{}, err
	}
	type embeddingResult struct {
		vectors [][]float32
		err     error
	}
	embedCtx, cancelEmbed := context.WithTimeout(ctx, 2*time.Second)
	defer cancelEmbed()
	embedding := make(chan embeddingResult, 1)
	go func() {
		if s.cfg.Embedder == nil {
			embedding <- embeddingResult{err: errors.New("embedder is not configured")}
			return
		}
		vectors, embedErr := s.cfg.Embedder.Embed(embedCtx, []string{req.Question})
		embedding <- embeddingResult{vectors: vectors, err: embedErr}
	}()
	syncResult, err := s.cfg.Freshener.EnsureFresh(ctx, paths, sink)
	var pending *indexer.FreshnessError
	if err != nil && !errors.As(err, &pending) {
		return core.RetrievalResult{}, err
	}
	searchPaths := expandPathScopes(paths, s.cfg.Freshener.Manifest())
	indexing := time.Since(started)
	retrievalStarted := time.Now()
	// A literal registered endpoint is a stronger seed than shared path words
	// or another HTTP method. Scope and hash verification still apply.
	if route := LiteralRoute(req.Question); route != "" {
		g := s.cfg.Freshener.Graph()
		if origin, ok := g.Lookup(route); ok && origin.Type == "route" {
			items := expandGraph(g, []string{route}, searchPaths, s.cfg.GraphDepth)
			if len(items) != 0 {
				items[0] = markExact(items[0], []string{origin.Symbol})
			}
			// Retain method-specific code and let scoped requirements compete for space.
			if lexical != nil {
				docs, err := lexical.SearchDocsFTS(ctx, s.cfg.ProjectID, route, searchPaths, 50/projects)
				if err != nil {
					return core.RetrievalResult{}, err
				}
				for _, doc := range docs {
					if strings.Contains(doc.Content, route) || strings.Contains(doc.Content, origin.Symbol) ||
						strings.Contains(doc.Heading, route) || strings.Contains(doc.Heading, origin.Symbol) {
						items = append(items, doc)
					}
				}
			}
			return core.RetrievalResult{
				Pending: syncResult.Pending, Candidates: withinCandidateBudget(items, candidateTokenBudget/projects),
				Warnings: compactIndexWarnings(syncResult.Warnings), Generation: syncResult.Generation,
				Indexing: indexing, Retrieval: time.Since(retrievalStarted),
			}, nil
		}
	}
	terms := extractTerms(req.Question)
	query := fullTextQuery(terms, req.Question)
	rankQuery := rankingQuery(terms, query)
	var focus changeFocus
	codeLimit := 50 / projects
	if req.Intent == "change" {
		focus = focusChange(req.Question, terms)
		if focus.subject != "" {
			terms = focus.terms
			query, rankQuery = focus.subject, rankingQuery(terms, query)
			if !workspace {
				codeLimit = 256
			}
		}
	}

	type searchResult struct {
		kind       string
		candidates []core.Candidate
		err        error
	}
	results := make(chan searchResult, 3)
	go func() {
		items, searchErr := lexical.SearchCode(ctx, s.cfg.ProjectID, query, rankQuery, searchPaths, codeLimit)
		results <- searchResult{kind: "code", candidates: items, err: searchErr}
	}()
	go func() {
		items, searchErr := lexical.SearchDocsFTS(ctx, s.cfg.ProjectID, query, searchPaths, 50/projects)
		results <- searchResult{kind: "docs", candidates: items, err: searchErr}
	}()
	go func() {
		var embedded embeddingResult
		select {
		case embedded = <-embedding:
		case <-embedCtx.Done():
			embedded.err = embedCtx.Err()
		}
		if embedded.err != nil || len(embedded.vectors) != 1 {
			embedErr := embedded.err
			if embedErr == nil {
				embedErr = errors.New("query embedding is missing")
			}
			results <- searchResult{kind: "vector", err: embedErr}
			return
		}
		items, searchErr := s.cfg.Store.SearchDocsVector(ctx, s.cfg.ProjectID, embedded.vectors[0], searchPaths, 50)
		results <- searchResult{kind: "vector", candidates: items, err: searchErr}
	}()

	found := make(map[string]searchResult, 3)
	warnings := compactIndexWarnings(syncResult.Warnings)
	for range 3 {
		result := <-results
		found[result.kind] = result
	}
	lists := make([][]core.Candidate, 0, 4)
	var requiredErr error
	for _, kind := range []string{"code", "docs", "vector"} {
		result := found[kind]
		if result.err != nil {
			if result.kind == "vector" {
				if s.cfg.Embedder == nil {
					continue
				}
				warnings = append(warnings, "document vector search unavailable: "+result.err.Error())
			} else {
				requiredErr = errors.Join(requiredErr, fmt.Errorf("%s search: %w", result.kind, result.err))
			}
			continue
		}
		if req.Intent == "change" && kind == "code" {
			if focus.subject != "" {
				result.candidates = focus.filter(result.candidates)
			} else {
				result.candidates = matchSubjects(result.candidates, terms)
			}
		}
		if len(result.candidates) != 0 {
			lists = append(lists, result.candidates)
		}
	}
	if requiredErr != nil {
		return core.RetrievalResult{}, requiredErr
	}
	if s.cfg.CodeVectors != nil {
		items, err := s.cfg.CodeVectors.Search(ctx, s.cfg.ProjectID, req.Question, searchPaths)
		if err != nil {
			warnings = append(warnings, "code vector search unavailable")
		} else if len(items) > 0 {
			lists = append(lists, items)
		}
	}
	preliminary := rank(lists, terms)
	if graphCandidates := expandGraph(s.cfg.Freshener.Graph(), terms, searchPaths, s.cfg.GraphDepth); len(graphCandidates) != 0 {
		lists = append(lists, graphCandidates)
	}
	if graphCandidates := expandCandidateGraph(s.cfg.Freshener.Graph(), preliminary, searchPaths, s.cfg.GraphDepth); len(graphCandidates) != 0 {
		lists = append(lists, graphCandidates)
	}
	if req.Intent == "change" {
		lists = append(lists, referencedTypes(s.cfg.Freshener.Graph(), preliminary, searchPaths))
	}
	var rankGraph *graph.Graph
	if !s.cfg.DisablePageRank {
		rankGraph = s.cfg.Freshener.Graph()
	}
	candidates := rankWithGraph(lists, terms, rankGraph, preliminary)
	if req.Intent != "change" {
		candidates = filterRouteIntent(candidates, terms)
	}
	if focus.subject != "" {
		candidates = focus.filter(candidates)
	}
	candidates = concreteLocations(candidates)
	for index := range candidates {
		if focus.subject != "" {
			candidates[index] = focus.location(candidates[index])
		} else {
			candidates[index] = focusCandidate(candidates[index], terms)
		}
	}
	if focus.subject != "" {
		candidates = focus.flow(candidates)
	}
	candidates = withinCandidateBudget(candidates, candidateTokenBudget/projects)
	sort.Strings(warnings)
	return core.RetrievalResult{
		Pending: syncResult.Pending, Candidates: candidates, Warnings: unique(warnings), Generation: syncResult.Generation,
		Indexing: indexing, Retrieval: time.Since(retrievalStarted),
	}, nil
}

func fullTextQuery(terms []string, question string) string {
	primary := make([]string, 0, len(terms))
	for _, term := range terms {
		lower := strings.ToLower(term)
		if !routeTerm(term) && !searchQualifiers[lower] && !searchStopwords[lower] && !strings.ContainsAny(term, "/\\") {
			primary = append(primary, term)
		}
	}
	if len(primary) != 0 {
		return strings.Join(primary, " ")
	}
	if len(terms) != 0 {
		return strings.Join(terms, " ")
	}
	return strings.TrimSpace(question)
}

func rankingQuery(terms []string, fallback string) string {
	result := make([]string, 0, len(terms))
	for _, term := range terms {
		if !searchStopwords[strings.ToLower(term)] && !strings.ContainsAny(term, "/\\") {
			result = append(result, literalForms(term)...)
		}
	}
	result = unique(result)
	if len(result) == 0 {
		return fallback
	}
	return strings.Join(result, " ")
}

func compactIndexWarnings(warnings []string) []string {
	if len(warnings) <= 8 {
		return append([]string(nil), warnings...)
	}
	warnings = append([]string(nil), warnings...)
	sort.Strings(warnings)
	return append(warnings[:7], fmt.Sprintf("%d additional index warnings omitted", len(warnings)-7))
}

func expandPathScopes(scopes []string, manifest map[string]core.FileState) []string {
	if len(scopes) == 0 {
		return nil
	}
	result := []string{}
	for _, scope := range scopes {
		matched := false
		prefix := strings.TrimSuffix(scope, "/") + "/"
		for filePath, file := range manifest {
			if !file.Deleted && (filePath == scope || strings.HasPrefix(filePath, prefix)) {
				result = append(result, filePath)
				matched = true
			}
		}
		if !matched {
			result = append(result, scope)
		}
	}
	sort.Strings(result)
	return unique(result)
}

func (s *Service) Impact(ctx context.Context, req core.ImpactRequest, sink core.ProgressSink) (core.ImpactResult, error) {
	result, err := s.ImpactCandidates(ctx, req, sink)
	if errors.Is(err, ErrAmbiguousOrigin) && len(result.Warnings) > 0 {
		return core.ImpactResult{}, errors.New(result.Warnings[0])
	}
	if err != nil {
		return core.ImpactResult{}, err
	}
	result.Origin = impactLocation(result.Origin)
	for i := range result.Matches {
		result.Matches[i] = impactLocation(result.Matches[i])
	}
	requested := req.MaxTokens
	if requested == 0 {
		requested = s.cfg.MaxTokens
	}
	result.Matches, result.Budget = budgetImpact(result.Origin, result.Matches, normalizedMaxTokens(requested))
	return result, nil
}

// ImpactCandidates preserves the active hashes for validation before budgeting.
// Its candidates contain source and must never be sent directly to clients.
func (s *Service) ImpactCandidates(ctx context.Context, req core.ImpactRequest, sink core.ProgressSink) (core.ImpactResult, error) {
	started := time.Now()
	if s == nil || s.cfg.Freshener == nil {
		return core.ImpactResult{}, errors.New("retrieval service is not configured")
	}
	origin := strings.TrimSpace(req.Symbol)
	paths := []string(nil)
	if req.Path != "" {
		if origin != "" {
			return core.ImpactResult{}, errors.New("exactly one of symbol and path is required")
		}
		var err error
		paths, err = normalizePaths([]string{req.Path})
		if err != nil {
			return core.ImpactResult{}, err
		}
		origin = paths[0]
	}
	if origin == "" {
		return core.ImpactResult{}, errors.New("exactly one of symbol and path is required")
	}
	if req.Direction != graph.Upstream && req.Direction != graph.Downstream && req.Direction != graph.Both {
		return core.ImpactResult{}, fmt.Errorf("unknown graph direction %q", req.Direction)
	}
	if req.Depth < 1 || req.Depth > 2 {
		return core.ImpactResult{}, errors.New("graph depth must be 1 or 2")
	}
	syncResult, err := s.cfg.Freshener.EnsureFresh(ctx, paths, sink)
	var pending *indexer.FreshnessError
	if err != nil && !errors.As(err, &pending) {
		return core.ImpactResult{}, err
	}
	indexing := time.Since(started)
	graphStarted := time.Now()
	g := s.cfg.Freshener.Graph()
	if g == nil {
		return core.ImpactResult{}, errors.New("code graph is unavailable")
	}
	result := g.Impact(origin, req.Direction, req.Depth)
	if len(result.Warnings) != 0 {
		if strings.HasPrefix(result.Warnings[0], "ambiguous") {
			return result, ErrAmbiguousOrigin
		}
		return core.ImpactResult{}, ErrMissingOrigin
	}
	result.Generation = syncResult.Generation
	result.Warnings = append(result.Warnings, compactIndexWarnings(syncResult.Warnings)...)
	result.Freshness = &core.Freshness{Generation: syncResult.Generation, State: s.cfg.Freshener.Status().State, Pending: syncResult.Pending}
	matches := make([]core.Candidate, 0, len(result.Matches))
	for _, match := range result.Matches {
		if usefulGraphLocation(match) {
			matches = append(matches, match)
		}
	}
	result.Matches = matches
	result.Timing.Indexing = indexing
	result.Timing.Retrieval = time.Since(graphStarted)
	result.Timing.Total = time.Since(started)
	return result, nil
}

func budgetImpact(origin core.Candidate, matches []core.Candidate, requested int) ([]core.Candidate, core.Budget) {
	encoded, _ := json.Marshal(origin)
	used := estimatedTokens(string(encoded))
	result := make([]core.Candidate, 0, len(matches))
	truncated := false
	for _, match := range matches {
		encoded, _ = json.Marshal(match)
		tokens := estimatedTokens(string(encoded))
		if used+tokens > requested {
			truncated = true
			continue
		}
		used += tokens
		result = append(result, match)
	}
	return result, core.Budget{Requested: requested, Used: used, Truncated: truncated}
}

func impactLocation(candidate core.Candidate) core.Candidate {
	return core.Candidate{
		Hops: candidate.Hops, CallLine: candidate.CallLine,
		Path: candidate.Path, Symbol: candidate.Symbol, Relation: candidate.Relation, Direction: candidate.Direction, Resolution: candidate.Resolution,
		StartLine: candidate.StartLine, EndLine: candidate.EndLine,
	}
}

func expandGraph(g *graph.Graph, terms, paths []string, depth int) []core.Candidate {
	if g == nil {
		return nil
	}
	allowed := map[string]bool{}
	for _, value := range paths {
		allowed[value] = true
	}
	result := []core.Candidate{}
	seen := map[string]bool{}
	for _, term := range terms[:min(32, len(terms))] {
		impact := g.Impact(term, graph.Both, depth)
		if len(impact.Warnings) == 0 && usefulGraphLocation(impact.Origin) && (len(allowed) == 0 || allowed[impact.Origin.Path]) && !seen[candidateKey(impact.Origin)] {
			seen[candidateKey(impact.Origin)] = true
			result = append(result, impact.Origin)
		}
		for _, candidate := range impact.Matches {
			if !usefulGraphLocation(candidate) || seen[candidateKey(candidate)] || len(allowed) != 0 && !allowed[candidate.Path] {
				continue
			}
			seen[candidateKey(candidate)] = true
			result = append(result, candidate)
		}
	}
	return result
}

func expandCandidateGraph(g *graph.Graph, seeds []core.Candidate, paths []string, depth int) []core.Candidate {
	if g == nil {
		return nil
	}
	allowed := make(map[string]bool, len(paths))
	for _, value := range paths {
		allowed[value] = true
	}
	result := []core.Candidate{}
	seen := map[string]bool{}
	seeded := 0
	for _, seed := range seeds {
		if seed.ID == "" || seed.Type == "doc" || seed.Type == "documentation" || seed.Symbol == seed.Path {
			continue
		}
		seeded++
		for _, match := range g.Neighbors([]string{seed.ID}, graph.Both, depth) {
			candidate := core.Candidate{
				ID: match.Unit.ID, Type: match.Unit.Kind, Language: match.Unit.Language, Extension: match.Unit.Extension,
				Path: match.Unit.Path, Symbol: match.Unit.QualifiedName, Relation: match.Relation, Direction: match.Direction, Resolution: match.Resolution, FileHash: match.Unit.FileHash,
				StartLine: match.Unit.StartLine, EndLine: match.Unit.EndLine, Weight: match.Unit.Weight, Content: match.Unit.Source,
				Match: fmt.Sprintf("graph_distance_%d", match.Distance),
			}
			if candidate.Symbol == "" {
				candidate.Symbol = match.Unit.Name
			}
			if !usefulGraphLocation(candidate) || seen[candidateKey(candidate)] || len(allowed) != 0 && !allowed[candidate.Path] {
				continue
			}
			seen[candidateKey(candidate)] = true
			result = append(result, candidate)
		}
		if seeded == 12 {
			break
		}
	}
	return result
}

func usefulGraphLocation(candidate core.Candidate) bool {
	return candidate.Type != "file" && candidate.Type != "package" && candidate.Relation != "imports" && candidate.Relation != "contains"
}

func concreteLocations(candidates []core.Candidate) []core.Candidate {
	result := make([]core.Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.Type == "file" || candidate.Type == "package" {
			continue
		}
		result = append(result, candidate)
	}
	return result
}

func normalizePaths(values []string) ([]string, error) {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
		clean := path.Clean(value)
		if value == "" || clean == "." || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			return nil, fmt.Errorf("invalid project-relative path %q", value)
		}
		if !seen[clean] {
			seen[clean] = true
			result = append(result, clean)
		}
	}
	sort.Strings(result)
	return result, nil
}

func unique(values []string) []string {
	result := values[:0]
	for index, value := range values {
		if index == 0 || value != values[index-1] {
			result = append(result, value)
		}
	}
	return result
}

// Go signature types and local struct literals may not have call edges.
// Resolve their exact package-qualified declarations in the current graph.
func referencedTypes(g *graph.Graph, seeds []core.Candidate, paths []string) []core.Candidate {
	if g == nil {
		return nil
	}
	seen := map[string]bool{}
	var declarations []core.Candidate
	for _, seed := range seeds[:min(len(seeds), 12)] {
		if seed.Extension != ".go" {
			continue
		}
		pkg, _, ok := strings.Cut(seed.Symbol, ".")
		if !ok {
			continue
		}
		for _, name := range termToken.FindAllString(seed.Content, 128) {
			if name[0] < 'A' || name[0] > 'Z' || strings.Contains(name, ".") {
				continue
			}
			symbol := pkg + "." + name
			if seen[symbol] {
				continue
			}
			c, ok := g.Lookup(symbol)
			if !ok || c.Type != "interface" && c.Type != "type" && c.Type != "constant" || path.Dir(c.Path) != path.Dir(seed.Path) {
				continue
			}
			if len(paths) > 0 && !slices.Contains(paths, c.Path) {
				continue
			}
			seen[symbol] = true
			declarations = append(declarations, c)
			if len(declarations) == 32 {
				return declarations
			}
		}
	}
	return declarations
}
