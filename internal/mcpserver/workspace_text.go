package mcpserver

import (
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

type fileKey struct{ repo, path, read, hash string }

// The file dictionary is scoped to this answer. Never accept a reference
// from it as a path or as authority to switch repositories.
func workspaceText(states []core.RepositoryState, coverage *core.EvidenceCoverage, budget core.Budget, warnings []string, gaps []core.Gap, timing core.Timing, write func(func(fileKey) string, *strings.Builder)) *mcp.CallToolResult {
	var head, body strings.Builder
	for _, s := range states {
		fmt.Fprintf(&head, "repo=%s gen=%d %s", field(s.RepositoryID), s.Generation, field(s.State))
		for _, p := range s.Pending {
			fmt.Fprintf(&head, " pending=%s", field(p))
		}
		head.WriteByte('\n')
	}
	refs := map[fileKey]string{}
	ref := func(k fileKey) string {
		if id := refs[k]; id != "" {
			return id
		}
		id := fmt.Sprintf("F%d", len(refs)+1)
		refs[k] = id
		fmt.Fprintf(&head, "%s %s path=%s", id, field(k.repo), field(k.path))
		if k.read != "" {
			fmt.Fprintf(&head, " read_path=%s", field(k.read))
		}
		if k.hash != "" {
			fmt.Fprintf(&head, " hash=%s", field(k.hash))
		}
		head.WriteByte('\n')
		return id
	}
	write(ref, &body)
	if coverage != nil {
		fmt.Fprintf(&body, "coverage=%s", field(coverage.Status))
		for _, m := range coverage.Missing {
			fmt.Fprintf(&body, " %s", field(m))
		}
		if coverage.Next != "" {
			fmt.Fprintf(&body, " next=%q", coverage.Next)
		}
		body.WriteByte('\n')
	}
	for _, gap := range gaps {
		fmt.Fprintf(&body, "gap %s=%s\n", field(gap.Role), field(gap.Reason))
	}
	for _, w := range warnings {
		fmt.Fprintf(&body, "warning=%q\n", w)
	}
	if timing.ModelTurns > 0 {
		fmt.Fprintf(&body, "model_turns=%d input=%d output=%d\n", timing.ModelTurns, timing.PromptTokens, timing.OutputTokens)
	}
	fmt.Fprintf(&body, "budget=%d/%d truncated=%t", budget.Used, budget.Requested, budget.Truncated)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: head.String() + body.String()}}}
}

func workspaceSearchText(r core.ContextResult) *mcp.CallToolResult {
	return workspaceText(r.Repositories, r.Coverage, r.Budget, r.Warnings, r.Gaps, r.Timing, func(ref func(fileKey) string, b *strings.Builder) {
		for _, e := range r.Evidence {
			e.Path = ref(fileKey{e.RepositoryID, e.Path, e.ReadPath, e.FileHash})
			writeLocation(b, e)
		}
	})
}

func workspaceImpactText(r core.ImpactResult) *mcp.CallToolResult {
	return workspaceText(r.Repositories, r.Coverage, r.Budget, r.Warnings, nil, r.Timing, func(ref func(fileKey) string, b *strings.Builder) {
		emit := func(label string, c core.Candidate) {
			f := ref(fileKey{c.RepositoryID, c.Path, c.ReadPath, c.FileHash})
			if c.Hops > 0 {
				fmt.Fprintf(b, "hops=%d ", c.Hops)
			}
			if c.CallLine > 0 {
				fmt.Fprintf(b, "call_line=%d ", c.CallLine)
			}
			if c.Flow != "" {
				fmt.Fprintf(b, "flow=%s ", field(c.Flow))
			}
			writeLocation(b, core.Evidence{ID: label, Path: f, Symbol: c.Symbol, StartLine: c.StartLine, EndLine: c.EndLine, Direction: c.Direction, Relation: c.Relation, Resolution: c.Resolution})
		}
		emit("origin", r.Origin)
		for _, c := range r.Matches {
			emit("match", c)
		}
	})
}

func specText(r app.SpecContext) *mcp.CallToolResult {
	result := workspaceText(r.Repositories, r.Coverage, r.Budget, nil, nil, core.Timing{}, func(ref func(fileKey) string, b *strings.Builder) {
		for _, n := range r.Locations {
			f := ref(fileKey{n.RepositoryID, n.Path, n.ReadPath, n.FileHash})
			writeLocation(b, core.Evidence{ID: n.Ref, Role: n.Role, Path: f, Symbol: n.Symbol, StartLine: n.StartLine, EndLine: n.EndLine})
		}
		for _, e := range r.Links {
			fmt.Fprintf(b, "%s %s %s %s %s", field(e.Origin), field(e.Direction), field(e.Target), field(e.Relation), field(e.Resolution))
			if e.Hops > 0 {
				fmt.Fprintf(b, " hops=%d", e.Hops)
			}
			if e.CallLine > 0 {
				fmt.Fprintf(b, " call_line=%d", e.CallLine)
			}
			if e.Flow != "" {
				fmt.Fprintf(b, " flow=%s", field(e.Flow))
			}
			b.WriteByte('\n')
		}
	})
	if len(r.Checks) > 0 {
		text := result.Content[0].(*mcp.TextContent)
		text.Text = "Verify in source before drafting:\n" + strings.Join(r.Checks, "\n") + "\n" + text.Text
	}
	return result
}
