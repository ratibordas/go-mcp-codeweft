package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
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

func TestRetrieveSendsOnlyMeaningfulTermsToFullTextSearch(t *testing.T) {
	store := &fakeSearchStore{}
	_, err := New(Config{ProjectID: "p", Freshener: &fakeFreshener{}, Store: store, Embedder: fakeEmbedder{}}).Retrieve(
		context.Background(), core.SearchRequest{Question: "Find the complete webhook implementation in dto/webhook.go and Return relevant locations"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if store.query != "webhook" {
		t.Fatalf("store query = %q", store.query)
	}
}

func TestFocusedChangeRespectsWorkspaceShares(t *testing.T) {
	store := &fakeSearchStore{}
	service := New(Config{ProjectID: "p", Freshener: &fakeFreshener{}, Store: store})
	req := core.SearchRequest{Intent: "change", Question: "GET void invoices with invoice_history tests"}
	if _, err := service.Retrieve(t.Context(), req, nil); err != nil {
		t.Fatal(err)
	}
	if store.codeLimit != 256 || store.docsLimit != 50 {
		t.Fatalf("single project limits = %d, %d", store.codeLimit, store.docsLimit)
	}
	for _, projects := range []int{1, 2, 3} {
		share := &fakeSearchStore{}
		if _, err := service.RetrieveShare(t.Context(), req, nil, projects, share); err != nil {
			t.Fatal(err)
		}
		if share.codeLimit != 50/projects || share.docsLimit != 50/projects {
			t.Fatalf("%d projects: shared limits = %d, %d", projects, share.codeLimit, share.docsLimit)
		}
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

func TestRetrieveSkipsGraphPackageAndFileLocations(t *testing.T) {
	units := []core.CodeUnit{
		{ID: "A", Name: "HandleWebhook", QualifiedName: "api.HandleWebhook", Kind: "function", Path: "api.go", Source: "func HandleWebhook()", Weight: 1},
		{ID: "P", Name: "rabbitmq", QualifiedName: "internal/rabbitmq", Kind: "package", Path: "internal/rabbitmq", Weight: 1},
		{ID: "F", Name: "client.go", QualifiedName: "internal/rabbitmq/client.go", Kind: "file", Path: "internal/rabbitmq/client.go", Source: "package rabbitmq", Weight: 1},
	}
	edges := []core.CodeEdge{{SourceID: "A", TargetID: "P", Relation: "imports"}, {SourceID: "A", TargetID: "F", Relation: "contains"}}
	fresh := &fakeFreshener{graph: graph.New(units, edges)}
	store := &fakeSearchStore{code: []core.Candidate{{ID: "A", Type: "function", Path: "api.go", Symbol: "api.HandleWebhook", Content: "func HandleWebhook()", Weight: 1}}}
	result, err := New(Config{ProjectID: "p", Freshener: fresh, Store: store, Embedder: fakeEmbedder{}}).Retrieve(
		context.Background(), core.SearchRequest{Question: "webhook"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 1 || result.Candidates[0].ID != "A" {
		t.Fatalf("candidates = %+v", result.Candidates)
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
	want := []string{"73 additional index warnings omitted", "excluded-000", "excluded-001", "excluded-002", "excluded-003", "excluded-004", "excluded-005", "excluded-006"}
	if !reflect.DeepEqual(result.Warnings, want) {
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

func TestRetrieveRouteIntentTreatsSQLAndRabbitMQAsQualifiers(t *testing.T) {
	store := &fakeSearchStore{docs: []core.Candidate{
		{ID: "webhook", Type: "doc", Extension: ".sql", Path: "db/075_webhook.up.sql", Content: "CREATE TABLE webhook_deliveries", Weight: 1},
		{ID: "generic", Type: "doc", Extension: ".sql", Path: "db/074_customer.up.sql", Content: "CREATE TABLE customers", Weight: 1},
	}}
	result, err := New(Config{ProjectID: "p", Freshener: &fakeFreshener{}, Store: store, Embedder: fakeEmbedder{}}).Retrieve(
		context.Background(), core.SearchRequest{Question: "webhook HTTP routes RabbitMQ consumer SQL migrations"}, nil)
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
	if result.Generation != 9 || result.Origin.Path != "api.go" || result.Origin.Symbol != "Handle" || len(result.Matches) != 1 || embed.calls != 0 {
		t.Fatalf("impact = %+v, embed calls = %d", result, embed.calls)
	}
}

func TestImpactSerializesOnlyLocations(t *testing.T) {
	units := []core.CodeUnit{
		{ID: "A", Name: "Handle", QualifiedName: "api.Handle", Kind: "function", Path: "api.go", Source: "func Handle() {}", StartLine: 2, EndLine: 2},
		{ID: "B", Name: "Serve", QualifiedName: "server.Serve", Kind: "function", Path: "server.go", Source: "func Serve() {}", StartLine: 4, EndLine: 4},
		{ID: "F", Name: "api.go", QualifiedName: "api.go", Kind: "file", Path: "api.go", Source: "package api", StartLine: 1, EndLine: 20},
	}
	fresh := &fakeFreshener{graph: graph.New(units, []core.CodeEdge{
		{SourceID: "A", TargetID: "B", Relation: "calls"},
		{SourceID: "F", TargetID: "A", Relation: "contains"},
	})}
	result, err := New(Config{ProjectID: "p", Freshener: fresh, Store: &fakeSearchStore{}}).Impact(
		context.Background(), core.ImpactRequest{Symbol: "api.Handle", Direction: graph.Both, Depth: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Matches) != 1 || result.Matches[0].Symbol != "server.Serve" {
		t.Fatalf("impact contains structural nodes: %+v", result.Matches)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{`"content"`, `"id"`, `"type"`, `"file_hash"`, `"score"`, `"weight"`} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("impact contains %s: %s", forbidden, encoded)
		}
	}
}

func TestImpactHonorsOutputBudget(t *testing.T) {
	units := []core.CodeUnit{{ID: "origin", Name: "Handle", QualifiedName: "api.Handle", Path: "api.go", StartLine: 2, EndLine: 2}}
	edges := []core.CodeEdge{}
	for index := range 100 {
		id := fmt.Sprintf("target-%03d", index)
		units = append(units, core.CodeUnit{ID: id, Name: "Consumer", QualifiedName: "consumer.Consumer", Path: fmt.Sprintf("internal/application/consumer/%03d.go", index), StartLine: 10, EndLine: 20})
		edges = append(edges, core.CodeEdge{SourceID: "origin", TargetID: id, Relation: "calls"})
	}
	fresh := &fakeFreshener{graph: graph.New(units, edges)}
	result, err := New(Config{ProjectID: "p", Freshener: fresh, Store: &fakeSearchStore{}, MaxTokens: 3500}).Impact(
		context.Background(), core.ImpactRequest{Symbol: "api.Handle", Direction: graph.Downstream, Depth: 1, MaxTokens: 256}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Budget.Truncated || result.Budget.Requested != 256 || result.Budget.Used > 256 || len(result.Matches) >= 100 {
		t.Fatalf("impact = %+v", result)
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
	want := []string{"excluded-000", "excluded-001", "excluded-002", "excluded-003", "excluded-004", "excluded-005", "excluded-006", "73 additional index warnings omitted"}
	if !reflect.DeepEqual(result.Warnings, want) {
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
	code, docs, vectors  []core.Candidate
	codeLimit, docsLimit int
	vectorErr            error
	paths                []string
	query                string
}

func (s *fakeSearchStore) SearchCode(_ context.Context, _ string, query, _ string, paths []string, limit int) ([]core.Candidate, error) {
	s.codeLimit = limit
	s.paths = append([]string(nil), paths...)
	s.query = query
	return append([]core.Candidate(nil), s.code...), nil
}

func (s *fakeSearchStore) SearchDocsFTS(_ context.Context, _ string, _ string, paths []string, limit int) ([]core.Candidate, error) {
	s.docsLimit = limit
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
