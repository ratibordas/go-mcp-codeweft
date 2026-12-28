package spec_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/spec"
)

func TestManualFallbackAndPendingChecks(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"service.go", "pending.go", "secret.go"} {
		if err := os.WriteFile(filepath.Join(root, p), []byte("func Confirm() {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("service.go", filepath.Join(root, "linked.go")); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{ProjectRoot: root, Index: config.Index{ExcludePaths: []string{"secret.go"}}}
	r := core.ContextResult{
		Freshness: core.Freshness{Pending: []string{"pending.go"}},
		Gaps:      []core.Gap{{Role: "test", Reason: "missing"}},
		Budget:    core.Budget{Truncated: true},
	}
	for _, p := range []string{"service.go", "pending.go", "secret.go", "linked.go", "../service.go"} {
		r.Evidence = append(r.Evidence, core.Evidence{Type: "code", Role: "service", Symbol: "Confirm", Path: p, StartLine: 1, EndLine: 1})
	}
	const draft = "# Keep confirmation response unchanged\n"
	got, err := spec.Render(cfg, draft, r, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{draft, "Manual fallback", "Pending MCP", "service.go:1-1", "test", "missing", "truncated", "accepted requirements"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "MCP generation") || strings.Count(got, "Stale or unverified") != 4 {
		t.Errorf("wrong evidence attribution %s", got)
	}
	if _, err := spec.Render(cfg, draft+"<!-- codeweft:review -->\nHuman decision.", r, true); err == nil {
		t.Fatal("accepted ambiguous replacement")
	}
}
