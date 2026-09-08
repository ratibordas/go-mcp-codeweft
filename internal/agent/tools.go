package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/ollama"
)

type ledger struct {
	locations    map[string]core.Candidate
	generation   uint64
	warnings     []string
	status       *core.IndexStatus
	refresh      *core.SyncResult
	indexTime    time.Duration
	investigated bool
}

func newLedger() *ledger { return &ledger{locations: map[string]core.Candidate{}} }

func (l *ledger) record(candidate core.Candidate) {
	if candidate.Path != "" && candidate.StartLine != 0 && candidate.EndLine >= candidate.StartLine {
		l.locations[locationKey(candidate.Path, candidate.Symbol, candidate.StartLine, candidate.EndLine)] = candidate
	}
}

func (l *ledger) observe(path, symbol string, start, end uint32) (core.Candidate, bool) {
	candidate, ok := l.locations[locationKey(path, symbol, start, end)]
	if ok {
		return candidate, true
	}
	var best core.Candidate
	bestSpan := ^uint32(0)
	bestSymbol := false
	for _, candidate := range l.locations {
		if candidate.Path != path || start < candidate.StartLine || end > candidate.EndLine || end < start {
			continue
		}
		symbolMatch := symbol == "" || symbol == candidate.Symbol
		span := candidate.EndLine - candidate.StartLine
		if bestSpan == ^uint32(0) || symbolMatch && !bestSymbol || symbolMatch == bestSymbol && span < bestSpan {
			best, bestSpan, bestSymbol = candidate, span, symbolMatch
		}
	}
	if bestSpan == ^uint32(0) {
		bestDistance := ^uint32(0)
		for _, candidate := range l.locations {
			if candidate.Path != path || start > candidate.EndLine || end < candidate.StartLine {
				continue
			}
			symbolMatch := symbol != "" && symbol == candidate.Symbol
			distance := uint32(0)
			if candidate.StartLine > start {
				distance = candidate.StartLine - start
			} else {
				distance = start - candidate.StartLine
			}
			span := candidate.EndLine - candidate.StartLine
			if bestSpan == ^uint32(0) || symbolMatch && !bestSymbol || symbolMatch == bestSymbol && (distance < bestDistance || distance == bestDistance && span < bestSpan) {
				best, bestSpan, bestDistance, bestSymbol = candidate, span, distance, symbolMatch
			}
		}
		if bestSpan == ^uint32(0) {
			return core.Candidate{}, false
		}
		return best, true
	}
	best.StartLine, best.EndLine = start, end
	return best, true
}

func locationKey(filePath, symbol string, start, end uint32) string {
	return fmt.Sprintf("%s\x00%s\x00%d\x00%d", filePath, symbol, start, end)
}

func (s *Service) repositoryTools() []ollama.Tool {
	return []ollama.Tool{
		tool("project_index_status", "Inspect current indexing state, progress, throughput, ETA, pending paths, and generation.", `{"type":"object","additionalProperties":false}`),
		tool("project_refresh", "Run or join a delta or full project index refresh.", `{"type":"object","additionalProperties":false,"required":["mode"],"properties":{"mode":{"type":"string","enum":["delta","full"]}}}`),
		tool("search_code", "Search current code and SQL. Returns source internally for reasoning.", `{"type":"object","additionalProperties":false,"required":["query"],"properties":{"query":{"type":"string"},"paths":{"type":"array","items":{"type":"string"}},"limit":{"type":"integer","minimum":1,"maximum":24}}}`),
		tool("search_docs", "Search current Markdown and Obsidian documentation using full text and embeddings.", `{"type":"object","additionalProperties":false,"required":["query"],"properties":{"query":{"type":"string"},"paths":{"type":"array","items":{"type":"string"}},"limit":{"type":"integer","minimum":1,"maximum":16}}}`),
		tool("graph_neighbors", "Inspect a bounded code graph neighborhood for an exact symbol or path.", `{"type":"object","additionalProperties":false,"required":["origin","direction","depth"],"properties":{"origin":{"type":"string"},"direction":{"type":"string","enum":["upstream","downstream","both"]},"depth":{"type":"integer","minimum":1,"maximum":2},"include_structural":{"type":"boolean"},"limit":{"type":"integer","minimum":1,"maximum":40}}}`),
		tool("read_locations", "Read exact current source or documentation line ranges selected from prior observations.", `{"type":"object","additionalProperties":false,"required":["locations"],"properties":{"locations":{"type":"array","minItems":1,"maxItems":12,"items":{"type":"object","additionalProperties":false,"required":["path","start_line","end_line"],"properties":{"path":{"type":"string"},"symbol":{"type":"string"},"start_line":{"type":"integer","minimum":1},"end_line":{"type":"integer","minimum":1}}}}}}`),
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
	case "read_locations":
		result, err = s.readLocations(ctx, call.Function.Arguments, l, sink)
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
	limit := bounded(input.Limit, 12, 24)
	items, err := s.cfg.Store.SearchCode(ctx, s.cfg.ProjectID, input.Query, input.Query, paths, limit)
	if err != nil {
		return searchObservation{}, err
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
	for _, candidate := range items {
		l.record(candidate)
	}
	for index := range items {
		items[index] = sourcePreview(items[index], input.Query)
	}
	l.generation = syncResult.Generation
	l.warnings = append(l.warnings, warnings...)
	l.investigated = true
	return searchObservation{Generation: syncResult.Generation, Results: items, Warnings: warnings}, nil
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
	limit := bounded(input.Limit, 8, 16)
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
	for _, candidate := range items {
		l.record(candidate)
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
	limit := bounded(input.Limit, 20, 40)
	if len(items) > limit {
		items = items[:limit]
	}
	sanitizeCandidates(items)
	for _, candidate := range items {
		l.record(candidate)
	}
	for index := range items {
		items[index] = sourcePreview(items[index], "")
	}
	l.generation = syncResult.Generation
	warnings := uniqueStrings(syncResult.Warnings)
	l.warnings = append(l.warnings, warnings...)
	l.investigated = true
	return searchObservation{Generation: syncResult.Generation, Results: items, Warnings: warnings}, nil
}

func (s *Service) readLocations(ctx context.Context, raw json.RawMessage, l *ledger, sink core.ProgressSink) (searchObservation, error) {
	var input struct {
		Locations []struct {
			Path      string `json:"path"`
			Symbol    string `json:"symbol"`
			StartLine uint32 `json:"start_line"`
			EndLine   uint32 `json:"end_line"`
		} `json:"locations"`
	}
	if err := decodeStrict(raw, &input); err != nil {
		return searchObservation{}, err
	}
	if len(input.Locations) == 0 || len(input.Locations) > 12 {
		return searchObservation{}, errors.New("locations must contain 1 to 12 items")
	}
	requestedPaths := make([]string, 0, len(input.Locations))
	for _, location := range input.Locations {
		requestedPaths = append(requestedPaths, location.Path)
	}
	paths, err := cleanPaths(requestedPaths)
	if err != nil {
		return searchObservation{}, err
	}
	started := time.Now()
	syncResult, err := s.cfg.Index.EnsureFresh(ctx, paths, sink)
	l.indexTime += time.Since(started)
	if err != nil {
		return searchObservation{}, err
	}
	manifest := s.cfg.Index.Manifest()
	items := make([]core.Candidate, 0, len(input.Locations))
	totalLines, totalBytes := uint32(0), 0
	for _, location := range input.Locations {
		cleaned, err := cleanPath(location.Path)
		if err != nil {
			return searchObservation{}, err
		}
		state, ok := manifest[cleaned]
		if !ok || state.Deleted {
			return searchObservation{}, fmt.Errorf("path %q is not active", cleaned)
		}
		if location.StartLine == 0 || location.EndLine < location.StartLine {
			return searchObservation{}, fmt.Errorf("invalid line range for %q", cleaned)
		}
		data, err := os.ReadFile(filepath.Join(s.cfg.Root, filepath.FromSlash(cleaned)))
		if err != nil {
			return searchObservation{}, err
		}
		hash := sha256.Sum256(data)
		if hex.EncodeToString(hash[:]) != state.Hash {
			return searchObservation{}, fmt.Errorf("path %q changed during read", cleaned)
		}
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		if int(location.EndLine) > len(lines) {
			return searchObservation{}, fmt.Errorf("line range exceeds %q", cleaned)
		}
		totalLines += location.EndLine - location.StartLine + 1
		content := strings.Join(lines[location.StartLine-1:location.EndLine], "\n")
		totalBytes += len(content)
		if totalLines > 400 || totalBytes > 64<<10 {
			return searchObservation{}, errors.New("read_locations output exceeds 400 lines or 64 KiB")
		}
		symbol := ""
		if observed, ok := l.observe(cleaned, location.Symbol, location.StartLine, location.EndLine); ok {
			symbol = observed.Symbol
		}
		candidate := core.Candidate{
			Type: state.Kind, Language: state.Language, Extension: state.Extension, Path: cleaned,
			Symbol: symbol, FileHash: state.Hash, StartLine: location.StartLine, EndLine: location.EndLine, Content: content,
		}
		items = append(items, candidate)
		l.record(candidate)
	}
	l.generation = syncResult.Generation
	warnings := uniqueStrings(syncResult.Warnings)
	l.warnings = append(l.warnings, warnings...)
	l.investigated = true
	return searchObservation{Generation: syncResult.Generation, Results: items, Warnings: warnings}, nil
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
	if len(lines) <= 40 {
		return candidate
	}
	center := 0
	terms := strings.Fields(strings.ToLower(query))
	found := false
	for index, line := range lines {
		lowerLine := strings.ToLower(line)
		for _, term := range terms {
			term = strings.Trim(term, " \t\r\n.,:;!?()[]{}\"'")
			if len(term) > 2 && strings.Contains(lowerLine, term) {
				center = index
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	start := max(0, center-10)
	end := min(len(lines), start+40)
	start = max(0, end-40)
	candidate.Content = fmt.Sprintf("[excerpt lines %d-%d of %d-%d]\n%s", candidate.StartLine+uint32(start), candidate.StartLine+uint32(end-1), candidate.StartLine, candidate.EndLine, strings.Join(lines[start:end], "\n"))
	return candidate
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
