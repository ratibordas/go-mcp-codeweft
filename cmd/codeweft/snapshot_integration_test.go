//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/app"
)

func TestSnapshotRefresh(t *testing.T) {
	dsn := os.Getenv("CODEWEFT_TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("requires disposable ClickHouse")
	}
	t.Setenv("CODEWEFT_CLICKHOUSE_DSN", dsn)
	t.Setenv("CODEWEFT_MODE", "direct")
	root, config := t.TempDir(), t.TempDir()
	write := func(path, body string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	raw, _ := json.Marshal(map[string]any{"repositories": []map[string]string{{"id": "api", "root": root}}})
	args := []string{"snapshot", "--workspace", write(filepath.Join(config, "ws"), string(raw)), "--plan", write(filepath.Join(config, "plan"), `{"repository_ids":["api"],"question":"applyOrder","decisions":[{"name":"apply","repository_id":"api","symbol":"applyOrder"}]}`)}
	runSnapshot := func(extra ...string) string {
		var buf bytes.Buffer
		if err := runTo(context.Background(), append(args, extra...), &buf); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	source := write(filepath.Join(root, "order.ts"), "function applyOrder(){ return 1 }\n")
	first := runSnapshot()
	var review bytes.Buffer
	err := runTo(context.Background(), append(args, "--require-coverage"), &review)
	if err == nil || review.String() != first || !bytes.Contains(review.Bytes(), []byte("api/test")) || !bytes.Contains(review.Bytes(), []byte("apply/upstream")) {
		t.Fatalf("expected missing coverage and complete JSON: %s %v", review.String(), err)
	}
	if bytes.Contains([]byte(first), []byte(root)) || bytes.Contains([]byte(first), []byte("return 1")) {
		t.Fatal("leaked raw data")
	}
	old := write(filepath.Join(config, "old"), first)
	if runSnapshot("--previous", old) != first {
		t.Fatal("unstable snapshot")
	}
	write(source, "function applyOrder(){ return 2 }\n")
	var changed app.Snapshot
	if err := json.Unmarshal([]byte(runSnapshot("--previous", old)), &changed); err != nil || len(changed.Changed) != 3 || changed.Decisions[0].Origin.FileHash == "" {
		t.Fatalf("changed: %+v %v", changed, err)
	}
}
