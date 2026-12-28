package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/chat"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
)

func TestOptionalRoleLossIsExplained(t *testing.T) {
	for _, role := range []string{"caller", "test_setup"} {
		got := budgetChange(core.ContextResult{Evidence: []core.Evidence{{Role: role, Path: strings.Repeat("x", 1100)}}}, 256, nil)
		found := false
		for _, g := range got.Gaps {
			if g.Role == role && g.Reason == "truncated" {
				found = true
			}
		}
		if !found || got.Budget.Used > 256 {
			t.Fatalf("%+v", got)
		}
	}
}

func TestPublicationChecksGenerationAndMountedRouteFiles(t *testing.T) {
	root := t.TempDir()
	index := &fakeIndex{generation: 5, manifest: map[string]core.FileState{}}
	for path, source := range map[string]string{"main.py": "app.include_router(router)", "routes.py": "@router.get('/old')"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		index.manifest[path] = fileState(path, ".py", []byte(source))
	}
	index.graph = graph.New([]core.CodeUnit{{ID: "child", Path: "routes.py", FileHash: index.manifest["routes.py"].Hash}}, []core.CodeEdge{{SourceID: "url", TargetID: "child", Relation: "route_source"}})
	s := New(Config{Root: root, Index: index})
	raw := core.RetrievalResult{Generation: 5, Candidates: []core.Candidate{{ID: "url", Path: "main.py", Language: "python", Type: "route", Symbol: "GET /old", FileHash: index.manifest["main.py"].Hash, StartLine: 1, EndLine: 1}}}
	verify := func() (core.ContextResult, error) {
		return s.VerifySearch(t.Context(), core.SearchRequest{}, raw, 1024)
	}
	if got, err := verify(); err != nil || len(got.Evidence) != 1 {
		t.Fatalf("fresh: %+v %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(root, "routes.py"), []byte("@router.get('/new')"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := verify(); err != nil || len(got.Evidence) != 0 || got.Freshness.State != "pending" {
		t.Fatalf("stale: %+v %v", got, err)
	}
	index.generation++
	if _, err := verify(); err == nil {
		t.Fatal("accepted superseded generation")
	}
}

func TestCommandsRunThroughModelAndReturnTypedResults(t *testing.T) {
	t.Run("search_context", func(t *testing.T) {
		root := t.TempDir()
		data := []byte("func Run() {\n}\n")
		if err := os.WriteFile(filepath.Join(root, "a.go"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		candidate := core.Candidate{FileHash: fileState("a.go", ".go", data).Hash, Type: "function", Language: "go", Extension: ".go", Path: "a.go", Symbol: "p.Run", StartLine: 1, EndLine: 2, Content: "func Run() {\n}"}
		index := &fakeIndex{generation: 5, manifest: map[string]core.FileState{"a.go": fileState("a.go", ".go", data)}}
		chat := scriptedChat(
			call("search_code", `{"query":"Run"}`),
			call("submit_result", `{"locations":[{"ref":"L1"}]}`),
		)
		service := New(Config{ProjectID: "p", Root: root, Chat: chat, Index: index, Store: &fakeStore{code: []core.Candidate{candidate}}})
		result, err := service.SearchContext(context.Background(), core.SearchRequest{Question: "Where is Run?"}, nil)
		if err != nil || len(result.Evidence) != 1 || result.Evidence[0].Path != "a.go" || result.Evidence[0].Quote != "" {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		if result.Timing.ModelTurns != 2 {
			t.Fatalf("model turns = %d, want 2", result.Timing.ModelTurns)
		}
		chat.assertUsed(t, "search_context")
		if hasTool(chat.requests[0].Tools, "search_docs") {
			t.Fatal("code-only request exposed search_docs")
		}
	})

	t.Run("impact_analysis", func(t *testing.T) {
		root := t.TempDir()
		a := []byte("func A() {\n}\n")
		b := []byte("package p\n\nfunc B() {\n}\n")
		if err := os.WriteFile(filepath.Join(root, "a.go"), a, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "b.go"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		units := []core.CodeUnit{
			{FileHash: fileState("a.go", ".go", a).Hash, ID: "a", Name: "A", QualifiedName: "p.A", Kind: "function", Path: "a.go", StartLine: 1, EndLine: 2},
			{FileHash: fileState("b.go", ".go", b).Hash, ID: "b", Name: "B", QualifiedName: "p.B", Kind: "function", Path: "b.go", StartLine: 3, EndLine: 4},
		}
		index := &fakeIndex{
			generation: 5,
			graph:      graph.New(units, []core.CodeEdge{{SourceID: "a", TargetID: "b", Relation: "calls"}}),
			manifest: map[string]core.FileState{
				"a.go": fileState("a.go", ".go", a),
				"b.go": fileState("b.go", ".go", b),
			},
		}
		chat := scriptedChat(
			call("graph_neighbors", `{"origin":"p.A","direction":"downstream","depth":1}`),
			call("submit_result", `{"origin_ref":"L1","match_refs":["L2"]}`),
		)
		service := New(Config{ProjectID: "p", Root: root, Chat: chat, Index: index, Store: &fakeStore{}})
		result, err := service.Impact(context.Background(), core.ImpactRequest{Symbol: "p.A", Direction: "downstream", Depth: 1}, nil)
		if err != nil || result.Origin.Symbol != "p.A" || len(result.Matches) != 1 || result.Matches[0].Symbol != "p.B" {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		chat.assertUsed(t, "impact_analysis")
	})

	t.Run("refresh_index", func(t *testing.T) {
		index := &fakeIndex{generation: 5}
		chat := scriptedChat(call("project_refresh", `{"mode":"delta"}`), call("submit_result", `{}`))
		service := New(Config{Chat: chat, Index: index, Store: &fakeStore{}})
		result, err := service.Refresh(context.Background(), indexer.Delta, nil)
		if err != nil || result.Generation != 6 {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		chat.assertUsed(t, "refresh_index")
	})

	t.Run("index_status", func(t *testing.T) {
		index := &fakeIndex{generation: 5}
		chat := scriptedChat(call("project_index_status", `{}`), call("submit_result", `{}`))
		service := New(Config{Chat: chat, Index: index, Store: &fakeStore{}})
		result, err := service.Status(context.Background(), nil)
		if err != nil || result.ActiveGeneration != 5 || result.State != "ready" {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		chat.assertUsed(t, "index_status")
	})
}

func TestDocumentationRequested(t *testing.T) {
	if documentationRequested(core.SearchRequest{Question: "find endpoint"}) {
		t.Fatal("code request classified as documentation")
	}
	if !documentationRequested(core.SearchRequest{Question: "find this in Obsidian documentation"}) {
		t.Fatal("documentation request was not detected")
	}
	if !documentationRequested(core.SearchRequest{Question: "find API", Paths: []string{"notes/api.md"}}) {
		t.Fatal("Markdown path was not detected")
	}
}

func TestStrictChangeSetRequested(t *testing.T) {
	question := "Find the complete change set for an endpoint, including tests, generated mocks, and dependency wiring."
	if !strictChangeSetRequested(question) {
		t.Fatal("explicit complete change set was not detected")
	}
	if strictChangeSetRequested("Where is this endpoint?") {
		t.Fatal("ordinary search was classified as a strict change set")
	}

}

func TestCompactConversationDropsOnlyConsumedSource(t *testing.T) {
	observation := func(path, content string) string {
		encoded, _ := json.Marshal(searchObservation{Results: []core.Candidate{{Path: path, StartLine: 1, EndLine: 1, Content: content}}})
		return string(encoded)
	}
	messages := []chat.Message{
		{Role: "system"},
		{Role: "assistant"},
		chat.Message{Role: "tool", ToolName: "search_code", Content: observation("old.go", "old source")},
		{Role: "user"},
		{Role: "assistant"},
		chat.Message{Role: "tool", ToolName: "search_code", Content: observation("new.go", "new source")},
	}

	compacted := compactConversation(messages, 1<<20)
	var oldResult, newResult searchObservation
	if err := json.Unmarshal([]byte(compacted[2].Content), &oldResult); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(compacted[5].Content), &newResult); err != nil {
		t.Fatal(err)
	}
	if oldResult.Results[0].Content != "" || newResult.Results[0].Content != "new source" {
		t.Fatalf("compacted old=%q new=%q", oldResult.Results[0].Content, newResult.Results[0].Content)
	}
}

func TestOnlyFinalTurnForcesSubmission(t *testing.T) {
	root := t.TempDir()
	data := []byte("package p\n\nfunc Run() {}\n")
	if err := os.WriteFile(filepath.Join(root, "a.go"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	responses := make([]chat.Response, 0, maxTurns)
	for turn := 1; turn < maxTurns; turn++ {
		responses = append(responses, call("search_code", fmt.Sprintf(`{"query":"Run%d"}`, turn)))
	}
	responses = append(responses, chat.Response{Message: chat.Message{Role: "assistant", Content: `{"locations":[{"ref":"L1"}]}`}})
	chat := scriptedChat(responses...)
	candidate := core.Candidate{FileHash: fileState("a.go", ".go", data).Hash, Path: "a.go", Symbol: "p.Run", Language: "go", Extension: ".go", StartLine: 3, EndLine: 3, Content: "func Run() {}"}
	index := &fakeIndex{generation: 5, manifest: map[string]core.FileState{"a.go": fileState("a.go", ".go", data)}}
	service := New(Config{ProjectID: "p", Root: root, Chat: chat, Index: index, Store: &fakeStore{code: []core.Candidate{candidate}}})

	if _, err := service.SearchContext(context.Background(), core.SearchRequest{Question: "Find Run"}, nil); err != nil {
		t.Fatal(err)
	}
	if !hasTool(chat.requests[maxTurns-2].Tools, "search_code") || len(chat.requests[maxTurns-1].Tools) != 0 || len(chat.requests[maxTurns-1].Format) == 0 {
		t.Fatalf("penultimate tools=%v final tools=%v", toolNames(chat.requests[maxTurns-2].Tools), toolNames(chat.requests[maxTurns-1].Tools))
	}
	finalMessages := chat.requests[maxTurns-1].Messages
	if len(finalMessages) != 3 {
		t.Fatalf("final message count = %d, want 3", len(finalMessages))
	}
	if !strings.Contains(finalMessages[len(finalMessages)-1].Content, `"ref":"L1"`) || !strings.Contains(finalMessages[len(finalMessages)-1].Content, "func Run") {
		t.Fatalf("final catalog = %q", finalMessages[len(finalMessages)-1].Content)
	}
}

func TestObservedCandidateDeduplicatesBoundedSymbols(t *testing.T) {
	lines := make([]string, 30)
	for index := range lines {
		lines[index] = "ordinary"
	}
	lines[5] = "first needle"
	lines[20] = "second needle"
	candidate := core.Candidate{Path: "service.go", Symbol: "service.Run", StartLine: 10, EndLine: 39, Content: strings.Join(lines, "\n")}
	ledger := newLedger()

	first := observeCandidate(ledger, candidate, "first")
	second := observeCandidate(ledger, candidate, "second")
	if first.Ref != "L1" || second.Ref != "L1" || ledger.nextRef != 1 {
		t.Fatalf("first=%+v second=%+v refs=%d", first, second, ledger.nextRef)
	}
	stored := ledger.refs["L1"]
	if stored.StartLine != 10 || stored.EndLine != 39 || len(strings.Split(stored.Content, "\n")) != 6 {
		t.Fatalf("stored candidate = %+v", stored)
	}
}

func TestMergeCandidatesKeepsTargetedDuplicate(t *testing.T) {
	targeted := core.Candidate{ID: "same", Content: "targeted"}
	broad := core.Candidate{ID: "same", Content: "broad"}

	merged := mergeCandidates([]core.Candidate{targeted}, []core.Candidate{broad}, 2)
	if len(merged) != 1 || merged[0].Content != "targeted" {
		t.Fatalf("merged = %+v", merged)
	}
}

func TestImpactExpansionRunsOnce(t *testing.T) {
	service := New(Config{ProjectID: "p", Store: &fakeStore{code: []core.Candidate{{ID: "repo", Path: "webhook/repo.go", Symbol: "repo.ListFailed", StartLine: 1, EndLine: 1}}}})
	ledger := newLedger()
	ledger.command = "impact_analysis"
	ledger.anchor = "ListFailedDeliveries"

	first, err := service.expandImpactCandidates(context.Background(), ledger, nil, nil)
	if err != nil || len(first) != 1 || !ledger.expandedSearch {
		t.Fatalf("first=%+v expanded=%v err=%v", first, ledger.expandedSearch, err)
	}
	second, err := service.expandImpactCandidates(context.Background(), ledger, nil, nil)
	if err != nil || len(second) != 0 {
		t.Fatalf("second=%+v err=%v", second, err)
	}
}

func TestValidateContextKeepsVerifiedSubset(t *testing.T) {
	root := t.TempDir()
	data := []byte("package p\n\nfunc Run() {}\n")
	if err := os.WriteFile(filepath.Join(root, "a.go"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	candidate := core.Candidate{FileHash: fileState("a.go", ".go", data).Hash, Path: "a.go", Symbol: "p.Run", Language: "go", Extension: ".go", StartLine: 3, EndLine: 3}
	index := &fakeIndex{generation: 5, manifest: map[string]core.FileState{"a.go": fileState("a.go", ".go", data)}}
	service := New(Config{Root: root, Index: index})
	state := &runState{started: time.Now(), ledger: newLedger()}
	state.ledger.investigated = true
	state.ledger.generation = 5
	state.ledger.record(candidate)

	result, err := service.validateContext(json.RawMessage(`{"locations":[{"ref":"L1"},{"ref":"L999"}]}`), state, 3500)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Evidence) != 1 || result.Evidence[0].Symbol != "p.Run" {
		t.Fatalf("evidence = %+v", result.Evidence)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "L999") {
		t.Fatalf("warnings = %q", result.Warnings)
	}
}

func TestValidateContextAcceptsSeparateDocumentationCitations(t *testing.T) {
	root := t.TempDir()
	data := []byte("# API\n\nUse GET /failed.\n")
	if err := os.WriteFile(filepath.Join(root, "api.md"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	candidate := core.Candidate{FileHash: fileState("api.md", ".md", data).Hash, Path: "api.md", Extension: ".md", Language: "markdown", Heading: "API", StartLine: 1, EndLine: 3}
	index := &fakeIndex{generation: 5, manifest: map[string]core.FileState{"api.md": fileState("api.md", ".md", data)}}
	service := New(Config{Root: root, Index: index})
	state := &runState{started: time.Now(), ledger: newLedger()}
	state.ledger.investigated = true
	state.ledger.generation = 5
	state.ledger.record(candidate)

	result, err := service.validateContext(json.RawMessage(`{"locations":[{"ref":"L1","quote":"Use GET /failed."}]}`), state, 3500)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Evidence) != 1 || result.Evidence[0].Type != "documentation" || result.Evidence[0].Quote != "Use GET /failed." {
		t.Fatalf("evidence = %+v", result.Evidence)
	}
}

func TestValidateImpactKeepsVerifiedMatches(t *testing.T) {
	root := t.TempDir()
	a := []byte("package p\n\nfunc A() {}\n")
	b := []byte("package p\n\nfunc B() {}\n")
	if err := os.WriteFile(filepath.Join(root, "a.go"), a, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.go"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	index := &fakeIndex{generation: 5, manifest: map[string]core.FileState{
		"a.go": fileState("a.go", ".go", a),
		"b.go": fileState("b.go", ".go", b),
	}}
	service := New(Config{Root: root, Index: index})
	state := &runState{started: time.Now(), ledger: newLedger()}
	state.ledger.investigated = true
	state.ledger.generation = 5
	state.ledger.record(core.Candidate{FileHash: index.manifest["a.go"].Hash, Path: "a.go", Symbol: "p.A", StartLine: 3, EndLine: 3})
	state.ledger.record(core.Candidate{FileHash: index.manifest["b.go"].Hash, Path: "b.go", Symbol: "p.B", StartLine: 3, EndLine: 3})

	result, err := service.validateImpact(json.RawMessage(`{"origin_ref":"L1","match_refs":["L2","L999"]}`), state, 3500)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Matches) != 1 || result.Matches[0].Symbol != "p.B" {
		t.Fatalf("matches = %+v", result.Matches)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "L999") {
		t.Fatalf("warnings = %q", result.Warnings)
	}
}

func TestValidImpactCandidateDropsStructuralNoise(t *testing.T) {
	origin := core.Candidate{Path: "service.go", Symbol: "webhook.Service.Run"}
	for name, candidate := range map[string]core.Candidate{
		"origin":        {Path: "service.go", Symbol: "webhook.Service.Run"},
		"container":     {Path: "service.go", Symbol: "webhook.Service", Relation: "contains"},
		"mock helper":   {Path: "webhook/mocks/mock.go", Symbol: "mocks.MockRepo_Run_Call"},
		"other feature": {Path: "account/controller.go", Symbol: "account.Controller.List"},
	} {
		if validImpactCandidate(origin, candidate) {
			t.Fatalf("%s was accepted", name)
		}
	}
	if !validImpactCandidate(origin, core.Candidate{Path: "webhook/repo.go", Symbol: "repository.repo.Run"}) {
		t.Fatal("concrete impact location was rejected")
	}
}

func TestSourcePreviewReportsOnlyObservedExcerptRange(t *testing.T) {
	lines := make([]string, 100)
	for index := range lines {
		lines[index] = "ordinary"
	}
	lines[49] = "needle"
	candidate := core.Candidate{Path: "large.go", StartLine: 100, EndLine: 199, Content: strings.Join(lines, "\n")}

	preview := sourcePreview(candidate, "needle")
	if preview.StartLine != 146 || preview.EndLine != 151 {
		t.Fatalf("preview range = %d-%d, want 146-151", preview.StartLine, preview.EndLine)
	}
	if !strings.Contains(preview.Content, "needle") || strings.Contains(preview.Content, "excerpt lines") {
		t.Fatalf("preview content = %q", preview.Content)
	}
}

func TestSourcePreviewCentersOnBestMatchingLine(t *testing.T) {
	lines := make([]string, 30)
	for index := range lines {
		lines[index] = "ordinary"
	}
	lines[4] = "webhook"
	lines[19] = "GET webhook failed endpoint"
	candidate := core.Candidate{Path: "routes.go", StartLine: 1, EndLine: 30, Content: strings.Join(lines, "\n")}

	preview := sourcePreview(candidate, "webhook failed endpoint")
	if preview.StartLine != 17 || preview.EndLine != 22 {
		t.Fatalf("preview range = %d-%d, want 17-22", preview.StartLine, preview.EndLine)
	}
}

func TestUniqueStringsKeepsWarningExamples(t *testing.T) {
	warnings := make([]string, 10)
	for index := range warnings {
		warnings[index] = fmt.Sprintf("warning-%02d", index)
	}
	result := uniqueStrings(warnings)
	if len(result) != 8 || result[0] != "warning-00" || result[7] != "3 additional warnings omitted" {
		t.Fatalf("warnings = %q", result)
	}
}

type fakeChat struct {
	responses []chat.Response
	requests  []chat.Request
}

func scriptedChat(responses ...chat.Response) *fakeChat { return &fakeChat{responses: responses} }

func (f *fakeChat) Chat(_ context.Context, request chat.Request) (chat.Response, error) {
	f.requests = append(f.requests, request)
	response := f.responses[0]
	f.responses = f.responses[1:]
	return response, nil
}

func (f *fakeChat) assertUsed(t *testing.T, command string) {
	t.Helper()
	if len(f.requests) != 2 || len(f.requests[0].Messages) < 2 || !strings.Contains(f.requests[0].Messages[0].Content, "Command: "+command) {
		t.Fatalf("unexpected model requests: %+v", f.requests)
	}
	for _, tool := range f.requests[0].Tools {
		if !json.Valid(tool.Function.Parameters) {
			t.Fatalf("invalid schema for %s: %s", tool.Function.Name, tool.Function.Parameters)
		}
	}
}

func call(name, arguments string) chat.Response {
	return chat.Response{Message: chat.Message{Role: "assistant", ToolCalls: []chat.ToolCall{{Type: "function", Function: chat.FunctionCall{Name: name, Arguments: json.RawMessage(arguments)}}}}}
}

func hasTool(tools []chat.Tool, name string) bool {
	for _, tool := range tools {
		if tool.Function.Name == name {
			return true
		}
	}
	return false
}

func toolNames(tools []chat.Tool) []string {
	result := make([]string, len(tools))
	for index, tool := range tools {
		result[index] = tool.Function.Name
	}
	return result
}

type fakeIndex struct {
	generation uint64
	manifest   map[string]core.FileState
	graph      *graph.Graph
}

func (f *fakeIndex) Sync(context.Context, indexer.Mode, core.ProgressSink) (core.SyncResult, error) {
	f.generation++
	return core.SyncResult{Generation: f.generation}, nil
}

func (f *fakeIndex) EnsureFresh(context.Context, []string, core.ProgressSink) (core.SyncResult, error) {
	return core.SyncResult{Generation: f.generation}, nil
}

func (f *fakeIndex) Status() core.IndexStatus {
	return core.IndexStatus{State: "ready", ActiveGeneration: f.generation}
}

func (f *fakeIndex) Manifest() map[string]core.FileState { return f.manifest }
func (f *fakeIndex) Graph() *graph.Graph                 { return f.graph }

type fakeStore struct{ code []core.Candidate }

func (f *fakeStore) SearchCode(context.Context, string, string, string, []string, int) ([]core.Candidate, error) {
	return f.code, nil
}

func (*fakeStore) SearchDocsFTS(context.Context, string, string, []string, int) ([]core.Candidate, error) {
	return nil, nil
}

func (*fakeStore) SearchDocsVector(context.Context, string, []float32, []string, int) ([]core.Candidate, error) {
	return nil, nil
}

func fileState(path, extension string, data []byte) core.FileState {
	hash := sha256.Sum256(data)
	return core.FileState{Path: path, Extension: extension, Hash: hex.EncodeToString(hash[:])}
}
