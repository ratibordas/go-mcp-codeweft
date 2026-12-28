package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/app"
	"github.com/ratibordas/go-mcp-codeweft/internal/benchmark"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/mcpserver"
	"github.com/ratibordas/go-mcp-codeweft/internal/spec"
)

var version = "dev"

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		slog.Error("codeweft failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	return runTo(ctx, args, os.Stdout)
}

func runTo(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "help" {
		return nil
	}
	command := args[0]
	if command == "version" || command == "--version" {
		if len(args) != 1 {
			return errors.New("version takes no arguments")
		}
		_, err := fmt.Fprintln(stdout, version)
		return err
	}
	if command == "snapshot" {
		return snapshotCommand(ctx, args[1:], stdout)
	}
	if command == "compare" {
		if len(args) != 3 || args[1] != "--pairs" {
			return errors.New("compare requires --pairs FILE")
		}
		var pairs []benchmark.Pair
		if err := loadJSON(args[2], &pairs); err != nil {
			return err
		}
		if len(pairs) == 0 {
			return errors.New("expected at least one benchmark pair")
		}
		return printJSON(stdout, benchmark.Compare(pairs))
	}
	if command == "probe-chat" {
		if len(args) != 1 {
			return errors.New("probe-chat takes no project or arguments")
		}
		profile, err := config.ChatProfile(os.LookupEnv)
		if err != nil {
			return err
		}
		result, err := agent.ProbeChat(ctx, profile)
		if err != nil {
			return err
		}
		return printJSON(stdout, result)
	}
	if command != "serve" && command != "index" && command != "search" && command != "status" && command != "benchmark" && command != "purge" && command != "spec" {
		return fmt.Errorf("unknown command %q", command)
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	projectRoot := flags.String("project", "", "project root")
	workspace := flags.String("workspace", "", "operator-controlled workspace JSON for serve")
	configPath := flags.String("config", "", "configuration file")
	full := flags.Bool("full", false, "full index")
	question := flags.String("question", "", "search question")
	intent := flags.String("intent", "", "lookup or change")
	hashes := flags.Bool("include-hashes", false, "return hashes for offline spec review")
	proposal := flags.String("proposal", "", "author's Markdown proposal")
	evidence := flags.String("evidence", "", "structured search result")
	manual := flags.Bool("manual", false, "use manually inspected locations")
	maxTokens := flags.Int("max-tokens", 0, "maximum context tokens")
	suite := flags.String("suite", "", "benchmark suite")
	yes := flags.Bool("yes", false, "confirm purge")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *workspace != "" {
		if command != "serve" || *projectRoot != "" || *configPath != "" {
			return errors.New("--workspace requires serve without --project or --config")
		}
		ws, err := app.OpenWorkspace(*workspace, os.LookupEnv)
		if err != nil {
			return err
		}
		defer ws.Close()
		return mcpserver.Run(ctx, mcpserver.Services{Workspace: ws, Version: version})
	}
	if command == "search" && *question == "" {
		return errors.New("--question is required")
	}
	if command == "benchmark" && *suite == "" {
		return errors.New("--suite is required")
	}
	if command == "purge" && !*yes {
		return errors.New("purge requires --yes")
	}
	configArgs := []string{"--project", *projectRoot}
	if *configPath != "" {
		configArgs = append(configArgs, "--config", *configPath)
	}
	if command == "spec" {
		if *proposal == "" || *evidence == "" {
			return errors.New("spec requires --proposal and --evidence")
		}
		// Read local index exclusions without initializing model or database profiles.
		cfg, err := config.Load(configArgs, func(string) (string, bool) { return "", false })
		if err != nil {
			return err
		}
		draft, err := os.ReadFile(*proposal)
		if err != nil {
			return err
		}
		var result core.ContextResult
		if err := loadJSON(*evidence, &result); err != nil {
			return err
		}
		rendered, err := spec.Render(cfg, string(draft), result, *manual)
		if err != nil {
			return err
		}
		_, err = io.WriteString(stdout, rendered)
		return err
	}
	cfg, err := config.Load(configArgs, os.LookupEnv)
	if err != nil {
		return err
	}
	var benchmarkSuite benchmark.Suite
	if command == "benchmark" {
		benchmarkSuite, err = benchmark.LoadSuite(*suite)
		if err != nil {
			return err
		}
	}
	application, err := app.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer application.Close()
	switch command {
	case "serve":
		application.StartInitial(ctx)
		return mcpserver.Run(ctx, mcpserver.Services{Commands: application.Agent, Version: version})
	case "index":
		mode := indexer.Delta
		if *full {
			mode = indexer.Full
		}
		result, err := application.Index.Sync(ctx, mode, cliProgress)
		if err != nil {
			return err
		}
		return printJSON(stdout, result)
	case "search":
		result, err := application.Agent.SearchContext(ctx, core.SearchRequest{Question: *question, MaxTokens: *maxTokens, Intent: *intent, IncludeHashes: *hashes}, cliProgress)
		if err != nil {
			return err
		}
		return printJSON(stdout, result)
	case "status":
		return printJSON(stdout, application.Index.Status())
	case "benchmark":
		report, err := benchmark.Run(ctx, cfg.ProjectRoot, benchmarkSuite, benchmark.Services{Index: application.Index, Retrieval: application.Retrieval, Commands: application.Agent})
		if err != nil {
			return err
		}
		return printJSON(stdout, report)
	case "purge":
		fmt.Fprintf(stdout, "purging project %s (%s)\n", application.ProjectID, cfg.ProjectRoot)
		return application.Purge(ctx)
	}
	return nil
}

func loadJSON(path string, value any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("expected exactly one JSON value")
	}
	return nil
}

func cliProgress(_ context.Context, progress core.Progress) {
	slog.Info(progress.Message())
}

func printJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
