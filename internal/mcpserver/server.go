package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const instructions = "Use search_context before broad repository scanning and impact_analysis before changing shared code. Check freshness before relying on a location."

func New(services Services) *mcp.Server {
	version := services.Version
	if version == "" {
		version = "dev"
	}
	guide := instructions
	if services.Workspace != nil {
		guide += " Select explicit repository_ids for every operation and a single origin_repository_id for impact. Check each repository's state separately."
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "codeweft", Version: version}, &mcp.ServerOptions{Instructions: guide})
	registerTools(server, services)
	return server
}

func Run(ctx context.Context, services Services) error {
	return New(services).Run(ctx, &mcp.StdioTransport{})
}
