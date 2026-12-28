package mcpserver

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/testutil"
)

func TestLocalOptionsCallbackIsInferred(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{"write.ts": "function check() {}\nfunction apply(){ const opts={prepare: async () => check(), skip: (check) => check()}; run(opts) }\nfunction other(){ const f = () => check() }\n"})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	got := symbolImpact(t, client, "check")
	if len(got.Matches) != 1 || got.Matches[0].Symbol != "apply" || got.Matches[0].Resolution != "inferred" {
		t.Fatalf("option callback %+v", got)
	}
}

func TestNextMultilineAliasAndWrappedCallback(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"app/api/orders/route.ts": "import {save} from './store'\nexport const POST = withAuth(async () => deadline(() => save()))\nfunction read() {}\nexport {\n read as GET\n}\n",
		"app/api/orders/store.ts": "export function save() {}\n",
		"other.ts":                "import {save} from './app/api/orders/store'\nexport function other(){ wrap(save => save()) }\n",
	})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	get := symbolImpact(t, client, "GET /api/orders")
	if get.Origin.StartLine != 4 || get.Origin.EndLine != 6 || !(core.Evidence{Path: get.Origin.Path, Symbol: get.Origin.Symbol, StartLine: 4, EndLine: 6}).MatchesRange([]string{"", "", "", "export {", " read as GET", "}"}) {
		t.Fatalf("bad export %+v", get)
	}
	wantLocation(t, symbolImpact(t, client, "POST /api/orders"), "app/api/orders/store.ts", "save", 1)
	for _, m := range symbolImpact(t, client, "save").Matches {
		if m.Symbol == "other" {
			t.Fatal("shadowed callback linked")
		}
	}
}

func TestNextParserUpgrade(t *testing.T) {
	root := t.TempDir()
	store := testutil.NewFakeStore()
	files := map[string]string{
		"app/api/ping/route.ts": "export function GET() {}\n",
		"client.js":             "function ping() { return fetch('/api/ping') }\n",
		"notes.md":              "# Existing document\n",
	}
	sourceFiles(t, root, files)
	for path, source := range files {
		store.ManifestState[path] = core.FileState{Path: path, Hash: fmt.Sprintf("%x", sha256.Sum256([]byte(source))), ParserVersion: "2"}
	}
	client := directIndexClient(t, root, store)
	var sync core.SyncResult
	callTool(t, client, "refresh_index", map[string]any{"mode": "delta"}, &sync)
	if sync.Changed != 2 {
		t.Fatalf("expected only pre-route scripts to refresh %+v", sync)
	}
	wantLocation(t, symbolImpact(t, client, "GET /api/ping"), "client.js", "ping", 1)
}

func TestNextWrappedRouteRefresh(t *testing.T) {
	root := t.TempDir()
	const dynamic = "app/api/[id]/route.ts"
	const exact = "app/api/me/route.ts"
	sourceFiles(t, root, map[string]string{
		dynamic:     "export const GET = withAuth(async () => {})\n",
		"client.ts": "export function load() { return fetch('/api/me') }\n",
	})
	store := testutil.NewFakeStore()
	client := directIndexClient(t, root, store)
	before := symbolImpact(t, client, "GET /api/me")
	wantLocation(t, before, dynamic, "GET", 1)
	wantLocation(t, before, "client.ts", "load", 1)
	sourceFiles(t, root, map[string]string{exact: "export function GET() {}\n"})
	client = directIndexClient(t, root, store)
	after := symbolImpact(t, client, "load")
	wantLocation(t, after, exact, "GET", 1)
	if slices.ContainsFunc(after.Matches, func(c core.Candidate) bool { return c.Path == dynamic }) {
		t.Errorf("stale dynamic route %+v", after)
	}
	if err := os.Remove(filepath.Join(root, exact)); err != nil {
		t.Fatal(err)
	}
	wantLocation(t, symbolImpact(t, client, "load"), dynamic, "GET", 1)
}

func TestNextDynamicRequest(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"app/api/one/route.ts": "export function GET() {}\n",
		"app/api/two/route.ts": "export function GET() {}\n",
		"client.tsx":           "function choose(flag) { return fetch(flag ? '/api/one' : '/api/two') }\nfunction send(options) { return fetch('/api/one', {...options}) }\nfunction custom(fetch) { return fetch('/api/one') }\n",
	})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	for _, name := range []string{"choose", "send"} {
		result := symbolImpact(t, client, name)
		if len(result.Matches) != 1 || result.Matches[0].Resolution != "unresolved" || result.Matches[0].Path != "client.tsx" {
			t.Errorf("expected unresolved client location for %s, got %+v", name, result)
		}
	}
	if got := symbolImpact(t, client, "custom"); len(got.Matches) != 0 {
		t.Errorf("shadowed fetch matched a route %+v", got)
	}
}

func TestNextConflictingRoutes(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"app/api/[id]/route.ts":        "export function GET() {}\n",
		"app/api/me/route.ts":          "export function PATCH() {}\n",
		"app/(a)/items/[key]/route.ts": "export function GET() {}\n",
		"app/(b)/items/[id]/route.ts":  "export function GET() {}\n",
		"client.ts":                    "function profile() { return fetch('/api/me') }\nfunction item() { return fetch('/items/7') }\n",
	})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	for _, name := range []string{"profile", "item"} {
		if got := symbolImpact(t, client, name); len(got.Matches) != 0 {
			t.Errorf("unsupported method or conflicting routes matched %+v", got)
		}
	}
}

func TestNextCallbackAndModuleFetch(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"app/api/me/route.ts": "export function GET() {}\n",
		"client.tsx":          "function Profile() { useEffect(() => { fetch('/api/me') }, []); return <main/> }\nfetch('/api/me')\nfunction shadow() { return wrap(fetch => fetch('/api/me')) }\n",
	})
	result := symbolImpact(t, directIndexClient(t, root, testutil.NewFakeStore()), "GET /api/me")
	wantLocation(t, result, "client.tsx", "Profile", 1)
	wantLocation(t, result, "client.tsx", "fetch", 2)
	if len(result.Matches) != 3 {
		t.Errorf("unexpected shadowed caller %+v", result)
	}
}

func TestNextPagesAliasRefresh(t *testing.T) {
	root := t.TempDir()
	const route = "pages/api/billing/index.js"
	sourceFiles(t, root, map[string]string{
		route:              "import {charge as pay} from '@/service'\nexport default function bill(req, res) { return pay(req) }\n",
		"jsconfig.json":    `{"compilerOptions":{"paths":{"@/*":["./wrong/*"],"@/service":["./lib/barrel"]}}}`,
		"lib/barrel.js":    "export {debit as charge} from './service'\n",
		"lib/service.js":   "export function debit(req) {}\n",
		"wrong/service.js": "export function charge(req) {}\n",
		".next/server/pages/api/billing/index.js": "export default function bill() {}\n",
		"out/client.js": "function bundled() { return fetch('/api/billing') }\n",
		"client.js":     "function submit() { return fetch('/api/billing', {method: 'POST'}) }\n",
	})
	store := testutil.NewFakeStore()
	client := directIndexClient(t, root, store)
	before := symbolImpact(t, client, "POST /api/billing")
	wantLocation(t, before, route, "bill", 2)
	wantLocation(t, before, "lib/service.js", "debit", 1)
	wantLocation(t, before, "client.js", "submit", 1)
	if len(before.Matches) != 3 {
		t.Errorf("unexpected alias or generated matches %+v", before)
	}
	sourceFiles(t, root, map[string]string{"jsconfig.json": `{"compilerOptions":{"paths":{"@/*":["./wrong/*"]}}}`})
	after := symbolImpact(t, directIndexClient(t, root, store), "/api/billing")
	wantLocation(t, after, "wrong/service.js", "charge", 1)
	if slices.ContainsFunc(after.Matches, func(c core.Candidate) bool { return c.Symbol == "debit" }) {
		t.Errorf("stale alias %+v", after)
	}
}

func TestNextCatchAll(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"src/app/api/store/[...keys]/route.ts":       "export { read as GET } from '@/handlers'\n",
		"tsconfig.json":                              `{"compilerOptions":{"paths":{"@/*":["./src/*"]}}}`,
		"src/handlers.ts":                            "// shared\nexport async function read() {}\n",
		"src/app/(public)/wiki/[[...slug]]/page.tsx": "export default function Wiki() { return <section /> }\n",
		"src/pages/books/[id].jsx":                   "const Book = () => <main/>; export default Book\n",
		"client.js":                                  "function list() { return fetch('/api/store/a/b') }\nfunction empty() { return fetch('/api/store') }\n",
	})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	store := symbolImpact(t, client, "GET /api/store/a/b")
	if store.Origin.Path != "src/app/api/store/[...keys]/route.ts" || store.Origin.StartLine != 1 {
		t.Errorf("incorrect re-export location %+v", store)
	}
	wantLocation(t, store, "src/handlers.ts", "read", 2)
	wantLocation(t, store, "client.js", "list", 1)
	if len(store.Matches) != 2 {
		t.Errorf("catch-all should require a segment %+v", store)
	}
	for _, path := range []string{"/wiki", "/wiki/one/two"} {
		wantLocation(t, symbolImpact(t, client, "GET "+path), "src/app/(public)/wiki/[[...slug]]/page.tsx", "Wiki", 1)
	}
	wantLocation(t, symbolImpact(t, client, "GET /books/123"), "src/pages/books/[id].jsx", "Book", 1)
}
