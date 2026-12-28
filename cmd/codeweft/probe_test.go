package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProbeRetriesOnlySyntheticRejectedReasoning(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		switch calls.Add(1) {
		case 1:
			if !strings.Contains(string(data), `"reasoning_effort":"low"`) {
				t.Error("missing reasoning probe")
			}
			http.Error(w, `{"error":{"message":"unsupported reasoning_effort"}}`, 400)
		case 2:
			if strings.Contains(string(data), "reasoning_effort") {
				t.Error("still requested reasoning")
			}
			io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"c","type":"function","function":{"name":"submit_refs","arguments":"{\"refs\":[\"L2\",\"L1\"]}"}}]}}],"usage":{"prompt_tokens":25,"completion_tokens":7}}`)
		case 3:
			if strings.Contains(string(data), "reasoning_effort") || !strings.Contains(string(data), "json_schema") {
				t.Error("wrong structured probe")
			}
			io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{\"refs\":[\"L2\",\"L1\"]}"}}],"usage":{"prompt_tokens":33,"completion_tokens":8}}`)
		default:
			t.Error("unexpected provider retry")
		}
	}))
	defer srv.Close()
	t.Setenv("CODEWEFT_CHAT_PROVIDER", "openai")
	t.Setenv("CODEWEFT_CHAT_BASE_URL", srv.URL)
	t.Setenv("CODEWEFT_CHAT_REASONING", "")
	if err := run(context.Background(), []string{"probe-chat"}); err != nil || calls.Load() != 3 {
		t.Fatalf("synthetic negotiation failed %v after %d calls", err, calls.Load())
	}
}
