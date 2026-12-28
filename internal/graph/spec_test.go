package graph

import (
	"context"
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
