package app

import (
	"context"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"testing"
)

func TestRecoverEvidence(t *testing.T) {
	g := graph.New([]core.CodeUnit{
		{ID: "a", Name: "ValidateInvoice", Path: "api/invoice.go", Kind: "function", FileHash: "x"},
		{ID: "b", Name: "TestInvoice", Path: "api/invoice_test.go", Kind: "function", FileHash: "y"},
		{ID: "c", Name: "TestInvoice", Path: "api2/invoice_test.go", Kind: "function"},
	}, nil)
	q := core.SearchRequest{Question: "invoice", Intent: "change", Paths: []string{"api"}}
	got := recoverEvidence(t.Context(), g, q, nil)
	if len(got) != 1 || got[0].FileHash != "x" || got[0].Relation != "recovered" {
		t.Fatal(got)
	}
	got = recoverEvidence(t.Context(), g, q, got)
	if len(got) != 2 || got[1].FileHash != "y" {
		t.Fatal(got)
	}
	if len(recoverEvidence(t.Context(), g, q, got)) != 2 {
		t.Fatal("repeated recovery")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if len(recoverEvidence(ctx, g, q, nil)) != 0 {
		t.Fatal("cancelled")
	}
	for _, s := range []string{"missing", "GET /invoice"} {
		q.Question = s
		if len(recoverEvidence(t.Context(), g, q, nil)) != 0 {
			t.Fatal(s)
		}
	}
	q.Question = "invoice"
	q.Paths = []string{"api/inv"}
	if len(recoverEvidence(t.Context(), g, q, nil)) != 0 {
		t.Fatal("escaped scope")
	}
}
