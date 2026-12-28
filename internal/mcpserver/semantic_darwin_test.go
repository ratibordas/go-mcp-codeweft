//go:build integration

package mcpserver

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type sample struct{ symbol, body, question string }

func TestSemanticHeldOut(t *testing.T) {
	if os.Getenv("CODEWEFT_TEST_APPLE_EMBEDDINGS") != "1" || os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN") == "" {
		t.Skip("requires macOS English embeddings and a disposable ClickHouse database")
	}
	root := t.TempDir()
	cases := []sample{
		{"debit", "decrease warehouse stock", "withdraw inventory"},
		{"refund", "reverse a payment", "return money"},
		{"allocate", "reserve a guest room", "hotel booking"},
		{"dispatch", "deliver outgoing messages", "send notification"},
		{"archive", "compress old files", "shrink historical documents"},
		{"expire", "close inactive sessions", "end idle connections"},
	}
	var src strings.Builder
	for _, c := range cases {
		fmt.Fprintf(&src, "export function %s() { return %q }\n", c.symbol, c.body)
	}
	if err := os.WriteFile(filepath.Join(root, "module.ts"), []byte(src.String()), 0600); err != nil {
		t.Fatal(err)
	}
	server := appleEncoder(t)
	clients := []*mcp.ClientSession{semanticClient(t, root, server.URL, "", ""), semanticClient(t, root, server.URL, "apple-en-r1", "512")}
	compareSemantic(t, clients, cases)
}

func appleEncoder(t *testing.T) *httptest.Server {
	cmd := exec.CommandContext(t.Context(), "swift", "../../testdata/benchmark/semantic.swift")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); cmd.Wait() })
	scanner := bufio.NewScanner(out)
	if !scanner.Scan() {
		t.Fatal("local English encoder unavailable")
	}
	t.Log(scanner.Text())
	var lock sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		defer lock.Unlock()
		var req struct{ Input []string }
		if r.URL.Path != "/api/embed" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid request")
			return
		}
		vectors := make([][]float32, len(req.Input))
		for i, text := range req.Input {
			fmt.Fprintln(in, strings.TrimSpace(text))
			if !scanner.Scan() || json.Unmarshal(scanner.Bytes(), &vectors[i]) != nil {
				t.Error("missing vector")
				return
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors})
	}))
	t.Cleanup(server.Close)
	return server
}

func compareSemantic(t *testing.T, clients []*mcp.ClientSession, cases []sample) {
	for k, c := range clients {
		start := time.Now()
		r := semanticSearch(t, c, cases[0].question)
		t.Log(k, "cold", time.Since(start), r.Warnings)
	}
	var times [2][]int
	var hits, top3, tokens [2]int
	for n := range 30 {
		q := cases[n%len(cases)]
		for m := range 2 {
			k := (m + n) % 2
			start := time.Now()
			r := semanticSearch(t, clients[k], q.question)
			times[k] = append(times[k], int(time.Since(start)/time.Millisecond))
			tokens[k] += r.Budget.Used
			var symbols []string
			for j, e := range r.Evidence {
				symbols = append(symbols, e.Symbol)
				if e.Path == "module.ts" && e.Symbol == q.symbol && int(e.StartLine) == n%len(cases)+1 && e.EndLine == e.StartLine {
					if j == 0 {
						hits[k]++
					}
					if j < 3 {
						top3[k]++
					}
				}
			}
			if n < 6 {
				t.Log(k, q.question, symbols)
			}
		}
	}
	for k := range clients {
		slices.Sort(times[k])
		t.Log(k, "top1", hits[k], "top3", top3[k], "tokens", tokens[k], "latencies", times[k])
	}
	if top3[1] == 0 {
		t.Error("local encoder found no expected locations")
	}
}
