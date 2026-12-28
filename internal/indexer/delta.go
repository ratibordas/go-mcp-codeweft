package indexer

import (
	"bytes"
	"context"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// Keep original facts, including duplicate IDs and unresolved route targets.
// Published graph adjacency cannot be used to reconstruct this information.
type facts struct {
	units []core.CodeUnit
	edges []core.CodeEdge
}

func (i *Indexer) loadFacts(ctx context.Context, mode Mode, old, active map[string]core.FileState, outputs map[string]core.IndexedFile) (facts, error) {
	i.mu.Lock()
	prior := i.facts
	i.mu.Unlock()
	if mode == Delta && prior != nil {
		if f, ok := prior.replace(old, active, outputs); ok {
			return f, nil
		}
	}
	units, edges, err := i.cfg.Store.LoadGraph(ctx, i.cfg.ProjectID)
	return facts{units, edges}, err
}

// Only reuse committed versions. An unexpected activation or missing input
// forces a full database read. Deletions are absent from the active manifest.
func (prev facts) replace(old, active map[string]core.FileState, outputs map[string]core.IndexedFile) (facts, bool) {
	keep := make(map[string]bool, len(active))
	var next facts
	for p, state := range active {
		if last, ok := old[p]; ok && state.Generation == last.Generation && state.Hash == last.Hash {
			keep[p] = true
			continue
		}
		f, ok := outputs[p]
		if !ok || f.File.Generation != state.Generation || f.File.Hash != state.Hash || state.Deleted {
			return facts{}, false
		}
		next.units = append(next.units, f.Units...)
		next.edges = append(next.edges, f.Edges...)
	}
	for _, u := range prev.units {
		if keep[u.Path] {
			next.units = append(next.units, u)
		}
	}
	for _, e := range prev.edges {
		if keep[e.Path] {
			next.edges = append(next.edges, e)
		}
	}
	return next, true
}

func (f facts) cache() *facts {
	// Limit additional retained slice storage per repository. Source strings
	// normally share the graph's storage.
	if len(f.units) > 50000 || len(f.edges) > 150000 {
		return nil
	}
	return &f
}

// Hash declarations, imports, initializers and directives. Ignore only
// function bodies, never method receivers, build constraints or signatures.
func goSurface(data []byte) string {
	if bytes.Contains(data, []byte("//go:")) || bytes.Contains(data, []byte("// +build")) || bytes.Contains(data, []byte(`"C"`)) {
		return ""
	}
	fs := token.NewFileSet()
	f, err := parser.ParseFile(fs, "", data, parser.SkipObjectResolution)
	if err != nil {
		return ""
	}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
			fn.Body = &ast.BlockStmt{}
		}
	}
	var b bytes.Buffer
	if format.Node(&b, token.NewFileSet(), f) != nil {
		return ""
	}
	return contentHash(b.Bytes())
}

type surface struct{ hash, signature string }

func nextSurfaces(old map[string]surface, active map[string]core.FileState, inputs map[string]capturedFile, outputs map[string]core.IndexedFile) map[string]surface {
	next := map[string]surface{}
	for p, state := range active {
		if !strings.HasSuffix(p, ".go") {
			continue
		}
		if input, ok := inputs[p]; ok && input.file.Hash == state.Hash && len(outputs[p].Units) > 0 {
			next[p] = surface{state.Hash, goSurface(input.data)}
		} else if last, ok := old[p]; ok && last.hash == state.Hash {
			next[p] = last
		}
	}
	return next
}
