package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
)

type workspaceScope struct {
	IDs []string `json:"repository_ids" jsonschema:"explicit configured repository IDs"`
}

type workspaceSearch struct {
	workspaceScope
	searchInput
}

type workspaceImpact struct {
	workspaceScope
	impactInput
	Origin string `json:"origin_repository_id" jsonschema:"one selected repository containing the origin"`
}

type workspaceRefresh struct {
	workspaceScope
	refreshInput
}

func registerWorkspace(server *mcp.Server, ws *app.Workspace) {
	mcp.AddTool(server, &mcp.Tool{Name: "impact_analysis", Description: "Trace a decision or write boundary, not just the first search hit. Use relative/path#symbol to distinguish client and server. Prefer depth 1. Check hops, direction and resolution. Manual mappings and inferred callbacks need source review."},
		func(ctx context.Context, req *mcp.CallToolRequest, in workspaceImpact) (*mcp.CallToolResult, core.ImpactResult, error) {
			out, err := ws.Impact(ctx, in.IDs, in.Origin, core.ImpactRequest{Symbol: in.Symbol, Path: in.Path, Direction: in.Direction, Depth: in.Depth, MaxTokens: in.MaxTokens}, progressSink(req))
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
	mcp.AddTool(server, &mcp.Tool{Name: "search_context", Description: "Search selected repositories within one location budget. Use a few concrete identifiers and behavior terms in the source language (usually English), translating the task first. Start with 1200 tokens. If hits miss the requested operation, narrow or check source before tracing impact."},
		func(ctx context.Context, req *mcp.CallToolRequest, in workspaceSearch) (*mcp.CallToolResult, core.ContextResult, error) {
			out, err := ws.Search(ctx, in.IDs, core.SearchRequest{Question: in.Question, Paths: in.Paths, Intent: in.Intent, IncludeHashes: in.IncludeHashes, MaxTokens: in.MaxTokens}, progressSink(req))
			return nil, out, err
		})
}
