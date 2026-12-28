package graph

import (
	"reflect"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestImpactReportsDirectSitesAndPropagatesInferredHops(t *testing.T) {
	g := New([]core.CodeUnit{{ID: "a", Path: "a.ts", FileHash: "x", StartLine: 1, EndLine: 8}, {ID: "b"}, {ID: "c"}}, []core.CodeEdge{
		{SourceID: "a", TargetID: "b", Relation: "calls", Resolution: "inferred", StartLine: 5, FileHash: "x", Path: "a.ts"},
		{SourceID: "b", TargetID: "c", Relation: "calls", Resolution: "local", StartLine: 1},
	})
	got := g.Impact("a", Downstream, 2).Matches
	if len(got) != 2 || got[0].CallLine != 5 || got[0].Hops != 1 || got[1].CallLine != 0 || got[1].Hops != 2 || got[1].Resolution != "inferred" {
		t.Fatal(got)
	}
	if g.Impact("b", Upstream, 1).Matches[0].CallLine != 5 {
		t.Fatal("upstream lost call site")
	}
}

func TestFileImpactStartsAtOwnedDeclarations(t *testing.T) {
	units := []core.CodeUnit{{ID: "file", Path: "a.go", Kind: "file", FileHash: "x"}, {ID: "fn", Path: "a.go", Kind: "function", FileHash: "x"}, {ID: "pkg", Path: "a.go", Kind: "package", FileHash: "x"}, {ID: "old", Path: "a.go", FileHash: "y"}, {ID: "caller", Path: "b.go"}, {ID: "other", Path: "c.go"}}
	edges := []core.CodeEdge{{SourceID: "caller", TargetID: "fn", Relation: "calls"}, {SourceID: "other", TargetID: "pkg", Relation: "imports"}, {SourceID: "other", TargetID: "old", Relation: "references"}}
	g := New(units, edges)
	got := g.Impact("a.go", Upstream, 1)
	if len(got.Matches) != 1 || got.Matches[0].ID != "caller" || got.Matches[0].Hops != 1 || got.Origin.ID != "file" {
		t.Fatal(got)
	}
	if len(g.Impact("a.go", Downstream, 1).Matches) != 0 {
		t.Fatal("wrong direction")
	}
}

func TestNeighborsUsesSortedMinimumDistanceAcrossCycles(t *testing.T) {
	g := New(
		[]core.CodeUnit{{ID: "A"}, {ID: "B"}, {ID: "C"}, {ID: "D"}, {ID: "E"}},
		[]core.CodeEdge{
			{SourceID: "A", TargetID: "C", Relation: "calls", Path: "a.go", StartLine: 3},
			{SourceID: "A", TargetID: "B", Relation: "calls", Path: "a.go", StartLine: 2},
			{SourceID: "A", TargetID: "B", Relation: "calls", Path: "a.go", StartLine: 2},
			{SourceID: "B", TargetID: "A", Relation: "calls", Path: "b.go", StartLine: 1},
			{SourceID: "B", TargetID: "D", Relation: "calls", Path: "b.go", StartLine: 2},
			{SourceID: "C", TargetID: "D", Relation: "calls", Path: "c.go", StartLine: 2},
			{SourceID: "D", TargetID: "E", Relation: "calls", Path: "d.go", StartLine: 2},
		},
	)

	got := g.Neighbors([]string{"A"}, Downstream, 2)
	if ids := matchIDs(got); !reflect.DeepEqual(ids, []string{"B", "C", "D"}) {
		t.Fatalf("match IDs = %v", ids)
	}
	if got[2].Distance != 2 || got[2].Relation != "calls" || got[2].Path != "b.go" {
		t.Fatalf("D evidence = %+v", got[2])
	}
}

func TestNeighborsSkipsMissingTargetsAndRejectsInvalidBounds(t *testing.T) {
	g := New(
		[]core.CodeUnit{{ID: "A"}, {ID: "B"}},
		[]core.CodeEdge{
			{SourceID: "A", TargetID: "missing", Relation: "calls", Path: "a.go", StartLine: 1},
			{SourceID: "missing", TargetID: "B", Relation: "calls", Path: "missing.go", StartLine: 1},
		},
	)
	if ids := matchIDs(g.Neighbors([]string{"A"}, Downstream, 2)); !reflect.DeepEqual(ids, []string{"B"}) {
		t.Fatalf("missing target traversal = %v", ids)
	}
	for _, depth := range []int{0, 3} {
		if got := g.Neighbors([]string{"A"}, Downstream, depth); len(got) != 0 {
			t.Fatalf("depth %d = %+v", depth, got)
		}
	}
}

func TestNeighborsNeverConnectsThroughEmptyEndpointIDs(t *testing.T) {
	g := New(
		[]core.CodeUnit{{ID: "A"}, {ID: "B"}, {ID: "C"}, {ID: "D"}, {ID: "Z"}},
		[]core.CodeEdge{
			{SourceID: "A", TargetID: "", Relation: "unresolved", Path: "a.go", StartLine: 1},
			{SourceID: "B", TargetID: "", Relation: "unresolved", Path: "b.go", StartLine: 1},
			{SourceID: "", TargetID: "C", Relation: "unresolved", Path: "c.go", StartLine: 1},
			{SourceID: "", TargetID: "D", Relation: "unresolved", Path: "d.go", StartLine: 1},
			{SourceID: "A", TargetID: "Z", Relation: "calls", Path: "a.go", StartLine: 2},
		},
	)
	for _, test := range []struct {
		direction string
		want      []string
	}{
		{Upstream, []string{}},
		{Downstream, []string{"Z"}},
		{Both, []string{"Z"}},
	} {
		if ids := matchIDs(g.Neighbors([]string{"A"}, test.direction, 2)); !reflect.DeepEqual(ids, test.want) {
			t.Fatalf("%s traversal = %v", test.direction, ids)
		}
	}
}

func TestNeighborsSupportsUpstreamDownstreamAndBoth(t *testing.T) {
	g := New(
		[]core.CodeUnit{{ID: "A"}, {ID: "B"}, {ID: "C"}},
		[]core.CodeEdge{
			{SourceID: "A", TargetID: "B", Relation: "calls", Path: "a.go", StartLine: 1},
			{SourceID: "B", TargetID: "C", Relation: "calls", Path: "b.go", StartLine: 1},
		},
	)
	if ids := matchIDs(g.Neighbors([]string{"B"}, Upstream, 1)); !reflect.DeepEqual(ids, []string{"A"}) {
		t.Fatalf("upstream = %v", ids)
	}
	if ids := matchIDs(g.Neighbors([]string{"B"}, Downstream, 1)); !reflect.DeepEqual(ids, []string{"C"}) {
		t.Fatalf("downstream = %v", ids)
	}
	if ids := matchIDs(g.Neighbors([]string{"B"}, Both, 1)); !reflect.DeepEqual(ids, []string{"A", "C"}) {
		t.Fatalf("both = %v", ids)
	}
}

func TestNeighborsBothDoesNotTurnThroughAParent(t *testing.T) {
	g := New(
		[]core.CodeUnit{{ID: "package"}, {ID: "file"}, {ID: "sibling"}, {ID: "symbol"}},
		[]core.CodeEdge{
			{SourceID: "package", TargetID: "file", Relation: "contains"},
			{SourceID: "package", TargetID: "sibling", Relation: "contains"},
			{SourceID: "file", TargetID: "symbol", Relation: "contains"},
		},
	)

	if ids := matchIDs(g.Neighbors([]string{"file"}, Both, 2)); !reflect.DeepEqual(ids, []string{"package", "symbol"}) {
		t.Fatalf("both traversal = %v", ids)
	}
}

func TestNeighborsDoesNotExpandAReachedPackage(t *testing.T) {
	g := New(
		[]core.CodeUnit{
			{ID: "file", Kind: "file"},
			{ID: "symbol", Kind: "function"},
			{ID: "method", Kind: "function"},
			{ID: "dependency", Kind: "package"},
			{ID: "dependency-file", Kind: "file"},
		},
		[]core.CodeEdge{
			{SourceID: "file", TargetID: "symbol", Relation: "contains"},
			{SourceID: "symbol", TargetID: "method", Relation: "calls"},
			{SourceID: "file", TargetID: "dependency", Relation: "imports"},
			{SourceID: "dependency", TargetID: "dependency-file", Relation: "contains"},
		},
	)

	if ids := matchIDs(g.Neighbors([]string{"file"}, Downstream, 2)); !reflect.DeepEqual(ids, []string{"dependency", "method", "symbol"}) {
		t.Fatalf("downstream traversal = %v", ids)
	}
}

func TestImpactResolvesExactIDPathAndNameAndReportsAmbiguity(t *testing.T) {
	g := New(
		[]core.CodeUnit{
			{ID: "id", Name: "same", Path: "a.go", Kind: "function", Language: "go", StartLine: 2, EndLine: 4},
			{ID: "other", Name: "same", Path: "b.go", Kind: "function", Language: "go", StartLine: 1, EndLine: 2},
			{ID: "target", Name: "target", Path: "target.go", Kind: "function", Language: "go"},
		},
		[]core.CodeEdge{{SourceID: "id", TargetID: "target", Relation: "calls", Path: "a.go", StartLine: 3}},
	)
	if got := g.Impact("id", Downstream, 1); got.Origin.ID != "id" || len(got.Matches) != 1 || got.Matches[0].Relation != "calls" {
		t.Fatalf("exact ID impact = %+v", got)
	}
	if got := g.Impact("a.go", Downstream, 1); got.Origin.ID != "id" {
		t.Fatalf("path impact = %+v", got)
	}
	if got := g.Impact("same", Downstream, 1); len(got.Warnings) != 1 || len(got.Matches) != 0 {
		t.Fatalf("ambiguous name impact = %+v", got)
	}
	if got := g.Impact("id", Downstream, 3); len(got.Warnings) != 1 || len(got.Matches) != 0 {
		t.Fatalf("invalid depth impact = %+v", got)
	}
	if got := g.Impact("id", "sideways", 1); len(got.Warnings) != 1 || len(got.Matches) != 0 {
		t.Fatalf("invalid direction impact = %+v", got)
	}
	ambiguousPath := New([]core.CodeUnit{{ID: "left", Path: "same.go"}, {ID: "right", Path: "same.go"}}, nil)
	if got := ambiguousPath.Impact("same.go", Downstream, 1); len(got.Warnings) != 1 || got.Origin.ID != "" {
		t.Fatalf("ambiguous path impact = %+v", got)
	}
}

func TestImpactResolvesQualifiedSymbolAndPrefersFileForPath(t *testing.T) {
	g := New([]core.CodeUnit{
		{ID: "file", Name: "webhook.go", QualifiedName: "internal/domain/webhook.go", Kind: "file", Path: "internal/domain/webhook.go"},
		{ID: "type", Name: "Webhook", QualifiedName: "domain.Webhook", Kind: "type", Path: "internal/domain/webhook.go"},
		{ID: "method", Name: "TableName", QualifiedName: "domain.Webhook.TableName", Kind: "method", Path: "internal/domain/webhook.go"},
	}, nil)

	if got := g.Impact("domain.Webhook", Downstream, 1); got.Origin.ID != "type" {
		t.Fatalf("qualified symbol impact = %+v", got)
	}
	if got := g.Impact("domain.Webhook.TableName", Downstream, 1); got.Origin.ID != "method" {
		t.Fatalf("qualified method impact = %+v", got)
	}
	if got := g.Impact("internal/domain/webhook.go", Downstream, 1); got.Origin.ID != "file" {
		t.Fatalf("path impact = %+v", got)
	}
}

func TestNewChoosesDuplicateUnitWinnerIndependentOfInputOrder(t *testing.T) {
	older := core.CodeUnit{ID: "same", Name: "a", QualifiedName: "a", Kind: "function", Language: "go", Extension: ".go", Path: "a.go", Source: "a", FileHash: "a", StartLine: 1, EndLine: 2, Generation: 1, Weight: 0.1}
	newer := core.CodeUnit{ID: "same", Name: "z", QualifiedName: "z", Kind: "function", Language: "go", Extension: ".go", Path: "z.go", Source: "z", FileHash: "z", StartLine: 9, EndLine: 10, Generation: 2, Weight: 0.1}
	for _, order := range [][]core.CodeUnit{{older, newer}, {newer, older}} {
		if got := New(order, nil).Impact("same", Downstream, 1).Origin; got.Path != "z.go" || got.Symbol != "z" || got.Weight != 0.1 {
			t.Fatalf("winner = %+v", got)
		}
	}
	lowWeight := newer
	lowWeight.Weight = 0.2
	highWeight := newer
	highWeight.Weight = 0.9
	for _, order := range [][]core.CodeUnit{{highWeight, lowWeight}, {lowWeight, highWeight}} {
		if got := New(order, nil).Impact("same", Downstream, 1).Origin; got.Weight != 0.2 {
			t.Fatalf("weight tie-break winner = %+v", got)
		}
	}
}

func matchIDs(matches []Match) []string {
	ids := make([]string, len(matches))
	for i, match := range matches {
		ids[i] = match.Unit.ID
	}
	return ids
}

func TestPageRankBoundedAndPersonalized(t *testing.T) {
	units := []core.CodeUnit{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "outside"}}
	candidates := []core.Candidate{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	edges := []core.CodeEdge{{SourceID: "a", TargetID: "b", Relation: "calls"}, {SourceID: "b", TargetID: "c", Relation: "references"}, {SourceID: "a", TargetID: "d", Relation: "contains"}, {SourceID: "c", TargetID: "outside", Relation: "calls"}}
	g := New(units, edges)
	scores := g.PageRank(candidates, candidates[:1])
	if len(scores) != 4 || scores["b"] <= scores["c"] || scores["c"] <= 0 || scores["d"] != 0 || !reflect.DeepEqual(scores, g.PageRank(candidates, candidates[:1])) {
		t.Fatal(scores)
	}
	sum := 0.0
	for _, v := range scores {
		sum += v
	}
	if sum < .999999 || sum > 1.000001 {
		t.Fatal(sum)
	}
	if g.PageRank(candidates, nil) != nil {
		t.Fatal("ranked without seeds")
	}
}
