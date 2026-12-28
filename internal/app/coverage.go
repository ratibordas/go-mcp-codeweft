package app

import (
	"path"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
)

// Only consume verified, retained locations. Never use ranks, model output
// or pre-budget candidates as proof. Search and impact have different scopes.
func checkEvidence(states []core.RepositoryState, evidence []core.Evidence, change, truncated bool, traces []Trace, direction string) *core.EvidenceCoverage {
	type facts struct {
		generation uint64
		code, test bool
		links      []string
	}
	repos := map[string]*facts{}
	for _, s := range states {
		r := &facts{}
		if s.State == "ready" && len(s.Pending) == 0 {
			r.generation = s.Generation
		}
		repos[s.RepositoryID] = r
	}
	current := func(id string, gen uint64) bool { return gen != 0 && repos[id] != nil && repos[id].generation == gen }
	record := func(id string, gen uint64, file, symbol, role string) bool {
		if !current(id, gen) || file == "" || symbol == "" || role == "mock" || role == "test_setup" {
			return false
		}
		r := repos[id]
		if role == "test" || testLocation(file) {
			r.test = r.test || agent.TestDeclaration(file, symbol)
			return false
		}
		r.code = true
		return true
	}
	var missing []string
	if truncated {
		missing = append(missing, "search/truncated")
	}
	for _, e := range evidence {
		if e.Type == "code" && e.Resolution != "inferred" && e.Resolution != "unresolved" {
			record(e.RepositoryID, e.Generation, e.Path, e.Symbol, e.Role)
		}
	}
	for _, d := range traces {
		if d.Truncated {
			missing = append(missing, d.Name+"/truncated")
		}
		o := d.Origin
		valid := o.RepositoryID == d.RepositoryID && record(o.RepositoryID, o.Generation, o.Path, o.Symbol, "")
		var up, down bool
		for _, m := range d.Related {
			if !valid || !record(m.RepositoryID, m.Generation, m.Path, m.Symbol, "") {
				continue
			}
			if m.RepositoryID != o.RepositoryID {
				if m.Resolution != "contract" || m.Relation != "fetches" {
					continue
				}
				a, b := repos[o.RepositoryID], repos[m.RepositoryID]
				a.links = append(a.links, m.RepositoryID)
				b.links = append(b.links, o.RepositoryID)
			} else if m.Relation != "calls" || m.Resolution != "local" || m.Hops != 1 || m.CallLine == 0 {
				continue
			}
			up = up || m.Direction == graph.Upstream
			down = down || m.Direction == graph.Downstream
		}
		if !up && direction != graph.Downstream {
			missing = append(missing, d.Name+"/upstream")
		}
		if !down && direction != graph.Upstream {
			missing = append(missing, d.Name+"/downstream")
		}
	}
	// Two disconnected pairs do not prove one multi-repository flow.
	reached := map[string]bool{}
	var visit func(string)
	visit = func(id string) {
		if reached[id] || repos[id] == nil {
			return
		}
		reached[id] = true
		for _, peer := range repos[id].links {
			visit(peer)
		}
	}
	if len(traces) > 0 {
		visit(traces[0].RepositoryID)
	}
	for _, s := range states {
		id := s.RepositoryID
		r := repos[id]
		if r.generation == 0 {
			missing = append(missing, id+"/freshness")
			continue
		}
		if (change || len(traces) == 0) && !r.code {
			missing = append(missing, id+"/code")
		}
		if change && !r.test {
			missing = append(missing, id+"/test")
		}
		if len(traces) > 0 && !reached[id] {
			missing = append(missing, id+"/contract")
		}
	}
	if len(missing) == 0 {
		return &core.EvidenceCoverage{Status: "covered"}
	}
	return &core.EvidenceCoverage{Status: "incomplete", Missing: missing, Next: "Verify gaps in source via read_path or local search. Trace other callers, bypasses, side effects and tests. Missing does not mean absent."}
}

func testLocation(file string) bool {
	base := path.Base(file)
	return strings.HasSuffix(base, "_test.go") ||
		strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") ||
		base == "tests.py" ||
		strings.HasSuffix(base, "_tests.py") ||
		strings.HasSuffix(base, "_test.py") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.") ||
		strings.Contains("/"+file, "/__tests__/") ||
		strings.Contains("/"+file, "/tests/")
}
