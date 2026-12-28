package mcpserver

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// Keep one record per line, including when a project path contains delimiters.
func field(s string) string {
	for _, r := range s {
		if !unicode.IsPrint(r) || unicode.IsSpace(r) || strings.ContainsRune(":=\"\\", r) {
			return strconv.Quote(s)
		}
	}
	return s
}

func compactSearch(result core.ContextResult) *mcp.CallToolResult {
	var b strings.Builder
	fmt.Fprintf(&b, "summary=%q\n", result.Summary)
	for _, e := range result.Evidence {
		writeLocation(&b, e)
	}
	for _, gap := range result.Gaps {
		fmt.Fprintf(&b, "gap %s=%s\n", field(gap.Role), field(gap.Reason))
	}
	return finishText(&b, result.Freshness, result.Budget, result.Warnings)
}

func compactImpact(result core.ImpactResult) *mcp.CallToolResult {
	var b strings.Builder
	write := func(label string, c core.Candidate) {
		if c.Hops > 1 {
			label += " indirect"
		}
		if c.CallLine > 0 {
			label += fmt.Sprintf(" call_line=%d", c.CallLine)
		}
		writeLocation(&b, core.Evidence{
			ID: label, Path: c.Path, Symbol: c.Symbol, StartLine: c.StartLine, EndLine: c.EndLine,
			Direction: c.Direction, Relation: c.Relation, Resolution: c.Resolution,
		})
	}
	write("origin", result.Origin)
	for _, match := range result.Matches {
		write("match", match)
	}
	fresh := core.Freshness{State: "unknown", Generation: result.Generation}
	if result.Freshness != nil {
		fresh = *result.Freshness
	}
	return finishText(&b, fresh, result.Budget, result.Warnings)
}

func writeLocation(b *strings.Builder, e core.Evidence) {
	fmt.Fprintf(b, "%s %s:%d", field(e.ID), field(e.Path), e.StartLine)
	if e.EndLine != e.StartLine {
		fmt.Fprintf(b, "-%d", e.EndLine)
	}
	if e.Symbol != "" {
		fmt.Fprintf(b, " %s", field(e.Symbol))
	}
	for _, attr := range [][2]string{
		{"role", e.Role}, {"direction", e.Direction}, {"relation", e.Relation},
		{"resolution", e.Resolution}, {"heading", e.Heading}, {"quote", e.Quote},
	} {
		if attr[1] != "" {
			fmt.Fprintf(b, " %s=%s", attr[0], field(attr[1]))
		}
	}
	b.WriteByte('\n')
}

func finishText(b *strings.Builder, f core.Freshness, budget core.Budget, warnings []string) *mcp.CallToolResult {
	for _, path := range f.Pending {
		fmt.Fprintf(b, "pending=%s\n", field(path))
	}
	for _, warning := range warnings {
		fmt.Fprintf(b, "warning=%q\n", warning)
	}
	fmt.Fprintf(b, "state=%s generation=%d budget=%d/%d truncated=%t", field(f.State), f.Generation, budget.Used, budget.Requested, budget.Truncated)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}
