package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestLocalAdaptive(t *testing.T) {
	for _, mode := range []string{"success", "timeout", "invalid", "offline"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				b, _ := io.ReadAll(r.Body)
				if strings.Contains(string(b), "SECRET") || !strings.Contains(string(b), "api") {
					t.Error("unsafe catalog")
				}
				switch mode {
				case "timeout":
					time.Sleep(80 * time.Millisecond)
				case "offline":
					w.WriteHeader(503)
				case "invalid":
					io.WriteString(w, "{}")
				default:
					io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"tool_calls":[{"id":"abc","type":"function","function":{"name":"submit_refs","arguments":"{\"refs\":[\"R2\"]}"}}]}}],"usage":{"prompt_tokens":5,"completion_tokens":3}}`)
				}
			}))
			defer srv.Close()
			opts := map[string]string{"CODEWEFT_CHAT_PROVIDER": "openai", "CODEWEFT_CHAT_BASE_URL": srv.URL}
			lookup := func(k string) (string, bool) { v, ok := opts[k]; return v, ok }
			if a, err := workspaceRanker(lookup); err != nil || a != nil {
				t.Fatal("implicitly enabled")
			}
			opts["CODEWEFT_WORKSPACE_ADAPTIVE"] = "true"
			a, err := workspaceRanker(lookup)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "timeout" {
				a.timeout = 30 * time.Millisecond
			}
			out := core.ContextResult{Freshness: core.Freshness{State: "ready"}, Evidence: []core.Evidence{{Symbol: "A", RepositoryID: "api", FileHash: "SECRET"}, {Symbol: "B", Quote: "SECRET"}}}
			req := core.SearchRequest{Intent: "change", Question: "A"}
			a.rank(t.Context(), req, &out, 256)
			if calls.Load() != 0 {
				t.Fatal("exact query")
			}
			req.Question = "complex task"
			a.rank(t.Context(), req, &out, 256)
			if mode == "success" {
				if out.Evidence[0].Symbol != "B" || out.Timing.PromptTokens != 5 {
					t.Fatal(out)
				}
			} else {
				a.rank(t.Context(), req, &out, 256)
				if out.Evidence[0].Symbol != "A" || len(out.Warnings) != 2 {
					t.Fatal(out)
				}
			}
			if calls.Load() != 1 {
				t.Fatal(calls.Load())
			}
			opts["CODEWEFT_CHAT_BASE_URL"] = "https://example.com"
			opts["CODEWEFT_CHAT_TRUSTED"] = "true"
			if _, err := workspaceRanker(lookup); err == nil {
				t.Fatal("remote provider accepted")
			}
		})
	}
}
