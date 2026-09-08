package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const instructions = "Use search_context before broad repository scanning and impact_analysis before changing shared code. Every tool delegates investigation to the local Codeweft model agent and returns compact, current repository locations."

func New(services Services) *mcp.Server {
	version := services.Version
	if version == "" {
		version = "dev"
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "codeweft", Version: version}, &mcp.ServerOptions{Instructions: instructions})
	registerTools(server, services)
	return server
}

func Run(ctx context.Context, services Services) error {
	return New(services).Run(ctx, &mcp.StdioTransport{})
}
