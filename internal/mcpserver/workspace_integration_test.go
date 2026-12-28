//go:build integration

package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/project"
	"github.com/scip-code/scip/bindings/go/scip"
	"google.golang.org/protobuf/proto"
)

func workspaceClient(t *testing.T, roots map[string]string, contracts ...map[string]string) *mcp.ClientSession {
	return connectWorkspace(t, roots, nil, contracts...)
}

func connectWorkspace(t *testing.T, roots map[string]string, options *mcp.ClientOptions, contracts ...map[string]string) *mcp.ClientSession {
	return connectIndexedWorkspace(t, roots, options, nil, contracts...)
}

func connectIndexedWorkspace(t *testing.T, roots map[string]string, options *mcp.ClientOptions, overlays map[string]string, contracts ...map[string]string) *mcp.ClientSession {
	return configuredWorkspace(t, roots, options, overlays, nil, contracts...)
}
func configuredWorkspace(t *testing.T, roots map[string]string, options *mcp.ClientOptions, overlays, env map[string]string, contracts ...map[string]string) *mcp.ClientSession {
	t.Helper()
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("requires disposable ClickHouse")
	}
	var repos []map[string]string
	for id, root := range roots {
		repo := map[string]string{"id": id, "root": root}
		if overlays[id] != "" {
			repo["scip"] = overlays[id]
		}
		repos = append(repos, repo)
	}
	raw, err := json.Marshal(map[string]any{"repositories": repos, "contracts": contracts})
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "workspace.json")
	if err := os.WriteFile(cfg, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ws, err := app.OpenWorkspace(cfg, func(key string) (string, bool) {
		if v, ok := env[key]; ok {
			return v, true
		}
		v, ok := map[string]string{"CODEWEFT_CLICKHOUSE_DSN": dsn, "CODEWEFT_MODE": "direct"}[key]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	server := New(Services{Workspace: ws})
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	client, err := mcp.NewClient(&mcp.Implementation{Name: "workspace-test", Version: "test"}, options).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return client
}

func expectRefusal(t *testing.T, client *mcp.ClientSession, name string, args map[string]any) {
	t.Helper()
	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err == nil && !result.IsError {
		t.Errorf("accepted %s %+v", name, args)
	}
}

func TestWorkspaceNavigation(t *testing.T) {
	parent := t.TempDir()
	roots := map[string]string{"server": filepath.Join(parent, "api"), "client": filepath.Join(parent, "web")}
	for _, root := range roots {
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		sourceFiles(t, root, map[string]string{"api/same.ts": "export function target(){}\nexport function second(){target()}\n"})
	}
	client := workspaceClient(t, roots)
	ids := []string{"client", "server"}
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"repository_ids": ids, "question": "target", "max_tokens": 256}, &result)
	if result.Coverage == nil || result.Budget.Truncated != slices.Contains(result.Coverage.Missing, "search/truncated") {
		t.Fatal(result.Coverage)
	}
	if len(result.Evidence) < 2 || result.Budget.Used > 256 || result.Evidence[0].RepositoryID == result.Evidence[1].RepositoryID {
		t.Fatalf("coverage %+v", result)
	}
	for _, e := range result.Evidence {
		want := filepath.Base(roots[e.RepositoryID]) + "/api/same.ts"
		if e.ReadPath != want || e.Path != "api/same.ts" {
			t.Fatal(e)
		}
		args := map[string]any{"repository_ids": ids, "origin_repository_id": e.RepositoryID, "direction": "both", "depth": 1, "read_path": e.ReadPath}
		var r core.ImpactResult
		callTool(t, client, "impact_analysis", args, &r)
		if r.Origin.Path != e.Path || r.Origin.ReadPath != want || r.Origin.RepositoryID != e.RepositoryID {
			t.Fatal(r)
		}
		args["origin_repository_id"] = map[string]string{"client": "server", "server": "client"}[e.RepositoryID]
		expectRefusal(t, client, "impact_analysis", args)
		args["origin_repository_id"] = e.RepositoryID
		args["path"] = e.Path
		expectRefusal(t, client, "impact_analysis", args)
		delete(args, "path")
		for _, bad := range []string{"other/api/same.ts", "api/../web/api/same.ts", "/tmp/private.ts", "api//same.ts", "api/./same.ts"} {
			args["read_path"] = bad
			expectRefusal(t, client, "impact_analysis", args)
		}
	}
	var single core.ImpactResult
	callTool(t, client, "impact_analysis", map[string]any{"repository_ids": []string{"server"}, "origin_repository_id": "server", "symbol": "target", "direction": "upstream", "depth": 1}, &single)
	if len(single.Matches) == 0 || single.Matches[0].ReadPath != "api/api/same.ts" {
		t.Fatal(single)
	}
}

func TestWorkspaceSCIP(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{"a.ts": "export function readValue(){return 1}\n", "b.ts": "import {readValue} from './a';\nexport function pass(){return readValue}\n"}
	sourceFiles(t, root, files)
	const sym = "scip-typescript npm client 1.0.0 a/readValue()."
	data, err := proto.Marshal(&scip.Index{Documents: []*scip.Document{
		{RelativePath: "a.ts", Text: files["a.ts"], Occurrences: []*scip.Occurrence{{Range: []int32{0, 16, 25}, Symbol: sym, SymbolRoles: 1}}},
		{RelativePath: "b.ts", Text: files["b.ts"], Occurrences: []*scip.Occurrence{{Range: []int32{1, 30, 39}, Symbol: sym}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "index.scip")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	client := connectIndexedWorkspace(t, map[string]string{"web": root}, nil, map[string]string{"web": path})
	query := func() bool {
		var out core.ImpactResult
		callTool(t, client, "impact_analysis", map[string]any{"repository_ids": []string{"web"}, "origin_repository_id": "web", "path": "a.ts", "direction": "upstream", "depth": 1}, &out)
		for _, m := range out.Matches {
			if m.Resolution == "scip" && m.Relation == "references" && m.Path == "b.ts" && m.CallLine == 0 {
				return true
			}
		}
		return false
	}
	if !query() {
		t.Fatal("reference missing")
	}
	sourceFiles(t, root, map[string]string{"b.ts": "export function pass(){return 42}\n"})
	if query() {
		t.Fatal("stale reference")
	}
}

func TestWorkspaceReviewedHandler(t *testing.T) {
	web, api := t.TempDir(), t.TempDir()
	sourceFiles(t, web, map[string]string{"client.ts": "export function current(){return fetch('/api/current/')}\n"})
	body := "class Profiles:\n    def current(self): return 42\n"
	sourceFiles(t, api, map[string]string{"views.py": body})
	symbol := "views.Profiles.current"
	client := workspaceClient(t, map[string]string{"web": web, "api": api}, map[string]string{"consumer": "web", "provider": "api", "method": "GET", "route": "/api/current/", "handler": symbol, "file_hash": fmt.Sprintf("%x", sha256.Sum256([]byte(body)))})
	check := func(repo, name, peer string) {
		t.Helper()
		var got core.ImpactResult
		callTool(t, client, "impact_analysis", map[string]any{"repository_ids": []string{"api", "web"}, "origin_repository_id": repo, "symbol": name, "depth": 1, "direction": "both"}, &got)
		for _, m := range got.Matches {
			if m.RepositoryID != repo {
				if peer == "" || m.Resolution != "manual" || m.Symbol != peer {
					t.Fatal(m)
				}
				return
			}
		}
		if peer != "" {
			t.Fatalf("missing %s %+v", peer, got)
		}
	}
	check("web", "current", symbol)
	check("api", symbol, "current")
	sourceFiles(t, api, map[string]string{"views.py": body + "# changed\n"})
	check("web", "current", "")
	check("api", symbol, "")
}

func TestWorkspaceImpactByPathWithDuplicateSymbols(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"client.ts": "export function submit() {}\n",
		"server.ts": "export function submit() {}\r\n",
	})
	client := workspaceClient(t, map[string]string{"app": root})
	args := map[string]any{"repository_ids": []string{"app"}, "origin_repository_id": "app", "direction": "both", "depth": 1, "symbol": "submit"}
	rejected, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "impact_analysis", Arguments: args})
	if err != nil || !rejected.IsError || !strings.Contains(rejected.Content[0].(*mcp.TextContent).Text, "#symbol") {
		t.Fatalf("ambiguous origin: %+v %v", rejected, err)
	}
	args["symbol"] = "server.ts#submit"
	var exact core.ImpactResult
	callTool(t, client, "impact_analysis", args, &exact)
	if exact.Origin.Symbol != "submit" || exact.Origin.Path != "server.ts" {
		t.Fatalf("%+v", exact)
	}
	delete(args, "symbol")
	args["path"] = "server.ts"
	var impact core.ImpactResult
	callTool(t, client, "impact_analysis", args, &impact)
	if impact.Origin.Path != "server.ts" || impact.Origin.EndLine != 1 || impact.Origin.Generation == 0 {
		t.Fatalf("unexpected file origin: %+v", impact.Origin)
	}
}

func TestWorkspaceScope(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	sourceFiles(t, b, map[string]string{"private.ts": "export function secret(){}"})
	if err := os.Symlink(b, filepath.Join(a, "link")); err != nil {
		t.Fatal(err)
	}
	client := workspaceClient(t, map[string]string{"a": a, "b": b})
	for _, ids := range [][]string{nil, {}, {"absent"}, {"a", "a"}, {"a", "../b"}} {
		expectRefusal(t, client, "search_context", map[string]any{"repository_ids": ids, "question": "secret"})
	}
	for _, p := range []string{"../b", "link/private.ts", filepath.Join(b, "private.ts")} {
		expectRefusal(t, client, "search_context", map[string]any{"repository_ids": []string{"a"}, "paths": []string{p}, "question": "secret"})
	}
	var r core.ContextResult
	callTool(t, client, "search_context", map[string]any{"repository_ids": []string{"a"}, "question": "secret"}, &r)
	if r.Coverage == nil || r.Coverage.Status != "incomplete" || len(r.Evidence) != 0 || len(r.Repositories) != 1 || r.Repositories[0].RepositoryID != "a" {
		t.Fatalf("unselected evidence: %+v", r)
	}
	legacy := directStoreClient(t, a)
	expectRefusal(t, legacy, "search_context", map[string]any{"repository_ids": []string{"b"}, "question": "secret"})
	var single core.ContextResult
	callTool(t, legacy, "search_context", map[string]any{"question": "secret"}, &single)
	if single.Coverage != nil || len(single.Evidence) != 0 || len(single.Repositories) != 0 {
		t.Fatal("legacy discovered sibling")
	}
}

func TestWorkspaceRefreshIsolation(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, r := range []string{a, b} {
		sourceFiles(t, r, map[string]string{"a.ts": "export function action(){}"})
	}
	client := workspaceClient(t, map[string]string{"a": a, "b": b})
	ids := []string{"a", "b"}
	expectRefusal(t, client, "refresh_index", map[string]any{"repository_ids": []string{"a", "ghost"}, "mode": "full"})
	var status, refresh, after struct {
		Repositories []struct {
			RepositoryID string           `json:"repository_id"`
			Status       core.IndexStatus `json:"status"`
			Refresh      core.SyncResult  `json:"refresh"`
		}
	}
	callTool(t, client, "index_status", map[string]any{"repository_ids": ids}, &status)
	if len(status.Repositories) != 2 || status.Repositories[0].Status.ActiveGeneration != 0 {
		t.Fatal("invalid selection wrote a generation")
	}
	callTool(t, client, "refresh_index", map[string]any{"mode": "full", "repository_ids": []string{"b"}}, &refresh)
	if len(refresh.Repositories) != 1 || refresh.Repositories[0].RepositoryID != "b" || refresh.Repositories[0].Refresh.Changed != 1 {
		t.Fatalf("refresh %+v", refresh)
	}
	callTool(t, client, "index_status", map[string]any{"repository_ids": ids}, &after)
	if after.Repositories[0].Status.ActiveGeneration != 0 || after.Repositories[1].Status.ActiveGeneration == 0 {
		t.Fatalf("status %+v", after)
	}
	if err := os.Rename(b, filepath.Join(t.TempDir(), "gone")); err != nil {
		t.Fatal(err)
	}
	var out core.ContextResult
	callTool(t, client, "search_context", map[string]any{"repository_ids": ids, "question": "action"}, &out)
	if len(out.Evidence) != 1 || out.Evidence[0].RepositoryID != "a" || out.Repositories[1].State != "unavailable" || out.Freshness.State != "partial" {
		t.Fatalf("partial %+v", out)
	}
}

func TestWorkspaceImpact(t *testing.T) {
	web, api, other := t.TempDir(), t.TempDir(), t.TempDir()
	for _, r := range []string{web, other} {
		sourceFiles(t, r, map[string]string{"client.ts": "export function listOrders() {return fetch('/api/orders')}\nexport function addOrder() {return fetch('/api/orders',{method:'POST'})}\n"})
	}
	sourceFiles(t, api, map[string]string{"app/api/orders/route.ts": "export function GET(){}\nexport function POST(){}\n"})
	client := workspaceClient(t, map[string]string{"web": web, "api": api, "other": other}, map[string]string{"consumer": "web", "provider": "api", "method": "GET", "route": "/api/orders"})
	args := map[string]any{"repository_ids": []string{"api", "web", "other"}, "symbol": "listOrders", "direction": "both", "depth": 1}
	expectRefusal(t, client, "impact_analysis", args)
	args["origin_repository_id"] = "absent"
	expectRefusal(t, client, "impact_analysis", args)
	args["origin_repository_id"] = "web"
	var out core.ImpactResult
	callTool(t, client, "impact_analysis", args, &out)
	if len(out.Matches) != 1 || out.Origin.RepositoryID != "web" || out.Origin.Generation == 0 || out.Matches[0].RepositoryID != "api" || out.Matches[0].Generation == 0 || out.Matches[0].Symbol != "GET /api/orders" || out.Matches[0].Direction != "downstream" || out.Matches[0].Resolution != "contract" || out.Matches[0].Content != "" {
		t.Fatalf("downstream %+v", out)
	}
	if out.Coverage == nil || !slices.Equal(out.Coverage.Missing, []string{"impact/upstream", "other/contract"}) {
		t.Fatal(out.Coverage)
	}
	args["repository_ids"] = []string{"web", "api"}
	out = core.ImpactResult{}
	args["direction"] = "upstream"
	args["origin_repository_id"] = "api"
	args["symbol"] = "GET /api/orders"
	callTool(t, client, "impact_analysis", args, &out)
	if len(out.Matches) != 1 || out.Matches[0].RepositoryID != "web" || out.Matches[0].Symbol != "listOrders" {
		t.Fatalf("upstream %+v", out)
	}
	if out.Coverage == nil || out.Coverage.Status != "covered" {
		t.Fatal(out.Coverage)
	}
	args["repository_ids"] = []string{"api", "other"}
	callTool(t, client, "impact_analysis", args, &out)
	if len(out.Matches) != 0 {
		t.Fatalf("unmapped caller %+v", out)
	}
	if !slices.Equal(out.Coverage.Missing, []string{"impact/upstream", "other/contract"}) {
		t.Fatal(out.Coverage)
	}
	args["repository_ids"] = []string{"api", "web"}
	sourceFiles(t, web, map[string]string{"client.ts": "export function listOrders() {return fetch('/api/orders',{method:'POST'})}\n"})
	callTool(t, client, "impact_analysis", args, &out)
	if len(out.Matches) != 0 {
		t.Fatalf("wrong method %+v", out)
	}
}

func TestWorkspaceRechecksAfterSlowPeer(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, r := range []string{a, b} {
		sourceFiles(t, r, map[string]string{"a.ts": "export function current(){}"})
	}
	client := workspaceClient(t, map[string]string{"a": a, "b": b})
	lock, err := project.LockWriter(t.Context(), b)
	if err != nil {
		t.Skip("writer lock unavailable")
	}
	defer lock.Close()
	type response struct {
		result *mcp.CallToolResult
		err    error
	}
	done := make(chan response, 1)
	go func() {
		r, e := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_context", Arguments: map[string]any{"question": "current", "repository_ids": []string{"a", "b"}}})
		done <- response{r, e}
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("healthy repository failed to index while a peer was blocked")
		}
		var status app.IndexReport
		callTool(t, client, "index_status", map[string]any{"repository_ids": []string{"a"}}, &status)
		if len(status.Repositories) != 1 || status.Repositories[0].Status == nil {
			t.Fatalf("missing repository status: %+v", status)
		}
		if status.Repositories[0].Status.ActiveGeneration > 0 {
			break
		}
	}
	sourceFiles(t, a, map[string]string{"a.ts": "export function removed(){}"})
	lock.Close()
	reply := <-done
	if reply.err != nil || reply.result.IsError {
		t.Fatalf("search failed %+v", reply)
	}
	raw, _ := json.Marshal(reply.result.StructuredContent)
	var out core.ContextResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Repositories[0].State != "pending" || len(out.Evidence) != 1 || out.Evidence[0].RepositoryID != "b" {
		t.Fatalf("stale after waiting: %+v", out)
	}
}

func TestWorkspaceBoundedSearch(t *testing.T) {
	ids := []string{"a", "b", "c"}
	roots := map[string]string{}
	for _, id := range ids {
		root := t.TempDir()
		roots[id] = root
		sourceFiles(t, root, map[string]string{"same.ts": "export function target(){}"})
		lock, err := project.LockWriter(t.Context(), root)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
	}
	started := make(chan string, 3)
	client := connectWorkspace(t, roots, &mcp.ClientOptions{ProgressNotificationHandler: func(_ context.Context, r *mcp.ProgressNotificationClientRequest) {
		if strings.Contains(r.Params.Message, " selected:") {
			started <- r.Params.Message
		}
	}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "search_context", Arguments: map[string]any{"repository_ids": ids, "question": "target"}, Meta: mcp.Meta{"progressToken": "bounded"}})
		done <- err
	}()
	for range 2 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("two repositories did not start")
		}
	}
	select {
	case <-started:
		t.Fatal("third repository started while two were waiting")
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled search succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled search did not exit")
	}
}

func TestWorkspaceCollisions(t *testing.T) {
	roots := map[string]string{"west": t.TempDir(), "east": t.TempDir()}
	for _, root := range roots {
		sourceFiles(t, root, map[string]string{"src/index.ts": "export function confirmOrder() {}\n"})
	}
	client := workspaceClient(t, roots)
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"repository_ids": []string{"west", "east"}, "question": "confirmOrder", "max_tokens": 256}, &result)
	if len(result.Repositories) != 2 || len(result.Evidence) != 2 || result.Budget.Used > 256 || result.Evidence[0].ID == result.Evidence[1].ID {
		t.Fatalf("collision: %+v", result)
	}
	for n, id := range []string{"east", "west"} {
		e := result.Evidence[n]
		if e.RepositoryID != id || e.Generation == 0 || e.Generation != result.Repositories[n].Generation || e.Symbol != "confirmOrder" || e.Path != "src/index.ts" {
			t.Errorf("evidence: %+v", e)
		}
	}
}

func TestWorkspaceInferredHTTP(t *testing.T) {
	web, api := t.TempDir(), t.TempDir()
	sourceFiles(t, web, map[string]string{"client.ts": "export function update<T>(id:string){const url=`/api/v2/orders/${id}`;return resource.post<T>(url)}"})
	sourceFiles(t, api, map[string]string{"urls.py": "router.register(r'orders', OrderViewSet)\n", "views.py": "class OrderViewSet:\n    @action(detail=False, methods=['POST'], url_path='(?P<key>[^/.]+)')\n    def change(self): pass\n"})
	client := workspaceClient(t, map[string]string{"web": web, "api": api})
	check := func(repo, symbol, dir, want string) {
		t.Helper()
		var got core.ImpactResult
		callTool(t, client, "impact_analysis", map[string]any{"repository_ids": []string{"web", "api"}, "origin_repository_id": repo, "symbol": symbol, "depth": 1, "direction": dir}, &got)
		if got.Coverage.Status != "incomplete" {
			t.Fatal(got.Coverage)
		}
		for _, m := range got.Matches {
			if m.RepositoryID != repo {
				if m.Resolution != "inferred" || m.Relation != "http_candidate" || m.Symbol != want {
					t.Fatal(m)
				}
				return
			}
		}
		if want != "" {
			t.Fatal(got)
		}
	}
	check("web", "update", "downstream", "views.OrderViewSet.change")
	check("api", "views.OrderViewSet.change", "upstream", "update")
	check("web", "update", "upstream", "")
	sourceFiles(t, api, map[string]string{"urls.py": "router.register('other', OrderViewSet)\n"})
	check("web", "update", "downstream", "")
}

func TestWorkspaceFlow(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"orders.py": "class Batch:\n    def key(self, row): return row.account\n    def add(self, row):\n        k = self.key(row)\n        return self.groups.get(k)\n\ndef collect(row):\n    bucket = Batch()\n    bucket.add(row)\n",
		"values.ts": "function build(){return 1}\nfunction persist(n:number){}\nexport function run(){const data=build();const copy=data;persist(copy)}\nexport function reset(){let data=build();data=0;persist(data)}",
	})
	client := workspaceClient(t, map[string]string{"api": root})
	get := func(symbol string, depth int, dir string) map[string]string {
		var r core.ImpactResult
		callTool(t, client, "impact_analysis", map[string]any{"repository_ids": []string{"api"}, "origin_repository_id": "api", "symbol": symbol, "depth": depth, "direction": dir}, &r)
		flows := map[string]string{}
		for _, m := range r.Matches {
			if m.Flow != "" {
				flows[m.Symbol] = m.Flow
			}
			if m.Relation == "data_flow" && (m.Resolution != "inferred" || m.CallLine != 0) {
				t.Fatal(m)
			}
		}
		return flows
	}
	if m := get("collect", 2, "downstream"); m["orders.Batch.key"] != "group_key" || m["orders.Batch.add"] != "receiver" {
		t.Fatal(m)
	}
	if m := get("collect", 1, "downstream"); m["orders.Batch.key"] != "" {
		t.Fatal(m)
	}
	if m := get("run", 1, "both"); m["build"] != "returns_to:persist" || m["persist"] != "receives_from:build" {
		t.Fatal(m)
	}
	if len(get("reset", 1, "both"))+len(get("run", 1, "upstream")) != 0 {
		t.Fatal("spurious flow")
	}
}

func TestWorkspaceCompactDictionary(t *testing.T) {
	t.Setenv("CODEWEFT_COMPACT", "true")
	a, b := t.TempDir(), t.TempDir()
	for _, root := range []string{a, b} {
		sourceFiles(t, root, map[string]string{"two words.ts": "export function target(){}\nexport function invoke(){target()}\n"})
	}
	client := workspaceClient(t, map[string]string{"a": a, "b": b})
	t.Setenv("CODEWEFT_COMPACT", "")
	args := map[string]any{"repository_ids": []string{"a", "b"}, "question": "target invoke", "include_hashes": true}
	r, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_context", Arguments: args})
	if err != nil || r.IsError {
		t.Fatal(err, r)
	}
	body := r.Content[0].(*mcp.TextContent).Text
	raw, _ := json.Marshal(r.StructuredContent)
	var parsed core.ContextResult
	if json.Unmarshal(raw, &parsed) != nil || len(parsed.Evidence) < 4 || len(body) >= len(raw) || strings.Count(body, "path=\"two words.ts\"") != 2 || strings.Count(body, "hash=") != 2 || !strings.Contains(body, "coverage=") {
		t.Fatal(body, string(raw))
	}
	r, err = client.CallTool(t.Context(), &mcp.CallToolParams{Name: "impact_analysis", Arguments: map[string]any{"repository_ids": []string{"a", "b"}, "origin_repository_id": "a", "symbol": "target", "direction": "upstream", "depth": 1}})
	if err != nil || r.IsError {
		t.Fatal(err, r)
	}
	body = r.Content[0].(*mcp.TextContent).Text
	for _, want := range []string{"origin F1:", "match F1:", "call_line=2", "b/contract", "coverage=incomplete", "resolution=local"} {
		if !strings.Contains(body, want) {
			t.Fatal(want, body)
		}
	}
}

func TestWorkspaceAdaptiveRechecksAfterFailure(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{"entry.ts": "export function updateInvoice(){}\nexport function readInvoice(){updateInvoice()}\n"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := os.WriteFile(filepath.Join(root, "entry.ts"), []byte("export function changed(){}"), 0600); err != nil {
			t.Error(err)
		}
		w.WriteHeader(503)
	}))
	defer srv.Close()
	client := configuredWorkspace(t, map[string]string{"api": root}, nil, nil, map[string]string{"CODEWEFT_WORKSPACE_ADAPTIVE": "true", "CODEWEFT_CHAT_PROVIDER": "openai", "CODEWEFT_CHAT_BASE_URL": srv.URL})
	var out core.ContextResult
	callTool(t, client, "search_context", map[string]any{"repository_ids": []string{"api"}, "intent": "change", "question": "updateInvoice readInvoice"}, &out)
	if len(out.Evidence) > 0 || out.Timing.ModelTurns != 1 || out.Freshness.State != "partial" || out.Coverage.Status != "incomplete" || len(out.Warnings) == 0 {
		t.Fatal(out)
	}
}

func TestWorkspaceHelperNotTest(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{"view.ts": "export function confirmAddress(){}\n", "view.test.ts": "function confirmAddressDialog(){}\n"})
	client := workspaceClient(t, map[string]string{"web": root})
	var result core.ContextResult
	callTool(t, client, "search_context", map[string]any{"repository_ids": []string{"web"}, "question": "confirmAddress confirmAddressDialog", "intent": "change"}, &result)
	if result.Coverage == nil || !slices.Contains(result.Coverage.Missing, "web/test") || slices.Contains(result.Coverage.Missing, "web/code") {
		t.Fatal(result)
	}
	for _, e := range result.Evidence {
		if e.Role == "test" {
			t.Fatal(e)
		}
	}
}
