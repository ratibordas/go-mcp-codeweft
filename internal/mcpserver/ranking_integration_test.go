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

	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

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
