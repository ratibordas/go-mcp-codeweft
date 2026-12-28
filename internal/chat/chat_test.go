package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/chat"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/ollama"
)

func TestOllamaChatPreservesToolAndUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Options struct {
				Predict int `json:"num_predict"`
			} `json:"options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Options.Predict != 1024 {
			t.Errorf("chat options %+v, err %v", body, err)
		}
		io.WriteString(w, `{"message":{"role":"assistant","tool_calls":[{"function":{"name":"submit_refs","arguments":{"refs":["L2"]}}}]},"done_reason":"stop","prompt_eval_count":41,"eval_count":9}`)
	}))
	defer srv.Close()
	var client chat.Client = ollama.New(config.Ollama{BaseURL: srv.URL, MaxOutputTokens: 8192}, nil)
	reply, err := client.Chat(context.Background(), chat.Request{Messages: []chat.Message{{Role: "user", Content: "rank"}}, MaxOutputTokens: 1024})
	if err != nil || reply.PromptTokens != 41 || reply.OutputTokens != 9 || reply.FinishReason != "stop" || len(reply.Message.ToolCalls) != 1 || string(reply.Message.ToolCalls[0].Function.Arguments) != `{"refs":["L2"]}` {
		t.Fatalf("reply %+v err %v", reply, err)
	}
}

func TestCompatibleProviderReplaysToolResultByIDAndFinishesWithSchema(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("invalid endpoint or authorization")
		}
		var b struct {
			Model    string
			Max      int    `json:"max_tokens"`
			Effort   string `json:"reasoning_effort"`
			Choice   string `json:"tool_choice"`
			Tools    []chat.Tool
			Messages []chat.Message
			Format   struct {
				Type   string
				Schema struct{ Strict bool } `json:"json_schema"`
			} `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.Model != "qwen4-35b-a3b" || b.Max != 1024 || b.Effort != "low" {
			t.Errorf("request %+v, err %v", b, err)
		}
		if len(b.Tools) > 0 {
			if b.Choice != "required" {
				t.Error("tool call must be required")
			}
			io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"abc","type":"function","function":{"name":"submit_refs","arguments":"{\"refs\":[\"L1\"]}"}}]}}],"usage":{"prompt_tokens":193,"completion_tokens":194}}`)
			return
		}
		if b.Format.Type != "json_schema" || !b.Format.Schema.Strict || len(b.Messages) != 3 || b.Messages[2].ToolCallID != "abc" || b.Messages[2].ToolName != "" || len(b.Messages[1].ToolCalls) != 1 || string(b.Messages[1].ToolCalls[0].Function.Arguments) != `"{\"refs\":[\"L1\"]}"` {
			t.Errorf("schema turn %+v", b)
		}
		io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{\"refs\":[\"L1\"]}"}}],"usage":{"prompt_tokens":37,"completion_tokens":76}}`)
	}))
	defer srv.Close()
	client := chat.OpenAI{BaseURL: srv.URL + "/v1/", APIKey: "test", Model: "qwen4-35b-a3b", LowReasoning: true}
	req := chat.Request{Messages: []chat.Message{{Role: "user", Content: "rank"}}, MaxOutputTokens: 1024, Tools: []chat.Tool{{Type: "function", Function: chat.Function{Name: "submit_refs", Parameters: json.RawMessage(`{"type":"object"}`)}}}}
	reply, err := client.Chat(context.Background(), req)
	if err != nil || reply.PromptTokens != 193 || reply.OutputTokens != 194 || reply.FinishReason != "tool_calls" || len(reply.Message.ToolCalls) != 1 || string(reply.Message.ToolCalls[0].Function.Arguments) != `{"refs":["L1"]}` {
		t.Fatalf("reply %+v err %v", reply, err)
	}
	req.Messages = append(req.Messages, reply.Message, reply.Message.ToolCalls[0].Result("ok"))
	req.Format = req.Tools[0].Function.Parameters
	req.Tools = nil
	final, err := client.Chat(context.Background(), req)
	if err != nil || final.Message.Content != `{"refs":["L1"]}` || final.OutputTokens != 76 || final.FinishReason != "stop" {
		t.Fatalf("reply %+v err %v", final, err)
	}
}

func TestProviderCannotRedirectEvidence(t *testing.T) {
	var leaks atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaks.Add(1) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	for _, provider := range []chat.Client{chat.OpenAI{BaseURL: srv.URL}, ollama.New(config.Ollama{BaseURL: srv.URL}, nil)} {
		if _, err := provider.Chat(context.Background(), chat.Request{Messages: []chat.Message{{Role: "user", Content: "synthetic"}}}); err == nil || leaks.Load() != 0 {
			t.Errorf("provider %T leaked to redirect %d times", provider, leaks.Load())
		}
	}
}

func TestCompatibleProviderPropagatesDeadline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(80 * time.Millisecond) }))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err := (chat.OpenAI{BaseURL: srv.URL}).Chat(ctx, chat.Request{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline lost: %v", err)
	}
}
