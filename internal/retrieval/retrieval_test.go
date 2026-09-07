package retrieval

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
)

func TestRetrieveUsesPathScopeAndFallsBackWhenVectorsFail(t *testing.T) {
	store := &fakeSearchStore{
		code:      []core.Candidate{{ID: "C1", Path: "src/api.ts", Symbol: "getUser", Content: "export function getUser() {}", Weight: 1}},
		docs:      []core.Candidate{{ID: "D1", Path: "docs/api.md", Heading: "Get User", Content: "Call getUser.", Weight: 1}},
		vectorErr: errors.New("vectors unavailable"),
	}
	fresh := &fakeFreshener{generation: 7}
	service := New(Config{ProjectID: "p", Freshener: fresh, Store: store, Embedder: fakeEmbedder{}})
	result, err := service.Retrieve(context.Background(), core.SearchRequest{Question: "getUser", Paths: []string{"src/api.ts"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Generation != 7 || len(result.Candidates) != 2 || len(result.Warnings) != 1 {
		t.Fatalf("result = %+v", result)
	}
	if !reflect.DeepEqual(store.paths, []string{"src/api.ts"}) || !reflect.DeepEqual(fresh.paths, []string{"src/api.ts"}) {
		t.Fatalf("scopes store=%v fresh=%v", store.paths, fresh.paths)
	}
}

func TestRetrieveEmbedsQueryWhileFreshnessRuns(t *testing.T) {
	fresh := &fakeFreshener{started: make(chan struct{}), release: make(chan struct{})}
	released := false
	defer func() {
		if !released {
			close(fresh.release)
		}
	}()
	embed := &signalingEmbedder{started: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, err := New(Config{ProjectID: "p", Freshener: fresh, Store: &fakeSearchStore{}, Embedder: embed}).Retrieve(
			context.Background(), core.SearchRequest{Question: "API"}, nil)
		done <- err
	}()
	select {
	case <-fresh.started:
	case <-time.After(time.Second):
		t.Fatal("freshness did not start")
	}
	select {
	case <-embed.started:
	case <-time.After(time.Second):
		t.Fatal("embedding waited for freshness")
	}
	close(fresh.release)
	released = true
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRetrieveExpandsPathPrefixesFromActiveManifest(t *testing.T) {
	store := &fakeSearchStore{}
	fresh := &fakeFreshener{manifest: map[string]core.FileState{
		"docs/api.md":      {Path: "docs/api.md"},
		"docs/internal.md": {Path: "docs/internal.md", Deleted: true},
		"src/api.ts":       {Path: "src/api.ts"},
	}}
	service := New(Config{ProjectID: "p", Freshener: fresh, Store: store})
	_, err := service.Retrieve(context.Background(), core.SearchRequest{Question: "API", Paths: []string{"docs"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fresh.paths, []string{"docs"}) {
		t.Fatalf("freshness scope = %v", fresh.paths)
	}
	if !reflect.DeepEqual(store.paths, []string{"docs/api.md"}) {
		t.Fatalf("search scope = %v", store.paths)
	}
}

func TestRetrieveAddsGraphNeighborsAtDepthTwo(t *testing.T) {
	units := []core.CodeUnit{
		{ID: "A", Name: "Handle", QualifiedName: "api.Handle", Path: "api.go", Source: "func Handle()", Weight: 1},
		{ID: "B", Name: "Serve", Path: "server.go", Source: "func Serve()", Weight: 1},
		{ID: "C", Name: "Run", Path: "main.go", Source: "func Run()", Weight: 1},
	}
	edges := []core.CodeEdge{{SourceID: "A", TargetID: "B", Relation: "calls"}, {SourceID: "B", TargetID: "C", Relation: "calls"}}
	fresh := &fakeFreshener{generation: 3, graph: graph.New(units, edges)}
	store := &fakeSearchStore{code: []core.Candidate{{ID: "A", Symbol: "api.Handle", Path: "api.go", Weight: 1}}}
	result, err := New(Config{ProjectID: "p", Freshener: fresh, Store: store, GraphDepth: 2}).Retrieve(
		context.Background(), core.SearchRequest{Question: "Handle"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if match(result.Candidates, "B") != "graph_distance_1" || match(result.Candidates, "C") != "graph_distance_2" {
		t.Fatalf("graph candidates = %+v", result.Candidates)
	}
}

func TestRetrieveExpandsGraphFromLexicalCodeHit(t *testing.T) {
	units := []core.CodeUnit{
		{ID: "webhook", Name: "Webhook", QualifiedName: "domain.Webhook", Path: "internal/domain/webhook.go", Source: "type Webhook struct{}", Weight: 1},
		{ID: "service", Name: "SendEvent", QualifiedName: "webhook.Service.SendEvent", Path: "internal/application/services/webhook/service.go", Source: "func SendEvent()", Weight: 1},
		{ID: "producer", Name: "AddComment", QualifiedName: "comments.Service.AddComment", Path: "internal/application/services/comments/service.go", Source: "func AddComment()", Weight: 1},
	}
	edges := []core.CodeEdge{
		{SourceID: "service", TargetID: "webhook", Relation: "uses"},
		{SourceID: "producer", TargetID: "service", Relation: "calls"},
	}
	fresh := &fakeFreshener{graph: graph.New(units, edges)}
	store := &fakeSearchStore{code: []core.Candidate{{ID: "webhook", Path: "internal/domain/webhook.go", Symbol: "domain.Webhook", Content: "type Webhook struct{}", Weight: 1}}}

	result, err := New(Config{ProjectID: "p", Freshener: fresh, Store: store, GraphDepth: 2}).Retrieve(
		context.Background(), core.SearchRequest{Question: "webhook"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if match(result.Candidates, "service") != "graph_distance_1" || match(result.Candidates, "producer") != "graph_distance_2" {
		t.Fatalf("graph candidates = %+v", result.Candidates)
	}
}

func TestRetrieveCompactsIndexWarnings(t *testing.T) {
	warnings := make([]string, 80)
	for index := range warnings {
		warnings[index] = fmt.Sprintf("excluded-%03d", index)
	}
	fresh := &fakeFreshener{warnings: warnings}
	result, err := New(Config{ProjectID: "p", Freshener: fresh, Store: &fakeSearchStore{}, Embedder: fakeEmbedder{}}).Retrieve(
		context.Background(), core.SearchRequest{Question: "webhook"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Warnings, []string{"80 index warnings; see index_status"}) {
		t.Fatalf("warnings = %q", result.Warnings)
	}
}

func TestRetrieveRouteIntentDropsCandidatesWithoutSubjectLiteral(t *testing.T) {
	store := &fakeSearchStore{code: []core.Candidate{
		{ID: "webhook", Path: "internal/application/controllers/webhook.go", Symbol: "controllers.WebhookController", Content: "type WebhookController struct{}", Weight: 1},
		{ID: "asterisk", Path: "internal/infrastructure/asterisk/client.go", Symbol: "asterisk.Client.GetEndpointState", Content: "func GetEndpointState()", Weight: 1},
	}}
	result, err := New(Config{ProjectID: "p", Freshener: &fakeFreshener{}, Store: store, Embedder: fakeEmbedder{}}).Retrieve(
		context.Background(), core.SearchRequest{Question: "webhook endpoint"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 1 || result.Candidates[0].ID != "webhook" {
		t.Fatalf("candidates = %+v", result.Candidates)
	}
}

func TestRetrieveRouteIntentDropsCommentOnlySubjectMatches(t *testing.T) {
	store := &fakeSearchStore{code: []core.Candidate{
		{ID: "route", Path: "internal/application/controllers/base.go", Symbol: "controllers.Api.init", Content: `webhooks := group.Group("/webhooks")`, Weight: 1},
		{ID: "comment", Path: "internal/application/services/brand/service.go", Symbol: "brand.Service.Start", Content: "// status webhooks can flip this value", Weight: 1},
	}}
	result, err := New(Config{ProjectID: "p", Freshener: &fakeFreshener{}, Store: store, Embedder: fakeEmbedder{}}).Retrieve(
		context.Background(), core.SearchRequest{Question: "webhook endpoint"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 1 || result.Candidates[0].ID != "route" {
		t.Fatalf("candidates = %+v", result.Candidates)
	}
}

func TestRetrieveFusionIsDeterministic(t *testing.T) {
	store := &fakeSearchStore{
		docs:    []core.Candidate{{ID: "D1", Path: "docs/api.md", Heading: "API Guide", Match: "full_text", Weight: 1}},
		vectors: []core.Candidate{{ID: "D1", Path: "docs/api.md", Heading: "API Guide", Match: "vector", Weight: 1}},
	}
	service := New(Config{ProjectID: "p", Freshener: &fakeFreshener{}, Store: store, Embedder: fakeEmbedder{}})
	for range 20 {
		result, err := service.Retrieve(context.Background(), core.SearchRequest{Question: "API Guide"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Candidates) != 1 || result.Candidates[0].Match != "full_text" {
			t.Fatalf("result = %+v", result)
		}
	}
}

func TestImpactIsFreshAndGraphOnly(t *testing.T) {
	units := []core.CodeUnit{{ID: "A", Name: "Handle", Path: "api.go"}, {ID: "B", Name: "Serve", Path: "server.go"}}
	fresh := &fakeFreshener{generation: 9, graph: graph.New(units, []core.CodeEdge{{SourceID: "A", TargetID: "B", Relation: "calls"}})}
	embed := &countingEmbedder{}
	result, err := New(Config{ProjectID: "p", Freshener: fresh, Store: &fakeSearchStore{}, Embedder: embed}).Impact(
		context.Background(), core.ImpactRequest{Symbol: "Handle", Direction: graph.Downstream, Depth: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Generation != 9 || result.Origin.ID != "A" || len(result.Matches) != 1 || embed.calls != 0 {
		t.Fatalf("impact = %+v, embed calls = %d", result, embed.calls)
	}
}

func TestImpactCompactsIndexWarnings(t *testing.T) {
	warnings := make([]string, 80)
	for index := range warnings {
		warnings[index] = fmt.Sprintf("excluded-%03d", index)
	}
	fresh := &fakeFreshener{
		generation: 9,
		warnings:   warnings,
		graph:      graph.New([]core.CodeUnit{{ID: "A", Name: "Handle"}}, nil),
	}
	result, err := New(Config{ProjectID: "p", Freshener: fresh, Store: &fakeSearchStore{}}).Impact(
		context.Background(), core.ImpactRequest{Symbol: "Handle", Direction: graph.Both, Depth: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Warnings, []string{"80 index warnings; see index_status"}) {
		t.Fatalf("warnings = %q", result.Warnings)
	}
}

func TestImpactRejectsAmbiguousSymbolWithSortedAlternatives(t *testing.T) {
	units := []core.CodeUnit{{ID: "z", Name: "Open", Path: "z.go"}, {ID: "a", Name: "Open", Path: "a.go"}}
	fresh := &fakeFreshener{graph: graph.New(units, nil)}
	_, err := New(Config{ProjectID: "p", Freshener: fresh, Store: &fakeSearchStore{}}).Impact(
		context.Background(), core.ImpactRequest{Symbol: "Open", Direction: graph.Both, Depth: 1}, nil)
	if err == nil || err.Error() != `ambiguous symbol "Open": a, z` {
		t.Fatalf("error = %v", err)
	}
}

type fakeFreshener struct {
	generation uint64
	warnings   []string
	paths      []string
	graph      *graph.Graph
	manifest   map[string]core.FileState
	started    chan struct{}
	release    chan struct{}
}

func (f *fakeFreshener) EnsureFresh(_ context.Context, paths []string, _ core.ProgressSink) (core.SyncResult, error) {
	f.paths = append([]string(nil), paths...)
	if f.started != nil {
		close(f.started)
		<-f.release
	}
	return core.SyncResult{Generation: f.generation, Warnings: append([]string(nil), f.warnings...)}, nil
}

func (f *fakeFreshener) Graph() *graph.Graph { return f.graph }

func (f *fakeFreshener) Manifest() map[string]core.FileState { return f.manifest }

func (f *fakeFreshener) Status() core.IndexStatus {
	return core.IndexStatus{State: "ready", ActiveGeneration: f.generation}
}

type fakeSearchStore struct {
	code, docs, vectors []core.Candidate
	vectorErr           error
	paths               []string
}

func (s *fakeSearchStore) SearchCode(_ context.Context, _ string, _ string, paths []string, _ int) ([]core.Candidate, error) {
	s.paths = append([]string(nil), paths...)
	return append([]core.Candidate(nil), s.code...), nil
}

func (s *fakeSearchStore) SearchDocsFTS(_ context.Context, _ string, _ string, paths []string, _ int) ([]core.Candidate, error) {
	return append([]core.Candidate(nil), s.docs...), nil
}

func (s *fakeSearchStore) SearchDocsVector(_ context.Context, _ string, _ []float32, paths []string, _ int) ([]core.Candidate, error) {
	return append([]core.Candidate(nil), s.vectors...), s.vectorErr
}

type fakeEmbedder struct{}

func (fakeEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	return [][]float32{{1}}, nil
}

type signalingEmbedder struct{ started chan struct{} }

func (e *signalingEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	close(e.started)
	return [][]float32{{1}}, nil
}

type countingEmbedder struct{ calls int }

func (e *countingEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	e.calls++
	return [][]float32{{1}}, nil
}

func match(values []core.Candidate, id string) string {
	for _, value := range values {
		if value.ID == id {
			return value.Match
		}
	}
	return ""
}
