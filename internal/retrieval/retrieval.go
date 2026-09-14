package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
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
	ProjectID  string
	Freshener  Freshener
	Store      SearchStore
	Embedder   core.Embedder
	GraphDepth int
	MaxTokens  int
}

type Service struct{ cfg Config }

func New(cfg Config) *Service {
	if cfg.GraphDepth < 1 || cfg.GraphDepth > 2 {
		cfg.GraphDepth = 2
	}
	return &Service{cfg: cfg}
}

func (s *Service) Retrieve(ctx context.Context, req core.SearchRequest, sink core.ProgressSink) (core.RetrievalResult, error) {
	started := time.Now()
	if strings.TrimSpace(req.Question) == "" {
		return core.RetrievalResult{}, errors.New("question is required")
	}
	if s == nil || s.cfg.Freshener == nil || s.cfg.Store == nil {
		return core.RetrievalResult{}, errors.New("retrieval service is not configured")
	}
	paths, err := normalizePaths(req.Paths)
	if err != nil {
		return core.RetrievalResult{}, err
	}
	type embeddingResult struct {
		vectors [][]float32
		err     error
	}
	embedCtx, cancelEmbed := context.WithCancel(ctx)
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
	if err != nil {
		return core.RetrievalResult{}, err
	}
	searchPaths := expandPathScopes(paths, s.cfg.Freshener.Manifest())
	indexing := time.Since(started)
	retrievalStarted := time.Now()
	terms := extractTerms(req.Question)
	query := fullTextQuery(terms, req.Question)
	rankQuery := rankingQuery(terms, query)

	type searchResult struct {
		kind       string
		candidates []core.Candidate
		err        error
	}
	results := make(chan searchResult, 3)
	go func() {
		items, searchErr := s.cfg.Store.SearchCode(ctx, s.cfg.ProjectID, query, rankQuery, searchPaths, 50)
		results <- searchResult{kind: "code", candidates: items, err: searchErr}
	}()
	go func() {
		items, searchErr := s.cfg.Store.SearchDocsFTS(ctx, s.cfg.ProjectID, query, searchPaths, 50)
		results <- searchResult{kind: "docs", candidates: items, err: searchErr}
	}()
	go func() {
		embedded := <-embedding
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
				warnings = append(warnings, "document vector search unavailable: "+result.err.Error())
			} else {
				requiredErr = errors.Join(requiredErr, fmt.Errorf("%s search: %w", result.kind, result.err))
			}
			continue
		}
		if len(result.candidates) != 0 {
			lists = append(lists, result.candidates)
		}
	}
	if requiredErr != nil {
		return core.RetrievalResult{}, requiredErr
	}
	preliminary := rank(lists, terms)
	if graphCandidates := expandGraph(s.cfg.Freshener.Graph(), terms, searchPaths, s.cfg.GraphDepth); len(graphCandidates) != 0 {
		lists = append(lists, graphCandidates)
	}
	if graphCandidates := expandCandidateGraph(s.cfg.Freshener.Graph(), preliminary, searchPaths, s.cfg.GraphDepth); len(graphCandidates) != 0 {
		lists = append(lists, graphCandidates)
	}
	candidates := rank(lists, terms)
	candidates = filterRouteIntent(candidates, terms)
	candidates = concreteLocations(candidates)
	for index := range candidates {
		candidates[index] = focusCandidate(candidates[index], terms)
	}
	candidates = withinCandidateBudget(candidates, candidateTokenBudget)
	sort.Strings(warnings)
	return core.RetrievalResult{
		Candidates: candidates, Warnings: unique(warnings), Generation: syncResult.Generation,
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
	if err != nil {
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
		return core.ImpactResult{}, errors.New(result.Warnings[0])
	}
	result.Generation = syncResult.Generation
	result.Warnings = append(result.Warnings, compactIndexWarnings(syncResult.Warnings)...)
	result.Origin = impactLocation(result.Origin)
	matches := make([]core.Candidate, 0, len(result.Matches))
	for _, match := range result.Matches {
		if usefulGraphLocation(match) {
			matches = append(matches, impactLocation(match))
		}
	}
	result.Matches = matches
	requested := req.MaxTokens
	if requested == 0 {
		requested = s.cfg.MaxTokens
	}
	requested = normalizedMaxTokens(requested)
	result.Matches, result.Budget = budgetImpact(result.Origin, result.Matches, requested)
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
		Path: candidate.Path, Symbol: candidate.Symbol, Relation: candidate.Relation,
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
	for _, term := range terms {
		impact := g.Impact(term, graph.Both, depth)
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
				Path: match.Unit.Path, Symbol: match.Unit.QualifiedName, Relation: match.Relation, FileHash: match.Unit.FileHash,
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
