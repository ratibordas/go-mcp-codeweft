//go:build integration

package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/benchmark"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
)

func TestMixedProjectRestartKeepsCurrentParsers(t *testing.T) {
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("disposable database required")
	}
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"server.go":               "package server\nfunc Open() {}\n",
		"package.json":            "{}",
		"client.js":               "export function load() {}\n",
		"app/api/orders/route.ts": "export function GET() {}\n",
		"guide.md":                "# Guide\n",
	})
	cfg, err := config.Load([]string{"--project", root}, func(k string) (string, bool) {
		v, ok := map[string]string{"CODEWEFT_MODE": "direct", "CODEWEFT_CLICKHOUSE_DSN": dsn}[k]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []indexer.Mode{indexer.Full, indexer.Delta} {
		a, err := app.Open(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer a.Close()
			if want == indexer.Delta {
				defer a.Purge(context.Background())
			}
			if a.InitialMode != want {
				t.Fatalf("startup chose %v, want %v", a.InitialMode, want)
			}
			server, client := connectTestServer(t, a.Agent, nil)
			defer server.Close()
			defer client.Close()
			var sync core.SyncResult
			callTool(t, client, "refresh_index", map[string]any{"mode": string(a.InitialMode)}, &sync)
			if sync.Generation != 1 || want == indexer.Delta && sync.Changed != 0 {
				t.Fatalf("unexpected refresh %+v", sync)
			}
		}()
	}
}

func TestOfflineChangeCoverage(t *testing.T) {
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("CODEWEFT_TEST_CLICKHOUSE_DSN is not set")
	}
	for _, fixtureName := range []string{"delivery", "parcel", "library"} {
		t.Run(fixtureName, func(t *testing.T) {
			dir := filepath.Join("../../testdata/benchmark", fixtureName)
			suite, err := benchmark.LoadSuite(dir + ".json")
			if err != nil {
				t.Fatal(err)
			}
			q := suite[0]
			root := t.TempDir()
			if err := os.CopyFS(root, os.DirFS(dir)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "policy.md"), []byte("# Policies\nOnly local evidence."), 0600); err != nil {
				t.Fatal(err)
			}
			offline := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("offline mode called model") }))
			defer offline.Close()
			cfg, err := config.Load([]string{"--project", root}, func(key string) (string, bool) {
				value, ok := map[string]string{"CODEWEFT_MODE": "direct", "CODEWEFT_CLICKHOUSE_DSN": dsn, "CODEWEFT_OLLAMA_URL": offline.URL}[key]
				return value, ok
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
			var sync core.SyncResult
			callTool(t, client, "refresh_index", map[string]any{"mode": "full"}, &sync)
			for _, question := range []string{q.Question, "Проследи изменение " + q.ExpectedSymbols[0] + " до " + q.ExpectedSymbols[1] + ", включая интерфейсы и тесты."} {
				var result core.ContextResult
				args := map[string]any{"intent": "change", "question": question, "max_tokens": q.MaxTokens}
				callTool(t, client, "search_context", args, &result)
				if score := benchmark.Evaluate(root, q, result, application.Index.Manifest()); !score.Passed || len(result.Gaps) > 0 {
					t.Fatalf("%+v %+v", score, result)
				}
				text := compareText(t, &fakeServices{contextResult: result}, "search_context", args)
				for _, r := range q.ExpectedRoles {
					if !strings.Contains(text, " "+r.Symbol+" role="+r.Role+"\n") && !strings.Contains(text, " "+r.Symbol+" role="+r.Role+" ") {
						t.Errorf("missing compact role %+v in %s", r, text)
					}
					if !slices.ContainsFunc(result.Evidence, func(e core.Evidence) bool { return e.Path == r.Path && e.Symbol == r.Symbol && e.Role == r.Role }) {
						t.Errorf("missing role %+v in %+v", r, result.Evidence)
					}
				}
			}
		})
	}
}
