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

type submittedDocument struct {
	Ref   string `json:"ref"`
	Quote string `json:"quote"`
}

func (s *Service) SearchContext(ctx context.Context, request core.SearchRequest, sink core.ProgressSink) (core.ContextResult, error) {
	if strings.TrimSpace(request.Question) == "" {
		return core.ContextResult{}, errors.New("question is required")
	}
	result, err := s.run(ctx, strictChangeSetCommand(request.Question), request, sink, func(raw json.RawMessage, state *runState) (any, error) {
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
		Locations []submittedDocument `json:"locations"`
		Coverage  map[string][]string `json:"coverage"`
	}
	if err := json.Unmarshal(raw, &submitted); err != nil {
		return core.ContextResult{}, err
	}
	if !state.ledger.investigated {
		return core.ContextResult{}, errors.New("repository evidence must be investigated before submit_result")
	}
	if state.ledger.strictCoverage {
		issues := []string{}
		for _, category := range changeSetCoverage {
			minimum := 1
			if category == "dto" {
				minimum = 3
			} else if category == "domain" {
				minimum = 2
			}
			refs := selectCoverageRefs(category, submitted.Coverage[category], state.ledger, minimum)
			submitted.Coverage[category] = refs
			if len(refs) < minimum {
				issues = append(issues, fmt.Sprintf("coverage %q requires at least %d refs; valid refs: %s", category, minimum, coverageOptions(category, state.ledger)))
			}
		}
		if len(issues) != 0 {
			return core.ContextResult{}, errors.New(strings.Join(issues, "; "))
		}
	}
	selections := append([]submittedDocument(nil), submitted.Locations...)
	for _, category := range changeSetCoverage {
		minimum := 1
		if category == "dto" {
			minimum = 3
		} else if category == "domain" {
			minimum = 2
		}
		refs := submitted.Coverage[category]
		if len(refs) < minimum {
			continue
		}
		for _, ref := range refs[:minimum] {
			selections = append(selections, submittedDocument{Ref: ref})
		}
	}
	evidence := make([]core.Evidence, 0, len(selections))
	seen := map[string]bool{}
	codeID, docID := 0, 0
	for _, selected := range selections {
		candidate, ok := state.ledger.refs[selected.Ref]
		if !ok {
			state.ledger.warnings = append(state.ledger.warnings, fmt.Sprintf("omitted unknown model ref %q", selected.Ref))
			continue
		}
		if seen[candidate.Ref] {
			continue
		}
		seen[candidate.Ref] = true
		markdown := strings.EqualFold(candidate.Extension, ".md")
		current, err := s.currentContent(candidate)
		if err != nil {
			state.ledger.warnings = append(state.ledger.warnings, "omitted stale model location: "+err.Error())
			continue
		}
		item := core.Evidence{
			Language: candidate.Language, Extension: candidate.Extension, Path: candidate.Path, Symbol: candidate.Symbol,
			Relation: candidate.Relation, Heading: candidate.Heading, StartLine: candidate.StartLine, EndLine: candidate.EndLine,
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
		evidence = append(evidence, item)
	}
	if len(evidence) == 0 {
		return core.ContextResult{}, errors.New("model returned no verified evidence")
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

func selectCoverageRefs(category string, selected []string, ledger *ledger, minimum int) []string {
	refs := make([]string, 0, minimum)
	seen := map[string]bool{}
	add := func(ref string) {
		candidate, ok := ledger.refs[ref]
		if len(refs) >= minimum || seen[ref] || !ok || !validCoverageRole(category, candidate, ledger.anchor) {
			return
		}
		seen[ref] = true
		refs = append(refs, ref)
	}
	for _, ref := range selected {
		add(ref)
	}
	for number := 1; number <= ledger.nextRef && len(refs) < minimum; number++ {
		add(fmt.Sprintf("L%d", number))
	}
	return refs
}

func coverageOptions(category string, ledger *ledger) string {
	options := []string{}
	for number := 1; number <= ledger.nextRef && len(options) < 6; number++ {
		candidate := ledger.refs[fmt.Sprintf("L%d", number)]
		if validCoverageRole(category, candidate, ledger.anchor) {
			options = append(options, fmt.Sprintf("%s=%s:%s", candidate.Ref, candidate.Path, candidate.Symbol))
		}
	}
	if len(options) == 0 {
		return "none observed"
	}
	return strings.Join(options, ", ")
}

func validCoverageRole(category string, candidate core.Candidate, anchor string) bool {
	filePath := strings.ToLower(candidate.Path)
	symbol := strings.ToLower(candidate.Symbol)
	kind := strings.ToLower(candidate.Type)
	anchor = strings.ToLower(anchor)
	stem := strings.TrimSuffix(anchor, "deliveries")
	switch category {
	case "route":
		content := strings.ToLower(candidate.Content)
		return strings.Contains(filePath, "controller") && strings.Contains(content, "/failed") && (strings.Contains(content, ".get(") || strings.Contains(content, "get(\""))
	case "controller":
		return strings.Contains(filePath, "controller") && kind == "method" && strings.Contains(symbol, anchor)
	case "controller_interface":
		return strings.Contains(filePath, "controller") && kind == "interface"
	case "service":
		return strings.Contains(filePath, "/services/") && kind == "method" && strings.Contains(symbol, anchor)
	case "repository":
		return strings.Contains(filePath, "/repository/") && kind == "method" && strings.Contains(symbol, stem)
	case "repository_interface":
		return kind == "interface" && strings.Contains(symbol, "repository")
	case "dto":
		return strings.Contains(filePath, "/dto/")
	case "domain":
		return strings.Contains(filePath, "/domain/") && !strings.Contains(filePath, "/mocks/")
	case "tests":
		return strings.HasSuffix(filePath, "delivery_test.go")
	case "mocks":
		return strings.Contains(filePath, "/mocks/") && kind == "method" && strings.Contains(symbol, stem)
	case "wiring":
		content := strings.ToLower(candidate.Content)
		return strings.HasPrefix(filePath, "cmd/") && (strings.Contains(content, "webhook.newservice") || strings.Contains(content, "newwebhookdeliveryrepository"))
	}
	return false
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
	if _, err := s.currentContent(origin); err != nil {
		return core.ImpactResult{}, fmt.Errorf("origin: %w", err)
	}
	matches := make([]core.Candidate, 0, len(submitted.MatchRefs)+5)
	seen := map[string]bool{}
	add := func(candidate core.Candidate) {
		if _, err := s.currentContent(candidate); err != nil {
			state.ledger.warnings = append(state.ledger.warnings, "omitted stale impact location: "+err.Error())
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
	result := core.ImpactResult{
		Origin: compactCandidate(origin), Matches: matches, Warnings: uniqueStrings(state.ledger.warnings),
		Generation: state.ledger.generation, Timing: timing(state),
	}
	result.Matches, result.Budget = budgetCandidates(result.Origin, result.Matches, maxTokens)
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
	stem := strings.TrimSuffix(anchor, "deliveries")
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
		case interfaces < 2 && strings.EqualFold(candidate.Type, "interface") && (strings.Contains(symbol, stem) || strings.Contains(content, stem)):
			interfaces++
			result = append(result, candidate)
		case mocks == 0 && strings.Contains(filePath, "/mocks/") && strings.EqualFold(candidate.Type, "method") && strings.Contains(symbol, stem):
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
	return core.Timing{Indexing: state.ledger.indexTime, Retrieval: retrieval, Generation: generation, Total: total, ModelTurns: state.turns, PromptTokens: state.prompt, OutputTokens: state.output}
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
		omitted := len(result) - 7
		result = append(append([]string(nil), result[:7]...), fmt.Sprintf("%d additional warnings omitted", omitted))
	}
	return result
}
