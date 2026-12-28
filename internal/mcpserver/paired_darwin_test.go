//go:build integration

package mcpserver

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/benchmark"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/goparser"
	"github.com/ratibordas/go-mcp-codeweft/internal/project"
	"github.com/ratibordas/go-mcp-codeweft/internal/spec"
)

func TestPairedSpecs(t *testing.T) {
	if os.Getenv("CODEWEFT_TEST_APPLE_EMBEDDINGS") != "1" || os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN") == "" {
		t.Skip("requires local Apple encoder and disposable ClickHouse")
	}
	encoder := appleEncoder(t)
	for _, fixture := range []struct{ name, route, state string }{
		{"delivery", "/deliveries/42/confirm", "delivered"},
		{"parcel", "/parcels/42/accept", "arrived"},
		{"library", "/loans/42/renew", "renewed"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			dir := filepath.Join("../../testdata/benchmark", fixture.name)
			suite, err := benchmark.LoadSuite(dir + ".json")
			if err != nil {
				t.Fatal(err)
			}
			q := suite[0]
			draft := fmt.Sprintf("# Audit successful requests\n\n## Scenario\nWhen POST %s succeeds, keep returning %s and record one event.\n", fixture.route, fixture.state)
			roots := []string{t.TempDir(), t.TempDir(), t.TempDir()}
			for _, root := range roots {
				if err := os.CopyFS(root, os.DirFS(dir)); err != nil {
					t.Fatal(err)
				}
			}
			files, err := project.DiscoverWithIndex(t.Context(), roots[0], config.Index{IncludeTests: true})
			if err != nil {
				t.Fatal(err)
			}
			manifest := map[string]core.FileState{}
			for _, f := range files {
				manifest[f.Path] = core.FileState{Hash: f.Hash}
			}
			clients := []*mcp.ClientSession{nil, semanticClient(t, roots[1], encoder.URL, "", ""), semanticClient(t, roots[2], encoder.URL, "apple-en-r1", "512")}
			var pairs [3][]benchmark.Pair
			for n := 0; n <= 30; n++ {
				var runs [3]benchmark.Sample
				for offset := range 3 {
					mode := (offset + n) % 3
					root := roots[mode]
					start := time.Now()
					var result core.ContextResult
					if mode == 0 {
						result = localDeclarations(t, root)
					} else {
						callTool(t, clients[mode], "search_context", map[string]any{"intent": "change", "question": q.Question, "max_tokens": q.MaxTokens, "include_hashes": true}, &result)
					}
					cfg := config.Config{ProjectRoot: root, Index: config.Index{IncludeTests: true}}
					output, err := spec.Render(cfg, draft, result, mode == 0)
					if err != nil {
						t.Fatal(err)
					}
					s := benchmark.Sample{ElapsedMS: float64(time.Since(start)) / float64(time.Millisecond), Worker: &benchmark.Usage{}}
					s.Score = benchmark.Evaluate(root, q, result, manifest)
					s.Verified = strings.HasPrefix(output, draft) && !strings.Contains(output, "Stale") && len(result.Gaps) == 0
					// Copies have no .git directory. Filesystem discovery is expected.
					for _, warning := range result.Warnings {
						if !strings.HasPrefix(warning, "git discovery unavailable:") && !strings.HasPrefix(warning, "git head unavailable:") {
							s.Verified = false
						}
					}
					for _, role := range q.ExpectedRoles {
						s.Verified = s.Verified && strings.Contains(output, "`"+role.Symbol+"`")
					}
					for _, e := range result.Evidence {
						s.Evidence = append(s.Evidence, fmt.Sprintf("%s:%d-%d:%s", e.Path, e.StartLine, e.EndLine, e.Symbol))
					}
					if n == 0 {
						payload, _ := json.Marshal(result)
						t.Logf("mode %d cold %.1f ms, result %d B, spec %d B", mode, s.ElapsedMS, len(payload), len(output))
					}
					if !s.Verified || !s.Score.Passed {
						t.Errorf("mode %d run %d %+v warnings %v", mode, n, s.Score, result.Warnings)
					}
					runs[mode] = s
				}
				if n > 0 {
					for _, mode := range []int{1, 2} {
						pairs[mode] = append(pairs[mode], benchmark.Pair{Baseline: runs[0], Candidate: runs[mode]})
					}
				}
			}
			for _, mode := range []int{1, 2} {
				t.Logf("mode %d warm %+v", mode, benchmark.Compare(pairs[mode]))
			}
		})
	}
}

// Inspect all declarations in the single affected package without an index.
func localDeclarations(t *testing.T, root string) core.ContextResult {
	parsed, err := goparser.New().Parse(t.Context(), goparser.Request{Root: root, Patterns: []string{"."}, Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	var r core.ContextResult
	for _, f := range parsed.Files {
		for _, u := range f.Units {
			if u.Kind == "package" || u.Kind == "file" {
				continue
			}
			r.Evidence = append(r.Evidence, core.Evidence{Type: "code", Path: u.Path, Symbol: u.QualifiedName, StartLine: u.StartLine, EndLine: u.EndLine})
		}
	}
	return r
}
