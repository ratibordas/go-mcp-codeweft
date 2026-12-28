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
)

type CommandService interface {
	SearchContext(context.Context, core.SearchRequest, core.ProgressSink) (core.ContextResult, error)
	Impact(context.Context, core.ImpactRequest, core.ProgressSink) (core.ImpactResult, error)
	Refresh(context.Context, indexer.Mode, core.ProgressSink) (core.SyncResult, error)
	Status(context.Context, core.ProgressSink) (core.IndexStatus, error)
}

type Services struct {
	Workspace *app.Workspace
	Commands  CommandService
	Version   string
}

type searchInput struct {
	IncludeHashes bool     `json:"include_hashes,omitempty" jsonschema:"include project and file hashes for local spec review in direct or rerank mode"`
	Intent        string   `json:"intent,omitempty" jsonschema:"optional lookup or change for explicit coverage"`
	Question      string   `json:"question" jsonschema:"question about the current project"`
	Paths         []string `json:"paths,omitempty" jsonschema:"optional project-relative path scopes"`
	MaxTokens     int      `json:"max_tokens,omitempty" jsonschema:"maximum context tokens from 256 to 12000"`
}

type impactInput struct {
	Symbol    string `json:"symbol,omitempty" jsonschema:"Use relative/path#symbol from search_context for duplicate names or an exact unique symbol. Omit path."`
	Path      string `json:"path,omitempty" jsonschema:"Project-relative file path instead of symbol. Prefer this for duplicate names. Omit symbol."`
	Direction string `json:"direction" jsonschema:"upstream, downstream, or both"`
	Depth     int    `json:"depth" jsonschema:"graph depth from 1 to 2"`
	MaxTokens int    `json:"max_tokens,omitempty" jsonschema:"maximum location tokens from 256 to 12000"`
}

type refreshInput struct {
	Mode string `json:"mode" jsonschema:"delta or full"`
}

type statusInput struct{}

func registerTools(server *mcp.Server, services Services) {
	if services.Workspace != nil {
		registerWorkspace(server, services.Workspace)
		return
	}
	compact := os.Getenv("CODEWEFT_COMPACT") == "true"
	mcp.AddTool(server, &mcp.Tool{Name: "search_context", Description: "Ask the local repository agent for compact current context with exact cited locations."},
		func(ctx context.Context, request *mcp.CallToolRequest, input searchInput) (*mcp.CallToolResult, core.ContextResult, error) {
			if services.Commands == nil {
				return nil, core.ContextResult{}, errors.New("model command service is unavailable")
			}
			output, err := services.Commands.SearchContext(ctx, core.SearchRequest{Intent: input.Intent, Question: input.Question, Paths: input.Paths, MaxTokens: input.MaxTokens, IncludeHashes: input.IncludeHashes}, progressSink(request))
			if compact && err == nil {
				return compactSearch(output), output, nil
			}
			return nil, output, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "impact_analysis", Description: "Ask the local repository agent to investigate upstream or downstream code impact."},
		func(ctx context.Context, request *mcp.CallToolRequest, input impactInput) (*mcp.CallToolResult, core.ImpactResult, error) {
			if services.Commands == nil {
				return nil, core.ImpactResult{}, errors.New("model command service is unavailable")
			}
			if (input.Symbol == "") == (input.Path == "") {
				return nil, core.ImpactResult{}, errors.New("exactly one of symbol and path is required")
			}
			if input.Direction != "upstream" && input.Direction != "downstream" && input.Direction != "both" {
				return nil, core.ImpactResult{}, fmt.Errorf("unknown graph direction %q", input.Direction)
			}
			if input.Depth < 1 || input.Depth > 2 {
				return nil, core.ImpactResult{}, errors.New("graph depth must be 1 or 2")
			}
			output, err := services.Commands.Impact(ctx, core.ImpactRequest{Symbol: input.Symbol, Path: input.Path, Direction: input.Direction, Depth: input.Depth, MaxTokens: input.MaxTokens}, progressSink(request))
			if compact && err == nil {
				return compactImpact(output), output, nil
			}
			return nil, output, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "refresh_index", Description: "Ask the local repository agent to control and verify an index refresh."},
		func(ctx context.Context, request *mcp.CallToolRequest, input refreshInput) (*mcp.CallToolResult, core.SyncResult, error) {
			if services.Commands == nil {
				return nil, core.SyncResult{}, errors.New("model command service is unavailable")
			}
			mode := indexer.Mode(input.Mode)
			if mode != indexer.Delta && mode != indexer.Full {
				return nil, core.SyncResult{}, fmt.Errorf("unknown index mode %q", input.Mode)
			}
			output, err := services.Commands.Refresh(ctx, mode, progressSink(request))
			return nil, output, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "index_status", Description: "Ask the local repository agent to inspect index state, progress, throughput, and ETA."},
		func(ctx context.Context, request *mcp.CallToolRequest, _ statusInput) (*mcp.CallToolResult, core.IndexStatus, error) {
			if services.Commands == nil {
				return nil, core.IndexStatus{}, errors.New("model command service is unavailable")
			}
			output, err := services.Commands.Status(ctx, progressSink(request))
			return nil, output, err
		})
}

func progressSink(request *mcp.CallToolRequest) core.ProgressSink {
	if request == nil || request.Params == nil {
		return nil
	}
	token := request.Params.GetProgressToken()
	if token == nil {
		return nil
	}
	return func(ctx context.Context, progress core.Progress) {
		_ = request.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
			ProgressToken: token, Progress: float64(progress.Completed), Total: float64(progress.Total), Message: progress.Message(),
		})
	}
}
