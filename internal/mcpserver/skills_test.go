package mcpserver

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// Replay the search and spec skill steps using only the public delivery fixture.
// The transport and typed tools are real. The command response is a recorded
// synthetic location, so this cannot establish model recall.
func TestProjectSkillsEvidence(t *testing.T) {
	ctx := t.Context()
	services := &fakeServices{contextResult: core.ContextResult{
		Freshness: core.Freshness{Generation: 1, State: "ready"},
		Evidence:  []core.Evidence{{ID: "C1", Type: "code", Path: "service.go", Symbol: "delivery.Confirm", StartLine: 11, EndLine: 15}},
	}}
	server, client := connectTestServer(t, services, nil)
	defer server.Close()
	defer client.Close()
	search := &mcp.CallToolParams{Name: "search_context", Arguments: map[string]any{"question": "Trace delivery.Confirm and Markdown docs for a status change", "max_tokens": 1200}}
	reply, err := client.CallTool(ctx, search)
	if err != nil || reply.IsError {
		t.Fatalf("search %v %v", reply, err)
	}
	data, err := json.Marshal(reply.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var result core.ContextResult
	if err = json.Unmarshal(data, &result); err != nil || result.Freshness.Generation != 1 || len(result.Evidence) != 1 {
		t.Fatalf("result %s %v", data, err)
	}
	e := result.Evidence[0]
	impact, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "impact_analysis", Arguments: map[string]any{"symbol": e.Symbol, "direction": "both", "depth": 1}})
	if err != nil || impact.IsError {
		t.Fatalf("impact %v %v", impact, err)
	}
	if err = client.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = client.CallTool(ctx, search); err == nil {
		t.Fatal("disconnected MCP still served a request")
	}
	source, err := os.ReadFile("../../testdata/benchmark/delivery/service.go")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(source), "\n")
	if e.Path != "service.go" || !strings.Contains(strings.Join(lines[e.StartLine-1:e.EndLine], "\n"), "State: Delivered") {
		t.Fatal("manual evidence disagrees with citation")
	}
	review, err := os.ReadFile("../../testdata/benchmark/skill-review.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"MCP generation 1", "Manual fallback", "Pending MCP", "Human decision", "Keep the response body unchanged", "delivery.Confirm", "service.go:11–15"} {
		if !strings.Contains(string(review), expected) {
			t.Errorf("review lost %q", expected)
		}
	}
}
