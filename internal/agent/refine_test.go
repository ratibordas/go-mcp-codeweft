package agent_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/chat"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestOneBoundedChatReordersOnlyServerReferences(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "private") || !strings.Contains(string(b), "second.go") || !strings.Contains(string(b), `"max_tokens":1024`) || len(b) > 16000 {
			t.Errorf("unexpected candidate payload (%d bytes)", len(b))
		}
		io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"abc","type":"function","function":{"name":"submit_refs","arguments":"{\"refs\":[\"L2\"]}"}}]}}],"usage":{"prompt_tokens":15,"completion_tokens":9}}`)
	}))
	defer srv.Close()
	model := agent.NewRefiner(chat.OpenAI{BaseURL: srv.URL, Model: "fixture"})
	candidates := []core.Candidate{{Ref: "L1", Path: "first.go", Content: "private source"}, {Ref: "L2", Path: "second.go", FileHash: "private hash"}, {Ref: "L3", Path: strings.Repeat("x", 48001)}}
	ranked, timing, err := model.Refine(context.Background(), "rank", slices.Clone(candidates))
	if err != nil || calls.Load() != 1 || timing.ModelTurns != 1 || timing.PromptTokens != 15 || timing.OutputTokens != 9 || !slices.Equal(ranked, []core.Candidate{candidates[1], candidates[0], candidates[2]}) {
		t.Fatalf("ranked count %d timing %+v err %v", len(ranked), timing, err)
	}
}

func TestInvalidOrIncompleteRankingRetainsOriginalEvidence(t *testing.T) {
	for name, body := range map[string]string{
		"unknown":    `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"abc","type":"function","function":{"name":"submit_refs","arguments":"{\"refs\":[\"L2\",\"L9\"]}"}}]}}]}`,
		"truncated":  `{"choices":[{"finish_reason":"length","message":{"role":"assistant","tool_calls":[{"id":"abc","type":"function","function":{"name":"submit_refs","arguments":"{\"refs\":[\"L2\"]}"}}]}}]}`,
		"extra path": `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"abc","type":"function","function":{"name":"submit_refs","arguments":"{\"refs\":[\"L2\"],\"path\":\"outside.go\"}"}}]}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, body) }))
			defer srv.Close()
			model := agent.NewRefiner(chat.OpenAI{BaseURL: srv.URL, Model: "fixture"})
			candidates := []core.Candidate{{Ref: "L1", Path: "first.go"}, {Ref: "L2", Path: "second.go"}}
			ranked, timing, err := model.Refine(context.Background(), "rank", slices.Clone(candidates))
			if err == nil || calls.Load() != 1 || timing.ModelTurns != 1 || !slices.Equal(ranked, candidates) {
				t.Fatalf("ranked %+v timing %+v err %v", ranked, timing, err)
			}
		})
	}
}
