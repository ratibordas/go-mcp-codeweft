package store

import (
	"context"
	"fmt"
	"math"

	"github.com/ratibordas/go-mcp-codeweft/internal/config"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

// The active manifest selects a file version. The symbol hash additionally
// permits reuse when another declaration in the same file has changed.
const activeSymbols = activeFilesCTE + `, symbols AS (
	SELECT u.id AS id, u.path AS path, u.file_hash AS file_hash, u.start_line AS start_line, u.end_line AS end_line,
		u.language AS language, u.extension AS extension, u.kind AS kind, u.weight AS weight,
		if(empty(u.qualified_name), u.name, u.qualified_name) AS symbol, SHA256(u.source) AS source_hash,
		substring(u.source, 1, 4096) AS fragment
	FROM code_units AS u
	INNER JOIN active_files AS f ON u.project_id=f.project_id AND u.path=f.path
		AND u.file_hash=f.file_hash AND u.generation=f.generation
	WHERE u.project_id=? AND NOT f.deleted AND u.kind NOT IN ('file','package') AND notEmpty(u.source)
)`

const vectorScope = `project_id=? AND encoder=? AND revision=? AND dimensions=? AND policy=?`
const vectorPolicy = "symbol-prefix-4096-v1"

// Cap memory for exact scans. Larger projects keep lexical results if a
// vector query exceeds its resource envelope.
const vectorSettings = " SETTINGS max_threads=2, max_block_size=2048, max_memory_usage=805306368"

type CodeVector struct {
	Path, ID, Hash, Text string
	Embedding            []float32
}

func vectorArgs(project string, cfg config.CodeVectors) []any {
	return []any{project, "ollama:" + cfg.Model, cfg.Revision, cfg.Dimensions, vectorPolicy}
}

func (s *Store) MissingCodeVectors(ctx context.Context, project string, cfg config.CodeVectors, limit int) ([]CodeVector, error) {
	query := activeSymbols + `
	SELECT u.path, u.id, u.source_hash, u.fragment FROM symbols AS u
	LEFT ANTI JOIN (SELECT path, unit_id, source_hash FROM code_vectors WHERE ` + vectorScope + `) AS v
	ON u.path=v.path AND u.id=v.unit_id AND u.source_hash=v.source_hash
	ORDER BY u.path, u.id LIMIT ?` + vectorSettings
	args := append([]any{project, project}, vectorArgs(project, cfg)...)
	rows, err := s.conn.Query(ctx, query, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []CodeVector
	for rows.Next() {
		var v CodeVector
		if err := rows.Scan(&v.Path, &v.ID, &v.Hash, &v.Text); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

func validVector(v []float32, dim int) bool {
	norm := 0.0
	for _, f := range v {
		norm += float64(f) * float64(f)
	}
	return len(v) == dim && norm > 0 && !math.IsInf(norm, 0)
}

func (s *Store) WriteCodeVectors(ctx context.Context, project string, cfg config.CodeVectors, vectors []CodeVector) error {
	rows := make([][]any, 0, len(vectors))
	for _, v := range vectors {
		if !validVector(v.Embedding, cfg.Dimensions) {
			return fmt.Errorf("invalid code embedding")
		}
		rows = append(rows, append(vectorArgs(project, cfg), v.Path, v.ID, v.Hash, v.Embedding))
	}
	return s.insertRows(ctx, "INSERT INTO code_vectors (project_id, encoder, revision, dimensions, policy, path, unit_id, source_hash, embedding)", rows)
}

func (s *Store) SearchCodeVectors(ctx context.Context, project string, cfg config.CodeVectors, vector []float32, paths []string, limit int) ([]core.Candidate, error) {
	if !validVector(vector, cfg.Dimensions) {
		return nil, fmt.Errorf("invalid query embedding")
	}
	pathSQL, pathArgs := pathPredicate("u", paths)
	// The optimizer can evaluate distance on mixed-dimension blocks before
	// applying vectorScope. Give it equal-length arrays in any evaluation order.
	// Keep the exact size filter so a resized row can never become a result.
	query := activeSymbols + `
	SELECT u.id,u.kind,u.language,u.extension,u.path,u.start_line,u.end_line,u.symbol,u.fragment,u.file_hash,u.weight,
		cosineDistance(arrayResize(v.embedding, ?), CAST(? AS Array(Float32))) AS distance
	FROM (SELECT path, unit_id, source_hash, embedding FROM code_vectors WHERE ` + vectorScope + `) AS v
	INNER JOIN symbols AS u ON u.path=v.path AND u.id=v.unit_id AND u.source_hash=v.source_hash
	WHERE length(v.embedding) = ? AND distance < 1` + pathSQL + `
	ORDER BY distance, u.path, u.start_line, u.end_line, u.id
	LIMIT 1 BY u.path, u.id LIMIT ?` + vectorSettings
	args := append([]any{project, project, cfg.Dimensions, vector}, vectorArgs(project, cfg)...)
	args = append(args, cfg.Dimensions)
	args = append(args, pathArgs...)
	rows, err := s.conn.Query(ctx, query, append(args, boundedLimit(limit))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []core.Candidate
	for rows.Next() {
		c := core.Candidate{Match: "code_vector"}
		var distance float32
		if err := rows.Scan(&c.ID, &c.Type, &c.Language, &c.Extension, &c.Path, &c.StartLine, &c.EndLine, &c.Symbol, &c.Content, &c.FileHash, &c.Weight, &distance); err != nil {
			return nil, err
		}
		c.Score = 1 - float64(distance)
		result = append(result, c)
	}
	return result, rows.Err()
}
