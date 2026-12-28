package spec_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/benchmark"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/spec"
)

func TestSyntheticAndFocusedCitations(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{ProjectRoot: root, Index: config.Index{IncludeTests: true}}
	id, err := app.ProjectID(root)
	if err != nil {
		t.Fatal(err)
	}
	manifest := map[string]core.FileState{}
	for path, body := range map[string]string{
		"app/api/orders/route.ts":   "export function GET() { return 'POST' }\nexport function POST() {}\n",
		"app/api/[id]/route.ts":     "export { read as GET } from './routes'\n",
		"src/app/(public)/page.tsx": "export default function Page() {}\n",
		"methods.go":                "package api\ntype Store[T any] struct{}\nfunc (s *Store[T]) Save() {}\nfunc Wire() { Register() }\n",
		"api.go":                    "package api\nfunc Register() {\n  orders.GET(\"/orders\", orders.List)\n}\nfunc Other() {\n  invoices.GET(\"/invoices\", invoices.List)\n}\n",
		"app_test.go":               "package api\nfunc newFixture() {\n  orders.NewService()\n}\n",
	} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		manifest[path] = core.FileState{Hash: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}
	}
	for _, tc := range []struct {
		path, symbol string
		line         uint32
		valid        bool
	}{
		{"app/api/orders/route.ts", "GET /api/orders", 1, true},
		{"app/api/orders/route.ts", "POST /api/orders", 1, false},
		{"app/api/orders/route.ts", "GET /api/invoices", 1, false},
		{"app/api/[id]/route.ts", "GET /api/[id]", 1, true},
		{"src/app/(public)/page.tsx", "GET /", 1, true},
		{"methods.go", "api.Store.Save", 3, true},
		{"methods.go", "api.OtherStore.Save", 3, false},
		{"methods.go", "other.Store.Save", 3, false},
		{"methods.go", "api.Register", 4, false},
		{"api.go", "api.Register", 3, true},
		{"api.go", "api.Register", 6, false},
		{"app_test.go", "api.newFixture", 3, true},
		{"app_test.go", "api.newFixture", 5, false},
	} {
		e := core.Evidence{Type: "code", Path: tc.path, Symbol: tc.symbol, StartLine: tc.line, EndLine: tc.line, FileHash: manifest[tc.path].Hash}
		result := core.ContextResult{ProjectID: id, Freshness: core.Freshness{Generation: 1}, Evidence: []core.Evidence{e}}
		for _, valid := range []bool{tc.valid, false} {
			got, err := spec.Render(cfg, "# Draft", result, false)
			score := benchmark.Evaluate(root, benchmark.Query{}, result, manifest)
			if err != nil || strings.Contains(got, "Stale or unverified") == valid || score.Passed != valid {
				t.Errorf("%+v want valid=%t, score=%+v review=%s err=%v", e, valid, score, got, err)
			}
			result.Evidence[0].FileHash = "stale"
		}
	}
}

func TestManualFallbackAndPendingChecks(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"service.go", "pending.go", "secret.go"} {
		if err := os.WriteFile(filepath.Join(root, p), []byte("package api; func Confirm() {}\n"), 0600); err != nil {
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
