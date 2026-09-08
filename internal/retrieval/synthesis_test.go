package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
)

func TestSynthesisUsesOnlyValidCitationsAndFilesystemEvidence(t *testing.T) {
	root := t.TempDir()
	writeEvidenceFile(t, root, "api.go", "package api\nfunc Handle() {}\n")
	manifest := evidenceManifest(root, "api.go")
	fresh := &contextFreshener{generation: 4, manifest: manifest}
	store := &fakeSearchStore{code: []core.Candidate{{ID: "stable", Type: "code", Path: "api.go", Symbol: "Handle", FileHash: manifest["api.go"].Hash, StartLine: 2, EndLine: 2, Content: "model copy", Weight: 1}}}
	generator := &fakeGenerator{responses: []string{`{"summary":"Use [C1], ignore [X9].","citations":["C1","C1","X9"]}`}}
	result, err := New(Config{ProjectID: "p", Root: root, Freshener: fresh, Store: store, Embedder: fakeEmbedder{}, Generator: generator}).SearchContext(
		context.Background(), core.SearchRequest{Question: "Handle", MaxTokens: 3500}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Summary != "Use [C1], ignore .\nLocations: api.go:2 (Handle) [C1]." || len(result.Evidence) != 1 {
		t.Fatalf("result = %+v", result)
	}
}

func TestSynthesisGeneratorOutageFallsBackToRankedEvidence(t *testing.T) {
	root := t.TempDir()
	writeEvidenceFile(t, root, "api.go", "func Handle() {}\n")
	manifest := evidenceManifest(root, "api.go")
	fresh := &contextFreshener{generation: 2, manifest: manifest}
	store := &fakeSearchStore{code: []core.Candidate{{Type: "code", Path: "api.go", Symbol: "Handle", FileHash: manifest["api.go"].Hash, StartLine: 1, EndLine: 1, Content: "func Handle() {}", Weight: 1}}}
	result, err := New(Config{ProjectID: "p", Root: root, Freshener: fresh, Store: store, Generator: &fakeGenerator{err: errors.New("offline")}}).SearchContext(
		context.Background(), core.SearchRequest{Question: "Handle"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Evidence) != 1 || !containsText(result.Warnings, "offline") {
		t.Fatalf("result = %+v", result)
	}
}

func TestExpansionRunsOnceAndRejectsUnsafeTerms(t *testing.T) {
	root := t.TempDir()
	writeEvidenceFile(t, root, "docs.md", "# Customer\nCreate the handler.\n")
	manifest := evidenceManifest(root, "docs.md")
	store := &expandingStore{candidate: core.Candidate{Type: "doc", Path: "docs.md", Heading: "Customer", FileHash: manifest["docs.md"].Hash, StartLine: 1, EndLine: 2, Content: "Create the handler.", Weight: 1}}
	generator := &fakeGenerator{responses: []string{
		`{"terms":["customer handler","../secret","x; rm","customer handler"]}`,
		`{"summary":"See [D1].","citations":["D1"]}`,
	}}
	result, err := New(Config{ProjectID: "p", Root: root, Freshener: &contextFreshener{manifest: manifest}, Store: store, Generator: generator}).SearchContext(
		context.Background(), core.SearchRequest{Question: "where is it"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if generator.calls != 2 || store.calls.Load() != 4 || len(result.Evidence) != 1 {
		t.Fatalf("calls generator=%d store=%d result=%+v", generator.calls, store.calls.Load(), result)
	}
}

func TestMalformedSynthesisCannotSupplyEvidenceText(t *testing.T) {
	root := t.TempDir()
	writeEvidenceFile(t, root, "docs.md", "trusted quote\n")
	manifest := evidenceManifest(root, "docs.md")
	store := &fakeSearchStore{docs: []core.Candidate{{Type: "doc", Path: "docs.md", Heading: "Trusted", FileHash: manifest["docs.md"].Hash, StartLine: 1, EndLine: 1, Content: "trusted quote", Weight: 1}}}
	generator := &fakeGenerator{responses: []string{`{"summary":"Fake [D1]","citations":["D1"],"quote":"invented"}`}}
	result, err := New(Config{ProjectID: "p", Root: root, Freshener: &contextFreshener{manifest: manifest}, Store: store, Generator: generator}).SearchContext(
		context.Background(), core.SearchRequest{Question: "docs.md"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Evidence) != 1 || result.Evidence[0].Quote != "trusted quote" || result.Summary == "Fake [D1]" {
		t.Fatalf("result = %+v", result)
	}
}

func TestSynthesisWithoutValidCitationsReportsInsufficientEvidence(t *testing.T) {
	root := t.TempDir()
	writeEvidenceFile(t, root, "api.go", "func Unrelated() {}\n")
	manifest := evidenceManifest(root, "api.go")
	store := &fakeSearchStore{code: []core.Candidate{{Type: "code", Path: "api.go", Symbol: "Unrelated", FileHash: manifest["api.go"].Hash, StartLine: 1, EndLine: 1, Content: "func Unrelated() {}", Weight: 1}}}
	generator := &fakeGenerator{responses: []string{`{"summary":"No endpoint exists.","citations":[]}`}}

	result, err := New(Config{ProjectID: "p", Root: root, Freshener: &contextFreshener{manifest: manifest}, Store: store, Generator: generator}).SearchContext(
		context.Background(), core.SearchRequest{Question: "Unrelated endpoint"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Summary != "Local synthesis returned no valid citations. Relevant ranked evidence follows.\nLocations: api.go:1 (Unrelated) [C1]." || !containsText(result.Warnings, "no valid citations") {
		t.Fatalf("result = %+v", result)
	}
}

func TestSynthesisFallbackIdentifiesRouteRegistration(t *testing.T) {
	root := t.TempDir()
	writeEvidenceFile(t, root, "base.go", "package api\nwebhooks := group.Group(\"/webhooks\")\n")
	manifest := evidenceManifest(root, "base.go")
	store := &fakeSearchStore{code: []core.Candidate{{
		Type: "code", Path: "base.go", Symbol: "api.init", FileHash: manifest["base.go"].Hash,
		StartLine: 2, EndLine: 2, Content: `webhooks := group.Group("/webhooks")`, Weight: 1,
	}}}
	generator := &fakeGenerator{responses: []string{`{"summary":"Unknown.","citations":[]}`}}

	result, err := New(Config{ProjectID: "p", Root: root, Freshener: &contextFreshener{manifest: manifest}, Store: store, Generator: generator}).SearchContext(
		context.Background(), core.SearchRequest{Question: "api.init webhook endpoint"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Summary != "HTTP route registration is in base.go:2 (api.init) [C1]. Related ranked evidence follows." {
		t.Fatalf("summary = %q", result.Summary)
	}
}

func TestSynthesisFallbackKeepsOneCanonicalSymbolPerPath(t *testing.T) {
	root := t.TempDir()
	writeEvidenceFile(t, root, "webhook.go", "package webhook\ntype Webhook struct{}\n")
	writeEvidenceFile(t, root, "service.go", "package webhook\ntype Service struct{}\n")
	manifest := evidenceManifest(root, "webhook.go", "service.go")
	store := &fakeSearchStore{code: []core.Candidate{
		{Type: "file", Path: "webhook.go", Symbol: "webhook.go", FileHash: manifest["webhook.go"].Hash, StartLine: 1, EndLine: 2, Content: "package webhook\ntype Webhook struct{}", Weight: 1},
		{Type: "code", Path: "webhook.go", Symbol: "webhook.Webhook", FileHash: manifest["webhook.go"].Hash, StartLine: 2, EndLine: 2, Content: "type Webhook struct{}", Weight: 1},
		{Type: "code", Path: "service.go", Symbol: "webhook.Service", FileHash: manifest["service.go"].Hash, StartLine: 2, EndLine: 2, Content: "type Service struct{}", Weight: 1},
	}}
	generator := &fakeGenerator{responses: []string{`{"summary":"Unknown.","citations":[]}`}}

	result, err := New(Config{ProjectID: "p", Root: root, Freshener: &contextFreshener{manifest: manifest}, Store: store, Generator: generator}).SearchContext(
		context.Background(), core.SearchRequest{Question: "webhook.Webhook"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Evidence) != 2 || result.Evidence[0].Symbol != "webhook.Webhook" || result.Evidence[1].Symbol != "webhook.Service" {
		t.Fatalf("evidence = %+v", result.Evidence)
	}
}

func TestFallbackKeepsMultipleCodeSymbolsFromOneFile(t *testing.T) {
	candidates := []core.Candidate{
		{ID: "C1", Type: "method", Path: "client.go", Symbol: "PublishWebhookDelivery"},
		{ID: "C2", Type: "method", Path: "client.go", Symbol: "StartWebhookConsumer"},
		{ID: "C3", Type: "method", Path: "client.go", Symbol: "processWebhookDeliveries"},
	}
	if got := fallbackCitationIDs(candidates, 32); !reflect.DeepEqual(got, []string{"C1", "C2", "C3"}) {
		t.Fatalf("citations = %v", got)
	}
}

func TestFinalBudgetSkipsWholeEvidence(t *testing.T) {
	root := t.TempDir()
	one := strings.Repeat("a", 700)
	two := strings.Repeat("b", 700)
	writeEvidenceFile(t, root, "one.md", one+"\n")
	writeEvidenceFile(t, root, "two.md", two+"\n")
	manifest := evidenceManifest(root, "one.md", "two.md")
	store := &fakeSearchStore{docs: []core.Candidate{
		{Type: "doc", Path: "one.md", Heading: "One", FileHash: manifest["one.md"].Hash, StartLine: 1, EndLine: 1, Content: one, Weight: 1},
		{Type: "doc", Path: "two.md", Heading: "Two", FileHash: manifest["two.md"].Hash, StartLine: 1, EndLine: 1, Content: two, Weight: 1},
	}}
	generator := &fakeGenerator{responses: []string{`{"summary":"Use [D1] and [D2].","citations":["D1","D2"]}`}}
	result, err := New(Config{ProjectID: "p", Root: root, Freshener: &contextFreshener{manifest: manifest}, Store: store, Generator: generator}).SearchContext(
		context.Background(), core.SearchRequest{Question: "one.md", MaxTokens: 256}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Budget.Truncated || len(result.Evidence) != 1 || result.Evidence[0].Quote != one || strings.Contains(result.Summary, "[D2]") {
		t.Fatalf("result = %+v", result)
	}
}

func TestModelSchemasAreValidJSON(t *testing.T) {
	if !json.Valid(expansionSchema) || !json.Valid(synthesisSchema) {
		t.Fatal("model schema is invalid JSON")
	}
}

func TestGroupedCitationMarkersAreValidatedIndividually(t *testing.T) {
	markers := citationMarkers("Use [C1, C2] and reject [X9].")
	if !markers["C1"] || !markers["C2"] || !markers["X9"] {
		t.Fatalf("markers = %v", markers)
	}
	got := removeRejectedMarkers("Use [C1, C2] and reject [X9].", map[string]bool{"C1": true, "C2": true})
	if got != "Use [C1, C2] and reject ." {
		t.Fatalf("summary = %q", got)
	}
}

func TestSynthesisKeepsAtMostOneCitationPerPath(t *testing.T) {
	service := New(Config{Generator: &fakeGenerator{responses: []string{`{"summary":"Use [C1, C2, C3].","citations":["C1","C2","C3"]}`}}})
	_, citations, err := service.synthesize(context.Background(), "webhook", []core.Candidate{
		{ID: "C1", Path: "webhook.go", Symbol: "webhook.Webhook"},
		{ID: "C2", Path: "webhook.go", Symbol: "webhook.Webhook.TableName"},
		{ID: "C3", Path: "service.go", Symbol: "webhook.Service"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(citations, []string{"C1", "C3"}) {
		t.Fatalf("citations = %v", citations)
	}
}

func TestSearchContextSupplementsSparseModelCitations(t *testing.T) {
	root := t.TempDir()
	writeEvidenceFile(t, root, "webhook.go", "package webhook\ntype Webhook struct{}\n")
	writeEvidenceFile(t, root, "service.go", "package webhook\ntype Service struct{}\n")
	manifest := evidenceManifest(root, "webhook.go", "service.go")
	store := &fakeSearchStore{code: []core.Candidate{
		{Type: "code", Path: "webhook.go", Symbol: "webhook.Webhook", FileHash: manifest["webhook.go"].Hash, StartLine: 2, EndLine: 2, Content: "type Webhook struct{}", Weight: 1},
		{Type: "code", Path: "service.go", Symbol: "webhook.Service", FileHash: manifest["service.go"].Hash, StartLine: 2, EndLine: 2, Content: "type Service struct{}", Weight: 1},
	}}
	generator := &fakeGenerator{responses: []string{`{"summary":"Use [C1].","citations":["C1"]}`}}

	result, err := New(Config{ProjectID: "p", Root: root, Freshener: &contextFreshener{manifest: manifest}, Store: store, Generator: generator}).SearchContext(
		context.Background(), core.SearchRequest{Question: "webhook.Webhook"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Evidence) != 2 || !strings.Contains(result.Summary, "webhook.go:2") || !strings.Contains(result.Summary, "service.go:2") {
		t.Fatalf("result = %+v", result)
	}
}

type contextFreshener struct {
	generation uint64
	manifest   map[string]core.FileState
}

func (f *contextFreshener) EnsureFresh(context.Context, []string, core.ProgressSink) (core.SyncResult, error) {
	return core.SyncResult{Generation: f.generation}, nil
}
func (*contextFreshener) Graph() *graph.Graph                   { return nil }
func (f *contextFreshener) Manifest() map[string]core.FileState { return f.manifest }
func (f *contextFreshener) Status() core.IndexStatus {
	return core.IndexStatus{State: "ready", ActiveGeneration: f.generation}
}

type fakeGenerator struct {
	responses []string
	err       error
	calls     int
}

func (g *fakeGenerator) Generate(context.Context, core.GenerateRequest) (string, error) {
	g.calls++
	if g.err != nil {
		return "", g.err
	}
	if len(g.responses) == 0 {
		return "", errors.New("no response")
	}
	response := g.responses[0]
	g.responses = g.responses[1:]
	return response, nil
}

type expandingStore struct {
	candidate core.Candidate
	calls     atomic.Int64
}

func (s *expandingStore) SearchCode(context.Context, string, string, string, []string, int) ([]core.Candidate, error) {
	s.calls.Add(1)
	return nil, nil
}
func (s *expandingStore) SearchDocsFTS(_ context.Context, _, query string, _ []string, _ int) ([]core.Candidate, error) {
	s.calls.Add(1)
	if strings.Contains(query, "customer") {
		return []core.Candidate{s.candidate}, nil
	}
	return nil, nil
}
func (s *expandingStore) SearchDocsVector(context.Context, string, []float32, []string, int) ([]core.Candidate, error) {
	s.calls.Add(1)
	return nil, nil
}

func containsText(values []string, text string) bool {
	for _, value := range values {
		if strings.Contains(value, text) {
			return true
		}
	}
	return false
}
