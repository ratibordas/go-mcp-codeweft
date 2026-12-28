package app

import (
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"os"
	"path/filepath"
	"testing"
)

func TestOperationHints(t *testing.T) {
	f := filepath.Join(t.TempDir(), "api.yaml")
	if err := os.WriteFile(f, []byte("openapi: 3.1.0\npaths:\n  /orders/{id}:\n    patch: {operationId: edit}\n    parameters: []\n    get: {$ref: 'file:///ignored'}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ops, err := loadOperations(f)
	if err != nil || len(ops) != 1 {
		t.Fatal(ops, err)
	}
	web := graph.New([]core.CodeUnit{{Name: "save", Kind: "function", ID: "client", Language: "typescript", Source: "function save(){return http.patch(`/orders/${id}`,body)}"}}, nil)
	api := graph.New([]core.CodeUnit{{Name: "edit", Kind: "function", ID: "handler"}}, nil)
	c, _ := web.Lookup("save")
	if got := web.InferHTTP(api, c, "downstream", ops, nil); len(got) != 1 || got[0].Resolution != "inferred" {
		t.Fatal(got)
	}
	ops[0].Method = "get"
	if got := web.InferHTTP(api, c, "both", ops, nil); len(got) != 0 {
		t.Fatal(got)
	}
	if _, err := loadOperations("relative.yaml"); err == nil {
		t.Fatal("untrusted path")
	}
}
