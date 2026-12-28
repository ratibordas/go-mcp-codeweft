package app

import (
	"slices"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestCheckRetainedEvidence(t *testing.T) {
	states := []core.RepositoryState{{RepositoryID: "api", State: "ready", Generation: 3}, {RepositoryID: "web", State: "ready", Generation: 4}}
	e := []core.Evidence{
		{RepositoryID: "api", Generation: 3, Type: "code", Path: "x_tests.py", Symbol: "test_update"},
		{RepositoryID: "api", Generation: 2, Type: "code", Path: "x.py", Symbol: "update"},
		{RepositoryID: "api", Generation: 3, Type: "documentation", Path: "x.md", Symbol: "update"},
		{RepositoryID: "web", Generation: 4, Type: "code", Path: "x.ts", Symbol: "update"},
	}
	c := checkEvidence(states, e, true, true, nil, "")
	if c.Status != "incomplete" || !slices.Equal(c.Missing, []string{"search/truncated", "api/code", "web/test"}) {
		t.Fatal(c)
	}
	states[1].Pending = []string{"x.ts"}
	if got := checkEvidence(states, e, false, false, nil, ""); !slices.Contains(got.Missing, "web/freshness") {
		t.Fatal(got)
	}
}

func TestDisconnectedTraces(t *testing.T) {
	var states []core.RepositoryState
	for _, id := range []string{"a", "b", "c", "d"} {
		states = append(states, core.RepositoryState{RepositoryID: id, Generation: 1, State: "ready"})
	}
	edge := func(a, b string) Trace {
		return Trace{Decision: Decision{Name: a, RepositoryID: a}, Origin: core.Candidate{RepositoryID: a, Generation: 1, Path: "x.ts", Symbol: "go"}, Related: []core.Candidate{{RepositoryID: b, Generation: 1, Path: "y.ts", Symbol: "GET /", Relation: "fetches", Direction: "downstream", Resolution: "contract"}}}
	}
	traces := []Trace{edge("a", "b"), edge("c", "d")}
	if c := checkEvidence(states, nil, false, false, traces, "downstream"); !slices.Equal(c.Missing, []string{"c/contract", "d/contract"}) {
		t.Fatal(c)
	}
	if c := checkEvidence(states, nil, false, false, append(traces, edge("b", "c")), "downstream"); c.Status != "covered" {
		t.Fatal(c)
	}
}

func TestCoverageTestLocations(t *testing.T) {
	for _, file := range []string{"feature_test.go", "tests/foo.py", "a/test_a.py", "client.spec.ts", "a/__tests__/view.tsx", "x.test.jsx"} {
		if !testLocation(file) {
			t.Fatal(file)
		}
	}
	for _, file := range []string{"latest.go", "testimonials.tsx", "protests/foo.py", "test_client.ts"} {
		if testLocation(file) {
			t.Fatal(file)
		}
	}
}

func TestCheckDecision(t *testing.T) {
	states := []core.RepositoryState{{RepositoryID: "api", State: "ready", Generation: 1}, {RepositoryID: "web", State: "ready", Generation: 2}}
	caller := core.Candidate{RepositoryID: "api", Generation: 1, Path: "caller.py", Symbol: "caller", Direction: "upstream", Hops: 1, Relation: "calls", Resolution: "local", CallLine: 5}
	cross := core.Candidate{RepositoryID: "web", Generation: 2, Path: "x.ts", Symbol: "fetch", Direction: "downstream", Relation: "fetches", Resolution: "contract"}
	d := Trace{Decision: Decision{Name: "save", RepositoryID: "api"}, Origin: core.Candidate{RepositoryID: "api", Generation: 1, Path: "x.py", Symbol: "save"}, Related: []core.Candidate{caller, cross}}
	check := func() *core.EvidenceCoverage { return checkEvidence(states, nil, false, false, []Trace{d}, "both") }
	if c := check(); c.Status != "covered" || len(c.Missing) != 0 {
		t.Fatal(c)
	}
	for _, bad := range []struct {
		relation, resolution string
		hops                 int
	}{{"calls", "inferred", 1}, {"references", "scip", 1}, {"calls", "local", 2}} {
		d.Related[0].Relation, d.Related[0].Resolution, d.Related[0].Hops = bad.relation, bad.resolution, bad.hops
		d.Related[1].Resolution = "manual"
		if c := check(); !slices.Equal(c.Missing, []string{"save/upstream", "save/downstream", "web/contract"}) {
			t.Fatal(c)
		}
	}
	d.Related = []core.Candidate{caller}
	if c := checkEvidence(states[:1], nil, false, false, []Trace{d}, "upstream"); c.Status != "covered" {
		t.Fatal(c)
	}
	d.Truncated = true
	if c := checkEvidence(states, []core.Evidence{}, true, false, []Trace{d}, "both"); !slices.Equal(c.Missing, []string{"save/truncated", "save/downstream", "api/test", "web/code", "web/test", "web/contract"}) {
		t.Fatal(c)
	}
}

func TestHelperIsNotTestEvidence(t *testing.T) {
	states := []core.RepositoryState{{RepositoryID: "web", Generation: 1, State: "ready"}}
	for _, tc := range []struct {
		path, symbol string
		valid        bool
	}{
		{"x.test.tsx", "confirmAddress", false}, {"x.spec.js", "testHelper", false},
		{"tests/x.py", "setup", false}, {"test_x.py", "Case.test_save", true},
		{"x_test.go", "Testinvoice", false}, {"x_test.go", "TestInvoice", true},
	} {
		e := core.Evidence{Path: tc.path, Symbol: tc.symbol, Role: "test", Type: "code", Generation: 1, RepositoryID: "web"}
		c := checkEvidence(states, []core.Evidence{e}, true, false, nil, "")
		if !slices.Contains(c.Missing, "web/code") || slices.Contains(c.Missing, "web/test") == tc.valid {
			t.Fatal(tc, c)
		}
	}
}
