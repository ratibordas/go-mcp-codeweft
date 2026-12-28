package retrieval

import (
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
)

const (
	rrfConstant          = 60.0
	candidateTokenBudget = 12_000
	maxLocationsPerPath  = 4
)

var (
	quotedTerm  = regexp.MustCompile(`["']([^"']+)["']`)
	headingTerm = regexp.MustCompile(`(?:\b[A-Z][A-Za-z0-9_-]*\s+){1,}[A-Z][A-Za-z0-9_-]*\b`)
	termToken   = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)+|(?:[A-Za-z0-9_.-]+/)+[A-Za-z0-9_.-]+|[\p{L}_][\p{L}0-9_]*`)
	routeCall   = regexp.MustCompile("(?i)\\.(?:group|get|post|patch|delete|put)\\(\\s*[\"'`]/")
	httpRoute   = regexp.MustCompile("(?i)\\b(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|TRACE)\\s+(/[^\\s\"'\x60?#,;)]*)")
)

// LiteralRoute returns one explicit method and path. Multi-route questions
// retain general retrieval so neither endpoint crowds out the other.
func LiteralRoute(question string) string {
	hits := httpRoute.FindAllStringSubmatch(question, 2)
	if len(hits) != 1 {
		return ""
	}
	return strings.ToUpper(hits[0][1]) + " " + strings.TrimSuffix(hits[0][2], ".")
}

var searchStopwords = map[string]bool{
	"about": true, "actual": true, "also": true, "codebase": true, "complete": true,
	"find": true, "from": true, "implementation": true, "into": true, "location": true,
	"locations": true, "method": true, "methods": true, "project": true, "relevant": true,
	"repository": true, "return": true, "service": true, "services": true, "that": true,
	"change": true, "through": true, "trace": true, "wiring": true, "persistence": true, "post": true, "patch": true, "the": true, "this": true, "where": true, "with": true,
}

var searchQualifiers = map[string]bool{
	"controller": true, "controllers": true,
	"consumer": true, "consumers": true, "domain": true, "dto": true, "dtos": true,
	"handler": true, "handlers": true, "migration": true, "migrations": true,
	"model": true, "models": true, "payload": true, "payloads": true, "publisher": true,
	"publishers": true, "rabbitmq": true, "repositories": true, "repository": true,
	"sql": true, "test": true, "tests": true,
}

// PrioritizeWorkspace preserves the merge order within each tier. A single
// generic word in an unrelated repository should not crowd out joint hits.
func PrioritizeWorkspace(question string, items []core.Evidence) {
	terms := extractTerms(question)
	if len(terms) == 0 {
		return
	}
	var tiers [3][]core.Evidence
	for _, e := range items {
		metadata := strings.ToLower(e.Path + " " + e.Symbol + " " + e.Heading)
		seen := map[string]bool{}
		tier := 0
		for _, term := range terms {
			if e.Symbol == term || e.Path == term {
				tier = 2
				break
			}
			lower := strings.ToLower(term)
			if !seen[lower] && strings.Contains(metadata, lower) {
				seen[lower] = true
				if len(seen) >= 2 {
					tier = 1
				}
			}
		}
		tiers[tier] = append(tiers[tier], e)
	}
	for i := len(tiers) - 1; i >= 0; i-- {
		items = items[copy(items, tiers[i]):]
	}
}

// RecoveryTerms keeps the second pass tied to the requested subject.
func RecoveryTerms(question string) []string {
	var out []string
	seen := map[string]bool{}
	for _, term := range extractTerms(question) {
		t := strings.ToLower(term)
		if len(t) < 4 || len(t) > 100 || seen[t] || searchQualifiers[t] || searchStopwords[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) == 12 {
			break
		}
	}
	return out
}

func extractTerms(question string) []string {
	seen := map[string]bool{}
	terms := []string{}
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			terms = append(terms, value)
		}
	}
	for _, match := range quotedTerm.FindAllStringSubmatch(question, -1) {
		add(match[1])
	}

	for _, heading := range headingTerm.FindAllString(question, -1) {
		add(heading)
	}
	for _, token := range termToken.FindAllString(question, -1) {
		lower := strings.ToLower(token)
		if searchStopwords[lower] {
			continue
		}
		if strings.ContainsAny(token, "/._") || identifierShaped(token) || len(lower) >= 4 && !searchStopwords[lower] {
			add(token)
		}
		if strings.Contains(token, ".") && !strings.Contains(token, "/") {
			for _, part := range strings.Split(token, ".") {
				if identifierShaped(part) {
					add(part)
				}
			}
		}
	}
	return terms
}

func identifierShaped(value string) bool {
	if strings.Contains(value, "_") || value == "" {
		return value != ""
	}
	for index, r := range value {
		if r >= 'A' && r <= 'Z' && index > 0 {
			return true
		}
	}
	return value[0] >= 'A' && value[0] <= 'Z'
}

func rank(lists [][]core.Candidate, terms []string) []core.Candidate {
	return rankWithGraph(lists, terms, nil, nil)
}
func rankWithGraph(lists [][]core.Candidate, terms []string, g *graph.Graph, seeds []core.Candidate) []core.Candidate {
	byID := map[string]core.Candidate{}
	for _, list := range lists {
		for index, candidate := range list {
			candidate = markExact(candidate, terms)
			key := candidateKey(candidate)
			current, exists := byID[key]
			if !exists {
				current = candidate
				current.Score = 0
			}
			current.Score += 1 / (rrfConstant + float64(index+1))
			if current.Match == "" {
				current.Match = candidate.Match
			}
			byID[key] = current
		}
	}
	result := make([]core.Candidate, 0, len(byID))
	for _, candidate := range byID {
		candidate.Score = boostedScore(candidate, terms)
		result = append(result, candidate)
	}
	less := func(i, j int) bool {
		if result[i].Exact() != result[j].Exact() {
			return result[i].Exact()
		}
		if result[i].Score != result[j].Score {
			return result[i].Score > result[j].Score
		}
		if result[i].Path != result[j].Path {
			return result[i].Path < result[j].Path
		}
		if result[i].StartLine != result[j].StartLine {
			return result[i].StartLine < result[j].StartLine
		}
		if result[i].EndLine != result[j].EndLine {
			return result[i].EndLine < result[j].EndLine
		}
		if result[i].Symbol != result[j].Symbol {
			return result[i].Symbol < result[j].Symbol
		}
		return result[i].ID < result[j].ID
	}
	sort.SliceStable(result, less)
	if mass := g.PageRank(result, seeds); len(mass) > 0 {
		for i, c := range result {
			if !c.Exact() {
				result[i].Score += .25 * mass[c.ID]
			}
		}
		sort.SliceStable(result, less)
	}
	return diversify(result)
}

func markExact(candidate core.Candidate, terms []string) core.Candidate {
	for _, term := range terms {
		if term == candidate.Path || term == path.Base(candidate.Path) {
			candidate.Match = "exact_path"
			return candidate
		}
	}
	for _, term := range terms {
		if term == candidate.Symbol || strings.HasSuffix(candidate.Symbol, "."+term) {
			candidate.Match = "exact_symbol"
			return candidate
		}
	}
	return candidate
}

func boostedScore(candidate core.Candidate, terms []string) float64 {
	boost := 0.0
	conceptMatch := false
	lowerPath := strings.ToLower(candidate.Path)
	lowerSymbol := strings.ToLower(candidate.Symbol)
	lowerContent := strings.ToLower(candidate.Content)
	for _, term := range terms {
		termBoost := 0.0
		if term == candidate.Path || term == path.Base(candidate.Path) {
			termBoost = max(termBoost, 2)
		}
		if term == candidate.Symbol || strings.HasSuffix(candidate.Symbol, "."+term) {
			termBoost = max(termBoost, 1.5)
		}
		if candidate.Heading != "" && strings.Contains(strings.ToLower(candidate.Heading), strings.ToLower(term)) {
			termBoost = max(termBoost, .5)
		}
		for _, form := range literalForms(term) {
			if strings.Contains(lowerPath, form) {
				termBoost = max(termBoost, 2.5)
				if !routeTerm(term) {
					conceptMatch = true
				}
			}
			if strings.Contains(lowerSymbol, form) {
				termBoost = max(termBoost, 2)
				if !routeTerm(term) {
					conceptMatch = true
				}
			}
			if strings.Contains(lowerContent, form) {
				termBoost = max(termBoost, .75)
				if !routeTerm(term) {
					conceptMatch = true
				}
			}
		}
		boost += termBoost
	}
	if routeIntent(terms) && conceptMatch && routeDeclaration(lowerContent) {
		boost += 3.5
	}
	if candidate.Match == "exact_path" {
		boost = max(boost, 2)
	}
	if candidate.Match == "exact_symbol" {
		boost = max(boost, 1.5)
	}
	score := (candidate.Score + boost) * sourceWeight(candidate)
	if candidate.Match == "graph_distance_1" {
		score *= .85
	} else if candidate.Match == "graph_distance_2" {
		score *= .65
	}
	return score
}

func literalForms(term string) []string {
	term = strings.ToLower(strings.TrimSpace(term))
	if len(term) < 3 {
		return nil
	}
	forms := []string{term}
	singular := term
	if strings.HasSuffix(term, "s") && len(term) > 3 {
		singular = strings.TrimSuffix(term, "s")
		forms = append(forms, singular)
	}
	switch singular {
	case "publisher":
		forms = append(forms, "publish")
	case "consumer":
		forms = append(forms, "consume")
	case "handler":
		forms = append(forms, "handle")
	case "migration":
		forms = append(forms, "migrate")
	}
	return unique(forms)
}

func routeIntent(terms []string) bool {
	for _, term := range terms {
		if routeTerm(term) {
			return true
		}
	}
	return false
}

func routeTerm(term string) bool {
	switch strings.ToLower(term) {
	case "endpoint", "endpoints", "route", "routes", "router", "http", "echo", "gin":
		return true
	}
	return false
}

func routeDeclaration(source string) bool {
	return routeCall.MatchString(source) || strings.Contains(strings.ToLower(source), "@router")
}

func filterRouteIntent(candidates []core.Candidate, terms []string) []core.Candidate {
	if !routeIntent(terms) {
		return candidates
	}
	return matchSubjects(candidates, terms)
}

func matchSubjects(candidates []core.Candidate, terms []string) []core.Candidate {
	subjects := []string{}
	for _, term := range terms {
		lower := strings.ToLower(term)
		if !routeTerm(term) && !searchStopwords[lower] && !searchQualifiers[lower] {
			subjects = append(subjects, term)
		}
	}
	if len(subjects) == 0 {
		return candidates
	}
	result := make([]core.Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		for _, subject := range subjects {
			if subject == candidate.Symbol || strings.HasSuffix(candidate.Symbol, "."+subject) || subjectMatch(candidate, subject) {
				result = append(result, candidate)
				break
			}
		}
	}
	return result
}

func subjectMatch(candidate core.Candidate, subject string) bool {
	forms := literalForms(subject)
	metadata := strings.ToLower(candidate.Path + " " + candidate.Symbol + " " + candidate.Heading)
	for _, form := range forms {
		if strings.Contains(metadata, form) {
			return true
		}
	}
	for _, line := range strings.Split(strings.ToLower(candidate.Content), "\n") {
		trimmed := strings.TrimSpace(line)
		if (strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*")) && !strings.Contains(trimmed, "@router") {
			continue
		}
		for _, form := range forms {
			if strings.Contains(line, form) {
				return true
			}
		}
	}
	return false
}

func sourceWeight(candidate core.Candidate) float64 {
	weight := candidate.Weight
	if weight <= 0 {
		weight = 1
	}
	lower := strings.ToLower(candidate.Path)
	if strings.HasSuffix(lower, ".d.ts") {
		weight *= .5
	}
	base := path.Base(lower)
	if strings.Contains(base, "_test.") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		weight *= .6
	}
	if candidate.Symbol != "" && candidate.Symbol == candidate.Path {
		weight *= .8
	}
	return weight
}

func diversify(candidates []core.Candidate) []core.Candidate {
	counts := map[string]int{}
	primary := make([]core.Candidate, 0, len(candidates))
	deferred := make([]core.Candidate, 0)
	for _, candidate := range candidates {
		if candidate.Path != "" && counts[candidate.Path] >= maxLocationsPerPath {
			deferred = append(deferred, candidate)
			continue
		}
		counts[candidate.Path]++
		primary = append(primary, candidate)
	}
	return append(primary, deferred...)
}

func withinCandidateBudget(candidates []core.Candidate, budget int) []core.Candidate {
	used := 0
	result := make([]core.Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if len(result) >= 256 {
			break
		}
		tokens := (len(candidate.Content) + 3) / 4
		if used+tokens > budget {
			continue
		}
		used += tokens
		result = append(result, candidate)
	}
	return result
}

func focusCandidate(candidate core.Candidate, terms []string) core.Candidate {
	if candidate.Type == "doc" || candidate.Type == "documentation" || candidate.EndLine-candidate.StartLine < 20 {
		return candidate
	}
	lines := strings.Split(candidate.Content, "\n")
	matches := make([]int, 0)
	for index, line := range lines {
		line = strings.ToLower(line)
		for _, term := range terms {
			for _, form := range literalForms(term) {
				if strings.Contains(line, form) {
					matches = append(matches, index)
					goto matched
				}
			}
		}
	matched:
	}
	if len(matches) == 0 {
		return candidate
	}
	bestStart, bestEnd := 0, 0
	for start, end := 0, 0; start < len(matches); start++ {
		if end < start {
			end = start
		}
		for end+1 < len(matches) && matches[end+1]-matches[start] <= 16 {
			end++
		}
		if end-start > bestEnd-bestStart {
			bestStart, bestEnd = start, end
		}
	}
	first, last := matches[bestStart], matches[bestEnd]
	candidate.StartLine += uint32(first)
	candidate.EndLine = candidate.StartLine + uint32(last-first)
	candidate.Content = strings.Join(lines[first:last+1], "\n")
	return candidate
}

func normalizedMaxTokens(value int) int {
	if value == 0 {
		return 3500
	}
	return min(max(value, 256), 12000)
}

func estimatedTokens(value string) int { return (utf8.RuneCountInString(value) + 3) / 4 }

func candidateKey(candidate core.Candidate) string {
	if candidate.ID != "" {
		return candidate.ID
	}
	return strings.Join([]string{candidate.Type, candidate.Path, candidate.Symbol, candidate.Heading, candidate.Relation}, "\x00")
}
