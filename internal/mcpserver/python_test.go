package mcpserver

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/retrieval"
	"github.com/ratibordas/go-mcp-codeweft/internal/testutil"
)

func directIndexClient(t *testing.T, root string, store *testutil.FakeStore) *mcp.ClientSession {
	t.Helper()
	idx := indexer.New(indexer.Config{Root: root, Index: config.Index{IncludeTests: true}, Store: store})
	service := retrieval.New(retrieval.Config{Freshener: idx, MaxTokens: 4096})
	session, client := connectTestServer(t, agent.New(agent.Config{Root: root, Index: idx, Direct: service, MaxTokens: 4096}), nil)
	t.Cleanup(func() { session.Close() })
	t.Cleanup(func() { client.Close() })
	return client
}

func sourceFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func symbolImpact(t *testing.T, client *mcp.ClientSession, symbol string) core.ImpactResult {
	t.Helper()
	var result core.ImpactResult
	callTool(t, client, "impact_analysis", map[string]any{"symbol": symbol, "direction": "both", "depth": 2}, &result)
	return result
}

func wantLocation(t *testing.T, result core.ImpactResult, path, symbol string, line uint32) {
	t.Helper()
	if !slices.ContainsFunc(result.Matches, func(c core.Candidate) bool { return c.Path == path && c.Symbol == symbol && c.StartLine == line }) {
		t.Errorf("missing %s (%s:%d) in %+v", symbol, path, line, result)
	}
}

func TestPythonPackageAliases(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"shop/__init__.py":    "from .billing import Charge as Checkout\n",
		"shop/billing.py":     "class Charge:\n    def run(self): return 1\n",
		"shop/views.py":       "from . import Checkout as Pay\ndef order():\n    return Pay().run()\n",
		"tests/test_order.py": "import shop.views as api\ndef test_order(): assert api.order() == 1\n",
		".venv/shop/views.py": "def order(): pass\n",
	})
	result := symbolImpact(t, directIndexClient(t, root, testutil.NewFakeStore()), "order")
	wantLocation(t, result, "shop/billing.py", "shop.billing.Charge.run", 2)
	wantLocation(t, result, "tests/test_order.py", "tests.test_order.test_order", 2)
}

func TestPythonParametersHideImports(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"service.py": "def send(): pass\n",
		"api.py":     "from service import send\ndef plain(send): send()\ndef typed(send: Callable = None): send()\ndef direct(): send()\n",
	})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	result := symbolImpact(t, client, "service.send")
	wantLocation(t, result, "api.py", "api.direct", 4)
	for _, m := range result.Matches {
		if m.Symbol == "api.plain" || m.Symbol == "api.typed" {
			t.Fatalf("parameter resolved as import: %+v", m)
		}
	}
}

func TestPythonAliasScope(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"first.py":  "def send(): pass\n",
		"second.py": "def send(): pass\n",
		"api.py":    "from first import send as publish\ndef inside():\n    from second import send as publish\n    publish()\ndef outside(): publish()\n",
	})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	wantLocation(t, symbolImpact(t, client, "inside"), "second.py", "second.send", 1)
	wantLocation(t, symbolImpact(t, client, "outside"), "first.py", "first.send", 1)
}

func TestPythonDjangoInclude(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"config/urls.py":  "from django.urls import include, path\nurlpatterns = [path('api/', include('shop.urls'))]\n",
		"shop/urls.py":    "from django.urls import path as url\nfrom . import views as v\nurlpatterns = [url('buy/', v.order)]\n",
		"shop/views.py":   "from .billing import charge as pay\ndef order(request):\n    return pay(request)\n",
		"shop/billing.py": "def charge(request): pass\n",
		"shop/tests.py":   "from .views import order\ndef test_order(request): order(request)\n",
	})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	result := symbolImpact(t, client, "shop.views.order")
	wantLocation(t, result, "config/urls.py", "/api/buy/", 2)
	wantLocation(t, result, "shop/urls.py", "/buy/", 3)
	wantLocation(t, result, "shop/billing.py", "shop.billing.charge", 1)
	wantLocation(t, result, "shop/tests.py", "shop.tests.test_order", 2)
	wantLocation(t, symbolImpact(t, client, "/api/buy/"), "shop/views.py", "shop.views.order", 2)
}

func TestPythonFastAPI(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"src/api/main.py":   "from fastapi import FastAPI\nfrom .routes import router as orders\napp = FastAPI()\napp.include_router(orders, prefix='/v1')\n",
		"src/api/routes.py": "from fastapi import APIRouter as Router\nrouter = Router(prefix='/orders')\n@router.put('/{key}')\nasync def amend(key: str): pass\n@router.get('/{key}')\ndef read(key: str): pass\n",
	})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	result := symbolImpact(t, client, "PUT /v1/orders/{key}")
	if result.Origin.Path != "src/api/main.py" || result.Origin.StartLine != 4 {
		t.Errorf("registration %+v", result.Origin)
	}
	wantLocation(t, result, "src/api/routes.py", "api.routes.amend", 4)
	if slices.ContainsFunc(result.Matches, func(c core.Candidate) bool { return c.Symbol == "api.routes.read" }) {
		t.Errorf("wrong method %+v", result)
	}
	wantLocation(t, symbolImpact(t, client, "api.routes.amend"), "src/api/routes.py", "PUT /orders/{key}", 3)
}

func TestPythonDynamicTargets(t *testing.T) {
	root := t.TempDir()
	sourceFiles(t, root, map[string]string{
		"plugins.py": "from importlib import import_module as lookup\ndef dispatch(name):\n    return lookup(name).run()\n",
		"other.py":   "def run(): pass\n",
		"urls.py":    "from django.urls import path,include\nurlpatterns=[path('api/',include(settings.PLUGIN))]\n",
	})
	client := directIndexClient(t, root, testutil.NewFakeStore())
	result := symbolImpact(t, client, "dispatch")
	wantLocation(t, result, "plugins.py", "unresolved dynamic import", 3)
	if len(result.Matches) != 1 || result.Matches[0].Resolution != "unresolved" || result.Matches[0].Direction != "downstream" {
		t.Error("dynamic import must not infer run", result)
	}
	wantLocation(t, symbolImpact(t, client, "urls.py"), "urls.py", "unresolved Django include", 2)
}

func TestPythonReverseInvalidation(t *testing.T) {
	root := t.TempDir()
	store := testutil.NewFakeStore()
	sourceFiles(t, root, map[string]string{
		"app.py":          "from fastapi import FastAPI\nfrom shop import routes\napp=FastAPI()\napp.include_router(routes.router,prefix='/api')\n",
		"shop/routes.py":  "from fastapi import APIRouter\nfrom .billing import checkout\nrouter=APIRouter(prefix='/orders')\n@router.post('/buy')\ndef place(): return checkout()\n",
		"shop/billing.py": "def checkout(): pass\n",
		"independent.py":  "def other(): pass\n",
	})
	client := directIndexClient(t, root, store)
	wantLocation(t, symbolImpact(t, client, "POST /api/orders/buy"), "shop/billing.py", "shop.billing.checkout", 1)
	client = directIndexClient(t, root, store)
	sourceFiles(t, root, map[string]string{"shop/billing.py": "# moved\ndef checkout(): pass\n"})
	var sync core.SyncResult
	callTool(t, client, "refresh_index", map[string]any{"mode": "delta"}, &sync)
	if sync.Changed != 3 {
		t.Errorf("expected service and both dependents after restart, got %+v", sync)
	}
	wantLocation(t, symbolImpact(t, client, "POST /api/orders/buy"), "shop/billing.py", "shop.billing.checkout", 2)
	sourceFiles(t, root, map[string]string{"app.py": "from fastapi import FastAPI\nfrom shop import routes\napp=FastAPI()\napp.include_router(routes.router,prefix='/v2')\n"})
	wantLocation(t, symbolImpact(t, client, "POST /v2/orders/buy"), "shop/routes.py", "shop.routes.place", 5)
	if err := os.Remove(filepath.Join(root, "shop/billing.py")); err != nil {
		t.Fatal(err)
	}
	result := symbolImpact(t, client, "shop.routes.place")
	if slices.ContainsFunc(result.Matches, func(c core.Candidate) bool { return c.Path == "shop/billing.py" }) {
		t.Fatalf("deleted target %+v", result)
	}
	sourceFiles(t, root, map[string]string{"shop/billing.py": "def checkout(): pass\n"})
	wantLocation(t, symbolImpact(t, client, "shop.routes.place"), "shop/billing.py", "shop.billing.checkout", 1)
}
