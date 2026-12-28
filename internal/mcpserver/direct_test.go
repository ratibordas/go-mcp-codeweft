package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/ollama"
	"github.com/ratibordas/go-mcp-codeweft/internal/retrieval"
)

type offlineIndex struct {
	agent.Index
	started chan struct{}
	stopped chan struct{}
}

func (idx *offlineIndex) Status() core.IndexStatus {
	return core.IndexStatus{State: "ready", ActiveGeneration: 8}
}

func (idx *offlineIndex) Sync(ctx context.Context, mode indexer.Mode, sink core.ProgressSink) (core.SyncResult, error) {
	if mode == indexer.Full {
		close(idx.started)
		<-ctx.Done()
		close(idx.stopped)
		return core.SyncResult{}, ctx.Err()
	}
	return core.SyncResult{Generation: 9}, nil
}

func callTool(t *testing.T, client *mcp.ClientSession, name string, args map[string]any, out any) {
	t.Helper()
	r, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if r.IsError {
		t.Fatalf("%s: %v", name, r.Content[0])
	}
	raw, err := json.Marshal(r.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
}

func TestDirectIndexCommandsOffline(t *testing.T) {
	idx := &offlineIndex{started: make(chan struct{}), stopped: make(chan struct{})}
	server, client := connectTestServer(t, agent.New(agent.Config{Index: idx, Direct: retrieval.New(retrieval.Config{})}), nil)
	defer server.Close()
	defer client.Close()
	var status core.IndexStatus
	callTool(t, client, "index_status", map[string]any{}, &status)
	if status.ActiveGeneration != 8 || status.State != "ready" {
		t.Fatal(status)
	}
	var refreshed core.SyncResult
	callTool(t, client, "refresh_index", map[string]any{"mode": "delta"}, &refreshed)
	if refreshed.Generation != 9 {
		t.Fatal(refreshed)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go client.CallTool(ctx, &mcp.CallToolParams{Name: "refresh_index", Arguments: map[string]any{"mode": "full"}})
	select {
	case <-idx.started:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("refresh did not start")
	}
	select {
	case <-idx.stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh ignored client cancellation")
	}
}

type snapshot struct {
	agent.Index
	agent.Store
	root    string
	files   map[string]core.FileState
	hits    []core.Candidate
	pending []string
	edges   []core.CodeEdge
}

func fixture(t *testing.T) *snapshot {
	return &snapshot{root: t.TempDir(), files: map[string]core.FileState{}}
}

func (f *snapshot) add(t *testing.T, path, kind, symbol, content string) {
	t.Helper()
	full := filepath.Join(f.root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	f.files[path] = core.FileState{Path: path, Hash: hash, Size: int64(len(content))}
	f.hits = append(f.hits, core.Candidate{ID: symbol, Type: kind, Path: path, StartLine: 1, EndLine: 1, Symbol: symbol, Content: content, Extension: filepath.Ext(path), FileHash: hash})
}

func (f *snapshot) Manifest() map[string]core.FileState { return f.files }
func (f *snapshot) Status() core.IndexStatus {
	return core.IndexStatus{State: "ready", ActiveGeneration: 8, Pending: f.pending}
}
func (f *snapshot) EnsureFresh(context.Context, []string, core.ProgressSink) (core.SyncResult, error) {
	result := core.SyncResult{Generation: 8, Pending: f.pending}
	if len(f.pending) > 0 {
		return result, &indexer.FreshnessError{Paths: f.pending}
	}
	return result, nil
}
func (f *snapshot) Graph() *graph.Graph {
	var units []core.CodeUnit
	for _, h := range f.hits {
		units = append(units, core.CodeUnit{ID: h.ID, Name: h.Symbol, Kind: h.Type, Path: h.Path, StartLine: h.StartLine, EndLine: h.EndLine, FileHash: h.FileHash, Source: h.Content})
	}
	return graph.New(units, f.edges)
}
func (f *snapshot) SearchCode(_ context.Context, _, _, _ string, paths []string, _ int) ([]core.Candidate, error) {
	var hits []core.Candidate
	for _, h := range f.hits {
		if len(paths) == 0 || slices.Contains(paths, h.Path) {
			hits = append(hits, h)
		}
	}
	return hits, nil
}
func (f *snapshot) SearchDocsFTS(context.Context, string, string, []string, int) ([]core.Candidate, error) {
	return nil, nil
}

func (f *snapshot) connect(t *testing.T, cfg agent.Config) *mcp.ClientSession {
	cfg.Root, cfg.Index, cfg.Store = f.root, f, f
	cfg.Direct = retrieval.New(retrieval.Config{Freshener: f, Store: f})
	server, client := connectTestServer(t, agent.New(cfg), nil)
	t.Cleanup(func() { client.Close(); server.Close() })
	return client
}

func TestDirectSearchScopesAndRechecksConcurrentResults(t *testing.T) {
	f := fixture(t)
	for _, name := range []string{"Current", "Changed", "Deleted", "Pending", "Reindexed", "Linked"} {
		f.add(t, "src/"+name+".go", "function", name, "func "+name+"() {}")
	}
	f.add(t, "other/Private.go", "function", "Private", "func Private() {}")
	f.edges = []core.CodeEdge{{SourceID: "Current", TargetID: "Private", Relation: "calls"}}
	f.pending = []string{"src/Pending.go"}
	f.hits[4].FileHash = "earlier generation"
	if err := os.WriteFile(filepath.Join(f.root, "src/Changed.go"), []byte("func Other() {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.root, "src/Deleted.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.root, "src/Linked.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.root, "other/Private.go"), filepath.Join(f.root, "src/Linked.go")); err != nil {
		t.Fatal(err)
	}
	client := f.connect(t, agent.Config{})
	for range 2 {
		t.Run("read", func(t *testing.T) {
			t.Parallel()
			var result core.ContextResult
			callTool(t, client, "search_context", map[string]any{"question": "Current", "paths": []string{"src"}}, &result)
			if len(result.Evidence) != 1 || result.Evidence[0].Symbol != "Current" || result.Evidence[0].Quote != "" || result.Timing.ModelTurns != 0 || result.Budget.Requested != 3500 {
				t.Fatalf("%+v", result)
			}
			if result.Freshness.State != "pending" || !slices.Equal(result.Freshness.Pending, []string{"src/Changed.go", "src/Deleted.go", "src/Linked.go", "src/Pending.go", "src/Reindexed.go"}) {
				t.Fatalf("%+v", result.Freshness)
			}
		})
	}
}

func TestDirectImpactOmitsStaleEdgesAndRetainsDirection(t *testing.T) {
	f := fixture(t)
	for _, name := range []string{"Start", "Sink", "Caller", "Stale"} {
		f.add(t, name+".go", "function", name, "func "+name+"() {}")
	}
	f.edges = []core.CodeEdge{
		{SourceID: "Start", TargetID: "Sink", Relation: "calls", Resolution: "inferred"},
		{SourceID: "Caller", TargetID: "Start", Relation: "calls"},
		{SourceID: "Start", TargetID: "Stale", Relation: "calls"},
	}
	if err := os.Remove(filepath.Join(f.root, "Stale.go")); err != nil {
		t.Fatal(err)
	}
	client := f.connect(t, agent.Config{})
	var result core.ImpactResult
	callTool(t, client, "impact_analysis", map[string]any{"symbol": "Start", "depth": 1, "direction": "downstream"}, &result)
	raw, _ := json.Marshal(result)
	if result.Origin.Symbol != "Start" || len(result.Matches) != 1 || result.Matches[0].Symbol != "Sink" || !slices.Equal(result.Freshness.Pending, []string{"Stale.go"}) || !strings.Contains(string(raw), `"direction":"downstream"`) || !strings.Contains(string(raw), `"resolution":"inferred"`) || strings.Contains(string(raw), "func ") {
		t.Fatalf("%s", raw)
	}
	if err := os.Remove(filepath.Join(f.root, "Start.go")); err != nil {
		t.Fatal(err)
	}
	broken, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "impact_analysis", Arguments: map[string]any{"path": "Start.go", "depth": 1, "direction": "both"}})
	if err != nil || !broken.IsError {
		t.Fatalf("missing origin returned %+v %v", broken, err)
	}
}

type refineFunc func(context.Context, string, []core.Candidate) ([]core.Candidate, core.Timing, error)

func (fn refineFunc) Refine(ctx context.Context, q string, c []core.Candidate) ([]core.Candidate, core.Timing, error) {
	return fn(ctx, q, c)
}

func TestDirectRefinementCannotExpandScopeOrReturnChangedRanges(t *testing.T) {
	f := fixture(t)
	f.add(t, "src/A.go", "function", "Action", "func Action() {}")
	f.add(t, "src/B.go", "function", "ActionTwo", "func ActionTwo() {}")
	f.add(t, "outside.go", "function", "ActionThree", "func ActionThree() {}")
	calls := 0
	refiner := refineFunc(func(ctx context.Context, q string, items []core.Candidate) ([]core.Candidate, core.Timing, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || len(items) != 2 || items[0].Ref != "L1" {
			t.Errorf("unbounded refinement %v", items)
		}
		if err := os.Remove(filepath.Join(f.root, "src/A.go")); err != nil {
			t.Error(err)
		}
		items[1].Path = "outside.go"
		return []core.Candidate{{Ref: "L999", Path: "outside.go"}}, core.Timing{ModelTurns: 1}, nil
	})
	if err := os.Symlink(t.TempDir(), filepath.Join(f.root, "outside")); err != nil {
		t.Fatal(err)
	}
	client := f.connect(t, agent.Config{Refiner: refiner})
	for _, scope := range []string{"../escape", "/abs", "outside/file.go", "C:\\outside", "src/../outside.go"} {
		r, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_context", Arguments: map[string]any{"question": "Action", "paths": []string{scope}}})
		if err != nil || !r.IsError {
			t.Fatalf("scope %q accepted", scope)
		}
	}
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"question": "Action", "paths": []string{"src"}}, &result)
	if calls != 1 || len(result.Evidence) != 1 || result.Evidence[0].Path != "src/B.go" || result.Timing.ModelTurns != 1 || len(result.Warnings) == 0 || !slices.Equal(result.Freshness.Pending, []string{"src/A.go"}) {
		t.Fatalf("%+v", result)
	}
}

func TestChangeGapsRespectBudgetAndUnrelatedEvidence(t *testing.T) {
	f := fixture(t)
	f.add(t, "accounts/model.go", "type", "accounts.Person", "type Person struct{}")
	f.add(t, "accounts/handler.go", "function", "accounts.PersonHandler", "func PersonHandler() {}")
	f.add(t, "accounts/routes.go", "function", "accounts.Routes", `func Routes() { mux.HandleFunc("PATCH /people",PersonHandler) }`)
	f.add(t, "accounts/service.go", "function", "accounts.UpdatePerson", "func UpdatePerson() {}")
	f.add(t, "accounts/person_test.go", "function", "accounts.TestPerson", "func TestPerson() {}")
	f.add(t, "accounts/repository.go", "method", "accounts.Store.SavePerson", "func (s Store) SavePerson() {}")
	f.add(t, "accounts/request.go", "type", "accounts.PersonRequest", "type PersonRequest struct{}")
	f.add(t, "accounts/new.go", "function", "accounts.NewPersonAPI", "func NewPersonAPI() {}")
	f.add(t, "unrelated/store.go", "interface", "books.BookStore", "type BookStore interface {}")
	client := f.connect(t, agent.Config{})
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"question": "Person", "intent": "change", "max_tokens": 256}, &result)
	if result.Budget.Used > 256 || !result.Budget.Truncated || !slices.Contains(result.Gaps, core.Gap{Role: "interface", Reason: "missing"}) || !slices.ContainsFunc(result.Gaps, func(g core.Gap) bool { return g.Reason == "truncated" }) {
		t.Fatalf("%+v", result)
	}
	for _, e := range result.Evidence {
		if e.Path == "unrelated/store.go" {
			t.Fatal("unrelated declaration filled a gap")
		}
	}
}

type legacySearch struct{ calls int }

func (s *legacySearch) Chat(_ context.Context, _ ollama.ChatRequest) (ollama.ChatResponse, error) {
	s.calls++
	name, args := "search_code", `{"query":"Link"}`
	if s.calls > 1 {
		name, args = "submit_result", `{"locations":[{"ref":"L1"},{"ref":"L2"}]}`
	}
	var reply ollama.ChatResponse
	reply.Message.ToolCalls = []ollama.ToolCall{{Function: ollama.FunctionCall{Name: name, Arguments: json.RawMessage(args)}}}
	return reply, nil
}

func TestLegacyRequestCannotWidenScopeOrUseOldHashes(t *testing.T) {
	f := fixture(t)
	f.add(t, "src/one.go", "function", "LinkHandler", "func LinkHandler() {}")
	f.add(t, "src/two.go", "interface", "LinkStore", "type LinkStore interface {}")
	f.add(t, "private.go", "function", "LinkOther", "func LinkOther() {}")
	f.hits[1].FileHash = "previous"
	model := &legacySearch{}
	server, client := connectTestServer(t, agent.New(agent.Config{Index: f, Store: f, Chat: model, Root: f.root}), nil)
	defer server.Close()
	defer client.Close()
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"question": "Link", "intent": "change", "paths": []string{"src"}}, &result)
	if len(result.Evidence) != 1 || result.Evidence[0].Role != "handler" || !slices.Equal(result.Freshness.Pending, []string{"src/two.go"}) || !slices.Contains(result.Gaps, core.Gap{Role: "interface", Reason: "pending"}) {
		t.Fatalf("%+v", result)
	}
}

func TestDirectChangeBudgetIncludesGaps(t *testing.T) {
	f := fixture(t)
	for i := range 10 {
		name := fmt.Sprintf("Person%d", i)
		f.add(t, name+".go", "type", name, "type "+name+" struct{}")
	}
	client := f.connect(t, agent.Config{})
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"intent": "change", "question": "Person", "max_tokens": 256}, &result)
	payload, _ := json.Marshal(map[string]any{"summary": result.Summary, "evidence": result.Evidence, "gaps": result.Gaps})
	if len(payload) > 256*4 || result.Budget.Used != (len(payload)+3)/4 || len(result.Evidence) == 0 {
		t.Fatalf("%d bytes, %+v", len(payload), result)
	}
}
