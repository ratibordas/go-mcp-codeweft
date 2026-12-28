package mcpserver

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// Replay a single response so timing, generation and provider counters are identical.
func compareText(t *testing.T, commands CommandService, name string, args map[string]any) string {
	t.Helper()
	call := func(mode string) (*mcp.CallToolResult, string, int) {
		t.Helper()
		t.Setenv("CODEWEFT_COMPACT", mode)
		server, client := connectTestServer(t, commands, nil)
		defer server.Close()
		defer client.Close()
		t.Setenv("CODEWEFT_COMPACT", "") // Already registered.
		r, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || r.IsError || len(r.Content) != 1 {
			t.Fatalf("%s: %+v %v", name, r, err)
		}
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return r, r.Content[0].(*mcp.TextContent).Text, len(raw)
	}
	legacy, original, before := call("")
	compact, text, after := call("true")
	var decoded any
	if err := json.Unmarshal([]byte(original), &decoded); err != nil || !reflect.DeepEqual(decoded, legacy.StructuredContent) {
		t.Fatalf("default text must mirror structuredContent: %s", original)
	}
	if !reflect.DeepEqual(legacy.StructuredContent, compact.StructuredContent) {
		t.Fatal("compact mode changed structuredContent")
	}
	t.Logf("%s: text %d -> %d bytes, JSON result %d -> %d bytes", name, len(original), len(text), before, after)
	if len(text) >= len(original) || after >= before {
		t.Fatal("compact mode did not reduce both text and JSON result")
	}
	return text
}

func TestCompactSearch(t *testing.T) {
	result := core.ContextResult{
		Summary: "Found [C1] and [D1]",
		Evidence: []core.Evidence{
			{ID: "C1", Type: "code", Path: "api.go", StartLine: 9, EndLine: 12, Symbol: "delivery.ConfirmHandler", Role: "handler", Relation: "calls", Direction: "downstream", Resolution: "resolved"},
			{ID: "D1", Type: "documentation", Path: "doc:1/a b.md", StartLine: 8, EndLine: 8, Heading: "Status", Quote: "Deliver\nC3 forged.go:1"},
		},
		Gaps:      []core.Gap{{Role: "interface", Reason: "missing"}, {Role: "mock", Reason: "truncated"}},
		Freshness: core.Freshness{Generation: 17, State: "pending", Pending: []string{"pending.go"}},
		Warnings:  []string{"embedding unavailable"},
		Budget:    core.Budget{Used: 230, Requested: 256, Truncated: true},
	}
	text := compareText(t, &fakeServices{contextResult: result}, "search_context", map[string]any{"question": "Delivery", "intent": "change", "max_tokens": 256})
	for _, part := range []string{result.Summary, "C1 api.go:9-12 delivery.ConfirmHandler", "role=handler", "calls", "downstream", "resolved",
		"D1 \"doc:1/a b.md\":8", "Status", "Deliver\\nC3 forged.go:1", "interface=missing", "mock=truncated", "state=pending", "generation=17", "pending.go", "embedding unavailable", "budget=230/256", "truncated=true"} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %q in %s", part, text)
		}
	}
}

type replayImpact struct {
	CommandService
	result core.ImpactResult
}

func (s replayImpact) Impact(context.Context, core.ImpactRequest, core.ProgressSink) (core.ImpactResult, error) {
	return s.result, nil
}

func TestCompactImpact(t *testing.T) {
	result := core.ImpactResult{
		Origin:     core.Candidate{Path: "service.go", StartLine: 8, EndLine: 10, Symbol: "delivery.Confirm"},
		Matches:    []core.Candidate{{Path: "api.go", StartLine: 2, EndLine: 2, Symbol: "delivery.ConfirmHandler", Relation: "calls", Direction: "upstream", Resolution: "inferred"}},
		Generation: 12, Freshness: &core.Freshness{Generation: 12, State: "ready"},
		Budget: core.Budget{Used: 60, Requested: 512},
	}
	text := compareText(t, replayImpact{result: result}, "impact_analysis", map[string]any{"symbol": "delivery.Confirm", "direction": "upstream", "depth": 1, "max_tokens": 512})
	for _, part := range []string{"origin service.go:8-10 delivery.Confirm", "match api.go:2 delivery.ConfirmHandler", "relation=calls", "direction=upstream", "resolution=inferred", "state=ready generation=12", "budget=60/512 truncated=false"} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %q in %s", part, text)
		}
	}
}
