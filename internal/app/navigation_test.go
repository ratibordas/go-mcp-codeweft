package app

import (
	"path/filepath"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestNavigationWithoutCommonParent(t *testing.T) {
	projects := map[string]*repository{}
	for _, id := range []string{"web", "api"} {
		projects[id] = &repository{cfg: config.Config{ProjectRoot: filepath.Join(t.TempDir(), id, "same")}}
	}
	setSiblingDirectories(projects)
	ws := Workspace{projects: projects}
	if projects["web"].readPath("a.ts") != "" {
		t.Fatal("guessed a root")
	}
	if _, err := ws.RepositoryPath("api", "same/a.ts"); err == nil {
		t.Fatal("ambiguous checkout path accepted")
	}
}

func TestReserveRepositoriesStable(t *testing.T) {
	var items []core.Evidence
	for i, r := range []string{"a", "a", "b", "b", "c", "a"} {
		items = append(items, core.Evidence{RepositoryID: r, StartLine: uint32(i)})
	}
	reserveRepositories(items)
	for i, want := range []uint32{0, 2, 4, 1, 3, 5} {
		if items[i].StartLine != want {
			t.Fatal(items)
		}
	}
}
