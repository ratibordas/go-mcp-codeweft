package pyparser

import (
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/graph"
)

// Snapshot references existing active file strings. A delta can follow an
// unchanged import without reading unverified bytes or querying per symbol.
type Snapshot struct {
	sources map[string]string
	reverse map[string][]string
}

const moduleID = "py:module:"

func Active(units []core.CodeUnit, edges []core.CodeEdge) Snapshot {
	s := Snapshot{sources: map[string]string{}, reverse: map[string][]string{}}
	for _, u := range units {
		if u.Language == "python" && u.Kind == "file" {
			s.sources[u.Path] = u.Source
		}
	}
	for _, e := range edges {
		if e.Relation != "imports" || !strings.HasPrefix(e.TargetID, moduleID) {
			continue
		}
		name := strings.TrimPrefix(e.TargetID, moduleID)
		// Keep missing imports as well, so adding a module repairs callers.
		base := strings.ReplaceAll(name, ".", "/")
		for _, candidate := range []string{base + ".py", base + "/__init__.py"} {
			s.reverse[candidate] = append(s.reverse[candidate], e.Path)
			s.reverse["src/"+candidate] = append(s.reverse["src/"+candidate], e.Path)
		}
	}
	return s
}

func (s Snapshot) Affected(changed []string) []string {
	if len(changed) == 0 {
		return nil
	}
	return graph.AffectedScript(changed, graph.ChangeMetadata{ScriptReverseImport: s.reverse})
}

func (m *module) dependency(name string, line uint32) {
	if name == "" || name == m.name {
		return
	}
	m.imports[name] = line
}
