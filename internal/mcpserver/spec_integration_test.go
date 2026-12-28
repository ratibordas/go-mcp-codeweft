//go:build integration

package mcpserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/spec"
)

func TestProposalFromMCP(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../testdata/benchmark/delivery")); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(root, os.DirFS("../../testdata/spec/contracts")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEWEFT_COMPACT", "true")
	c := directStoreClient(t, root)
	var result core.ContextResult
	args := map[string]any{"intent": "change", "question": "Delivery confirmation ConfirmHandler Delivered Markdown docs"}
	callTool(t, c, "search_context", args, &result)
	if len(result.Evidence) == 0 || result.Evidence[0].FileHash != "" {
		t.Fatal("ordinary change search should stay compact")
	}
	args["include_hashes"] = true
	callTool(t, c, "search_context", args, &result)
	text := compareText(t, &fakeServices{contextResult: result}, "search_context", args)
	if result.ProjectID == "" || strings.Contains(text, result.ProjectID) || len(result.Evidence) == 0 {
		t.Fatal("expected project identity in structured evidence only")
	}
	for _, e := range result.Evidence {
		if e.FileHash == "" || strings.Contains(text, e.FileHash) {
			t.Fatalf("expected file hash in structured evidence only for %s", e.Path)
		}
	}
	cfg := config.Config{ProjectRoot: root, Index: config.Index{IncludeTests: true}}
	raw, err := os.ReadFile("../../testdata/spec/proposal.md")
	if err != nil {
		t.Fatal(err)
	}
	draft := string(raw)
	got, err := spec.Render(cfg, draft, result, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := spec.Render(config.Config{ProjectRoot: t.TempDir()}, draft, result, false); err == nil {
		t.Fatal("accepted another checkout's generation")
	}
	for _, want := range []string{draft, "MCP generation 1", "delivery.ConfirmHandler", "service.go:11-15", "delivery.TestConfirm", "Accepted requirement", "SHALL return delivered", "Pending change", "SHALL return JSON", "Conflict", "Delivery confirmation"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	edited := strings.Replace(got, "one event", "one idempotent event", 1) + "\n## Release gate\nWait for approval.\n"
	source := filepath.Join(root, "service.go")
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte(strings.Replace(string(data), "State: Delivered", "State: \"held\"", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	stale, err := spec.Render(cfg, edited, result, false)
	if err != nil || !strings.Contains(stale, "Stale") || !strings.Contains(stale, "delivery.Confirm") {
		t.Fatalf("stale result %s %v", stale, err)
	}
	if err := os.Rename(source, filepath.Join(root, "moved.go")); err != nil {
		t.Fatal(err)
	}
	callTool(t, c, "search_context", args, &result)
	refreshed, err := spec.Render(cfg, stale, result, false)
	if err != nil || !strings.Contains(refreshed, "moved.go:11-15") || strings.Contains(refreshed, "service.go:") || !strings.Contains(refreshed, "one idempotent event") || !strings.Contains(refreshed, "Wait for approval.") || strings.Count(refreshed, "## Evidence review") != 1 {
		t.Fatalf("refreshed result %s %v", refreshed, err)
	}
}
