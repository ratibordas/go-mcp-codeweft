package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
)

type submittedDocument struct {
	Ref   string `json:"ref"`
	Quote string `json:"quote"`
}

func NormalizeSearch(request core.SearchRequest) (core.SearchRequest, error) {
	if strings.TrimSpace(request.Question) == "" {
		return request, errors.New("question is required")
	}
	switch request.Intent {
	case "":
		if strictChangeSetRequested(request.Question) {
			request.Intent = "change"
		}
	case "lookup", "change":
	default:
		return request, errors.New("intent must be lookup or change")
	}
	paths, err := cleanPaths(request.Paths)
	request.Paths = paths
	return request, err
}

func (s *Service) SearchContext(ctx context.Context, request core.SearchRequest, sink core.ProgressSink) (core.ContextResult, error) {
	request, err := NormalizeSearch(request)
	if err != nil {
		return core.ContextResult{}, err
	}
	if err := checkScope(s.cfg.Root, request.Paths); err != nil {
		return core.ContextResult{}, err
	}
	if s.cfg.Direct != nil {
		return s.directSearch(ctx, request, sink)
	}
	if request.IncludeHashes {
		return core.ContextResult{}, errors.New("include_hashes requires direct or rerank mode")
	}
	result, err := s.run(ctx, searchCommand, request, sink, func(raw json.RawMessage, state *runState) (any, error) {
		return s.validateContext(raw, state, requestedTokens(request.MaxTokens, s.cfg.MaxTokens))
	})
	if err != nil {
		return core.ContextResult{}, err
	}
	return result.(core.ContextResult), nil
}

func (s *Service) Impact(ctx context.Context, request core.ImpactRequest, sink core.ProgressSink) (core.ImpactResult, error) {
	if (strings.TrimSpace(request.Symbol) == "") == (strings.TrimSpace(request.Path) == "") {
		return core.ImpactResult{}, errors.New("exactly one of symbol and path is required")
	}
	if request.Depth < 1 || request.Depth > 2 {
		return core.ImpactResult{}, errors.New("graph depth must be 1 or 2")
	}
	if request.Direction != "upstream" && request.Direction != "downstream" && request.Direction != "both" {
		return core.ImpactResult{}, errors.New("invalid graph direction")
	}
	if request.Path != "" {
		p, err := cleanPath(request.Path)
		if err != nil {
			return core.ImpactResult{}, err
		}
		if err := checkScope(s.cfg.Root, []string{p}); err != nil {
			return core.ImpactResult{}, err
		}
		request.Path = p
	}
	if s.cfg.Direct != nil {
		return s.directImpact(ctx, request, sink)
	}
	result, err := s.run(ctx, impactCommand, request, sink, func(raw json.RawMessage, state *runState) (any, error) {
		return s.validateImpact(raw, state, requestedTokens(request.MaxTokens, s.cfg.MaxTokens))
	})
	if err != nil {
		return core.ImpactResult{}, err
	}
	return result.(core.ImpactResult), nil
}

func (s *Service) Refresh(ctx context.Context, mode indexer.Mode, sink core.ProgressSink) (core.SyncResult, error) {
	if mode != indexer.Delta && mode != indexer.Full {
		return core.SyncResult{}, fmt.Errorf("unknown index mode %q", mode)
	}
	if s.cfg.Direct != nil {
		if err := ctx.Err(); err != nil {
			return core.SyncResult{}, err
		}
		result, err := s.cfg.Index.Sync(ctx, mode, sink)
		return compactSync(result), err
	}
	result, err := s.run(ctx, refreshCommand, map[string]string{"mode": string(mode)}, sink, func(raw json.RawMessage, state *runState) (any, error) {
		var submitted struct{}
		if err := decodeStrict(raw, &submitted); err != nil {
			return nil, err
		}
		if state.ledger.refresh == nil {
			return nil, errors.New("project_refresh must be observed before submit_result")
		}
		return *state.ledger.refresh, nil
	})
	if err != nil {
		return core.SyncResult{}, err
	}
	return result.(core.SyncResult), nil
}

func (s *Service) Status(ctx context.Context, sink core.ProgressSink) (core.IndexStatus, error) {
	if s.cfg.Direct != nil {
		if err := ctx.Err(); err != nil {
			return core.IndexStatus{}, err
		}
		return compactStatus(s.cfg.Index.Status()), nil
	}
	result, err := s.run(ctx, statusCommand, struct{}{}, sink, func(raw json.RawMessage, state *runState) (any, error) {
		var submitted struct{}
		if err := decodeStrict(raw, &submitted); err != nil {
			return nil, err
		}
		if state.ledger.status == nil {
			return nil, errors.New("project_index_status must be observed before submit_result")
		}
		return *state.ledger.status, nil
	})
	if err != nil {
		return core.IndexStatus{}, err
	}
	return result.(core.IndexStatus), nil
}

func (s *Service) validateContext(raw json.RawMessage, state *runState, maxTokens int) (core.ContextResult, error) {
	var submitted struct {
		Locations []submittedDocument `json:"locations"`
	}
	if err := json.Unmarshal(raw, &submitted); err != nil {
		return core.ContextResult{}, err
	}
	if !state.ledger.investigated {
		return core.ContextResult{}, errors.New("repository evidence must be investigated before submit_result")
	}
	v, err := s.verify(state.ledger.generation, state.ledger.paths, nil)
	if err != nil {
		return core.ContextResult{}, err
	}
	defer v.root.Close()
	unverified := map[string]string{}
	selections := submitted.Locations
	evidence := make([]core.Evidence, 0, len(selections))
	seen := map[string]bool{}
	codeID, docID := 0, 0
	for _, selected := range selections {
		candidate, ok := state.ledger.refs[selected.Ref]
		if !ok {
			state.ledger.warnings = append(state.ledger.warnings, fmt.Sprintf("omitted unknown model ref %q", selected.Ref))
			continue
		}
		if seen[candidate.Ref] || !inScope(candidate.Path, state.ledger.paths) {
			continue
		}
		seen[candidate.Ref] = true
		markdown := strings.EqualFold(candidate.Extension, ".md")
		current, ok := v.current(candidate)
		if !ok {
			state.ledger.warnings = append(state.ledger.warnings, "omitted stale model location: "+candidate.Path)
			unverified[roleFor(candidate, candidate.Content)] = "pending"
			v.markPending(candidate.Path)
			continue
		}
		item := core.Evidence{
			Language: candidate.Language, Extension: candidate.Extension, Path: candidate.Path, Symbol: candidate.Symbol,
			Relation: candidate.Relation, Direction: candidate.Direction, Resolution: candidate.Resolution, Heading: candidate.Heading, StartLine: candidate.StartLine, EndLine: candidate.EndLine,
		}
		if markdown {
			if strings.TrimSpace(selected.Quote) == "" || !strings.Contains(current, selected.Quote) {
				state.ledger.warnings = append(state.ledger.warnings, fmt.Sprintf("omitted unverified documentation quote for %s:%d-%d", candidate.Path, candidate.StartLine, candidate.EndLine))
				continue
			}
			docID++
			item.ID, item.Type, item.Format = fmt.Sprintf("D%d", docID), "documentation", "markdown"
			item.Quote = selected.Quote
		} else {
			codeID++
			item.ID, item.Type = fmt.Sprintf("C%d", codeID), "code"
		}
		if state.ledger.strictCoverage {
			if candidate.Resolution == "inferred" || candidate.Resolution == "unresolved" {
				unverified[roleFor(candidate, current)] = "uncertain"
			} else {
				item.Role = roleFor(candidate, current)
			}
		}
		evidence = append(evidence, item)
	}
	if len(evidence) == 0 {
		return core.ContextResult{}, errors.New("model returned no verified evidence")
	}
	result := core.ContextResult{
		Summary: "Verified locations selected by the local model.", Evidence: evidence, Warnings: uniqueStrings(state.ledger.warnings),
		Freshness: v.result(),
		Timing:    timing(state),
	}
	if state.ledger.strictCoverage {
		return budgetChange(result, maxTokens, unverified), nil
	}
	return budgetContext(result, maxTokens), nil
}

func (s *Service) validateImpact(raw json.RawMessage, state *runState, maxTokens int) (core.ImpactResult, error) {
	var submitted struct {
		OriginRef string   `json:"origin_ref"`
		MatchRefs []string `json:"match_refs"`
	}
	if err := json.Unmarshal(raw, &submitted); err != nil {
		return core.ImpactResult{}, err
	}
	if !state.ledger.investigated {
		return core.ImpactResult{}, errors.New("repository evidence must be investigated before submit_result")
	}
	origin, err := state.ledger.location(submitted.OriginRef)
	if err != nil {
		return core.ImpactResult{}, fmt.Errorf("origin: %w", err)
	}
	v, err := s.verify(state.ledger.generation, nil, nil)
	if err != nil {
		return core.ImpactResult{}, err
	}
	defer v.root.Close()
	if _, ok := v.current(origin); !ok {
		return core.ImpactResult{}, errors.New("impact origin is pending")
	}
	matches := make([]core.Candidate, 0, len(submitted.MatchRefs)+5)
	seen := map[string]bool{}
	add := func(candidate core.Candidate) {
		if _, ok := v.current(candidate); !ok {
			v.markPending(candidate.Path)
			state.ledger.warnings = append(state.ledger.warnings, "omitted stale impact location: "+candidate.Path)
			return
		}
		if !validImpactCandidate(origin, candidate) {
			return
		}
		key := locationKey(candidate.Path, candidate.Symbol, candidate.StartLine, candidate.EndLine)
		if !seen[key] {
			seen[key] = true
			matches = append(matches, compactCandidate(candidate))
		}
	}
	for _, ref := range submitted.MatchRefs {
		candidate, err := state.ledger.location(ref)
		if err != nil {
			state.ledger.warnings = append(state.ledger.warnings, "omitted unverified impact location: "+err.Error())
			continue
		}
		add(candidate)
	}
	for _, candidate := range impactSupplements(origin, state.ledger) {
		add(candidate)
	}
	fresh := v.result()
	result := core.ImpactResult{Freshness: &fresh,
		Origin: compactCandidate(origin), Matches: matches, Warnings: uniqueStrings(state.ledger.warnings),
		Generation: state.ledger.generation, Timing: timing(state),
	}
	result.Matches, result.Budget = BudgetCandidates(result.Origin, result.Matches, maxTokens)
	return result, nil
}

func validImpactCandidate(origin, candidate core.Candidate) bool {
	if candidate.Path == origin.Path && candidate.Symbol == origin.Symbol {
		return false
	}
	kind := strings.ToLower(candidate.Type)
	relation := strings.ToLower(candidate.Relation)
	if kind == "package" || kind == "file" || kind == "import" || relation == "contains" || relation == "declares" {
		return false
	}
	if candidate.Path == origin.Path && relation == "" {
		return false
	}
	if strings.Contains(strings.ToLower(candidate.Path), "/mocks/") && (strings.Contains(candidate.Symbol, "_Expecter") || strings.Contains(candidate.Symbol, "_Call")) {
		return false
	}
	feature := impactFeature(origin)
	if feature != "" && !strings.Contains(strings.ToLower(candidate.Path+" "+candidate.Symbol+" "+candidate.Content), feature) {
		return false
	}
	return true
}

func impactSupplements(origin core.Candidate, ledger *ledger) []core.Candidate {
	parts := strings.Split(origin.Symbol, ".")
	anchor := strings.ToLower(parts[len(parts)-1])

	originTest := strings.TrimSuffix(strings.ToLower(origin.Path), ".go") + "_test.go"
	result := make([]core.Candidate, 0, 5)
	interfaces, mocks, wiring, tests := 0, 0, 0, 0
	for number := 1; number <= ledger.nextRef; number++ {
		candidate := ledger.refs[fmt.Sprintf("L%d", number)]
		if !validImpactCandidate(origin, candidate) {
			continue
		}
		filePath := strings.ToLower(candidate.Path)
		symbol := strings.ToLower(candidate.Symbol)
		content := strings.ToLower(candidate.Content)
		switch {
		case interfaces < 2 && strings.EqualFold(candidate.Type, "interface") && (strings.Contains(symbol, anchor) || strings.Contains(content, anchor)):
			interfaces++
			result = append(result, candidate)
		case mocks == 0 && strings.Contains(filePath, "/mocks/") && strings.EqualFold(candidate.Type, "method") && strings.Contains(symbol, anchor):
			mocks++
			result = append(result, candidate)
		case wiring == 0 && strings.HasPrefix(filePath, "cmd/") && strings.Contains(content, "newservice"):
			wiring++
			result = append(result, candidate)
		case tests == 0 && filePath == originTest:
			tests++
			result = append(result, candidate)
		}
	}
	return result
}

func impactFeature(origin core.Candidate) string {
	packageName := strings.ToLower(strings.Split(origin.Symbol, ".")[0])
	switch packageName {
	case "", "main", "controllers", "controller", "service", "repository", "domain":
		return ""
	default:
		return packageName
	}
}

func (l *ledger) location(ref string) (core.Candidate, error) {
	candidate, ok := l.refs[ref]
	if !ok {
		return core.Candidate{}, fmt.Errorf("unknown model ref %q", ref)
	}
	return candidate, nil
}

func compactCandidate(candidate core.Candidate) core.Candidate {
	return core.Candidate{Path: candidate.Path, Symbol: candidate.Symbol, Relation: candidate.Relation, Direction: candidate.Direction, Resolution: candidate.Resolution, StartLine: candidate.StartLine, EndLine: candidate.EndLine}
}

func timing(state *runState) core.Timing {
	total := time.Since(state.started)
	generation := total - state.toolTime
	if generation < 0 {
		generation = 0
	}
	retrieval := state.toolTime - state.ledger.indexTime
	if retrieval < 0 {
		retrieval = 0
	}
	return core.Timing{Indexing: state.ledger.indexTime, Retrieval: retrieval, Generation: generation, Total: total, ModelTurns: state.turns, PromptTokens: state.prompt, OutputTokens: state.output}
}

func requestedTokens(requested, fallback int) int {
	if requested == 0 {
		requested = fallback
	}
	return min(max(requested, 256), 12000)
}

// BudgetContext applies the same coverage and byte limits after workspace merging.
func BudgetContext(result core.ContextResult, requested int, change bool, gaps map[string]string) core.ContextResult {
	if change {
		return budgetChange(result, requested, gaps)
	}
	return budgetContext(result, requested)
}

func budgetContext(result core.ContextResult, requested int) core.ContextResult {
	// Count the serialized evidence payload, including compact gap metadata.
	header, _ := json.Marshal(struct {
		ProjectID string          `json:"project_id,omitempty"`
		Summary   string          `json:"summary"`
		Evidence  []core.Evidence `json:"evidence"`
		Gaps      []core.Gap      `json:"gaps,omitempty"`
	}{result.ProjectID, result.Summary, []core.Evidence{}, result.Gaps})
	used := len(header)
	kept := []core.Evidence{}
	for _, item := range result.Evidence {
		encoded, _ := json.Marshal(item)
		size := len(encoded)
		if len(kept) > 0 {
			size++
		}
		if used+size > requested*4 {
			result.Budget.Truncated = true
			continue
		}
		used += size
		kept = append(kept, item)
	}
	result.Budget.Used, result.Budget.Requested = (used+3)/4, requested
	result.Evidence = kept
	return result
}

func BudgetCandidates(origin core.Candidate, matches []core.Candidate, requested int) ([]core.Candidate, core.Budget) {
	result := make([]core.Candidate, 0, len(matches))
	used := encodedTokens(origin)
	truncated := false
	for _, candidate := range matches {
		tokens := encodedTokens(candidate)
		if used+tokens > requested {
			truncated = true
			continue
		}
		used += tokens
		result = append(result, candidate)
	}
	return result, core.Budget{Requested: requested, Used: used, Truncated: truncated}
}

func encodedTokens(value any) int {
	encoded, _ := json.Marshal(value)
	return estimatedTokens(encoded)
}

func estimatedTokens(value []byte) int { return (len(value) + 3) / 4 }

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	sort.Strings(result)
	if len(result) > 8 {
		omitted := len(result) - 7
		result = append(append([]string(nil), result[:7]...), fmt.Sprintf("%d additional warnings omitted", omitted))
	}
	return result
}
