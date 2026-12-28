package graph

import (
	"strconv"
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// A repeatable graph of about the size of a small multi-module service.
func BenchmarkServiceGraph(b *testing.B) {
	units := make([]core.CodeUnit, 3000)
	var edges []core.CodeEdge
	for i := range units {
		id := strconv.Itoa(i)
		units[i] = core.CodeUnit{ID: id, Name: "run" + id, Path: id + ".ts", Kind: "function"}
		for j := 1; j <= 7; j++ {
			edges = append(edges, core.CodeEdge{SourceID: id, TargetID: strconv.Itoa((i*7 + j) % len(units)), Relation: "calls", Path: units[i].Path, StartLine: uint32(j)})
		}
	}
	b.Run("build", func(b *testing.B) {
		for b.Loop() {
			New(units, edges)
		}
	})
	g := New(units, edges)
	b.Run("impact", func(b *testing.B) {
		for b.Loop() {
			g.Impact("100", Both, 2)
		}
	})
}
