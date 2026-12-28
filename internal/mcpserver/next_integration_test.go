//go:build integration

package mcpserver

import (
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestRouteRequirementsWithDocumentScope(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"app/api/orders/route.ts":       "export function GET() {}\n",
		"openspec/specs/orders/spec.md": "# Orders\nGET /api/orders returns orders.\n",
	})
	client := directStoreClient(t, root)
	for _, paths := range [][]string{nil, {"openspec/specs"}} {
		var result core.ContextResult
		args := map[string]any{"question": "GET /api/orders Markdown docs"}
		if paths != nil {
			args["paths"] = paths
		}
		callTool(t, client, "search_context", args, &result)
		var doc, code bool
		for _, e := range result.Evidence {
			doc = doc || e.Type == "documentation"
			code = code || e.Type == "code"
		}
		if !doc || code != (paths == nil) {
			t.Fatalf("scope %v: %+v", paths, result)
		}
	}
}

func TestNextAppRoute(t *testing.T) {
	root := t.TempDir()
	const route = "src/app/(staff)/api/(v1)/orders/[key]/route.ts"
	sourceFiles(t, root, map[string]string{
		route:           "export async function GET() {}\nexport const POST = async () => {}\n",
		"src/client.ts": "export function load() { return fetch('/api/orders/42?full=true') }\nexport function create() { return fetch('/api/orders/42', {method:'POST'}) }\n",
	})
	client := directStoreClient(t, root)
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"question": "Where is GET /api/orders/42?", "intent": "change"}, &result)
	want := map[string]string{"GET /api/orders/[key]": "registration", "GET": "handler", "load": "caller"}
	for _, item := range result.Evidence {
		role, ok := want[item.Symbol]
		if !ok || item.Role != role {
			t.Errorf("unexpected evidence %+v", item)
		}
		delete(want, item.Symbol)
	}
	if len(want) != 0 {
		t.Errorf("missing %v in %+v", want, result)
	}
	post := symbolImpact(t, client, "POST /api/orders/[key]")
	wantLocation(t, post, route, "POST", 2)
	wantLocation(t, post, "src/client.ts", "create", 2)
}
