package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
)

type submittedLocation struct {
	Path      string `json:"path"`
	Symbol    string `json:"symbol"`
	Relation  string `json:"relation"`
	StartLine uint32 `json:"start_line"`
	EndLine   uint32 `json:"end_line"`
	Quote     string `json:"quote"`
}

func (s *Service) SearchContext(ctx context.Context, request core.SearchRequest, sink core.ProgressSink) (core.ContextResult, error) {
	if strings.TrimSpace(request.Question) == "" {
		return core.ContextResult{}, errors.New("question is required")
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
		Evidence []submittedLocation `json:"evidence"`
	}
	if err := decodeStrict(raw, &submitted); err != nil {
		return core.ContextResult{}, err
	}
	if !state.ledger.investigated {
		return core.ContextResult{}, errors.New("repository evidence must be investigated before submit_result")
	}
	evidence := make([]core.Evidence, 0, len(submitted.Evidence))
	seen := map[string]bool{}
	codeID, docID := 0, 0
	for _, location := range submitted.Evidence {
		candidate, ok := state.ledger.observe(location.Path, location.Symbol, location.StartLine, location.EndLine)
		if !ok {
			return core.ContextResult{}, fmt.Errorf("unobserved location %s:%d-%d (%s)", location.Path, location.StartLine, location.EndLine, location.Symbol)
		}
		key := locationKey(candidate.Path, candidate.Symbol, candidate.StartLine, candidate.EndLine)
		if seen[key] {
			continue
		}
		seen[key] = true
		if location.Relation != "" && candidate.Relation != "" && location.Relation != candidate.Relation {
			return core.ContextResult{}, fmt.Errorf("unobserved relation %q for %s", location.Relation, location.Path)
		}
		current, err := s.currentContent(candidate)
		if err != nil {
			return core.ContextResult{}, err
		}
		item := core.Evidence{
			Language: candidate.Language, Extension: candidate.Extension, Path: candidate.Path, Symbol: candidate.Symbol,
			Relation: candidate.Relation, Heading: candidate.Heading, StartLine: candidate.StartLine, EndLine: candidate.EndLine,
		}
		if strings.EqualFold(candidate.Extension, ".md") {
			docID++
			item.ID, item.Type, item.Format = fmt.Sprintf("D%d", docID), "documentation", "markdown"
			if strings.TrimSpace(location.Quote) == "" || !strings.Contains(current, location.Quote) {
				return core.ContextResult{}, fmt.Errorf("documentation quote does not match %s:%d-%d", candidate.Path, candidate.StartLine, candidate.EndLine)
			}
			item.Quote = location.Quote
		} else {
			codeID++
			item.ID, item.Type = fmt.Sprintf("C%d", codeID), "code"
		}
		evidence = append(evidence, item)
	}
	status := s.cfg.Index.Status()
	noun := "locations"
	if len(evidence) == 1 {
		noun = "location"
	}
	result := core.ContextResult{
		Summary: fmt.Sprintf("%d current project %s selected by the local model.", len(evidence), noun), Evidence: evidence, Warnings: uniqueStrings(state.ledger.warnings),
		Freshness: core.Freshness{Generation: state.ledger.generation, State: status.State, Pending: status.Pending},
		Timing:    timing(state),
	}
	result = budgetContext(result, maxTokens)
	return result, nil
}

func (s *Service) validateImpact(raw json.RawMessage, state *runState, maxTokens int) (core.ImpactResult, error) {
	var submitted struct {
		Origin  submittedLocation   `json:"origin"`
		Matches []submittedLocation `json:"matches"`
	}
	if err := decodeStrict(raw, &submitted); err != nil {
		return core.ImpactResult{}, err
	}
	if !state.ledger.investigated {
		return core.ImpactResult{}, errors.New("repository evidence must be investigated before submit_result")
	}
	origin, err := state.ledger.location(submitted.Origin)
	if err != nil {
		return core.ImpactResult{}, fmt.Errorf("origin: %w", err)
	}
	if _, err := s.currentContent(origin); err != nil {
		return core.ImpactResult{}, fmt.Errorf("origin: %w", err)
	}
	matches := make([]core.Candidate, 0, len(submitted.Matches))
	seen := map[string]bool{}
	for _, location := range submitted.Matches {
		candidate, err := state.ledger.location(location)
		if err != nil {
			return core.ImpactResult{}, err
		}
		if _, err := s.currentContent(candidate); err != nil {
			return core.ImpactResult{}, err
		}
		key := locationKey(candidate.Path, candidate.Symbol, candidate.StartLine, candidate.EndLine)
		if !seen[key] {
			seen[key] = true
			matches = append(matches, compactCandidate(candidate))
		}
	}
	result := core.ImpactResult{
		Origin: compactCandidate(origin), Matches: matches, Warnings: uniqueStrings(state.ledger.warnings),
		Generation: state.ledger.generation, Timing: timing(state),
	}
	result.Matches, result.Budget = budgetCandidates(result.Origin, result.Matches, maxTokens)
	return result, nil
}

func (l *ledger) location(submitted submittedLocation) (core.Candidate, error) {
	candidate, ok := l.observe(submitted.Path, submitted.Symbol, submitted.StartLine, submitted.EndLine)
	if !ok {
		return core.Candidate{}, fmt.Errorf("unobserved location %s:%d-%d (%s)", submitted.Path, submitted.StartLine, submitted.EndLine, submitted.Symbol)
	}
	if submitted.Relation != "" && candidate.Relation != "" && submitted.Relation != candidate.Relation {
		return core.Candidate{}, fmt.Errorf("unobserved relation %q for %s", submitted.Relation, submitted.Path)
	}
	return candidate, nil
}

func (s *Service) currentContent(candidate core.Candidate) (string, error) {
	state, ok := s.cfg.Index.Manifest()[candidate.Path]
	if !ok || state.Deleted {
		return "", fmt.Errorf("path %q is not active", candidate.Path)
	}
	data, err := os.ReadFile(filepath.Join(s.cfg.Root, filepath.FromSlash(candidate.Path)))
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(data)
	if hex.EncodeToString(hash[:]) != state.Hash {
		return "", fmt.Errorf("path %q changed before validation", candidate.Path)
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if candidate.StartLine == 0 || candidate.EndLine < candidate.StartLine || int(candidate.EndLine) > len(lines) {
		return "", fmt.Errorf("invalid active line range for %q", candidate.Path)
	}
	return strings.Join(lines[candidate.StartLine-1:candidate.EndLine], "\n"), nil
}

func compactCandidate(candidate core.Candidate) core.Candidate {
	return core.Candidate{Path: candidate.Path, Symbol: candidate.Symbol, Relation: candidate.Relation, StartLine: candidate.StartLine, EndLine: candidate.EndLine}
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
	return core.Timing{Indexing: state.ledger.indexTime, Retrieval: retrieval, Generation: generation, Total: total}
}

func requestedTokens(requested, fallback int) int {
	if requested == 0 {
		requested = fallback
	}
	return min(max(requested, 256), 12000)
}

func budgetContext(result core.ContextResult, requested int) core.ContextResult {
	result.Budget.Requested = requested
	for {
		encoded, _ := json.Marshal(struct {
			Summary  string          `json:"summary"`
			Evidence []core.Evidence `json:"evidence"`
		}{result.Summary, result.Evidence})
		result.Budget.Used = estimatedTokens(encoded)
		if result.Budget.Used <= requested || len(result.Evidence) == 0 {
			break
		}
		result.Budget.Truncated = true
		result.Evidence = result.Evidence[:len(result.Evidence)-1]
	}
	return result
}

func budgetCandidates(origin core.Candidate, matches []core.Candidate, requested int) ([]core.Candidate, core.Budget) {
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
		return []string{fmt.Sprintf("%d index warnings; see index_status", len(result))}
	}
	return result
}
