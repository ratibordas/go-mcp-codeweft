package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"
	"sync"

	"github.com/ratibordas/go-mcp-codeweft/internal/agent"
	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/indexer"
	"github.com/ratibordas/go-mcp-codeweft/internal/ollama"
	"github.com/ratibordas/go-mcp-codeweft/internal/project"
	"github.com/ratibordas/go-mcp-codeweft/internal/retrieval"
	"github.com/ratibordas/go-mcp-codeweft/internal/scipindex"
	"github.com/ratibordas/go-mcp-codeweft/internal/store"
)

type App struct {
	root        string
	ProjectID   string
	Store       *store.Store
	Index       *indexer.Indexer
	Retrieval   *retrieval.Service
	Agent       *agent.Service
	InitialMode indexer.Mode

	start  sync.Once
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func Open(ctx context.Context, cfg config.Config) (*App, error) {
	projectID, err := ProjectID(cfg.ProjectRoot)
	if err != nil {
		return nil, err
	}
	dsn, err := clickHouseDSN(cfg.ClickHouse)
	if err != nil {
		return nil, err
	}
	overlay, err := scipindex.Load(cfg.SCIPPath)
	if err != nil {
		return nil, fmt.Errorf("load SCIP: %w", err)
	}
	database, err := store.New(dsn)
	if err != nil {
		return nil, err
	}
	closeOnError := func(err error) (*App, error) {
		_ = database.Close()
		return nil, err
	}
	if err := database.Migrate(ctx); err != nil {
		return closeOnError(err)
	}
	models := ollama.New(cfg.Ollama, nil)
	var embedder core.Embedder = models
	if cfg.Mode == "direct" || (cfg.Mode == "rerank" && !cfg.DocumentEmbeddings) {
		embedder = nil
	} else {
		database = database.WithDocumentProfile(models.DocumentProfile())
	}
	var code *indexer.CodeVectors
	if cfg.CodeVectors != nil {
		code = &indexer.CodeVectors{Profile: *cfg.CodeVectors, Store: database, Embedder: models.WithEncoder(*cfg.CodeVectors)}
	}
	idx := indexer.New(indexer.Config{
		SCIP:              overlay,
		BoundedEmbeddings: cfg.Mode == "rerank",
		CodeVectors:       code,
		ProjectID:         projectID, Root: cfg.ProjectRoot, Index: cfg.Index,
		TextOnly: embedder == nil, Store: indexer.NewStoreAdapter(database), Embedder: embedder,
	})
	if err := idx.Initialize(ctx); err != nil {
		return closeOnError(err)
	}
	retriever := retrieval.New(retrieval.Config{
		DisablePageRank: cfg.DisablePageRank,
		CodeVectors:     code,
		ProjectID:       projectID, Freshener: idx, Store: database, Embedder: embedder,
		GraphDepth: cfg.Retrieval.GraphDepth, MaxTokens: cfg.Retrieval.MaxTokens,
	})
	agentCfg := agent.Config{
		ProjectID: projectID, Root: cfg.ProjectRoot, Chat: models, Index: idx, Store: database, Embedder: embedder,
		MaxTokens: cfg.Retrieval.MaxTokens, ContextTokens: cfg.Ollama.ContextTokens,
	}
	if cfg.Mode == "direct" || cfg.Mode == "rerank" {
		agentCfg.Direct = retriever
	}
	if cfg.Mode == "rerank" {
		if cfg.CompatibleChat != nil {
			agentCfg.Chat = *cfg.CompatibleChat
		}
		agentCfg.Refiner = agent.NewRefiner(agentCfg.Chat)
	}
	modelAgent := agent.New(agentCfg)
	return &App{root: cfg.ProjectRoot, ProjectID: projectID, Store: database, Index: idx, Retrieval: retriever, Agent: modelAgent, InitialMode: initialMode(idx.Manifest())}, nil
}

func (a *App) StartInitial(ctx context.Context) {
	if a == nil || a.Index == nil {
		return
	}
	a.start.Do(func() {
		ctx, a.cancel = context.WithCancel(ctx)
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			if _, err := a.Index.Sync(ctx, a.InitialMode, nil); err != nil && ctx.Err() == nil {
				slog.Error("initial indexing failed", "error", err)
			}
		}()
	})
}

func (a *App) Purge(ctx context.Context) error {
	if a == nil || a.Store == nil {
		return fmt.Errorf("application is not open")
	}
	lock, err := project.LockWriter(ctx, a.root)
	if err != nil {
		return err
	}
	defer lock.Close()
	return a.Store.Purge(ctx, a.ProjectID)
}

func (a *App) Close() error {
	if a == nil || a.Store == nil {
		return nil
	}
	if a.cancel != nil {
		a.cancel()
	}
	a.wg.Wait()
	return a.Store.Close()
}

func ProjectID(root string) (string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("canonicalize project root: %w", err)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("canonicalize project root: %w", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(root))), nil
}

func initialMode(manifest map[string]core.FileState) indexer.Mode {
	if len(manifest) == 0 {
		return indexer.Full
	}
	for _, file := range manifest {
		expected := project.File{Kind: file.Kind, Language: file.Language}
		if file.ParserVersion != expected.ParserVersion() {
			return indexer.Full
		}
	}
	return indexer.Delta
}

func clickHouseDSN(cfg config.ClickHouse) (string, error) {
	parsed, err := url.Parse(cfg.DSN)
	if err != nil {
		return "", fmt.Errorf("invalid ClickHouse DSN")
	}
	if cfg.User != "" || cfg.Password != "" {
		if cfg.Password == "" {
			parsed.User = url.User(cfg.User)
		} else {
			user := cfg.User
			if user == "" {
				user = parsed.User.Username()
			}
			if user == "" {
				user = "default"
			}
			parsed.User = url.UserPassword(user, cfg.Password)
		}
	}
	return parsed.String(), nil
}
