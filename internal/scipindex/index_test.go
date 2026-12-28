package scipindex

import (
	"encoding/json"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/scip-code/scip/bindings/go/scip"
	"google.golang.org/protobuf/proto"
	"os"
	"testing"
)

const sym = "scip-typescript npm lib 1.0.0 lib/Result#"

func save(t *testing.T, raw *scip.Index) (string, []byte) {
	t.Helper()
	path := t.TempDir() + "/index.scip"
	data, err := proto.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path, data
}
func TestBindings(t *testing.T) {
	doc := &scip.Document{RelativePath: "src/lib.ts"}
	path, data := save(t, &scip.Index{Documents: []*scip.Document{doc}})
	if _, err := Load(path); err == nil {
		t.Fatal("unbound")
	}
	for _, hash := range []string{digest(nil), digest(data)} {
		b, _ := json.Marshal(map[string]any{"sha256": hash, "files": map[string]string{doc.RelativePath: digest([]byte("source"))}})
		if err := os.WriteFile(path+".sha256.json", b, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); (err == nil) != (hash == digest(data)) {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"../lib.ts", "/abs", "a\\b", "./x", "a/../b", "."} {
		doc.RelativePath, doc.Text = p, "source"
		path, _ := save(t, &scip.Index{Documents: []*scip.Document{doc}})
		if _, err := Load(path); err == nil {
			t.Fatal(p)
		}
	}
}
func TestReferenceNeedsDistinctCurrentUnits(t *testing.T) {
	def := &scip.Occurrence{Range: []int32{0, 5, 11}, Symbol: sym, SymbolRoles: 1}
	ref := &scip.Occurrence{Symbol: sym}
	ref.SetSourceRange(scip.NewRangeUnchecked([]int32{2, 4, 10}))
	doc := &scip.Document{RelativePath: "lib.ts", Text: "type Result = {};\nfunction f(){\n    Result;\n}", Occurrences: []*scip.Occurrence{def, ref, {Symbol: "local 1", Range: []int32{2, 4, 5}}, {Symbol: sym, SymbolRoles: 2, Range: []int32{1, 4, 5}}, {Symbol: sym, Range: []int32{-1, 4, 5}}}}
	path, _ := save(t, &scip.Index{Documents: []*scip.Document{doc}})
	idx, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	hash := digest([]byte(doc.Text))
	files := map[string]core.FileState{"lib.ts": {Hash: hash}}
	units := []core.CodeUnit{{ID: "target", Name: "Result", Path: "lib.ts", StartLine: 1, EndLine: 1, FileHash: hash}, {ID: "caller", Path: "lib.ts", StartLine: 2, EndLine: 4, FileHash: hash}}
	got := idx.Edges(files, units)
	if len(got) != 1 || got[0].SourceID != "caller" || got[0].TargetID != "target" || got[0].StartLine != 3 || got[0].Relation != "references" {
		t.Fatal(got)
	}
	if len(idx.Edges(nil, units)) > 0 {
		t.Fatal("stale")
	}
	units[1].Generation++
	if len(idx.Edges(files, units)) > 0 {
		t.Fatal("stale unit")
	}
	units[1].Generation--
	idx.sites = append(idx.sites, idx.sites[0])
	if len(idx.Edges(files, units)) > 0 {
		t.Fatal("duplicate declaration")
	}
}
