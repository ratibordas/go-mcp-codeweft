package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/retrieval"
)

type workspaceScope struct {
	IDs []string `json:"repository_ids" jsonschema:"explicit configured repository IDs"`
}

type workspaceSearch struct {
	workspaceScope
	searchInput
}

type specInput struct {
	workspaceScope
	Query         string `json:"query,omitempty" jsonschema:"alternative to question; provide only one"`
	Question      string `json:"question,omitempty" jsonschema:"concise behavior and domain terms in the source language (usually English), no starting symbols needed"`
	MaxTokens     int    `json:"max_tokens,omitempty" jsonschema:"shared location and link budget, default 3500"`
	IncludeHashes bool   `json:"include_hashes,omitempty" jsonschema:"include file hashes for private attachments"`
}

type workspaceImpact struct {
	ReadPath string `json:"read_path,omitempty" jsonschema:"copy a workspace read_path exactly instead of symbol or path"`
	workspaceScope
	impactInput
	Origin string `json:"origin_repository_id" jsonschema:"one selected repository containing the origin"`
}

type workspaceRefresh struct {
	workspaceScope
	refreshInput
}

func registerWorkspace(server *mcp.Server, ws *app.Workspace) {
	compact := os.Getenv("CODEWEFT_COMPACT") == "true"
	mcp.AddTool(server, &mcp.Tool{Name: "spec_context", Description: "Start a spec or plan in one call with repository_ids and question. Discover entry points, callers, downstream effects, HTTP and grouping hints across selected repositories. Use read_path verbatim for focused source reads. Check coverage.missing and verify inferred links, grouping keys, alternative paths and tests."},
		func(ctx context.Context, req *mcp.CallToolRequest, in specInput) (*mcp.CallToolResult, app.SpecContext, error) {
			if in.Query != "" {
				if in.Question != "" {
					return nil, app.SpecContext{}, errors.New("provide only question or query")
				}
				in.Question = in.Query
			}
			out, err := ws.SpecContext(ctx, in.IDs, in.Question, in.MaxTokens, in.IncludeHashes, progressSink(req))
			if err != nil {
				return nil, app.SpecContext{}, err
			}
			return specText(out), out, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "impact_analysis", Description: "Trace a decision or write boundary. Copy origin_repository_id and exactly one of read_path, path or symbol (path#symbol for collisions). Use depth 2 for data flow and grouping keys. Check coverage.missing locally. Verify inferred or manual links."},
		func(ctx context.Context, req *mcp.CallToolRequest, in workspaceImpact) (*mcp.CallToolResult, core.ImpactResult, error) {
			if in.ReadPath != "" {
				if in.Path != "" || in.Symbol != "" {
					return nil, core.ImpactResult{}, errors.New("use only one of read_path, path or symbol")
				}
				p, err := ws.RepositoryPath(in.Origin, in.ReadPath)
				if err != nil {
					return nil, core.ImpactResult{}, err
				}
				in.Path = p
			}
			out, err := ws.Impact(ctx, in.IDs, in.Origin, core.ImpactRequest{Symbol: in.Symbol, Path: in.Path, Direction: in.Direction, Depth: in.Depth, MaxTokens: in.MaxTokens}, progressSink(req))
			if errors.Is(err, retrieval.ErrMissingOrigin) {
				err = fmt.Errorf("%w; copy the entire path from %s, including any repeated directory, or retry with the returned symbol", err, in.Origin)
			}
			if compact && err == nil {
				return workspaceImpactText(out), out, nil
			}
			return nil, out, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "index_status", Description: "Inspect only selected repository indexes."},
		func(ctx context.Context, req *mcp.CallToolRequest, in workspaceScope) (*mcp.CallToolResult, app.IndexReport, error) {
			out, err := ws.Index(ctx, in.IDs, "", nil)
			return nil, out, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "refresh_index", Description: "Refresh only selected repository indexes."},
		func(ctx context.Context, req *mcp.CallToolRequest, in workspaceRefresh) (*mcp.CallToolResult, app.IndexReport, error) {
			mode := indexer.Mode(in.Mode)
			if mode != indexer.Full && mode != indexer.Delta {
				return nil, app.IndexReport{}, errors.New("expected delta or full")
			}
			out, err := ws.Index(ctx, in.IDs, mode, progressSink(req))
			return nil, out, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "search_context", Description: "Search selected repositories. For shell reads from the checkouts' parent use read_path verbatim, including repeated folders. For MCP paths use path verbatim. Use a few concrete identifiers and behavior terms in the source language (usually English), translating the task first. Start with 1200 tokens. If hits miss the requested operation, narrow or check source before tracing impact."},
		func(ctx context.Context, req *mcp.CallToolRequest, in workspaceSearch) (*mcp.CallToolResult, core.ContextResult, error) {
			out, err := ws.Search(ctx, in.IDs, core.SearchRequest{Question: in.Question, Paths: in.Paths, Intent: in.Intent, IncludeHashes: in.IncludeHashes, MaxTokens: in.MaxTokens}, progressSink(req))
			if compact && err == nil {
				return workspaceSearchText(out), out, nil
			}
			return nil, out, err
		})
}
