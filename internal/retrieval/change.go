package retrieval

import (
	"regexp"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// A compound identifier and its repeated noun are stronger evidence of
// subject than transport verbs and a checklist of architectural roles.
type changeFocus struct {
	subject string
	terms   []string
	verb    string
	docs    bool
}

var httpMethod = regexp.MustCompile(`(?i)\b(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\b`)
var boilerplate = regexp.MustCompile(`(?i)\b(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|flow|dependency|request|response|interface|interfaces|mock|mocks|statuses|symbols|line|ranges|existing|like|find|only|through|full|including|include|following|exact|return|change|using|records|list|generated|status|constants|needed|similar|which)\b`)

func focusChange(question string, terms []string) changeFocus {
	// Keep explicit routes on the exact route / graph path. A repeated
	// path segment there does not imply that dependencies share its name.
	verbs := httpMethod.FindAllString(strings.ToUpper(question), 16)
	if len(verbs) == 0 || httpRoute.MatchString(question) {
		return changeFocus{}
	}
	for _, verb := range verbs[1:] {
		if verb != verbs[0] {
			return changeFocus{}
		}
	}
	lowerQuestion := strings.ToLower(question)
	f := changeFocus{docs: strings.Contains(lowerQuestion, "markdown") || strings.Contains(lowerQuestion, "docs") || strings.Contains(lowerQuestion, "documentation"), verb: verbs[0]}
	var parts []string
	for _, term := range terms {
		if strings.Contains(term, "_") && !strings.ContainsAny(term, " /.") {
			fields := strings.Split(strings.ToLower(term), "_")
			if len(fields) > len(parts) {
				parts = fields
			}
		}
	}
	counts := map[string]int{}
	for _, word := range termToken.FindAllString(question, 128) {
		lower := strings.ToLower(word)
		if !subjectWord(lower) {
			continue
		}
		stem := strings.TrimSuffix(lower, "s")
		counts[stem]++
		if counts[stem] > 1 && f.subject == "" {
			f.subject = stem
		}
	}
	for _, part := range parts {
		if !subjectWord(part) {
			continue
		}
		if counts[strings.TrimSuffix(part, "s")] > 0 {
			f.subject = part
			break
		}
		if f.subject == "" {
			f.subject = part
		}
	}
	if f.subject == "" {
		return f
	}
	seen := map[string]bool{}
	for _, term := range append(parts, terms...) {
		lower := strings.ToLower(term)
		if subjectWord(lower) && !seen[lower] {
			f.terms = append(f.terms, lower)
			seen[lower] = true
		}
	}
	return f
}

func subjectWord(word string) bool {
	return len(word) >= 4 && word[0] >= 'a' && word[0] <= 'z' && !strings.ContainsAny(word, " /_") && !routeTerm(word) && !searchQualifiers[word] && !searchStopwords[word] && !boilerplate.MatchString(word)
}

func (f changeFocus) filter(items []core.Candidate) []core.Candidate {
	result := items[:0]
	for _, item := range items {
		if !subjectMatch(item, f.subject) {
			continue
		}
		if strings.Contains(item.Symbol, "_Expecter") || strings.Contains(item.Symbol, "_Call") || strings.HasSuffix(item.Symbol, ".EXPECT") {
			continue
		}
		result = append(result, item)
	}
	return result
}

func (f changeFocus) location(c core.Candidate) core.Candidate {
	if c.Extension != ".go" {
		return focusCandidate(c, f.terms)
	}
	// Preserve declaration boundaries for regular implementations. In a shared
	// router, prefer a single method and path over a dense run of unrelated calls.
	lines := strings.Split(c.Content, "\n")
	best, score := -1, 0
	for i, line := range lines {
		text := strings.ToLower(line)
		if !strings.Contains(text, f.subject) || !routeDeclaration(line) {
			continue
		}
		value := 1
		if strings.Contains(strings.ToUpper(line), "."+f.verb+"(") {
			value += 8
		}
		for _, term := range f.terms {
			if strings.Contains(text, term) {
				value++
			}
		}
		if value > score {
			best, score = i, value
		}
	}
	if best >= 0 {
		c.StartLine += uint32(best)
		c.EndLine = c.StartLine
		c.Content = lines[best]
	} else if start := f.constructor(lines); len(lines) > 20 && start >= 0 {
		end := min(start+8, len(lines))
		c.StartLine += uint32(start)
		c.EndLine = c.StartLine + uint32(end-start) - 1
		c.Content = strings.Join(lines[start:end], "\n")
	} else if len(lines) > 120 {
		return focusCandidate(c, f.terms)
	}
	return c
}

func (f changeFocus) constructor(lines []string) int {
	best, score := -1, 0
	for i, line := range lines {
		lower := strings.ToLower(line)
		if !strings.Contains(lower, f.subject+".new") && !strings.Contains(lower, ".new"+f.subject) {
			continue
		}
		value := 1
		for _, term := range f.terms {
			if strings.Contains(lower, term) {
				value++
			}
		}
		if value > score {
			best, score = i, value
		}
	}
	return best
}

var callName = regexp.MustCompile(`\b([a-zA-Z_][a-zA-Z0-9_]*)\s*\(`)
var handlerSelector = regexp.MustCompile(`\.([A-Za-z_][A-Za-z0-9_]*)\s*\)\s*$`)

func shortName(symbol string) string { return symbol[strings.LastIndex(symbol, ".")+1:] }

func identifiers(source string, names map[string]bool) {
	for _, token := range termToken.FindAllString(source, 512) {
		names[shortName(token)] = true
	}
}

// A literal method registration ties the question to a specific handler.
// Follow its identifiers into signatures and the concrete methods it calls.
// Keep a wider lexical result when registration cannot be established.
func (f changeFocus) flow(items []core.Candidate) []core.Candidate {
	var operation string
	for _, item := range items {
		if item.Extension != ".go" || !strings.Contains(item.Content, "."+f.verb+"(") {
			continue
		}
		if match := handlerSelector.FindStringSubmatch(item.Content); match != nil {
			operation = match[1]
			break
		}
	}
	if operation == "" {
		return items
	}
	refs := map[string]bool{}
	calls := map[string]bool{}
	tests := map[string]bool{}
	receivers := map[string]bool{}
	for _, item := range items {
		if shortName(item.Symbol) == operation && (item.Type == "method" || item.Type == "function") {
			identifiers(item.Content, refs)
			for _, match := range callName.FindAllStringSubmatch(item.Content, 256) {
				calls[match[1]] = true
			}
			tests[strings.TrimSuffix(item.Path, ".go")+"_test.go"] = true
		}
	}
	if len(refs) == 0 {
		return items
	}
	dependencies := map[string]bool{}
	for _, item := range items {
		if calls[shortName(item.Symbol)] && item.Type == "method" {
			receivers[strings.TrimSuffix(item.Symbol, "."+shortName(item.Symbol))] = true
			identifiers(item.Content, dependencies)
		}
	}
	families := map[string]bool{}
	for _, item := range items {
		if item.Type == "constant" && dependencies[shortName(item.Symbol)] {
			families[constantFamily(item.Symbol)] = true
		}
	}
	var primary, related, examples []core.Candidate
	hasTest := false
	for _, item := range items {
		name := shortName(item.Symbol)
		switch {
		case item.Type == "interface":
			for _, token := range termToken.FindAllString(item.Content, 256) {
				if calls[token] && strings.Contains(item.Content, token+"(") {
					primary = append(primary, item)
					break
				}
			}
		case item.Type == "constant":
			if families[constantFamily(item.Symbol)] || dependencies[name] || refs[name] {
				primary = append(primary, item)
			}
		case item.Type == "type" || item.Type == "struct":
			if strings.Contains(strings.ToLower(name), f.subject) && (dependencies[name] || refs[name] || strings.Contains(name, operation)) && !receivers[item.Symbol] {
				primary = append(primary, item)
			}
		case strings.HasSuffix(item.Path, "_test.go"):
			if item.Type == "function" && strings.HasPrefix(name, "Test") && strings.Contains(item.Content, operation) {
				hasTest = true
				primary = append(primary, item)
			} else if tests[item.Path] && item.Type == "function" && strings.HasPrefix(name, "new") {
				item.Relation = "test_setup"
				item.Direction, item.Resolution = "", ""
				examples = append(examples, item)
			}
		case item.Type == "function" || item.Type == "method":
			directCall := calls[name] && (item.Type == "function" || strings.Contains(strings.ToLower(item.Symbol), f.subject))
			registration := routeDeclaration(item.Content) && strings.Contains(item.Content, operation)
			if name == operation || directCall || registration {
				primary = append(primary, item)
			} else if f.constructor(strings.Split(item.Content, "\n")) >= 0 {
				related = append(related, item)
			}
		case item.Extension == ".md" && f.docs:
			related = append(related, item)
		}
	}
	if len(primary) == 0 {
		return items
	}
	primary = append(primary, related...)
	if !hasTest && len(examples) > 0 {
		primary = append(primary, examples[0])
	}
	return primary
}

func constantFamily(symbol string) string {
	if i := strings.LastIndexFunc(symbol, func(r rune) bool { return r >= 'A' && r <= 'Z' }); i > strings.LastIndex(symbol, ".")+1 {
		return symbol[:i]
	}
	return symbol
}
