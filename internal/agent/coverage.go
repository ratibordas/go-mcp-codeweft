package agent

import (
	"regexp"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// TestDeclaration recognizes indexed test names. A JS helper in a test
// file is not a test registration, even when its name starts with "test".
func TestDeclaration(file, symbol string) bool {
	name := symbol[strings.LastIndex(symbol, ".")+1:]
	switch {
	case strings.HasSuffix(file, "_test.go"):
		return strings.HasPrefix(name, "Test") && len(name) > 4 && (name[4] < 'a' || name[4] > 'z') && name != "TestMain"
	case strings.HasSuffix(file, ".py"):
		return strings.HasPrefix(name, "test_")
	}
	return false
}

var changeRoles = []string{"registration", "handler", "interface", "service", "data_access", "model", "dto", "status", "test", "mock", "wiring"}
var routeRegistration = regexp.MustCompile(`(?i)\.(handlefunc|handle|get|put|delete|post|patch|options|route)\s*\(\s*["']`)
var persistence = regexp.MustCompile(`(?i)^(save|insert|update|delete|find|load|store|persist|query|upsert)`)

func verifiedRole(c core.Candidate, source string, unverified map[string]string) string {
	role := roleFor(c, source)
	if c.Resolution == "inferred" || c.Resolution == "unresolved" {
		unverified[role] = "uncertain"
		return ""
	}
	return role
}

// Use the declaration and verified range, never a role supplied by a model.
func roleFor(c core.Candidate, source string) string {
	file := strings.ToLower(c.Path)
	symbol := strings.ToLower(c.Symbol)
	name := symbol[strings.LastIndex(symbol, ".")+1:]
	switch {
	case c.Type == "route":
		return "registration"
	case c.Relation == "fetches" && c.Direction == "upstream":
		return "caller"
	case c.Relation == "registers" && c.Direction == "downstream":
		return "handler"
	case (c.Type == "function" || c.Type == "method" && c.Language == "python") && TestDeclaration(c.Path, c.Symbol):
		return "test"
	case (c.Type == "method" || c.Type == "function") && (strings.Contains(symbol, "fake") || strings.Contains(symbol, "mock") || strings.Contains(file, "/mocks/")):
		return "mock"
	case c.Relation == "test_setup":
		return "test_setup"
	case c.Type == "interface":
		return "interface"
	case c.Type == "constant":
		return "status"
	case c.Type == "type" || c.Type == "struct":
		if strings.Contains(file, "/dto/") || strings.Contains(name, "request") || strings.Contains(name, "response") || strings.HasSuffix(name, "dto") || strings.Contains(name, "payload") {
			return "dto"
		}
		if strings.Contains(source, "struct") && !strings.Contains(symbol, "fake") && !strings.Contains(symbol, "mock") {
			return "model"
		}
	case c.Type == "method" || c.Type == "function":
		switch {
		case routeRegistration.MatchString(source):
			return "registration"
		case strings.HasPrefix(name, "new") || name == "main" || strings.Contains(name, "wire") || strings.HasPrefix(file, "cmd/") && strings.Contains(source, ".New"):
			return "wiring"
		case strings.Contains(name, "handler") || strings.Contains(symbol, "controller") || strings.Contains(file, "handler") || strings.Contains(source, "http.ResponseWriter"):
			return "handler"
		case strings.Contains(symbol, "repository") || strings.Contains(file, "repository") || c.Type == "method" && persistence.MatchString(name):
			return "data_access"
		case strings.Contains(symbol, "service") || strings.Contains(file, "service") || strings.Contains(source, "Request") && strings.Contains(source, "Response"):
			return "service"
		}
	}
	return ""
}

func budgetChange(result core.ContextResult, requested int, unverified map[string]string) core.ContextResult {
	// Reserve the first available location for each role before repetitions.
	seen := map[string]bool{}
	repos := map[string]bool{}
	var other []core.Evidence
	var first []core.Evidence
	for _, e := range result.Evidence {
		if e.Role != "" && !seen[e.Role] || e.RepositoryID != "" && (!repos[e.RepositoryID] || e.Role == "test" && !repos[e.RepositoryID+"/test"]) {
			if e.Role == "test" {
				repos[e.RepositoryID+"/test"] = true
			}
			repos[e.RepositoryID] = true
			first = append(first, e)
			seen[e.Role] = true
		} else {
			other = append(other, e)
		}
	}
	result.Evidence = append(first, other...)
	roles := changeRoles
	for _, role := range []string{"caller", "test_setup"} {
		if seen[role] || unverified[role] != "" {
			roles = append(roles, role)
		}
	}
	for {
		result.Gaps = nil
		kept := map[string]bool{}
		for _, e := range result.Evidence {
			kept[e.Role] = true
		}
		for _, role := range roles {
			if kept[role] {
				continue
			}
			reason := unverified[role]
			if seen[role] {
				reason = "truncated"
			} else if reason == "" {
				reason = "missing"
			}
			result.Gaps = append(result.Gaps, core.Gap{Role: role, Reason: reason})
		}
		// Another pass is necessary only when adding a gap displaces evidence.
		before := len(result.Evidence)
		result = budgetContext(result, requested)
		if len(result.Evidence) == before {
			return result
		}
	}
}
