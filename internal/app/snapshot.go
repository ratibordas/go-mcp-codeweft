package app

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

type Decision struct {
	Name         string `json:"name"`
	RepositoryID string `json:"repository_id"`
	Symbol       string `json:"symbol"`
}
type Plan struct {
	IDs       []string   `json:"repository_ids"`
	Question  string     `json:"question"`
	Decisions []Decision `json:"decisions"`
}
type Trace struct {
	Decision
	Origin    core.Candidate   `json:"origin"`
	Related   []core.Candidate `json:"related"`
	Truncated bool             `json:"truncated"`
}
type Snapshot struct {
	Coverage     *core.EvidenceCoverage `json:"coverage,omitempty"`
	Question     string                 `json:"question"`
	Repositories []core.RepositoryState `json:"repositories"`
	Evidence     []core.Evidence        `json:"evidence"`
	Gaps         []core.Gap             `json:"gaps,omitempty"`
	Truncated    bool                   `json:"truncated"`
	Decisions    []Trace                `json:"decisions"`
	Changed      []string               `json:"changed,omitempty"`
}

func (ws *Workspace) Roots(ids []string) (map[string]string, error) {
	projects, err := ws.selectProjects(ids)
	if err != nil {
		return nil, err
	}
	roots := map[string]string{}
	for _, p := range projects {
		roots[p.id] = p.cfg.ProjectRoot
	}
	return roots, nil
}

func (ws *Workspace) Snapshot(ctx context.Context, p Plan) (Snapshot, error) {
	if len(p.Decisions) < 1 || len(p.Decisions) > 8 {
		return Snapshot{}, errors.New("expected 1 to 8 decisions")
	}
	seen := map[string]bool{}
	for _, d := range p.Decisions {
		if strings.TrimSpace(d.Name) == "" || len(d.Name) > 256 || seen[d.Name] || !slices.Contains(p.IDs, d.RepositoryID) || strings.TrimSpace(d.Symbol) == "" {
			return Snapshot{}, errors.New("expected unique decision names, selected repositories and symbols")
		}
		seen[d.Name] = true
	}
	search, err := ws.search(ctx, p.IDs, core.SearchRequest{Question: p.Question, Intent: "change", IncludeHashes: true, MaxTokens: 2400}, nil, nil)
	if err != nil {
		return Snapshot{}, err
	}
	s := Snapshot{Question: p.Question, Repositories: search.Repositories, Evidence: search.Evidence, Gaps: search.Gaps, Truncated: search.Budget.Truncated}
	for i := range s.Evidence {
		s.Evidence[i].Quote = ""
	}
	for _, d := range p.Decisions {
		r, err := ws.impact(ctx, p.IDs, d.RepositoryID, core.ImpactRequest{Symbol: d.Symbol, Direction: "both", Depth: 1}, nil, true)
		if err != nil {
			return Snapshot{}, fmt.Errorf("decision %q: %w", d.Name, err)
		}
		if !consistent(s.Repositories, r.Repositories) {
			return Snapshot{}, errors.New("incomplete or changing workspace, refresh and retry")
		}
		s.Decisions = append(s.Decisions, Trace{d, r.Origin, r.Matches, r.Budget.Truncated})
	}
	s.Coverage = checkEvidence(s.Repositories, s.Evidence, true, s.Truncated, s.Decisions, "both")
	return s, nil
}

func consistent(a, b []core.RepositoryState) bool {
	return len(a) > 0 && slices.EqualFunc(a, b, func(x, y core.RepositoryState) bool {
		return x.State == "ready" && y.State == "ready" && len(x.Pending)+len(y.Pending) == 0 && x.RepositoryID == y.RepositoryID && x.Generation > 0 && x.Generation == y.Generation
	})
}

// Changes compares only reproducible evidence. A generation change makes
// the entire scope worth checking even if line numbers are identical.
func (s Snapshot) Changes(old Snapshot) []string {
	var changed []string
	scope := !reflect.DeepEqual(s.Repositories, old.Repositories)
	if scope {
		changed = append(changed, "workspace")
	}
	if scope || s.Question != old.Question || s.Truncated != old.Truncated || !reflect.DeepEqual(s.Evidence, old.Evidence) || !reflect.DeepEqual(s.Gaps, old.Gaps) {
		changed = append(changed, "search")
	}
	byName := map[string]Trace{}
	for _, d := range old.Decisions {
		byName[d.Name] = d
	}
	for _, d := range s.Decisions {
		if scope || !reflect.DeepEqual(byName[d.Name], d) {
			changed = append(changed, "decision/"+d.Name)
		}
		delete(byName, d.Name)
	}
	for _, d := range old.Decisions {
		if _, ok := byName[d.Name]; ok {
			changed = append(changed, "removed/"+d.Name)
		}
	}
	return changed
}
