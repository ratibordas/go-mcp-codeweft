package graph

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestSpecSeeds(t *testing.T) {
	unit := func(id, p, name string) core.CodeUnit {
		return core.CodeUnit{ID: id, Name: name, Path: p, Kind: "function", StartLine: 1, FileHash: "x", Language: "typescript"}
	}
	units := []core.CodeUnit{
		unit("1", "invoice.ts", "chargeInvoice"), unit("2", "invoice.ts", "refundInvoice"), unit("3", "invoice.ts", "printInvoice"),
		unit("4", "invoiceApi.ts", "save"), unit("5", "invoice_test.go", "TestChargeInvoice"), unit("6", "view.ts", "render"),
		unit("7", "other.ts", "create"),
	}
	units[3].Source = "function save(){return api.post('/invoice')}"
	units[6].Source = "function create(){return api.post('/unrelated')}"
	skip := func(p string) bool { return strings.HasSuffix(p, "_test.go") }
	for range 2 {
		g := New(units, nil)
		got, cut := g.SpecSeeds(t.Context(), []string{"invoices", "charge"}, nil, skip)
		if cut || len(got) != 4 || got[0].ID != "1" || got[1].ID != "4" || got[2].ID != "2" {
			t.Fatal(got)
		}
		hits := []core.Evidence{{Path: "view.ts", Symbol: "render", FileHash: "x"}}
		if got, _ := g.SpecSeeds(t.Context(), nil, hits, skip); len(got) != 1 || got[0].ID != "6" {
			t.Fatal(got)
		}
		hits[0].FileHash = "old"
		if got, _ := g.SpecSeeds(t.Context(), nil, hits, skip); len(got) > 0 {
			t.Fatal(got)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, cut := g.SpecSeeds(ctx, []string{"invoice"}, nil, skip); len(got) > 0 || !cut {
			t.Fatal(got)
		}
		slices.Reverse(units)
	}
}

func TestSpecWorkflowExpansion(t *testing.T) {
	origin := core.Candidate{Path: "charge.py", Language: "python", FileHash: "x"}
	file := core.CodeUnit{ID: "f", Kind: "file", Path: "charge.py", FileHash: "x", Source: "Order.objects.get()\nOrder.objects.filter()"}
	model := core.CodeUnit{ID: "m", Kind: "class", Path: "models.py", Name: "Order"}
	g := New([]core.CodeUnit{file, model}, nil)
	hint, ok := g.ModelHint(origin)
	if !ok || hint.Symbol != "Order" || hint.Resolution != "inferred" || hint.Relation != "file_model" {
		t.Fatal(hint)
	}
	for _, body := range []string{"Order.objects.get()", "Order.objects.get()\nOrder.objects.filter()\nLine.objects.get()\nLine.objects.get()"} {
		file.Source = body
		if _, ok := New([]core.CodeUnit{file, model}, nil).ModelHint(origin); ok {
			t.Fatal(body)
		}
	}
	web := New([]core.CodeUnit{
		{ID: "u", Name: "getWorkspaceUser", Kind: "function", Path: "users.ts", StartLine: 1},
		{ID: "c", Name: "Orders", Kind: "component", Path: "ui/pages/Orders/Orders.tsx", StartLine: 1},
		{ID: "a", Name: "cancel", Language: "typescript", Kind: "function", Source: "function cancel(){return api.post('/orders')}", Path: "api.ts", StartLine: 1},
	}, nil)
	got, _ := web.SpecSeeds(t.Context(), []string{"workspace", "user", "charge"}, nil, func(string) bool { return false }, "order")
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" {
		t.Fatal(got)
	}
}

func TestSpecNeighborsSkipsOversizedDirections(t *testing.T) {
	units := []core.CodeUnit{{ID: "a"}, {ID: "b"}}
	edges := []core.CodeEdge{{SourceID: "a", TargetID: "b", Relation: "calls"}}
	for i := range 1025 {
		edges = append(edges, core.CodeEdge{SourceID: fmt.Sprint(i), TargetID: "a", Relation: "calls"})
	}
	g := New(units, edges)
	origin, _ := g.Lookup("a")
	neighbors, cut := g.SpecNeighbors(origin)
	if !cut || len(neighbors) != 1 || neighbors[0].ID != "b" {
		t.Fatal(cut, neighbors)
	}
}
