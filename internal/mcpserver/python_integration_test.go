//go:build integration

package mcpserver

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/benchmark"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/spec"
)

func directStoreClient(t *testing.T, root string) *mcp.ClientSession {
	t.Helper()
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("CODEWEFT_TEST_CLICKHOUSE_DSN is not set")
	}
	cfg, err := config.Load([]string{"--project", root}, func(key string) (string, bool) {
		v, ok := map[string]string{"CODEWEFT_MODE": "direct", "CODEWEFT_CLICKHOUSE_DSN": dsn}[key]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	application, err := app.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { application.Close() })
	t.Cleanup(func() { application.Purge(context.Background()) })
	server, client := connectTestServer(t, application.Agent, nil)
	t.Cleanup(func() { server.Close() })
	t.Cleanup(func() { client.Close() })
	return client
}

func TestPythonDirectSearch(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"main.py":     "from fastapi import FastAPI\nfrom routes import router\napp=FastAPI()\napp.include_router(router)\n",
		"routes.py":   "from fastapi import APIRouter\nfrom services import save\nrouter=APIRouter(prefix='/orders')\n@router.get('/{key}')\ndef read(key): pass\n@router.put('/{key}')\ndef update(key): return save(key)\n",
		"services.py": "def save(key): pass\n",
		"plugins.py":  "def dispatch(name): return __import__(name)\n",
	})
	client := directStoreClient(t, root)
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"question": "Where is the PUT /orders/{key} route?", "intent": "change", "include_hashes": true}, &result)
	for symbol, role := range map[string]string{"PUT /orders/{key}": "registration", "routes.update": "handler", "services.save": "service"} {
		if !slices.ContainsFunc(result.Evidence, func(e core.Evidence) bool {
			return e.Symbol == symbol && e.Role == role && (role != "registration" || e.Path == "main.py")
		}) {
			t.Errorf("missing %s %s in %+v", symbol, role, result)
		}
	}
	if slices.ContainsFunc(result.Evidence, func(e core.Evidence) bool { return e.Symbol == "routes.read" || e.Symbol == "GET /orders/{key}" }) {
		t.Errorf("wrong method %+v", result)
	}
	if !slices.ContainsFunc(result.Gaps, func(g core.Gap) bool { return g.Role == "test" && g.Reason == "missing" }) {
		t.Errorf("missing test gap %+v", result)
	}
	manifest := map[string]core.FileState{}
	for _, e := range result.Evidence {
		manifest[e.Path] = core.FileState{Hash: e.FileHash}
	}
	for _, valid := range []bool{true, false} {
		review, err := spec.Render(config.Config{ProjectRoot: root}, "# Proposal", result, false)
		score := benchmark.Evaluate(root, benchmark.Query{}, result, manifest)
		if err != nil || score.Passed != valid || strings.Contains(review, "Stale or unverified") == valid {
			t.Errorf("want valid=%v score=%+v review=%s err=%v", valid, score, review, err)
		}
		for i, e := range result.Evidence {
			if e.Role == "registration" {
				result.Evidence[i].Symbol = "DELETE /orders/{key}"
			}
		}
	}
	result = core.ContextResult{}
	callTool(t, client, "search_context", map[string]any{"question": "dispatch", "intent": "change"}, &result)
	if !slices.ContainsFunc(result.Evidence, func(e core.Evidence) bool {
		return e.Resolution == "unresolved" && e.Symbol == "unresolved dynamic import"
	}) {
		t.Errorf("missing unresolved evidence %+v", result)
	}
}
