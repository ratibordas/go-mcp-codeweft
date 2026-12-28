//go:build integration

package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/benchmark"
)

func TestSpecContextWorkspace(t *testing.T) {
	var turns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { turns.Add(1); w.WriteHeader(503) }))
	defer srv.Close()
	web, api, other := t.TempDir(), t.TempDir(), t.TempDir()
	sourceFiles(t, web, map[string]string{"client.ts": "export function updateOrders(id:string){const url=`/api/v2/orders/${id}`;return resource.post(url)}\nexport function save(){updateOrders('PRIVATE')}\n"})
	sourceFiles(t, api, map[string]string{"urls.py": "router.register(r'orders', OrderViewSet)\n", "orders.py": "class OrderViewSet:\n    @action(detail=False, methods=['POST'], url_path='(?P<key>[^/.]+)')\n    def updateOrders(self): persist()\n\ndef persist(): pass\n", "test_orders.py": "def test_updateOrders(): pass\n"})
	sourceFiles(t, other, map[string]string{"other.py": "def updateOrdersPrivate(): pass\n"})
	client := configuredWorkspace(t, map[string]string{"web": web, "api": api, "other": other}, nil, nil, map[string]string{"CODEWEFT_WORKSPACE_ADAPTIVE": "true", "CODEWEFT_CHAT_PROVIDER": "openai", "CODEWEFT_CHAT_BASE_URL": srv.URL})
	args := map[string]any{"repository_ids": []string{"web", "api"}, "question": "update orders", "include_hashes": true}
	query := func() (app.SpecContext, string) {
		t.Helper()
		r, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "spec_context", Arguments: args})
		if err != nil || r.IsError {
			t.Fatal(err, r)
		}
		raw, _ := json.Marshal(r.StructuredContent)
		text := r.Content[0].(*mcp.TextContent).Text
		var got app.SpecContext
		if json.Unmarshal(raw, &got) != nil || got.Coverage == nil || strings.Contains(text+string(raw), "PRIVATE") || strings.Contains(text+string(raw), "OrdersPrivate") {
			t.Fatal(text)
		}
		for _, n := range got.Locations {
			if len(n.FileHash) != 64 || n.Generation == 0 || n.RepositoryID == "other" {
				t.Fatal(n)
			}
		}
		return got, text
	}
	got, body := query()
	if got.Coverage.Status != "incomplete" || (!slices.Contains(got.Coverage.Missing, "web/test") && !slices.Contains(got.Coverage.Missing, "web/freshness")) || slices.Contains(got.Coverage.Missing, "api/test") || !strings.Contains(body, "http_candidate inferred") || !strings.Contains(body, "call_line=") || !strings.Contains(body, "test_updateOrders") {
		t.Fatal(body)
	}
	args["repository_ids"] = []string{"api", "web"}
	_, warm := query()
	if !strings.Contains(warm, "/contract") && !strings.Contains(warm, "web/freshness") {
		t.Fatal(warm)
	}
	if _, again := query(); again != warm {
		t.Fatal(again)
	}
	args["query"] = "update orders"
	expectRefusal(t, client, "spec_context", args)
	delete(args, "question")
	if _, alias := query(); alias != warm {
		t.Fatal(alias)
	}
	delete(args, "query")
	expectRefusal(t, client, "spec_context", args)
	args["question"] = "update orders"
	args["max_tokens"] = 256
	if small, _ := query(); !small.Budget.Truncated || small.Budget.Used > 256 || !slices.Contains(small.Coverage.Missing, "search/truncated") {
		t.Fatal(small)
	}
	delete(args, "max_tokens")
	if err := os.WriteFile(filepath.Join(api, "urls.py"), []byte("router.register(r'changed', OrderViewSet)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, changed := query(); strings.Contains(changed, "http_candidate") {
		t.Fatal(changed)
	}
	for _, bad := range []any{nil, []string{}, []string{"web", "web"}, []string{"unknown"}} {
		args["repository_ids"] = bad
		expectRefusal(t, client, "spec_context", args)
	}
	args["repository_ids"] = []string{"web"}
	for _, q := range []string{" ", strings.Repeat("x", 4097)} {
		args["question"] = q
		expectRefusal(t, client, "spec_context", args)
	}
	if turns.Load() != 0 {
		t.Fatal("called a provider")
	}
}

func TestSpecContextFlowAndConcurrentClients(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"orders.py": "class Batch:\n    def key(self, row): return row.account\n    def add(self, row):\n        k = self.key(row)\n        return self.groups.get(k)\n\ndef collect(row):\n    bucket = Batch()\n    bucket.add(row)\n",
	})
	client := workspaceClient(t, map[string]string{"api": root})
	params := &mcp.CallToolParams{Name: "spec_context", Arguments: map[string]any{"repository_ids": []string{"api"}, "question": "collect orders"}}
	get := func() string {
		r, err := client.CallTool(t.Context(), params)
		if err != nil || r.IsError {
			t.Errorf("query failed %v %v", err, r)
			return ""
		}
		text := r.Content[0].(*mcp.TextContent).Text
		if !strings.HasPrefix(text, "Verify in source before drafting:") || !strings.Contains(text, "inspect and cite the grouping key") || strings.Contains(text, "hash=") || !strings.Contains(text, "flow=group_key") || !strings.Contains(text, "orders.Batch.key") || !strings.Contains(text, "api/test") {
			t.Error(text)
		}
		return text
	}
	get()
	want := get()
	done := make(chan string, 4)
	for range cap(done) {
		go func() { done <- get() }()
	}
	for range cap(done) {
		if got := <-done; got != want {
			t.Errorf("inconsistent concurrent result: %s", got)
		}
	}
}

func TestSpecContextParsedContract(t *testing.T) {
	web, api := t.TempDir(), t.TempDir()
	sourceFiles(t, web, map[string]string{"orders.ts": "export function listOrders(){return fetch('/api/orders')}\n"})
	sourceFiles(t, api, map[string]string{"app/api/orders/route.ts": "export function GET(){}\n"})
	client := workspaceClient(t, map[string]string{"web": web, "api": api}, map[string]string{"consumer": "web", "provider": "api", "method": "GET", "route": "/api/orders"})
	var got app.SpecContext
	callTool(t, client, "spec_context", map[string]any{"repository_ids": []string{"web", "api"}, "question": "list orders"}, &got)
	if !slices.ContainsFunc(got.Links, func(l app.SpecLink) bool { return l.Resolution == "contract" && l.Relation == "fetches" }) || slices.Contains(got.Coverage.Missing, "web/contract") {
		t.Fatal(got)
	}
}

func TestSpecContextPublicFixtures(t *testing.T) {
	for _, name := range []string{"delivery", "library", "parcel"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join("../../testdata/benchmark", name)
			suite, err := benchmark.LoadSuite(dir + ".json")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.CopyFS(root, os.DirFS(dir)); err != nil {
				t.Fatal(err)
			}
			client := workspaceClient(t, map[string]string{name: root})
			var result app.SpecContext
			callTool(t, client, "spec_context", map[string]any{"repository_ids": []string{name}, "question": suite[0].Question}, &result)
			for _, want := range suite[0].ExpectedRoles {
				if !slices.ContainsFunc(result.Locations, func(n app.SpecLocation) bool {
					return n.Path == want.Path && n.Symbol == want.Symbol && n.RepositoryID == name
				}) {
					t.Errorf("missing %s %s", want.Path, want.Symbol)
				}
			}
			if !slices.ContainsFunc(result.Links, func(e app.SpecLink) bool { return e.Relation == "calls" && e.Resolution == "local" && e.CallLine > 0 }) {
				t.Fatal(result.Links)
			}
		})
	}
}
