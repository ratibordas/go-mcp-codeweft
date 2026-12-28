package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/project"
)

func TestProjectIDUsesCanonicalRoot(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	first, err := ProjectID(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ProjectID(link)
	if err != nil {
		t.Fatal(err)
	}
	if first != second || len(first) != 64 {
		t.Fatalf("ids = %q %q", first, second)
	}
}

func TestClickHouseEnvironmentCredentials(t *testing.T) {
	for _, tc := range []struct{ dsn, user, password, want string }{
		{"runner:disposable@", "", "", "runner:disposable@"},
		{"runner:disposable@", "", "changed", "runner:changed@"},
		{"runner:disposable@", "other", "", "other@"},
		{"", "other", "secret", "other:secret@"},
		{"", "", "secret", "default:secret@"},
		{"", "", "", ""},
	} {
		root := t.TempDir()
		cfg, err := config.Load([]string{"--project", root}, func(k string) (string, bool) {
			v := map[string]string{"CODEWEFT_CLICKHOUSE_DSN": "clickhouse://" + tc.dsn + "localhost/db", "CODEWEFT_CLICKHOUSE_USER": tc.user, "CODEWEFT_CLICKHOUSE_PASSWORD": tc.password}[k]
			return v, v != ""
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := clickHouseDSN(cfg.ClickHouse)
		if err != nil || got != "clickhouse://"+tc.want+"localhost/db" {
			t.Fatal(got, err)
		}
	}
}

func TestInitialModeUsesFullOnlyWithoutCompatibleManifest(t *testing.T) {
	if initialMode(nil) != indexer.Full {
		t.Fatal("empty manifest did not request full indexing")
	}
	compatible := map[string]core.FileState{"a.go": {Path: "a.go", ParserVersion: project.ParserVersion}}
	if initialMode(compatible) != indexer.Delta {
		t.Fatal("compatible manifest did not request delta indexing")
	}
	compatible["a.go"] = core.FileState{Path: "a.go", ParserVersion: "old"}
	if initialMode(compatible) != indexer.Full {
		t.Fatal("parser mismatch did not request full indexing")
	}
}
