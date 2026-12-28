// Package citations checks locations against the caller's verified source snapshots.
package citations

import (
	"context"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/pyparser"
)

// Check returns one verdict per citation. A mounted Python route can span
// several files. Replay the parser only on cited, hash-checked sources,
// without following imports on disk. Incomplete chains remain unverified.
func Check(items []core.Evidence, source func(core.Evidence) []string) []bool {
	valid := make([]bool, len(items))
	python := map[string][]string{}
	var routes []int
	for i, e := range items {
		lines := source(e)
		if len(lines) == 0 {
			continue
		}
		if strings.HasSuffix(e.Path, ".py") {
			python[e.Path] = lines
			if strings.HasPrefix(e.Symbol, "/") || strings.Contains(e.Symbol, " /") {
				routes = append(routes, i)
				continue
			}
		}
		valid[i] = e.MatchesRange(lines)
	}
	if len(routes) == 0 {
		return valid
	}
	sources := make(map[string][]byte, len(python))
	for path, lines := range python {
		sources[path] = []byte(strings.Join(lines, "\n"))
	}
	files, err := (pyparser.Snapshot{}).Parse(context.Background(), sources, nil)
	if err != nil {
		return valid
	}
	for _, i := range routes {
		e := items[i]
		for _, u := range files[e.Path].Units {
			if u.Kind == "route" && u.Name == e.Symbol && u.StartLine == e.StartLine && u.EndLine == e.EndLine {
				valid[i] = true
				break
			}
		}
	}
	return valid
}
