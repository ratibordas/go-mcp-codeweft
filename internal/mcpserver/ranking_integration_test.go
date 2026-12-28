//go:build integration

package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestDocumentEncoderChangeOnRestart(t *testing.T) {
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("disposable database required")
	}
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{"guide.md": "# Dispatch\nDispatch orders\n"})
	var indexed atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" {
			http.Error(w, "ranking offline", 503)
			return
		}
		var req struct{ Input []string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if strings.Contains(req.Input[0], "Dispatch") {
			indexed.Add(1)
		}
		v := make([]float32, 1024)
		v[0] = 1
		json.NewEncoder(w).Encode(map[string]any{"embeddings": [][]float32{v}})
	}))
	defer model.Close()
	for _, tc := range []struct {
		model, rev string
		want       int32
	}{
		{"embed", "v1", 1}, {"embed", "v1", 1}, {"embed", "v2", 2}, {"other", "v2", 3},
	} {
		env := map[string]string{"CODEWEFT_MODE": "rerank", "CODEWEFT_CLICKHOUSE_DSN": dsn, "CODEWEFT_EMBEDDINGS": "ollama", "CODEWEFT_OLLAMA_URL": model.URL, "CODEWEFT_EMBEDDING_REVISION": tc.rev}
		cfg, err := config.Load([]string{"--project", root}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
		if err != nil {
			t.Fatal(err)
		}
		cfg.Ollama.EmbeddingModel = tc.model
		a, err := app.Open(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Close()
		if tc.want == 1 && indexed.Load() == 0 {
			defer a.Purge(context.Background())
		}
		if indexed.Load() < tc.want {
			v := make([]float32, 1024)
			v[0] = 1
			if hits, err := a.Store.SearchDocsVector(t.Context(), a.ProjectID, v, nil, 10); err != nil || len(hits) != 0 {
				t.Fatalf("incompatible vectors visible for %+v: %+v %v", tc, hits, err)
			}
		}
		server, client := connectTestServer(t, a.Agent, nil)
		result := semanticSearch(t, client, "mailing")
		client.Close()
		server.Close()
		if len(result.Evidence) != 1 || result.Evidence[0].Path != "guide.md" || indexed.Load() != tc.want {
			t.Fatalf("%+v: %d indexed, %+v", tc, indexed.Load(), result)
		}
	}
}

func TestSlowDocumentProviderKeepsLexicalEvidence(t *testing.T) {
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("disposable database required")
	}
	var embeds atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/api/embed" {
			embeds.Add(1)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(7 * time.Second):
			}
		}
		http.Error(w, "offline", 503)
	}))
	defer model.Close()
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{"guide.md": "# Dispatch\nDispatch orders\n"})
	env := map[string]string{"CODEWEFT_MODE": "rerank", "CODEWEFT_CLICKHOUSE_DSN": dsn, "CODEWEFT_EMBEDDINGS": "ollama", "CODEWEFT_OLLAMA_URL": model.URL}
	cfg, err := config.Load([]string{"--project", root}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	defer a.Purge(context.Background())
	server, client := connectTestServer(t, a.Agent, nil)
	defer server.Close()
	defer client.Close()
	started := time.Now()
	result := semanticSearch(t, client, "Dispatch")
	warnings := strings.Join(result.Warnings, " ")
	if time.Since(started) > 6*time.Second || embeds.Load() != 2 || len(result.Evidence) != 1 || result.Evidence[0].Path != "guide.md" || !strings.Contains(warnings, "embedding unavailable") || !strings.Contains(warnings, "document vector search unavailable") {
		t.Fatalf("after %v, %d embeddings: %+v", time.Since(started), embeds.Load(), result)
	}
}

func TestMCPIndependentRankingAndEmbeddings(t *testing.T) {
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("disposable database required")
	}
	var chats, embeds atomic.Int32
	rank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer rank" {
			t.Error("wrong chat connection")
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "private text") || strings.Contains(string(body), "func Confirm(") {
			t.Error("source leaked")
		}
		if chats.Add(1) > 1 {
			io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"c","type":"function","function":{"name":"submit_refs","arguments":"{\"refs\":[\"L9999\"]}"}}]}}]}`)
			return
		}
		io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"c","type":"function","function":{"name":"submit_refs","arguments":"{\"refs\":[\"L2\"]}"}}]}}],"usage":{"prompt_tokens":19,"completion_tokens":8}}`)
	}))
	defer rank.Close()
	embed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" || r.Header.Get("Authorization") != "Bearer embed" {
			t.Error("wrong embedding connection")
			http.Error(w, "invalid", 400)
			return
		}
		embeds.Add(1)
		vec := make([]float32, 1024)
		vec[0] = 1
		json.NewEncoder(w).Encode(map[string]any{"embeddings": [][]float32{vec}})
	}))
	defer embed.Close()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../testdata/benchmark/delivery")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "policy.md"), []byte("# Policy\nprivate text"), 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"CODEWEFT_MODE": "rerank", "CODEWEFT_CLICKHOUSE_DSN": dsn, "CODEWEFT_CHAT_PROVIDER": "openai", "CODEWEFT_CHAT_BASE_URL": rank.URL + "/v1", "CODEWEFT_CHAT_API_KEY": "rank", "CODEWEFT_EMBEDDINGS": "ollama", "CODEWEFT_OLLAMA_URL": embed.URL, "CODEWEFT_OLLAMA_TOKEN": "embed"}
	cfg, err := config.Load([]string{"--project", root}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	defer a.Purge(context.Background())
	server, client := connectTestServer(t, a.Agent, nil)
	defer server.Close()
	defer client.Close()
	var sync core.SyncResult
	callTool(t, client, "refresh_index", map[string]any{"mode": "full"}, &sync)
	if chats.Load() != 0 || embeds.Load() != 1 {
		t.Fatalf("refresh calls chat %d embed %d", chats.Load(), embeds.Load())
	}
	var empty core.ContextResult
	callTool(t, client, "search_context", map[string]any{"question": "delivery.Confirm", "paths": []string{"absent"}}, &empty)
	if len(empty.Evidence) != 0 || chats.Load() != 0 {
		t.Fatal("empty scope forwarded to chat")
	}
	for i := range 2 {
		var result core.ContextResult
		callTool(t, client, "search_context", map[string]any{"question": "Trace delivery.Confirm and Delivered", "intent": "change"}, &result)
		if result.Timing.ModelTurns != 1 || chats.Load() != int32(i+1) || len(result.Evidence) < 2 || len(result.Gaps) > 0 {
			t.Fatalf("result %+v chat %d", result, chats.Load())
		}
		if i == 0 && result.Timing.PromptTokens != 19 {
			t.Fatal("usage missing")
		}
		if i == 1 && !strings.Contains(strings.Join(result.Warnings, " "), "direct") {
			t.Fatal("invalid ranking did not fall back")
		}
	}
}
