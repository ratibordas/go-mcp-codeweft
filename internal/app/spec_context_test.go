package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
)

func TestSpecPackProof(t *testing.T) {
	states := []core.RepositoryState{{RepositoryID: "one", Generation: 1, State: "ready"}}
	loc := func(id string) core.Candidate {
		return core.Candidate{ID: id, Path: "order.go", Symbol: id, Content: "PRIVATE", FileHash: "hash", Generation: 1, RepositoryID: "one", StartLine: 1, EndLine: 3}
	}
	build := func(tokens int) *specPack {
		p := newSpecPack(states, tokens, false)
		ref := p.add(loc("update"), "origin", "")
		test := loc("TestUpdate")
		test.Path = "order_test.go"
		p.add(test, "test", "")
		m := loc("handler")
		m.Direction = "upstream"
		m.Relation = "calls"
		m.Hops = 1
		m.Resolution = "local"
		m.CallLine = 2
		p.add(m, "related", ref)
		p.add(m, "related", ref)
		m.ID, m.Symbol, m.Direction = "write", "write", "downstream"
		p.add(m, "related", ref)
		return p
	}
	full := build(12000).finish()
	raw, _ := json.Marshal(full)
	if full.Coverage.Status != "covered" || len(full.Links) != 2 || len(full.Locations) != 4 || strings.Contains(string(raw), "PRIVATE") || strings.Contains(string(raw), "hash") {
		t.Fatal(string(raw))
	}
	cut := build(full.Budget.Used - 1).finish()
	if cut.Budget.Used > cut.Budget.Requested || !cut.Budget.Truncated || len(cut.Links) != 1 || len(cut.Locations) != 3 || !slices.Contains(cut.Coverage.Missing, "N1/downstream") {
		t.Fatal(cut)
	}
	if c := newSpecPack(states, 256, false).finish().Coverage; !slices.Contains(c.Missing, "one/origin") {
		t.Fatal(c)
	}
}
func TestSpecWalkScopeAndHints(t *testing.T) {
	states := []core.RepositoryState{{RepositoryID: "web", Generation: 1, State: "ready"}, {RepositoryID: "api", Generation: 2, State: "ready"}}
	scope := func(i int, units []core.CodeUnit) specScope {
		return specScope{&repository{id: states[i].RepositoryID, directory: states[i].RepositoryID}, graph.New(units, nil), states[i].Generation}
	}
	web := scope(0, []core.CodeUnit{{ID: "same", Path: "a.ts", Name: "updateOrders", Kind: "function", Language: "typescript", FileHash: "hash", StartLine: 1, Source: "function updateOrders(){return api.post('/orders')}"}})
	api := scope(1, []core.CodeUnit{{ID: "same", Path: "api.py", Name: "save", Kind: "function", Language: "python", StartLine: 1, FileHash: "hash"}})
	ws := Workspace{operations: map[string][]graph.Operation{"api": {{Method: "POST", Path: "/orders", Handler: "save"}}}}
	p := newSpecPack(states, 1200, true)
	ws.walkSpec(t.Context(), []specScope{web, api}, nil, []string{"orders"}, p)
	out := p.finish()
	if len(out.Links) != 1 || len(out.Locations) != 2 || out.Locations[1].ReadPath != "api/api.py" || out.Locations[1].Generation != 2 || out.Locations[0].FileHash != "hash" || out.Links[0].Resolution != "inferred" || !slices.Contains(out.Coverage.Missing, "api/contract") || !slices.Contains(out.Coverage.Missing, "api/origin") {
		t.Fatal(out)
	}
	p = newSpecPack(states[:1], 1200, true)
	ws.walkSpec(t.Context(), []specScope{web}, nil, []string{"orders"}, p)
	if len(p.out.Locations) != 1 || len(p.out.Links) > 0 {
		t.Fatal(p)
	}
}

func TestSpecChecksKeepOnlyRetainedReferences(t *testing.T) {
	links := []SpecLink{{Origin: "N1", Target: "N2", Flow: "group_key"}, {Origin: "N3", Target: "N2", Flow: "group_key"}, {Origin: "N1", Target: "N5", Relation: "file_model"}, {Origin: "N4", Target: "N1", Relation: "http_candidate"}}
	got := specChecks(links)
	if len(got) != 3 || !strings.Contains(got[0], "N1 / N2") || !strings.Contains(got[1], "N1 / N5") || !strings.Contains(got[2], "N4 / N1") {
		t.Fatal(got)
	}
	if len(specChecks(nil)) != 0 {
		t.Fatal("invented checks")
	}
}
