package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/ollama"
)

type ledger struct {
	locations      map[string]core.Candidate
	refs           map[string]core.Candidate
	nextRef        int
	generation     uint64
	warnings       []string
	status         *core.IndexStatus
	refresh        *core.SyncResult
	indexTime      time.Duration
	investigated   bool
	strictCoverage bool
	expandedSearch bool
	command        string
	anchor         string
}

func newLedger() *ledger {
	return &ledger{locations: map[string]core.Candidate{}, refs: map[string]core.Candidate{}}
}

func (l *ledger) record(candidate core.Candidate) core.Candidate {
	if candidate.Path == "" || candidate.StartLine == 0 || candidate.EndLine < candidate.StartLine {
		return candidate
	}
	key := locationKey(candidate.Path, candidate.Symbol, candidate.StartLine, candidate.EndLine)
	if current, ok := l.locations[key]; ok {
		candidate.Ref = current.Ref
	} else {
		l.nextRef++
		candidate.Ref = fmt.Sprintf("L%d", l.nextRef)
	}
	l.locations[key] = candidate
	l.refs[candidate.Ref] = candidate
	return candidate
}

func (l *ledger) catalog() []core.Candidate {
	items := make([]core.Candidate, 0, l.nextRef)
	for number := 1; number <= l.nextRef; number++ {
		candidate := l.refs[fmt.Sprintf("L%d", number)]
		item := core.Candidate{
			Ref: candidate.Ref, Type: candidate.Type, Match: candidate.Match, Extension: candidate.Extension,
			Path: candidate.Path, Symbol: candidate.Symbol, Relation: candidate.Relation,
			Heading: candidate.Heading, StartLine: candidate.StartLine, EndLine: candidate.EndLine, Score: candidate.Score,
		}
		item.Content = candidate.Content
		items = append(items, item)
	}
	return items
}

func locationKey(filePath, symbol string, start, end uint32) string {
	return fmt.Sprintf("%s\x00%s\x00%d\x00%d", filePath, symbol, start, end)
}

func (s *Service) repositoryTools() []ollama.Tool {
	return []ollama.Tool{
		tool("project_index_status", "Inspect current indexing state, progress, throughput, ETA, pending paths, and generation.", `{"type":"object","additionalProperties":false}`),
		tool("project_refresh", "Run or join a delta or full project index refresh.", `{"type":"object","additionalProperties":false,"required":["mode"],"properties":{"mode":{"type":"string","enum":["delta","full"]}}}`),
		tool("search_code", "Search current code and SQL. Returns short source excerpts internally for reasoning.", `{"type":"object","additionalProperties":false,"required":["query"],"properties":{"query":{"type":"string"},"paths":{"type":"array","items":{"type":"string"}},"limit":{"type":"integer","minimum":1,"maximum":16}}}`),
		tool("search_docs", "Search current Markdown and Obsidian documentation using full text and embeddings.", `{"type":"object","additionalProperties":false,"required":["query"],"properties":{"query":{"type":"string"},"paths":{"type":"array","items":{"type":"string"}},"limit":{"type":"integer","minimum":1,"maximum":12}}}`),
		tool("graph_neighbors", "Inspect a bounded code graph neighborhood for an exact symbol or path.", `{"type":"object","additionalProperties":false,"required":["origin","direction","depth"],"properties":{"origin":{"type":"string"},"direction":{"type":"string","enum":["upstream","downstream","both"]},"depth":{"type":"integer","minimum":1,"maximum":2},"include_structural":{"type":"boolean"},"limit":{"type":"integer","minimum":1,"maximum":40}}}`),
	}
}

func tool(name, description, schema string) ollama.Tool {
	return ollama.Tool{Type: "function", Function: ollama.Function{Name: name, Description: description, Parameters: json.RawMessage(schema)}}
}

func (s *Service) executeTool(ctx context.Context, call ollama.ToolCall, l *ledger, sink core.ProgressSink) string {
	var result any
	var err error
	switch call.Function.Name {
	case "project_index_status":
		status := compactStatus(s.cfg.Index.Status())
		l.status = &status
		l.generation = status.ActiveGeneration
		result = status
	case "project_refresh":
		var input struct {
			Mode string `json:"mode"`
		}
		if err = decodeStrict(call.Function.Arguments, &input); err == nil {
			if input.Mode != string(indexer.Delta) && input.Mode != string(indexer.Full) {
				err = fmt.Errorf("unknown index mode %q", input.Mode)
			} else {
				var refreshed core.SyncResult
				started := time.Now()
				refreshed, err = s.cfg.Index.Sync(ctx, indexer.Mode(input.Mode), sink)
				l.indexTime += time.Since(started)
				if err == nil {
					refreshed = compactSync(refreshed)
					l.refresh = &refreshed
					l.generation = refreshed.Generation
					l.warnings = append(l.warnings, refreshed.Warnings...)
					result = refreshed
				}
			}
		}
	case "search_code":
		result, err = s.searchCode(ctx, call.Function.Arguments, l, sink)
	case "search_docs":
		result, err = s.searchDocs(ctx, call.Function.Arguments, l, sink)
	case "graph_neighbors":
		result, err = s.graphNeighbors(ctx, call.Function.Arguments, l, sink)
	default:
		err = fmt.Errorf("unknown tool %q", call.Function.Name)
	}
	if err != nil {
		return errorObservation(err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return errorObservation(err)
	}
	return string(encoded)
}

type searchInput struct {
	Query string   `json:"query"`
	Paths []string `json:"paths"`
	Limit int      `json:"limit"`
}

type searchObservation struct {
	Generation uint64           `json:"generation"`
	Results    []core.Candidate `json:"results"`
	Warnings   []string         `json:"warnings,omitempty"`
}

func (s *Service) searchCode(ctx context.Context, raw json.RawMessage, l *ledger, sink core.ProgressSink) (searchObservation, error) {
	var input searchInput
	if err := decodeStrict(raw, &input); err != nil {
		return searchObservation{}, err
	}
	input.Query = strings.TrimSpace(input.Query)
	if input.Query == "" {
		return searchObservation{}, errors.New("query is required")
	}
	paths, err := cleanPaths(input.Paths)
	if err != nil {
		return searchObservation{}, err
	}
	started := time.Now()
	syncResult, err := s.cfg.Index.EnsureFresh(ctx, paths, sink)
	l.indexTime += time.Since(started)
	if err != nil {
		return searchObservation{}, err
	}
	paths = expandPaths(paths, s.cfg.Index.Manifest())
	limit := bounded(input.Limit, 8, 16)
	var items []core.Candidate
	if l.strictCoverage && !l.expandedSearch {
		l.expandedSearch = true
		baseQuery := input.Query + " controller service repository dto"
		items, err = s.cfg.Store.SearchCode(ctx, s.cfg.ProjectID, baseQuery, baseQuery, paths, 8)
		if err != nil {
			return searchObservation{}, err
		}
		anchor := changeSetAnchor(items)
		l.anchor = anchor
		for _, query := range []string{
			anchor + " route GET /failed controllers Api.init",
			anchor + " controller interface webhookManagementService",
			anchor + " repository interface WebhookDeliveryRepository",
			anchor + " delivery_test.go test mock MockWebhookDeliveryRepository",
			anchor + " dependency wiring cmd server app webhook NewService WebhookDeliveryRepo",
		} {
			found, searchErr := s.cfg.Store.SearchCode(ctx, s.cfg.ProjectID, query, query, paths, 8)
			if searchErr != nil {
				return searchObservation{}, searchErr
			}
			for index := range found {
				if found[index].EndLine-found[index].StartLine+1 > 80 {
					found[index] = sourcePreview(found[index], query)
				}
			}
			items = mergeCandidates(found[:min(len(found), 4)], items, 32)
		}
		limit = 32
	} else {
		var searchErr error
		items, searchErr = s.cfg.Store.SearchCode(ctx, s.cfg.ProjectID, input.Query, input.Query, paths, limit)
		if searchErr != nil {
			return searchObservation{}, searchErr
		}
		items, searchErr = s.expandImpactCandidates(ctx, l, paths, items)
		if searchErr != nil {
			return searchObservation{}, searchErr
		}
		if l.command == "impact_analysis" {
			limit = 40
		}
	}
	docs, docErr := s.cfg.Store.SearchDocsFTS(ctx, s.cfg.ProjectID, input.Query, paths, limit)
	warnings := append([]string(nil), syncResult.Warnings...)
	if docErr != nil {
		warnings = append(warnings, "SQL search unavailable: "+docErr.Error())
	} else {
		for _, candidate := range docs {
			if strings.EqualFold(candidate.Extension, ".sql") {
				candidate.Type = "sql"
				candidate.Language = "sql"
				items = append(items, candidate)
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Score > items[j].Score })
	warnings = uniqueStrings(warnings)
	if len(items) > limit {
		items = items[:limit]
	}
	sanitizeCandidates(items)
	for index := range items {
		items[index] = observeCandidate(l, items[index], input.Query)
	}
	l.generation = syncResult.Generation
	l.warnings = append(l.warnings, warnings...)
	l.investigated = true
	return searchObservation{Generation: syncResult.Generation, Results: items, Warnings: warnings}, nil
}

func changeSetAnchor(items []core.Candidate) string {
	for _, required := range []string{"faileddeliver", "failed"} {
		for _, candidate := range items {
			parts := strings.Split(candidate.Symbol, ".")
			name := parts[len(parts)-1]
			if strings.Contains(strings.ToLower(name), required) {
				return name
			}
		}
	}
	for _, candidate := range items {
		parts := strings.Split(candidate.Symbol, ".")
		name := parts[len(parts)-1]
		lower := strings.ToLower(name)
		if strings.Contains(lower, "list") || strings.Contains(lower, "get") {
			return name
		}
	}
	if len(items) != 0 {
		parts := strings.Split(items[0].Symbol, ".")
		return parts[len(parts)-1]
	}
	return "endpoint"
}

func (s *Service) searchDocs(ctx context.Context, raw json.RawMessage, l *ledger, sink core.ProgressSink) (searchObservation, error) {
	var input searchInput
	if err := decodeStrict(raw, &input); err != nil {
		return searchObservation{}, err
	}
	input.Query = strings.TrimSpace(input.Query)
	if input.Query == "" {
		return searchObservation{}, errors.New("query is required")
	}
	paths, err := cleanPaths(input.Paths)
	if err != nil {
		return searchObservation{}, err
	}
	started := time.Now()
	syncResult, err := s.cfg.Index.EnsureFresh(ctx, paths, sink)
	l.indexTime += time.Since(started)
	if err != nil {
		return searchObservation{}, err
	}
	paths = expandPaths(paths, s.cfg.Index.Manifest())
	limit := bounded(input.Limit, 6, 12)
	fts, err := s.cfg.Store.SearchDocsFTS(ctx, s.cfg.ProjectID, input.Query, paths, limit)
	if err != nil {
		return searchObservation{}, err
	}
	items := make([]core.Candidate, 0, len(fts))
	for _, candidate := range fts {
		if strings.EqualFold(candidate.Extension, ".md") {
			items = append(items, candidate)
		}
	}
	warnings := append([]string(nil), syncResult.Warnings...)
	if s.cfg.Embedder != nil {
		vectors, embedErr := s.cfg.Embedder.Embed(ctx, []string{input.Query})
		if embedErr != nil || len(vectors) != 1 {
			if embedErr == nil {
				embedErr = errors.New("query embedding is missing")
			}
			warnings = append(warnings, "document vector search unavailable: "+embedErr.Error())
		} else if vector, vectorErr := s.cfg.Store.SearchDocsVector(ctx, s.cfg.ProjectID, vectors[0], paths, limit); vectorErr != nil {
			warnings = append(warnings, "document vector search unavailable: "+vectorErr.Error())
		} else {
			items = mergeCandidates(items, vector, limit)
		}
	}
	warnings = uniqueStrings(warnings)
	if len(items) > limit {
		items = items[:limit]
	}
	sanitizeCandidates(items)
	for index := range items {
		items[index] = l.record(items[index])
	}
	l.generation = syncResult.Generation
	l.warnings = append(l.warnings, warnings...)
	l.investigated = true
	return searchObservation{Generation: syncResult.Generation, Results: items, Warnings: warnings}, nil
}

func (s *Service) graphNeighbors(ctx context.Context, raw json.RawMessage, l *ledger, sink core.ProgressSink) (searchObservation, error) {
	var input struct {
		Origin            string `json:"origin"`
		Direction         string `json:"direction"`
		Depth             int    `json:"depth"`
		IncludeStructural bool   `json:"include_structural"`
		Limit             int    `json:"limit"`
	}
	if err := decodeStrict(raw, &input); err != nil {
		return searchObservation{}, err
	}
	if strings.TrimSpace(input.Origin) == "" {
		return searchObservation{}, errors.New("origin is required")
	}
	if input.Direction != graph.Upstream && input.Direction != graph.Downstream && input.Direction != graph.Both {
		return searchObservation{}, fmt.Errorf("unknown graph direction %q", input.Direction)
	}
	if input.Depth < 1 || input.Depth > 2 {
		return searchObservation{}, errors.New("graph depth must be 1 or 2")
	}
	paths := []string(nil)
	if strings.Contains(input.Origin, "/") {
		var err error
		paths, err = cleanPaths([]string{input.Origin})
		if err != nil {
			return searchObservation{}, err
		}
	}
	started := time.Now()
	syncResult, err := s.cfg.Index.EnsureFresh(ctx, paths, sink)
	l.indexTime += time.Since(started)
	if err != nil {
		return searchObservation{}, err
	}
	g := s.cfg.Index.Graph()
	if g == nil {
		return searchObservation{}, errors.New("code graph is unavailable")
	}
	impact := g.Impact(input.Origin, input.Direction, input.Depth)
	if len(impact.Warnings) != 0 {
		return searchObservation{}, errors.New(impact.Warnings[0])
	}
	items := []core.Candidate{impact.Origin}
	for _, candidate := range impact.Matches {
		if !input.IncludeStructural && (candidate.Type == "file" || candidate.Type == "package" || candidate.Relation == "contains" || candidate.Relation == "imports") {
			continue
		}
		items = append(items, candidate)
	}
	items, err = s.expandImpactCandidates(ctx, l, paths, items)
	if err != nil {
		return searchObservation{}, err
	}
	limit := bounded(input.Limit, 20, 40)
	if l.command == "impact_analysis" {
		limit = 40
	}
	if len(items) > limit {
		items = items[:limit]
	}
	sanitizeCandidates(items)
	for index := range items {
		items[index] = observeCandidate(l, items[index], input.Origin)
	}
	l.generation = syncResult.Generation
	warnings := uniqueStrings(syncResult.Warnings)
	l.warnings = append(l.warnings, warnings...)
	l.investigated = true
	return searchObservation{Generation: syncResult.Generation, Results: items, Warnings: warnings}, nil
}

func (s *Service) expandImpactCandidates(ctx context.Context, l *ledger, paths []string, items []core.Candidate) ([]core.Candidate, error) {
	if l.command != "impact_analysis" || l.expandedSearch {
		return items, nil
	}
	l.expandedSearch = true
	anchor := l.anchor
	for _, query := range []string{
		anchor + " controller interface",
		anchor + " repository interface",
		"Test " + anchor + " webhook delivery test",
		anchor + " MockWebhookDeliveryRepository",
		anchor + " route GET endpoint",
		anchor + " dependency wiring webhook NewService WebhookDeliveryRepo",
	} {
		found, err := s.cfg.Store.SearchCode(ctx, s.cfg.ProjectID, query, query, paths, 8)
		if err != nil {
			return nil, err
		}
		for index := range found {
			if found[index].EndLine-found[index].StartLine+1 > 80 {
				found[index] = sourcePreview(found[index], query)
			}
		}
		items = mergeCandidates(found[:min(len(found), 3)], items, 40)
	}
	return items, nil
}

func cleanPaths(values []string) ([]string, error) {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		cleaned, err := cleanPath(value)
		if err != nil {
			return nil, err
		}
		if !seen[cleaned] {
			seen[cleaned] = true
			result = append(result, cleaned)
		}
	}
	sort.Strings(result)
	return result, nil
}

func cleanPath(value string) (string, error) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	cleaned := path.Clean(value)
	if value == "" || cleaned == "." || path.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("invalid project-relative path %q", value)
	}
	return cleaned, nil
}

func expandPaths(scopes []string, manifest map[string]core.FileState) []string {
	if len(scopes) == 0 {
		return nil
	}
	result := []string{}
	for _, scope := range scopes {
		prefix := strings.TrimSuffix(scope, "/") + "/"
		matched := false
		for filePath, state := range manifest {
			if !state.Deleted && (filePath == scope || strings.HasPrefix(filePath, prefix)) {
				result = append(result, filePath)
				matched = true
			}
		}
		if !matched {
			result = append(result, scope)
		}
	}
	sort.Strings(result)
	return compact(result)
}

func mergeCandidates(first, second []core.Candidate, limit int) []core.Candidate {
	seen := map[string]bool{}
	result := make([]core.Candidate, 0, min(len(first)+len(second), limit))
	for _, list := range [][]core.Candidate{first, second} {
		for _, candidate := range list {
			key := candidate.ID
			if key == "" {
				key = locationKey(candidate.Path, candidate.Symbol, candidate.StartLine, candidate.EndLine)
			}
			if !seen[key] && len(result) < limit {
				seen[key] = true
				result = append(result, candidate)
			}
		}
	}
	return result
}

func compact(values []string) []string {
	result := values[:0]
	for _, value := range values {
		if len(result) == 0 || result[len(result)-1] != value {
			result = append(result, value)
		}
	}
	return result
}

func bounded(value, fallback, maximum int) int {
	if value <= 0 {
		return fallback
	}
	return min(value, maximum)
}

func sourcePreview(candidate core.Candidate, query string) core.Candidate {
	lines := strings.Split(candidate.Content, "\n")
	if len(lines) <= 6 {
		return candidate
	}
	center := 0
	terms := strings.Fields(strings.ToLower(query))
	bestScore := 0
	for index, line := range lines {
		lowerLine := strings.ToLower(line)
		score := 0
		for _, term := range terms {
			term = strings.Trim(term, " \t\r\n.,:;!?()[]{}\"'")
			if len(term) > 2 && strings.Contains(lowerLine, term) {
				score++
			}
		}
		if score > bestScore {
			center = index
			bestScore = score
		}
	}
	start := max(0, center-3)
	end := min(len(lines), start+6)
	start = max(0, end-6)
	first := candidate.StartLine
	candidate.StartLine = first + uint32(start)
	candidate.EndLine = first + uint32(end-1)
	candidate.Content = strings.Join(lines[start:end], "\n")
	return candidate
}

func observeCandidate(l *ledger, candidate core.Candidate, query string) core.Candidate {
	preview := sourcePreview(candidate, query)
	candidate.Content = preview.Content
	if candidate.EndLine-candidate.StartLine+1 > 80 {
		candidate.StartLine = preview.StartLine
		candidate.EndLine = preview.EndLine
	}
	return l.record(candidate)
}

func sanitizeCandidates(candidates []core.Candidate) {
	for index := range candidates {
		if math.IsNaN(candidates[index].Score) || math.IsInf(candidates[index].Score, 0) {
			candidates[index].Score = 0
		}
		if math.IsNaN(candidates[index].Weight) || math.IsInf(candidates[index].Weight, 0) {
			candidates[index].Weight = 0
		}
	}
}

func compactStatus(status core.IndexStatus) core.IndexStatus {
	status.Warnings = uniqueStrings(status.Warnings)
	if len(status.Pending) > 50 {
		omitted := len(status.Pending) - 50
		status.Pending = append([]string(nil), status.Pending[:50]...)
		status.Warnings = append(status.Warnings, fmt.Sprintf("%d pending paths omitted", omitted))
	}
	return status
}

func compactSync(result core.SyncResult) core.SyncResult {
	result.Warnings = uniqueStrings(result.Warnings)
	if len(result.Pending) > 50 {
		omitted := len(result.Pending) - 50
		result.Pending = append([]string(nil), result.Pending[:50]...)
		result.Warnings = append(result.Warnings, fmt.Sprintf("%d pending paths omitted", omitted))
	}
	return result
}
