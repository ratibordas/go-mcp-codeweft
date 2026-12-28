package indexer

import (
	"context"
	"errors"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
	"github.com/ratibordas/go-mcp-codeweft/internal/project"
	"github.com/ratibordas/go-mcp-codeweft/internal/store"
)

type CodeVectors struct {
	Profile  config.CodeVectors
	Store    *store.Store
	Embedder core.Embedder
}

// The anti-join is also the durable retry queue. Bound both the work per
// refresh and the total delay before lexical results become available.
func (v *CodeVectors) backfill(ctx context.Context, root, projectID string, generation uint64) error {
	const page = 256
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	units, err := v.Store.MissingCodeVectors(ctx, projectID, v.Profile, page+1)
	if err != nil {
		return err
	}
	more := len(units) > page
	if more {
		units = units[:page]
	}
	for len(units) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := units[:min(embeddingBatchSize, len(units))]
		texts := make([]string, len(batch))
		for j, u := range batch {
			texts[j] = u.Text
		}
		vectors, err := v.Embedder.Embed(ctx, texts)
		if err != nil {
			return err
		}
		if len(vectors) != len(batch) {
			return errors.New("incomplete code embedding batch")
		}
		for j, vector := range vectors {
			batch[j].Embedding = vector
		}
		lock, err := project.LockWriter(ctx, root)
		if err != nil {
			return err
		}
		next, err := v.Store.NextGeneration(ctx, projectID)
		if err == nil && next != generation+1 {
			err = errors.New("index generation superseded")
		}
		if err == nil {
			err = v.Store.WriteCodeVectors(ctx, projectID, v.Profile, batch)
		}
		lock.Close()
		if err != nil {
			return err
		}
		units = units[len(batch):]
	}
	if more {
		return errors.New("backfill incomplete")
	}
	return nil
}

func (v *CodeVectors) Search(ctx context.Context, project, question string, paths []string) ([]core.Candidate, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	vectors, err := v.Embedder.Embed(ctx, []string{question})
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 {
		return nil, errors.New("missing query embedding")
	}
	return v.Store.SearchCodeVectors(ctx, project, v.Profile, vectors[0], paths, 50)
}

func (i *Indexer) updateCodeVectors(ctx context.Context, result *core.SyncResult) error {
	if i.codeReady && i.codeGeneration == result.Generation {
		return nil
	}
	if err := i.cfg.CodeVectors.backfill(ctx, i.cfg.Root, i.cfg.ProjectID, result.Generation); err != nil {
		warning := "code vectors pending"
		result.Warnings = append(result.Warnings, warning)
		i.tracker.warn(warning)
		i.tracker.finish(result.Generation, true, nil)
		return ctx.Err()
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.codeReady = true
	i.codeGeneration = result.Generation
	return nil
}
