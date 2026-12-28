package benchmark

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/goparser"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
)

func TestFrozenSuitesAgainstGoDeclarations(t *testing.T) {
	for _, fixture := range []string{"delivery", "parcel", "library"} {
		t.Run(fixture, func(t *testing.T) {
			root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "benchmark", fixture))
			if err != nil {
				t.Fatal(err)
			}
			suite, err := LoadSuite(root + ".json")
			if err != nil {
				t.Fatal(err)
			}
			started := time.Now()
			parsed, err := goparser.New().Parse(t.Context(), goparser.Request{Root: root, Patterns: []string{"./..."}, Generation: 1})
			if err != nil {
				t.Fatal(err)
			}
			manifest := map[string]core.FileState{}
			result := core.ContextResult{}
			for _, f := range parsed.Files {
				f.File.Hash = parsed.Consulted[f.File.Path]
				manifest[f.File.Path] = f.File
				for _, unit := range f.Units {
					if unit.Kind == "package" || unit.Kind == "file" {
						continue
					}
					result.Evidence = append(result.Evidence, core.Evidence{Type: "code", Symbol: unit.QualifiedName, Path: unit.Path, StartLine: unit.StartLine, EndLine: unit.EndLine})
				}
			}
			for _, q := range suite {
				if score := Evaluate(root, q, result, manifest); !score.Passed || len(q.ExpectedRoles) < 11 {
					t.Fatalf("score=%+v declarations=%+v", score, result.Evidence)
				}
			}
			t.Logf("local declaration check %v, %d locations", time.Since(started), len(result.Evidence))
		})
	}
}

func TestRunRejectsShortAnswersWithoutTheConsumer(t *testing.T) {
	root := t.TempDir()
	const source = "package example; func Send() {}\nfunc Receive() {}\n"
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	q := Query{Question: "What changes?", ExpectedPaths: []string{"a.go", "b.md"}, ExpectedSymbols: []string{"Send", "Receive"},
		ExpectedRoles: []Role{{Role: "producer", Path: "a.go", Symbol: "Send"}, {Role: "consumer", Path: "a.go", Symbol: "Receive"}}}
	first := core.Evidence{Type: "code", Path: "a.go", Symbol: "example.Send", StartLine: 1, EndLine: 1}
	s := &fakeServices{contextResult: core.ContextResult{Evidence: []core.Evidence{first}, Budget: core.Budget{Requested: 256, Used: 10}},
		manifest: map[string]core.FileState{"a.go": {Hash: fmt.Sprintf("%x", sha256.Sum256([]byte(source)))}}}
	run := func() Score {
		report, err := Run(t.Context(), root, Suite{q}, Services{Index: s, Retrieval: s, Commands: s})
		if err != nil || len(report.Scores) != 1 {
			t.Fatalf("report=%+v err=%v", report, err)
		}
		return report.Scores[0]
	}
	if got := run(); got.Passed || !slices.Equal(got.MissingRoles, []string{"consumer"}) || !slices.Equal(got.MissingPaths, []string{"b.md"}) || !slices.Equal(got.MissingSymbols, []string{"Receive"}) {
		t.Fatalf("short: %+v", got)
	}
	q.ExpectedPaths = q.ExpectedPaths[:1]
	second := core.Evidence{Type: "code", Path: "a.go", Symbol: "Receive", StartLine: 2, EndLine: 2}
	s.contextResult.Evidence = []core.Evidence{first, second}
	if got := run(); !got.Passed {
		t.Fatalf("complete: %+v", got)
	}
	second.StartLine, second.EndLine = 1, 1
	s.contextResult.Evidence = []core.Evidence{first, first, second}
	if got := run(); got.Passed || got.Duplicates != 1 || got.Stale != 1 {
		t.Fatalf("moved and repeated: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("func Send() { panic(1) }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s.contextResult.Evidence = []core.Evidence{first}
	if got := run(); got.Stale != 1 {
		t.Fatalf("changed hash: %+v", got)
	}
}

func TestRoleRequiresMatchingLocation(t *testing.T) {
	root := t.TempDir()
	const source = "package example; func Send() {}\n"
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]core.FileState{"a.go": {Hash: fmt.Sprintf("%x", sha256.Sum256([]byte(source)))}}
	q := Query{ExpectedRoles: []Role{{Role: "consumer", Path: "a.go"}}}
	for _, role := range []string{"", "producer", "consumer"} {
		result := core.ContextResult{Evidence: []core.Evidence{{Path: "a.go", Symbol: "Send", Role: role, StartLine: 1, EndLine: 1}}}
		if score := Evaluate(root, q, result, manifest); score.Passed != (role == "consumer") {
			t.Fatalf("role %q scored %+v", role, score)
		}
	}
}

func TestPercentile95UsesCeilingRank(t *testing.T) {
	values := []time.Duration{5, 1, 3, 2, 4, 8, 7, 6, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
	if got := percentile95(values); got != 19 {
		t.Fatalf("p95 = %s", got)
	}
}

func TestComparisonRequiresCompleteUsageAndVerifiedDelivery(t *testing.T) {
	base := Sample{Primary: &Usage{Input: 1000, Output: 100}, Worker: &Usage{}, Verified: true, Score: Score{Passed: true}, Evidence: []string{"a", "b"}}
	candidate := base
	candidate.Local = Usage{Input: 500, Output: 200}
	candidate.Primary = &Usage{Input: 700, Output: 50}
	candidate.Worker = nil
	candidate.ElapsedMS = 1
	pairs := []Pair{{Baseline: base, Candidate: candidate}}
	report := Compare(pairs)
	if report.MedianSavingsPercent != nil || report.Candidate.HostedTokens != nil || report.Candidate.Local.Input != 500 {
		t.Fatalf("unknown worker: %+v", report)
	}
	candidate.Worker = &Usage{Input: 90, Output: 10}
	pairs[0].Candidate = candidate
	candidate.ElapsedMS = 7
	candidate.Evidence = []string{"a", "c"}
	candidate.Primary = &Usage{Input: 500, Output: 50}
	pairs = append(pairs, Pair{Baseline: base, Candidate: candidate})
	report = Compare(pairs)
	if report.MedianSavingsPercent == nil || *report.MedianSavingsPercent != 40 || report.Candidate.Samples != 2 || report.Candidate.MedianMS != 4 || report.Candidate.P95MS != 7 || report.Candidate.DistinctEvidenceSets != 2 || report.Candidate.HostedTokens == nil || *report.Candidate.HostedTokens != 1500 {
		t.Fatalf("paired: %+v", report)
	}
	pairs[0].Candidate.Score.Passed = false
	if got := Compare(pairs); got.MedianSavingsPercent != nil || got.Candidate.Failures != 1 {
		t.Fatalf("incomplete: %+v", got)
	}
}

func TestComparisonRejectsContradictoryQuality(t *testing.T) {
	base := Sample{Primary: &Usage{Input: 100}, Worker: &Usage{}, Verified: true, Score: Score{Passed: true}, Evidence: []string{"a"}}
	short := base
	short.Primary = &Usage{Input: 10}
	short.Score.MissingRoles = []string{"consumer"}
	result := Compare([]Pair{{Baseline: base, Candidate: short}})
	if result.MedianSavingsPercent != nil || result.Candidate.Failures != 1 {
		t.Fatalf("incomplete report %+v", result)
	}
}

func TestRunCountsEvidenceThatDoesNotMatchCurrentFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "api.md"), []byte("current\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	services := &fakeServices{contextResult: core.ContextResult{
		Evidence: []core.Evidence{{Type: "documentation", Path: "api.md", StartLine: 1, EndLine: 1, Quote: "old"}},
		Budget:   core.Budget{Requested: 3500, Used: 100},
	}}
	report, err := Run(context.Background(), root, Suite{{Question: "Where?"}}, Services{Index: services, Retrieval: services, Commands: services})
	if err != nil {
		t.Fatal(err)
	}
	if report.StaleEvidence != 1 {
		t.Fatalf("stale evidence = %d", report.StaleEvidence)
	}
}

func TestRunMeasuresFullIndexThirtyWarmRetrievalsAndGeneration(t *testing.T) {
	services := &fakeServices{}
	report, err := Run(context.Background(), "/project", Suite{{Question: "Where?", MaxTokens: 3500}}, Services{Index: services, Retrieval: services, Commands: services})
	if err != nil {
		t.Fatal(err)
	}
	if services.syncMode != indexer.Full || services.retrievalCalls != 30 || services.contextCalls != 1 {
		t.Fatalf("sync=%q retrieval=%d context=%d", services.syncMode, services.retrievalCalls, services.contextCalls)
	}
	if report.Project != "/project" || report.Files != 2 || len(report.GenerationMS) != 1 || report.BudgetViolations != 0 {
		t.Fatalf("report = %+v", report)
	}
}

type fakeServices struct {
	manifest                     map[string]core.FileState
	syncMode                     indexer.Mode
	retrievalCalls, contextCalls int
	contextResult                core.ContextResult
}

func (f *fakeServices) Sync(_ context.Context, mode indexer.Mode, _ core.ProgressSink) (core.SyncResult, error) {
	f.syncMode = mode
	return core.SyncResult{Generation: 2, Changed: 2}, nil
}
func (*fakeServices) Status() core.IndexStatus {
	return core.IndexStatus{Progress: core.Progress{FilesPerSecond: 10}}
}
func (f *fakeServices) Manifest() map[string]core.FileState {
	if f.manifest != nil {
		return f.manifest
	}
	return map[string]core.FileState{"a.go": {Path: "a.go"}, "b.md": {Path: "b.md"}}
}
func (f *fakeServices) Retrieve(context.Context, core.SearchRequest, core.ProgressSink) (core.RetrievalResult, error) {
	f.retrievalCalls++
	return core.RetrievalResult{}, nil
}
func (f *fakeServices) SearchContext(context.Context, core.SearchRequest, core.ProgressSink) (core.ContextResult, error) {
	f.contextCalls++
	if f.contextResult.Budget.Requested != 0 {
		return f.contextResult, nil
	}
	return core.ContextResult{Timing: core.Timing{Generation: 2 * time.Millisecond}, Budget: core.Budget{Requested: 3500, Used: 100}}, nil
}
