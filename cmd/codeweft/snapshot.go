package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"runtime/debug"

	"github.com/ratibordas/go-mcp-codeweft/internal/app"
)

func snapshotCommand(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	workspace := fs.String("workspace", "", "operator controlled workspace")
	plan := fs.String("plan", "", "private plan")
	previous := fs.String("previous", "", "earlier snapshot")
	check := fs.Bool("check", false, "show resolved roots locally without opening stores")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *workspace == "" || *plan == "" || *check && *previous != "" {
		return errors.New("snapshot requires --workspace FILE --plan FILE [--check | --previous FILE]")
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
	return printJSON(out, s)
}
