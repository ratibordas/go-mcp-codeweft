package indexer

import (
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func TestSurfaceOnlySkipsBodyEdits(t *testing.T) {
	original := goSurface([]byte("package p\nfunc F() int { return 1 }"))
	if original == "" || original != goSurface([]byte("package p\nfunc F() int {\n return 2\n}")) {
		t.Fatal("body edit invalidated importers")
	}
	for _, s := range []string{"package p\nfunc F() string {return \"x\"}", "package q\nfunc F() int {return 1}", "package p\nconst V=1\nfunc F() int{return 2}", "//go:build foo\npackage p\nfunc F() int{return 1}", "broken"} {
		if original == goSurface([]byte(s)) {
			t.Fatal(s)
		}
	}
}
func TestDeltaUsesOnlyActivatedFacts(t *testing.T) {
	old := map[string]core.FileState{"a": {Generation: 1}, "b": {Generation: 1}, "deleted": {Generation: 1}}
	active := map[string]core.FileState{"a": {Generation: 2}, "b": {Generation: 1}}
	prev := facts{[]core.CodeUnit{{Path: "a", Name: "old"}, {Path: "b", Name: "same"}}, []core.CodeEdge{{Path: "deleted"}, {Path: "b"}}}
	writes := map[string]core.IndexedFile{"a": {File: active["a"], Units: []core.CodeUnit{{Path: "a", Name: "new"}}}, "b": {File: core.FileState{Generation: 2}}}
	got, ok := prev.replace(old, active, writes)
	if !ok || len(got.units) != 2 || got.units[0].Name != "new" || got.units[1].Name != "same" || len(got.edges) != 1 || got.edges[0].Path != "b" {
		t.Fatal(got)
	}
	active["a"] = core.FileState{Generation: 3}
	if _, ok := prev.replace(old, active, writes); ok {
		t.Fatal("accepted superseded generation")
	}
}
