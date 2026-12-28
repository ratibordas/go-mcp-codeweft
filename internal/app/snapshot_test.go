package app

import (
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"slices"
	"testing"
)

func TestSnapshotChanges(t *testing.T) {
	old := Snapshot{Repositories: []core.RepositoryState{{RepositoryID: "a", State: "ready", Generation: 1}}, Decisions: []Trace{{Decision: Decision{Name: "write"}, Origin: core.Candidate{FileHash: "old"}}, {Decision: Decision{Name: "read"}}}}
	if len(old.Changes(old)) != 0 || !consistent(old.Repositories, old.Repositories) {
		t.Fatal("unstable")
	}
	next := old
	next.Decisions = slices.Clone(old.Decisions[:1])
	next.Decisions[0].Origin.FileHash = "new"
	if diff := next.Changes(old); !slices.Equal(diff, []string{"decision/write", "removed/read"}) {
		t.Fatal(diff)
	}
	next.Repositories = slices.Clone(old.Repositories)
	next.Repositories[0].Generation++
	if consistent(old.Repositories, next.Repositories) || len(next.Changes(old)) != 4 {
		t.Fatal("mixed generations")
	}
	next.Repositories[0].Generation--
	next.Repositories[0].Pending = []string{"x"}
	if consistent(old.Repositories, next.Repositories) {
		t.Fatal("pending")
	}
}
