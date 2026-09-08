package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/ollama"
)

func TestCommandsRunThroughModelAndReturnTypedResults(t *testing.T) {
	t.Run("search_context", func(t *testing.T) {
		root := t.TempDir()
		data := []byte("func Run() {\n}\n")
		if err := os.WriteFile(filepath.Join(root, "a.go"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		candidate := core.Candidate{Type: "function", Language: "go", Extension: ".go", Path: "a.go", Symbol: "p.Run", StartLine: 1, EndLine: 2, Content: "func Run() {\n}"}
		index := &fakeIndex{generation: 5, manifest: map[string]core.FileState{"a.go": fileState("a.go", ".go", data)}}
		chat := scriptedChat(
			call("search_code", `{"query":"Run"}`),
			call("submit_result", `{"evidence":[{"path":"a.go","symbol":"p.Run","start_line":1,"end_line":1}]}`),
		)
		service := New(Config{ProjectID: "p", Root: root, Chat: chat, Index: index, Store: &fakeStore{code: []core.Candidate{candidate}}})
		result, err := service.SearchContext(context.Background(), core.SearchRequest{Question: "Where is Run?"}, nil)
		if err != nil || len(result.Evidence) != 1 || result.Evidence[0].Path != "a.go" || result.Evidence[0].Quote != "" {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		chat.assertUsed(t, "search_context")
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
			{ID: "a", Name: "A", QualifiedName: "p.A", Kind: "function", Path: "a.go", StartLine: 1, EndLine: 2},
			{ID: "b", Name: "B", QualifiedName: "p.B", Kind: "function", Path: "b.go", StartLine: 3, EndLine: 4},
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
			call("submit_result", `{"origin":{"path":"a.go","symbol":"p.A","start_line":1,"end_line":2},"matches":[{"path":"b.go","symbol":"p.B alias","relation":"calls","start_line":1,"end_line":4}]}`),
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

type fakeChat struct {
	responses []ollama.ChatResponse
	requests  []ollama.ChatRequest
}

func scriptedChat(responses ...ollama.ChatResponse) *fakeChat { return &fakeChat{responses: responses} }

func (f *fakeChat) Chat(_ context.Context, request ollama.ChatRequest) (ollama.ChatResponse, error) {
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

func call(name, arguments string) ollama.ChatResponse {
	return ollama.ChatResponse{Message: ollama.Message{Role: "assistant", ToolCalls: []ollama.ToolCall{{Type: "function", Function: ollama.FunctionCall{Name: name, Arguments: json.RawMessage(arguments)}}}}}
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
