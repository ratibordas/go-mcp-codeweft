// Package spec attaches a local, non-normative evidence review to an author's proposal.
package spec

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/citations"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/project"
)

const (
	start = "<!-- codeweft:review -->"
	end   = "<!-- /codeweft:review -->"
)

// Render leaves the author's template and decisions outside the generated review.
func Render(cfg config.Config, proposal string, result core.ContextResult, manual bool) (string, error) {
	id, err := app.ProjectID(cfg.ProjectRoot)
	if err != nil {
		return "", err
	}
	if !manual && (id != result.ProjectID || result.Freshness.Generation == 0) {
		return "", errors.New("missing generation or wrong project, capture search_context with include_hashes in the intended checkout")
	}
	root, err := os.OpenRoot(cfg.ProjectRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	before, tail, exists := strings.Cut(proposal, start)
	_, after, closed := strings.Cut(tail, end)
	if exists != closed || strings.Count(proposal, start) > 1 || strings.Count(proposal, end) > 1 || strings.Contains(before, end) {
		return "", errors.New("ambiguous Codeweft review markers")
	}
	if !exists {
		before += "\n\n"
		after = "\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s\n## Evidence review\n\nProject %s. ", before, start, inline(id[:12]))
	if manual {
		b.WriteString("Manual fallback. Only local citation ranges were checked. Pending MCP checks include search, impact and freshness.\n\n")
	} else {
		fmt.Fprintf(&b, "MCP generation %d %s. Rechecked cited files locally.\n\n", result.Freshness.Generation, inline(result.Freshness.State))
	}
	if result.Budget.Truncated {
		b.WriteString("- Search was truncated. Check missing consumers.\n")
	}
	for _, gap := range result.Gaps {
		fmt.Fprintf(&b, "- Gap %s %s\n", inline(gap.Role), inline(gap.Reason))
	}
	for _, p := range result.Freshness.Pending {
		fmt.Fprintf(&b, "- Pending %s\n", inline(p))
	}
	if len(result.Warnings) > 0 {
		fmt.Fprintf(&b, "- Check %d search warnings in the source result.\n", len(result.Warnings))
	}
	accepted, pending := map[string][]string{}, map[string][]string{}
	code := false
	files := map[string]source{}
	remaining := int64(32 << 20)
	verified := citations.Check(result.Evidence, func(e core.Evidence) []string {
		file, ok := files[e.Path]
		if !ok {
			file = readSource(root, cfg, e.Path, &remaining)
			files[e.Path] = file
		}
		checkHash := !manual || e.FileHash != ""
		if slices.Contains(result.Freshness.Pending, e.Path) || checkHash && e.FileHash != file.hash {
			return nil
		}
		return file.lines
	})
	for i, e := range result.Evidence {
		ref := fmt.Sprintf("%s:%d-%d", e.Path, e.StartLine, e.EndLine)
		if !verified[i] {
			fmt.Fprintf(&b, "- Stale or unverified %s %s. Recheck any dependent decision.\n", inline(e.Symbol+e.Heading), inline(ref))
			continue
		}
		if e.Type != "documentation" {
			code = true
			line := strings.Join([]string{inline(e.Role), inline(e.Symbol), inline(ref), inline(strings.TrimSpace(e.Direction + " " + e.Relation + " " + e.Resolution))}, " ")
			fmt.Fprintf(&b, "- %s\n", strings.TrimSpace(line))
			continue
		}
		label := "Documentation"
		// OpenSpec wraps the same requirement in different parent sections in deltas.
		heading := e.Heading
		if i := strings.LastIndex(heading, " > "); i >= 0 {
			heading = heading[i+3:]
		}
		switch {
		case strings.HasPrefix(e.Path, "openspec/specs/") && strings.HasSuffix(e.Path, "/spec.md"):
			label = "Accepted requirement"
			accepted[heading] = append(accepted[heading], e.Quote)
		case strings.HasPrefix(e.Path, "openspec/changes/archive/"):
			label = "Historical record"
		case strings.HasPrefix(e.Path, "openspec/changes/"):
			label = "Pending change"
			pending[heading] = append(pending[heading], e.Quote)
		case strings.HasPrefix(e.Path, "docs/adr/"):
			label = "ADR"
		}
		fmt.Fprintf(&b, "- %s %s %s %s\n", label, inline(e.Heading), inline(ref), inline(e.Quote))
	}
	if !code {
		b.WriteString("- Check current implementation and affected consumers.\n")
	}
	if len(accepted) == 0 {
		b.WriteString("- Check accepted requirements. None verified in this result.\n")
	}
	for _, heading := range slices.Sorted(maps.Keys(accepted)) {
		if p, ok := pending[heading]; ok && !slices.Equal(p, accepted[heading]) && heading != "" {
			fmt.Fprintf(&b, "\nConflict to review under %s. Compare the draft with the accepted text and implementation before changing the contract.\n", inline(heading))
		}
	}
	return b.String() + end + after, nil
}

type source struct {
	hash  string
	lines []string
}

func readSource(root *os.Root, cfg config.Config, p string, remaining *int64) source {
	if !fs.ValidPath(p) || strings.Contains(p, "\\") || *remaining <= 0 {
		return source{}
	}
	for name := p; name != "."; name = path.Dir(name) {
		info, err := root.Lstat(name)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return source{}
		}
	}
	meta, why, err := project.InspectWithIndex(cfg.ProjectRoot, p, cfg.Index)
	if err != nil || why != "" || meta.Size > *remaining {
		return source{}
	}
	f, err := root.Open(p)
	if err != nil {
		return source{}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, meta.Size+1))
	*remaining -= int64(len(data))
	if err != nil || int64(len(data)) != meta.Size {
		return source{}
	}
	text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	return source{fmt.Sprintf("%x", sha256.Sum256(data)), strings.Split(strings.TrimSuffix(text, "\n"), "\n")}
}

func inline(s string) string {
	if s == "" {
		return ""
	}
	return "`" + strings.NewReplacer("`", "'", "<!--", "‹!--").Replace(strings.Join(strings.Fields(s), " ")) + "`"
}
