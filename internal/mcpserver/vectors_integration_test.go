//go:build integration

package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func semanticClient(t *testing.T, root, endpoint, revision, dimensions string) *mcp.ClientSession {
	t.Helper()
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("CODEWEFT_TEST_CLICKHOUSE_DSN is not set")
	}
	env := map[string]string{"CODEWEFT_MODE": "direct", "CODEWEFT_CLICKHOUSE_DSN": dsn, "CODEWEFT_OLLAMA_URL": endpoint}
	if revision != "" {
		env["CODEWEFT_CODE_VECTORS"] = "ollama"
		env["CODEWEFT_CODE_REVISION"] = revision
		env["CODEWEFT_CODE_DIMENSIONS"] = dimensions
	}
	cfg, err := config.Load([]string{"--project", root}, func(key string) (string, bool) { v, ok := env[key]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer a.Close()
		if err := a.Purge(context.Background()); err != nil {
			t.Error(err)
		}
	})
	server, client := connectTestServer(t, a.Agent, nil)
	t.Cleanup(func() { client.Close(); server.Close() })
	return client
}

func TestEmbeddingExcludesSymlinkAliases(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "credentials.py"), []byte("def secret_alias(): pass\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("credentials.py", filepath.Join(root, "public.py")); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Input []string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		for _, text := range req.Input {
			if strings.Contains(text, "secret_alias") {
				t.Error("excluded declaration sent to embedding provider")
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": [][]float32{{1, 0}}})
	}))
	defer server.Close()
	client := semanticClient(t, root, server.URL, "r1", "2")
	var sync core.SyncResult
	callTool(t, client, "refresh_index", map[string]any{"mode": "full"}, &sync)
}

func TestSemanticCompetingWriters(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "stock.ts"), []byte("export function debit() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	clients := []*mcp.ClientSession{semanticClient(t, root, "", "", ""), semanticClient(t, root, "", "", "")}
	start := make(chan struct{})
	results := make(chan uint64, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, client := range clients {
		go func() {
			<-start
			res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "refresh_index", Arguments: map[string]any{"mode": "full"}})
			if err != nil || res.IsError {
				t.Errorf("refresh: %v %+v", err, res)
				results <- 0
				return
			}
			data, _ := json.Marshal(res.StructuredContent)
			var sync core.SyncResult
			if err := json.Unmarshal(data, &sync); err != nil {
				t.Error(err)
			}
			results <- sync.Generation
		}()
	}
	close(start)
	a, b := <-results, <-results
	if min(a, b) != 1 || max(a, b) != 2 {
		t.Fatalf("competing refresh generations %d, %d", a, b)
	}
	for _, c := range clients {
		result := semanticSearch(t, c, "debit")
		if result.Freshness.Generation != 2 || len(result.Evidence) != 1 {
			t.Fatalf("writer did not observe latest generation: %+v", result)
		}
	}
}

func semanticSearch(t *testing.T, client *mcp.ClientSession, question string) core.ContextResult {
	t.Helper()
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"question": question}, &result)
	return result
}

func TestSemanticSearch(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "stock.ts"), []byte("export function debit(x: number) { return x - 1 }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var units atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Input []string }
		if r.URL.Path != "/api/embed" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("unexpected request")
			return
		}
		vectors := make([][]float32, len(req.Input))
		for j, text := range req.Input {
			if strings.Contains(text, "debit") {
				units.Add(1)
			}
			vectors[j] = []float32{1, 0}
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors})
	}))
	defer server.Close()
	client := semanticClient(t, root, server.URL, "r1", "2")
	for range 2 {
		result := semanticSearch(t, client, "withdraw inventory")
		if len(result.Evidence) != 1 || result.Evidence[0].Path != "stock.ts" || !strings.Contains(result.Evidence[0].Symbol, "debit") || result.Evidence[0].StartLine != 1 || units.Load() != 1 {
			t.Fatalf("embedded %d units, got %+v", units.Load(), result)
		}
	}
}

func TestSemanticRevisionAndPending(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "units.ts")
	write := func(value int) {
		var code strings.Builder
		fmt.Fprintf(&code, "export function debit() {return %d}\n", value)
		for n := range 16 {
			fmt.Fprintf(&code, "export function item%d() {return %d}\n", n, n)
		}
		if err := os.WriteFile(path, []byte(code.String()), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(100)
	var units, batches, dim atomic.Int32
	dim.Store(2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Input []string }
		if r.URL.Path != "/api/embed" || json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Input) > 16 {
			t.Error("unexpected embedding request")
			return
		}
		vectors := make([][]float32, len(req.Input))
		for j, text := range req.Input {
			vectors[j] = make([]float32, dim.Load())
			if strings.Contains(text, "function") {
				if j == 0 {
					batches.Add(1)
				}
				units.Add(1)
				if dim.Load() == 1 {
					vectors[j] = []float32{1}
					continue
				}
				if strings.Contains(text, "item") {
					vectors[j][1] = 1
					continue
				}
			}
			vectors[j][0] = 1
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors})
	}))
	defer server.Close()
	client := semanticClient(t, root, server.URL, "v1", "2")
	check := func(c *mcp.ClientSession, want int32) {
		t.Helper()
		r := semanticSearch(t, c, "withdraw inventory")
		if len(r.Evidence) != 1 || !strings.Contains(r.Evidence[0].Symbol, "debit") || units.Load() != want {
			t.Fatalf("embedded %d, wanted %d: %+v", units.Load(), want, r)
		}
	}
	check(client, 17)
	if batches.Load() != 2 {
		t.Fatalf("expected two batches, got %d", batches.Load())
	}
	write(200)
	check(client, 18)
	check(semanticClient(t, root, server.URL, "v1", "2"), 18)
	dim.Store(1)
	v2 := semanticClient(t, root, server.URL, "v2", "2")
	pending := semanticSearch(t, v2, "debit")
	if len(pending.Evidence) != 1 || !strings.Contains(pending.Evidence[0].Symbol, "debit") || !slices.ContainsFunc(pending.Warnings, func(w string) bool { return strings.Contains(w, "code vectors pending") }) {
		t.Fatalf("bad dimension lost degraded lexical evidence: %+v", pending)
	}
	dim.Store(2)
	check(v2, units.Load()+17)
	dim.Store(3)
	check(semanticClient(t, root, server.URL, "v2", "3"), units.Load()+17)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	dim.Store(2)
	if r := semanticSearch(t, v2, "withdraw inventory"); len(r.Evidence) != 0 {
		t.Fatalf("deleted evidence: %+v", r)
	}
	var sync core.SyncResult
	callTool(t, v2, "refresh_index", map[string]any{"mode": "full"}, &sync)
	write(200)
	check(v2, units.Load()+17)
}
