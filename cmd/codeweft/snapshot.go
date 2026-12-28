package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

func snapshotCommand(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	workspace := fs.String("workspace", "", "operator controlled workspace")
	plan := fs.String("plan", "", "private plan")
	previous := fs.String("previous", "", "earlier snapshot")
	brief := fs.Bool("brief", false, "rank verified metadata with the explicitly configured chat provider")
	check := fs.Bool("check", false, "show resolved roots locally without opening stores")
	require := fs.Bool("require-coverage", false, "fail after writing the full snapshot if structural evidence is incomplete")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *workspace == "" || *plan == "" || (*check || *brief) && (*previous != "" || *require) || *check && *brief {
		return errors.New("snapshot requires --workspace FILE --plan FILE [--check | --brief | [--previous FILE] [--require-coverage]]")
	}
	var p app.Plan
	if err := loadJSON(*plan, &p); err != nil {
		return err
	}
	var old app.Snapshot
	if *previous != "" {
		if err := loadJSON(*previous, &old); err != nil {
			return err
		}
	}
	ws, err := app.OpenWorkspace(*workspace, os.LookupEnv)
	if err != nil {
		return err
	}
	defer ws.Close()
	if *check {
		roots, err := ws.Roots(p.IDs)
		if err != nil {
			return err
		}
		revision := version
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" {
					revision = s.Value
				}
			}
		}
		return printJSON(out, map[string]any{"revision": revision, "roots": roots})
	}
	s, err := ws.Snapshot(ctx, p)
	if err != nil {
		return err
	}
	if *previous != "" {
		s.Changed = s.Changes(old)
	}
	if *brief {
		profile, err := config.ChatProfile(os.LookupEnv)
		if err != nil {
			return err
		}
		timeout, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		anchors, pool := briefCandidates(s)
		ranked, usage, err := agent.NewRefiner(profile).Refine(timeout, p.Question, pool)
		if err != nil {
			return err
		}
		fresh, err := ws.Snapshot(ctx, p)
		if err != nil {
			return err
		}
		if len(fresh.Changes(s)) > 0 {
			return errors.New("workspace changed during ranking, retry")
		}
		return printJSON(out, map[string]any{"repositories": s.Repositories, "anchors": anchors, "selection": selectBrief(ranked), "partial": true, "gaps": s.Gaps, "usage": usage})
	}
	if err := printJSON(out, s); err != nil {
		return err
	}
	if *require && (s.Coverage == nil || s.Coverage.Status != "covered") {
		return errors.New("incomplete evidence: inspect coverage.missing in the snapshot")
	}
	return nil
}

// Reserve slots for consumers of shared operations before filling by rank.
func selectBrief(ranked []core.Candidate) []core.Candidate {
	var first, other []core.Candidate
	for _, c := range ranked {
		if len(first) < 4 && (c.Direction == "upstream" || c.Resolution == "contract" || c.Resolution == "manual") {
			first = append(first, c)
		} else {
			other = append(other, c)
		}
	}
	return append(first, other[:min(len(other), 10-len(first))]...)
}

func briefCandidates(s app.Snapshot) (anchors, pool []core.Candidate) {
	type key struct {
		repo, path, symbol string
	}
	seen := map[key]bool{}
	add := func(c core.Candidate, anchor bool) {
		k := key{c.RepositoryID, c.Path, c.Symbol}
		if seen[k] {
			return
		}
		seen[k] = true
		c.FileHash = ""
		if anchor {
			anchors = append(anchors, c)
			return
		}
		c.Ref = fmt.Sprintf("R%d", len(pool)+1)
		pool = append(pool, c)
	}
	for _, d := range s.Decisions {
		add(d.Origin, true)
	}
	for _, d := range s.Decisions {
		for _, c := range d.Related {
			if c.Direction == "upstream" || c.Resolution == "contract" || c.Resolution == "manual" {
				c.Relation = fmt.Sprintf("%s (%s)", c.Relation, d.Origin.Symbol)
				add(c, false)
			}
		}
	}
	for _, e := range s.Evidence {
		add(core.Candidate{RepositoryID: e.RepositoryID, Path: e.Path, Symbol: e.Symbol, StartLine: e.StartLine, EndLine: e.EndLine, Type: e.Role, Heading: e.Heading}, false)
	}
	for _, d := range s.Decisions {
		for _, c := range d.Related {
			c.Relation = fmt.Sprintf("%s (%s)", c.Relation, d.Origin.Symbol)
			add(c, false)
		}
	}
	return anchors, pool
}
