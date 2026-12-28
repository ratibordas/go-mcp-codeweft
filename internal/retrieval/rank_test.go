package retrieval

import (
	"strings"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
)

func TestPrioritizeWorkspace(t *testing.T) {
	items := []core.Evidence{{Symbol: "OtherRule"}, {Symbol: "previewRuleRestore"}, {Symbol: "applyRuleRestore"}, {Symbol: "RuleRestoreForm"}, {Symbol: "other"}}
	PrioritizeWorkspace("rule Rule restore applyRuleRestore", items)
	for i, want := range []string{"applyRuleRestore", "previewRuleRestore", "RuleRestoreForm", "OtherRule", "other"} {
		if items[i].Symbol != want {
			t.Fatal(items)
		}
	}
}

func TestExtractTermsFindsPathsAndSymbols(t *testing.T) {
	got := extractTerms("Add \"docs/API guide.md\" under # API Guide for crm.UserService.GetUser and user_id in src/http.tsx")
	want := []string{"docs/API guide.md", "crm.UserService.GetUser", "user_id", "src/http.tsx", "GetUser", "UserService", "API Guide"}
	for _, term := range want {
		if !contains(got, term) {
			t.Fatalf("missing %q in %v", term, got)
		}
	}
}

func TestExtractTermsKeepsLowercaseCodeLiterals(t *testing.T) {
	got := extractTerms("Find the webhook endpoint and webhooks routes")
	for _, term := range []string{"webhook", "endpoint", "webhooks", "routes"} {
		if !contains(got, term) {
			t.Fatalf("missing %q in %v", term, got)
		}
	}
	if russian := extractTerms("Где находится endpoint вебхуков?"); !contains(russian, "вебхуков") || !contains(russian, "endpoint") {
		t.Fatalf("multilingual code literals missing in %v", russian)
	}
}

func TestLiteralFormsIncludeCodeVocabularyRoots(t *testing.T) {
	for term, want := range map[string]string{
		"DTOs":       "dto",
		"publishers": "publish",
		"consumers":  "consume",
		"handlers":   "handle",
		"migrations": "migrate",
	} {
		if got := literalForms(term); !contains(got, want) {
			t.Fatalf("literalForms(%q) = %v, missing %q", term, got, want)
		}
	}
}

func TestRankingQueryUsesCodeVocabularyRoots(t *testing.T) {
	got := strings.Fields(rankingQuery([]string{"webhook", "DTOs", "publishers"}, "webhook"))
	for _, want := range []string{"webhook", "dto", "publish"} {
		if !contains(got, want) {
			t.Fatalf("ranking query terms = %v, missing %q", got, want)
		}
	}
}

func TestFullTextQueryKeepsTheSubjectOnly(t *testing.T) {
	question := "Find the complete webhook implementation: HTTP routes, handlers, service methods, domain models, DTOs and payloads, repositories, RabbitMQ publishers and consumers, SQL migrations, and tests"
	if got := fullTextQuery(extractTerms(question), question); got != "webhook" {
		t.Fatalf("full text query = %q, want webhook", got)
	}
}

func TestMaxTokensDefaultsAndClamps(t *testing.T) {
	if normalizedMaxTokens(0) != 3500 || normalizedMaxTokens(1) != 256 || normalizedMaxTokens(20_000) != 12_000 {
		t.Fatal("max token bounds changed")
	}
}

func TestRRFKeepsExactSymbolFirst(t *testing.T) {
	lists := [][]core.Candidate{
		{{ID: "C1", Symbol: "GetUser", Match: "exact_symbol", Weight: 1}, {ID: "C2", Weight: 1}},
		{{ID: "C2", Weight: 1}, {ID: "C1", Symbol: "GetUser", Weight: 1}},
	}
	got := rank(lists, []string{"GetUser"})
	if got[0].ID != "C1" {
		t.Fatalf("exact symbol lost priority: %+v", got)
	}
}

func TestRankBoostsWebhookPathsAndRouteDeclarations(t *testing.T) {
	got := rank([][]core.Candidate{{
		{ID: "noise", Path: "internal/application/controllers/customer.go", Symbol: "controllers.CustomerController.RegisterRoutes", Content: "customers.GET(\"\", controller.List)", Weight: 1},
		{ID: "service", Path: "internal/application/services/webhook/service.go", Symbol: "webhook.Service", Content: "type Service struct{}", Weight: 1},
		{ID: "route", Path: "internal/application/controllers/base.go", Symbol: "controllers.Api.init", Content: "webhooks := brands.Group(\"/webhooks\")\nwebhooks.GET(\"\", controller.List)", Weight: 1},
	}}, extractTerms("webhook endpoint routes"))

	if got[0].ID != "route" || got[1].ID != "service" {
		t.Fatalf("ranked candidates = %+v", got)
	}
}

func TestRouteDeclarationRequiresAPathLiteral(t *testing.T) {
	if routeDeclaration(`received = r.Header.Get("Authorization")`) {
		t.Fatal("HTTP header access was classified as a route")
	}
	if !routeDeclaration(`webhooks.POST("/redrive", controller.Redrive)`) {
		t.Fatal("HTTP route was not detected")
	}
}

func TestRankPrefersDirectLocationOverGraphExpansion(t *testing.T) {
	got := rank([][]core.Candidate{
		{{ID: "direct", Path: "internal/application/dto/webhook.go", Symbol: "dto.WebhookCreateRequest", Match: "full_text", Weight: 1}},
		{{ID: "graph", Path: "internal/application/services/webhook/service.go", Symbol: "webhook.NewService", Match: "graph_distance_1", Weight: 1}},
	}, []string{"webhook"})
	if got[0].ID != "direct" {
		t.Fatalf("ranked candidates = %+v", got)
	}
}

func TestRankAddsRequestedFacetMatches(t *testing.T) {
	got := rank([][]core.Candidate{{
		{ID: "generic", Path: "internal/domain/webhook.go", Symbol: "domain.Webhook", Content: "type Webhook struct{}", Weight: 1},
		{ID: "dto", Path: "internal/application/dto/webhook.go", Symbol: "dto.WebhookCreateRequest", Content: "type WebhookCreateRequest struct{}", Weight: 1},
		{ID: "reconnect", Path: "internal/infrastructure/rabbitmq/client.go", Symbol: "rabbitmq.Client.reconnect", Content: "func reconnect()", Weight: 1},
		{ID: "publisher", Path: "internal/infrastructure/rabbitmq/client.go", Symbol: "rabbitmq.Client.PublishWebhookDelivery", Content: "func PublishWebhookDelivery()", Weight: 1},
	}}, extractTerms("webhook DTOs RabbitMQ publishers"))

	if positions := candidatePositions(got); positions["dto"] > positions["generic"] || positions["publisher"] > positions["reconnect"] {
		t.Fatalf("ranked candidates = %+v", got)
	}
}

func TestRankPrefersCanonicalSymbolOverWholeFileDuplicate(t *testing.T) {
	got := rank([][]core.Candidate{{
		{ID: "file", Path: "internal/domain/webhook.go", Symbol: "internal/domain/webhook.go", StartLine: 1, Content: "type Webhook struct{}", Weight: 1},
		{ID: "type", Path: "internal/domain/webhook.go", Symbol: "domain.Webhook", StartLine: 20, Content: "type Webhook struct{}", Weight: 1},
	}}, []string{"webhook"})
	if got[0].ID != "type" {
		t.Fatalf("ranked candidates = %+v", got)
	}
}

func TestFocusCandidateNarrowsDenseLiteralBlock(t *testing.T) {
	candidate := core.Candidate{
		Path: "internal/application/controllers/base.go", StartLine: 390, EndLine: 415,
		Content: strings.Join([]string{
			"before", "before", "before", "before", "before", "before", "before", "before", "before", "before",
			"webhooks := brands.Group(\"/webhooks\")",
			"webhooks.GET(\"\", controller.List)",
			"webhooks.POST(\"\", controller.Create)",
			"after", "after", "after", "after", "after", "after", "after", "after", "after", "after", "after", "after", "after",
		}, "\n"),
	}
	got := focusCandidate(candidate, []string{"webhook", "webhooks", "endpoint"})
	if got.StartLine != 400 || got.EndLine != 402 || strings.Contains(got.Content, "before") || strings.Contains(got.Content, "after") {
		t.Fatalf("focused candidate = %+v", got)
	}
}

func TestRankAppliesWeightsGraphDistanceAndDiversification(t *testing.T) {
	lists := [][]core.Candidate{{
		{ID: "prod", Path: "prod.go", Weight: 1},
		{ID: "test", Path: "prod_test.go", Weight: .6},
		{ID: "decl", Path: "types.d.ts", Weight: .5},
		{ID: "near", Path: "near.go", Match: "graph_distance_1", Weight: 1},
		{ID: "far", Path: "far.go", Match: "graph_distance_2", Weight: 1},
		{ID: "same1", Path: "same.go", Weight: 1},
		{ID: "same2", Path: "same.go", Weight: 1},
		{ID: "same3", Path: "same.go", Weight: 1},
		{ID: "same4", Path: "same.go", Weight: 1},
		{ID: "same5", Path: "same.go", Weight: 1},
		{ID: "other", Path: "other.go", Weight: 1},
	}}
	got := rank(lists, nil)
	if score(got, "prod") <= score(got, "test") || score(got, "test") <= score(got, "decl") {
		t.Fatalf("source weights not applied: %+v", got)
	}
	if score(got, "near") <= score(got, "far") {
		t.Fatalf("graph distance penalty not applied: %+v", got)
	}
	positions := map[string]int{}
	for index, candidate := range got {
		positions[candidate.ID] = index
	}
	if positions["other"] > positions["same5"] {
		t.Fatalf("fifth same-file candidate was not deferred: %+v", got)
	}
}

func TestBudgetKeepsCompleteCandidatesUnderTwelveThousandTokens(t *testing.T) {
	content := strings.Repeat("x", 24_000)
	got := withinCandidateBudget([]core.Candidate{
		{ID: "one", Content: content},
		{ID: "two", Content: content},
		{ID: "three", Content: content},
	}, candidateTokenBudget)
	if len(got) != 2 || got[1].Content != content {
		t.Fatalf("budgeted candidates = %d", len(got))
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func score(values []core.Candidate, id string) float64 {
	for _, value := range values {
		if value.ID == id {
			return value.Score
		}
	}
	return -1
}

func candidatePositions(values []core.Candidate) map[string]int {
	result := make(map[string]int, len(values))
	for index, value := range values {
		result[value.ID] = index
	}
	return result
}

func TestRankWithGraphPreservesExactAndBreaksLexicalTie(t *testing.T) {
	list := []core.Candidate{{ID: "a", Symbol: "Start", Path: "a"}, {ID: "b", Path: "b"}, {ID: "c", Path: "c"}}
	g := graph.New([]core.CodeUnit{{ID: "a", Path: "a"}, {ID: "b", Path: "b"}, {ID: "c", Path: "c"}}, []core.CodeEdge{{SourceID: "a", TargetID: "c", Relation: "calls"}})
	got := rankWithGraph([][]core.Candidate{list}, []string{"Start"}, g, list[:1])
	if len(got) != 3 || got[0].ID != "a" || got[1].ID != "c" {
		t.Fatal(got)
	}
}
