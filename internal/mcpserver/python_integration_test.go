//go:build integration

package mcpserver

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestPythonDirectSearch(t *testing.T) {
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("CODEWEFT_TEST_CLICKHOUSE_DSN is not set")
	}
	root := t.TempDir()
	pythonFiles(t, root, map[string]string{
		"main.py":     "from fastapi import FastAPI\nfrom routes import router\napp=FastAPI()\napp.include_router(router)\n",
		"routes.py":   "from fastapi import APIRouter\nfrom services import save\nrouter=APIRouter(prefix='/orders')\n@router.get('/{key}')\ndef read(key): pass\n@router.put('/{key}')\ndef update(key): return save(key)\n",
		"services.py": "def save(key): pass\n",
		"plugins.py":  "def dispatch(name): return __import__(name)\n",
	})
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
	defer application.Close()
	defer application.Purge(context.Background())
	server, client := connectTestServer(t, application.Agent, nil)
	defer server.Close()
	defer client.Close()
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"question": "Where is the PUT /orders/{key} route?", "intent": "change"}, &result)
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
	result = core.ContextResult{}
	callTool(t, client, "search_context", map[string]any{"question": "dispatch", "intent": "change"}, &result)
	if !slices.ContainsFunc(result.Evidence, func(e core.Evidence) bool {
		return e.Resolution == "unresolved" && e.Symbol == "unresolved dynamic import"
	}) {
		t.Errorf("missing unresolved evidence %+v", result)
	}
}
