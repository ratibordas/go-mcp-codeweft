package core

import (
	"encoding/json"
	"fmt"
	"time"
)

type FileState struct {
	ProjectID     string
	Path          string
	Kind          string
	Language      string
	Extension     string
	Size          int64
	MTimeNS       int64
	Hash          string
	ParserVersion string
	Generation    uint64
	Deleted       bool
}

type CodeUnit struct {
	ID, Name, QualifiedName, Kind, Language, Extension, Path, Source, FileHash string
	StartLine, EndLine                                                         uint32
	Generation                                                                 uint64
	Weight                                                                     float64
}

type CodeEdge struct {
	SourceID, TargetID, Relation, Path, FileHash, Resolution string
	StartLine, EndLine                                       uint32
	Generation                                               uint64
}

type DocChunk struct {
	ID, Path, Extension, Heading, Content, SearchText, ChunkHash, FileHash string
	StartLine, EndLine                                                     uint32
	Tags, Links                                                            []string
	Embedding                                                              []float32
	Generation                                                             uint64
}

type IndexedFile struct {
	File     FileState
	Units    []CodeUnit
	Edges    []CodeEdge
	Chunks   []DocChunk
	Warnings []string
}

type Candidate struct {
	Flow         string  `json:"flow,omitempty"`
	ReadPath     string  `json:"read_path,omitempty"`
	Hops         int     `json:"hops,omitempty"`
	CallLine     uint32  `json:"call_line,omitempty"`
	RepositoryID string  `json:"repository_id,omitempty"`
	Generation   uint64  `json:"generation,omitempty"`
	ID           string  `json:"id,omitempty"`
	Ref          string  `json:"ref,omitempty"`
	Type         string  `json:"type,omitempty"`
	Match        string  `json:"match,omitempty"`
	Language     string  `json:"language,omitempty"`
	Extension    string  `json:"extension,omitempty"`
	Path         string  `json:"path"`
	Symbol       string  `json:"symbol,omitempty"`
	Relation     string  `json:"relation,omitempty"`
	Direction    string  `json:"direction,omitempty"`
	Resolution   string  `json:"resolution,omitempty"`
	Heading      string  `json:"heading,omitempty"`
	FileHash     string  `json:"file_hash,omitempty"`
	StartLine    uint32  `json:"start_line"`
	EndLine      uint32  `json:"end_line"`
	Score        float64 `json:"score,omitempty"`
	Weight       float64 `json:"weight,omitempty"`
	Content      string  `json:"content,omitempty"`
}

func (c Candidate) Exact() bool {
	return c.Match == "exact_symbol" || c.Match == "exact_path"
}

type SearchRequest struct {
	IncludeHashes bool     `json:"include_hashes,omitempty"`
	Intent        string   `json:"intent,omitempty"`
	Question      string   `json:"question"`
	Paths         []string `json:"paths,omitempty"`
	MaxTokens     int      `json:"max_tokens,omitempty"`
}

type ImpactRequest struct {
	Symbol    string `json:"symbol,omitempty"`
	Path      string `json:"path,omitempty"`
	Direction string `json:"direction"`
	Depth     int    `json:"depth"`
	MaxTokens int    `json:"max_tokens,omitempty"`
}

type GenerateRequest struct {
	Prompt string
	Schema json.RawMessage
}

type Progress struct {
	Phase           string        `json:"phase"`
	Completed       uint64        `json:"completed"`
	Total           uint64        `json:"total"`
	Changed         uint64        `json:"changed"`
	Deleted         uint64        `json:"deleted"`
	Skipped         uint64        `json:"skipped"`
	Failed          uint64        `json:"failed"`
	Elapsed         time.Duration `json:"elapsed"`
	ETA             time.Duration `json:"eta"`
	FilesPerSecond  float64       `json:"files_per_second"`
	ChunksPerSecond float64       `json:"chunks_per_second"`
}

func (p Progress) Message() string {
	return fmt.Sprintf("%s: elapsed %s, files/s %.2f, chunks/s %.2f, eta %s", p.Phase, p.Elapsed, p.FilesPerSecond, p.ChunksPerSecond, p.ETA)
}

type IndexStatus struct {
	State            string                   `json:"state"`
	Phase            string                   `json:"phase"`
	LastError        string                   `json:"last_error,omitempty"`
	ActiveGeneration uint64                   `json:"active_generation"`
	TargetGeneration uint64                   `json:"target_generation"`
	Progress         Progress                 `json:"progress"`
	LastSuccess      time.Time                `json:"last_success"`
	Pending          []string                 `json:"pending,omitempty"`
	Warnings         []string                 `json:"warnings,omitempty"`
	PhaseTimings     map[string]time.Duration `json:"phase_timings,omitempty"`
}

type SyncResult struct {
	Generation uint64   `json:"generation"`
	Changed    int      `json:"changed"`
	Deleted    int      `json:"deleted"`
	Skipped    int      `json:"skipped"`
	Failed     int      `json:"failed"`
	Pending    []string `json:"pending,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
}

type ModelHealth struct {
	GenerationAvailable bool     `json:"generation_available"`
	EmbeddingAvailable  bool     `json:"embedding_available"`
	Warnings            []string `json:"warnings,omitempty"`
}

type RetrievalResult struct {
	Pending    []string      `json:"pending,omitempty"`
	Candidates []Candidate   `json:"candidates"`
	Warnings   []string      `json:"warnings"`
	Generation uint64        `json:"generation"`
	Indexing   time.Duration `json:"indexing"`
	Retrieval  time.Duration `json:"retrieval"`
}

type Evidence struct {
	ReadPath     string `json:"read_path,omitempty"`
	RepositoryID string `json:"repository_id,omitempty"`
	Generation   uint64 `json:"generation,omitempty"`
	FileHash     string `json:"file_hash,omitempty"`
	Role         string `json:"role,omitempty"`
	ID           string `json:"id"`
	Type         string `json:"type"`
	Language     string `json:"language,omitempty"`
	Extension    string `json:"extension"`
	Path         string `json:"path"`
	Symbol       string `json:"symbol,omitempty"`
	Relation     string `json:"relation,omitempty"`
	Direction    string `json:"direction,omitempty"`
	Resolution   string `json:"resolution,omitempty"`
	Format       string `json:"format,omitempty"`
	Heading      string `json:"heading,omitempty"`
	StartLine    uint32 `json:"start_line"`
	EndLine      uint32 `json:"end_line"`
	Quote        string `json:"quote,omitempty"`
}

type Freshness struct {
	Generation uint64   `json:"generation"`
	State      string   `json:"state"`
	Pending    []string `json:"pending,omitempty"`
}

type Timing struct {
	Indexing     time.Duration `json:"indexing"`
	Retrieval    time.Duration `json:"retrieval"`
	Generation   time.Duration `json:"generation"`
	Total        time.Duration `json:"total"`
	ModelTurns   int           `json:"model_turns"`
	PromptTokens int           `json:"prompt_tokens"`
	OutputTokens int           `json:"output_tokens"`
}

type Budget struct {
	Requested int  `json:"requested"`
	Used      int  `json:"used"`
	Truncated bool `json:"truncated"`
}

type Gap struct {
	Role   string `json:"role"`
	Reason string `json:"reason"`
}

type RepositoryState struct {
	RepositoryID string   `json:"repository_id"`
	Generation   uint64   `json:"generation"`
	State        string   `json:"state"`
	Pending      []string `json:"pending,omitempty"`
	ProjectID    string   `json:"project_id,omitempty"`
}

// EvidenceCoverage checks structural prerequisites only, never the truth of a claim.
type EvidenceCoverage struct {
	Status  string   `json:"status"`
	Missing []string `json:"missing,omitempty"`
	Next    string   `json:"next,omitempty"`
}

type ContextResult struct {
	Coverage     *EvidenceCoverage `json:"coverage,omitempty"`
	Repositories []RepositoryState `json:"repositories,omitempty"`
	ProjectID    string            `json:"project_id,omitempty"`
	Gaps         []Gap             `json:"gaps,omitempty"`
	Summary      string            `json:"summary"`
	Evidence     []Evidence        `json:"evidence"`
	Warnings     []string          `json:"warnings"`
	Freshness    Freshness         `json:"freshness"`
	Timing       Timing            `json:"timing"`
	Budget       Budget            `json:"budget"`
}

type ImpactResult struct {
	Coverage     *EvidenceCoverage `json:"coverage,omitempty"`
	Repositories []RepositoryState `json:"repositories,omitempty"`
	Freshness    *Freshness        `json:"freshness,omitempty"`
	Origin       Candidate         `json:"origin"`
	Matches      []Candidate       `json:"matches"`
	Warnings     []string          `json:"warnings"`
	Generation   uint64            `json:"generation"`
	Timing       Timing            `json:"timing"`
	Budget       Budget            `json:"budget"`
}
