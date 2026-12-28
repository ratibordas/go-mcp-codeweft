// Package scipindex adds read-only, operator-supplied symbol references.
// It never opens document paths, runs indexers or writes to the store.
package scipindex

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/scip-code/scip/bindings/go/scip"
	"google.golang.org/protobuf/proto"
)

type Index struct {
	hashes map[string]string
	sites  []site
}
type site struct {
	path, symbol, name string
	line               uint32
}

func read(name string, limit int64) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("expected bounded regular SCIP file")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("oversized SCIP file")
	}
	return b, err
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Load accepts embedded text or a build-time companion manifest for indexers
// that omit it. The index digest prevents accidentally mixing two builds.
func Load(name string) (*Index, error) {
	if name == "" {
		return nil, nil
	}
	data, err := read(name, 32<<20)
	if err != nil {
		return nil, err
	}
	var raw scip.Index
	dec := proto.UnmarshalOptions{DiscardUnknown: true, RecursionLimit: 64}
	if err := dec.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	if len(raw.Documents) == 0 || len(raw.Documents) > 20000 {
		return nil, errors.New("invalid SCIP document count")
	}
	var binding struct {
		SHA256 string
		Files  map[string]string
	}
	idx := &Index{hashes: map[string]string{}}
	count := 0
	for _, doc := range raw.Documents {
		path := doc.RelativePath
		if !fs.ValidPath(path) || path == "." || strings.ContainsAny(path, "\\:\x00") || idx.hashes[path] != "" {
			return nil, errors.New("invalid or duplicate SCIP document path")
		}
		hash := digest([]byte(doc.Text))
		if doc.Text == "" {
			if binding.SHA256 == "" {
				b, err := read(name+".sha256.json", 4<<20)
				if err != nil {
					return nil, err
				}
				if json.Unmarshal(b, &binding) != nil || binding.SHA256 != digest(data) {
					return nil, errors.New("incorrect SCIP companion digest")
				}
			}
			hash = binding.Files[path]
			if len(hash) != 64 || strings.Trim(hash, "0123456789abcdef") != "" {
				return nil, errors.New("missing SCIP document digest")
			}
		}
		idx.hashes[path] = hash
		count += len(doc.Occurrences)
		if count > 500000 {
			return nil, errors.New("too many SCIP occurrences")
		}
		for _, o := range doc.Occurrences {
			if s, ok := parseSite(path, o); ok {
				idx.sites = append(idx.sites, s)
			}
		}
	}
	return idx, nil
}

func parseSite(path string, o *scip.Occurrence) (site, bool) {
	roles := scip.SymbolRole(o.SymbolRoles)
	if o.Symbol == "" || strings.HasPrefix(o.Symbol, "local ") || roles&(scip.SymbolRole_Import|scip.SymbolRole_ForwardDefinition) != 0 {
		return site{}, false
	}
	r, ok := o.SourceRange()
	// Only the line is used. It is identical across UTF-8/16/32 offsets.
	if !ok || r.Start.Line < 0 || r.Start.Line != r.End.Line || r.Start.Character < 0 || r.End.Character <= r.Start.Character {
		return site{}, false
	}
	s := site{path: path, line: uint32(r.Start.Line) + 1, symbol: o.Symbol}
	if roles&scip.SymbolRole_Definition != 0 {
		sym, err := scip.ParseSymbol(o.Symbol)
		if err != nil || len(sym.Descriptors) == 0 {
			return site{}, false
		}
		s.name = sym.Descriptors[len(sym.Descriptors)-1].Name
		if s.name == "" {
			return site{}, false
		}
	}
	return s, true
}

// A stale document can change resolution in other files too. Suppress the
// entire overlay until all its documents match the active snapshot.
func (idx *Index) Edges(active map[string]core.FileState, units []core.CodeUnit) []core.CodeEdge {
	if idx == nil {
		return nil
	}
	for p, hash := range idx.hashes {
		if f := active[p]; f.Deleted || f.Hash != hash {
			return nil
		}
	}
	files := map[string][]*core.CodeUnit{}
	for i := range units {
		u := &units[i]
		if u.ID != "" && u.FileHash != "" && u.FileHash == idx.hashes[u.Path] && u.Generation == active[u.Path].Generation && u.Kind != "file" && u.Kind != "package" && u.Kind != "route" && u.Kind != "unresolved" {
			files[u.Path] = append(files[u.Path], u)
		}
	}
	defs := map[string]*core.CodeUnit{}
	refs := map[int]*core.CodeUnit{}
	budget := 20000000
	for i, s := range idx.sites {
		budget -= len(files[s.path])
		if budget < 0 {
			return nil
		}
		u := s.owner(files[s.path])
		if s.name != "" {
			if _, dup := defs[s.symbol]; dup {
				u = nil
			}
			defs[s.symbol] = u
		} else if u != nil {
			refs[i] = u
		}
	}
	var edges []core.CodeEdge
	for i, s := range idx.sites {
		from, to := refs[i], defs[s.symbol]
		if from == nil || to == nil || from.ID == to.ID {
			continue
		}
		edges = append(edges, core.CodeEdge{SourceID: from.ID, TargetID: to.ID, Path: s.path, FileHash: from.FileHash, Generation: from.Generation, Relation: "references", Resolution: "scip", StartLine: s.line, EndLine: s.line})
		if len(edges) > 100000 {
			return nil
		}
	}
	return edges
}

func (s site) owner(units []*core.CodeUnit) *core.CodeUnit {
	var best *core.CodeUnit
	ambiguous := false
	for _, u := range units {
		if s.line < u.StartLine || s.line > u.EndLine || s.name != "" && u.Name != s.name {
			continue
		}
		if best == nil || u.EndLine-u.StartLine < best.EndLine-best.StartLine {
			best, ambiguous = u, false
		} else if u.EndLine-u.StartLine == best.EndLine-best.StartLine && u.ID != best.ID {
			ambiguous = true
		}
	}
	if ambiguous {
		return nil
	}
	return best
}
