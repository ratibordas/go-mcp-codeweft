# Model-First MCP Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Route every Codeweft MCP command through a local Ollama agent that chooses bounded index, search, graph, and source-reading tools before submitting a validated command result.

**Execution status:** Implemented and verified on 2026-09-08 against ClickHouse, `qwen3.6:35b-a3b-q4_K_M`, and all four MCP commands on the real `crm-api` project.

**Architecture:** Add native `/api/chat` tool calling to the existing Ollama client, then place one small agent service between MCP and the existing index/store/graph capabilities. The model loops over internal tool calls and must finish with a command-specific `submit_result`; Codeweft validates observations and adds server-owned timing and budget fields.

**Tech Stack:** Go 1.27, Ollama native HTTP API, ClickHouse, official MCP Go SDK, existing Codeweft parsers and graph.

**Spec:** `docs/superpowers/specs/2026-09-08-model-first-mcp-design.md`

## Global Constraints

- Keep the external MCP names and input shapes: `search_context`, `impact_analysis`, `refresh_index`, and `index_status`.
- Every successful external command must perform at least one Ollama chat request.
- Use `qwen3.6:35b-a3b-q4_K_M` through the configured Ollama URL.
- Use native Ollama tool calling; add no LangChain, LangGraph, or orchestration dependency.
- Keep one configured project per process and preserve project-root, exclusion, freshness, and hash checks.
- Internal source text may be shown to the local model; external code evidence contains locations only, while Markdown evidence may contain exact quotes.
- Keep existing parser, indexer, graph, and store tests. Replace only tests tied to removed deterministic command execution.
- Add one command-level contract test rather than exhaustive tests for agent internals, per user direction.
- Keep documentation and user-facing strings in English and code comments minimal.
- Do not create commits.

---

### Task 1: Native Ollama Chat Tool Calling

**Files:**
- Modify: `internal/ollama/client.go`
- Modify: `internal/ollama/client_test.go`

**Interfaces:**
- Produces: `ollama.Chat(ctx context.Context, request ChatRequest) (ChatResponse, error)`
- Produces: `Message`, `Tool`, `ToolCall`, `ChatRequest`, `ChatResponse`, and `Usage` types using the native Ollama `/api/chat` wire format.

- [ ] **Step 1: Add the single retained chat transport test**

Add one HTTP test that verifies `/api/chat`, the configured generation model, messages, tools, `stream:false`, `think:false`, context options, decoded tool calls, and usage counters.

```go
response, err := client.Chat(ctx, ollama.ChatRequest{
    Messages: []ollama.Message{{Role: "user", Content: "inspect"}},
    Tools: []ollama.Tool{{Type: "function", Function: ollama.Function{
        Name: "search_code", Parameters: json.RawMessage(`{"type":"object"}`),
    }}},
})
if err != nil || response.Message.ToolCalls[0].Function.Name != "search_code" {
    t.Fatalf("response=%+v err=%v", response, err)
}
```

- [ ] **Step 2: Run the focused test and confirm the missing API failure**

Run: `go test ./internal/ollama -run TestChatUsesNativeToolCalling -count=1`

Expected: compile failure because chat types and `Chat` do not exist.

- [ ] **Step 3: Implement the native chat method**

Use the existing `call` and `locked` path. The request body is:

```go
type ChatRequest struct {
    Messages []Message `json:"messages"`
    Tools    []Tool    `json:"tools,omitempty"`
}

func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
    body := chatBody{
        Model: c.cfg.GenerationModel, Messages: req.Messages, Tools: req.Tools,
        Stream: false, Think: false,
        Options: generateOptions{Context: c.cfg.ContextTokens, Predict: c.cfg.MaxOutputTokens},
    }
    var response ChatResponse
    err := c.call(ctx, http.MethodPost, "/api/chat", body, &response)
    return response, err
}
```

Tool arguments are stored as `json.RawMessage` so the agent can validate them against the selected tool schema.

- [ ] **Step 4: Run the focused package test**

Run: `go test ./internal/ollama`

Expected: PASS.

### Task 2: Model Agent Loop and Command Definitions

**Files:**
- Create: `internal/agent/agent.go`
- Create: `internal/agent/commands.go`
- Create: `internal/agent/agent_test.go`

**Interfaces:**
- Consumes: `ollama.Chat`, `core.SearchRequest`, `core.ImpactRequest`, `indexer.Mode`, and `core.ProgressSink`.
- Produces: `Service.SearchContext`, `Service.Impact`, `Service.Refresh`, and `Service.Status`.
- Produces: a private `run(ctx, command, arguments, sink)` loop shared by all four commands.

- [ ] **Step 1: Add the command-level contract test**

Use a scripted fake chat client. For each command, the fake first requests its required internal observation and then calls `submit_result`. Assert that every command invoked chat and returned the submitted typed result.

```go
tests := []struct {
    name string
    call func(*agent.Service) error
}{
    {"search_context", callSearch},
    {"impact_analysis", callImpact},
    {"refresh_index", callRefresh},
    {"index_status", callStatus},
}
```

The same test also asserts that plain assistant text is not accepted as completion and that a ninth turn fails.

- [ ] **Step 2: Run the contract test and confirm the missing service failure**

Run: `go test ./internal/agent -run TestCommandsUseOllamaAndReturnTypedResults -count=1`

Expected: compile failure because `internal/agent` does not exist.

- [ ] **Step 3: Define the four command prompts and terminal schemas**

`commands.go` defines one `command` value per MCP tool:

```go
type command struct {
    name         string
    instructions string
    submitSchema json.RawMessage
}
```

Each system prompt states the command goal, requires bounded internal tools, forbids invented repository facts, and requires `submit_result`. The four submit schemas describe only model-owned fields; server-owned timing, budget, freshness, and observed counters are attached after validation.

- [ ] **Step 4: Implement the eight-turn agent loop**

```go
for turn := 1; turn <= 8; turn++ {
    response, err := s.chat.Chat(ctx, ollama.ChatRequest{Messages: messages, Tools: tools})
    if err != nil { return nil, err }
    messages = append(messages, response.Message)
    for _, call := range response.Message.ToolCalls {
        if call.Function.Name == "submit_result" {
            return s.validate(command, call.Function.Arguments, ledger, started)
        }
        observation := s.executeTool(ctx, call, ledger, sink)
        messages = append(messages, ollama.Message{
            Role: "tool", ToolName: call.Function.Name, Content: observation,
        })
    }
}
return nil, fmt.Errorf("agent turn limit exceeded after 8 turns")
```

Reject repeated identical calls. Permit one corrective turn for plain text or invalid `submit_result`.

- [ ] **Step 5: Run the agent contract test**

Run: `go test ./internal/agent`

Expected: PASS.

### Task 3: Bounded Repository Tools

**Files:**
- Create: `internal/agent/tools.go`
- Create: `internal/agent/validate.go`
- Modify: `internal/retrieval/evidence.go`
- Modify: `internal/retrieval/retrieval.go`

**Interfaces:**
- Consumes: existing indexer freshness/status/graph methods, store search methods, embedder, configured root, and project ID.
- Produces internal tools: `project_index_status`, `project_refresh`, `search_code`, `search_docs`, `graph_neighbors`, and `read_locations`.
- Produces an observation ledger used by terminal validation.

- [ ] **Step 1: Implement internal tool schemas and strict argument decoding**

Every schema sets `additionalProperties:false`, explicit limits, project-relative paths, graph depth `1..2`, and fixed direction/mode enums. `submit_result` is added separately by the command definition.

- [ ] **Step 2: Implement index and code tools**

- `project_index_status` returns `Indexer.Status()` and records it.
- `project_refresh` calls `Indexer.Sync`, forwards the outer progress sink, and records the result.
- `search_code` calls `EnsureFresh`, expands path scopes, searches active code with a limit capped at 50, and records every candidate location and generation.

- [ ] **Step 3: Implement documentation search**

Run Markdown full-text search first. If embeddings are available, embed the model's query and run vector search. Merge by chunk ID, cap at 30, preserve exact content for the model, and include any vector degradation warning in the observation.

- [ ] **Step 4: Implement graph and exact-read tools**

- `graph_neighbors` calls `EnsureFresh`, then bounded `Graph.Impact` or `Graph.Neighbors`, removes structural nodes by default, caps results at 50, and records concrete locations.
- `read_locations` validates up to 12 path/range requests, ensures freshness for those paths, verifies the active hash, and returns at most 400 lines and 64 KiB total.

- [ ] **Step 5: Implement terminal validation**

The ledger records observed locations, current generations, status snapshots, and refresh results. Validation rules are:

```go
func (l *ledger) observed(path, symbol string, start, end uint32) bool
func validateContext(raw json.RawMessage, l *ledger, root string) (core.ContextResult, error)
func validateImpact(raw json.RawMessage, l *ledger) (core.ImpactResult, error)
func validateRefresh(raw json.RawMessage, l *ledger) (core.SyncResult, error)
func validateStatus(raw json.RawMessage, l *ledger) (core.IndexStatus, error)
```

Code locations must have been observed. Markdown quotes are re-read from disk and must match exactly. Status and refresh results must equal recorded observations. Evidence IDs are assigned by Codeweft. Existing token-budget helpers operate only on complete result records.

- [ ] **Step 6: Run existing retrieval, indexer, graph, and store tests**

Run: `go test ./internal/retrieval ./internal/indexer ./internal/graph ./internal/store`

Expected: PASS after `NormalizePaths`, `ExpandPathScopes`, and evidence verification are exported from `internal/retrieval` without changing indexing behavior.

### Task 4: Route MCP Through the Agent

**Files:**
- Modify: `internal/app/app.go`
- Modify: `internal/mcpserver/tools.go`
- Modify: `internal/mcpserver/server.go`
- Modify: `internal/mcpserver/server_test.go`
- Modify: `cmd/codeweft/main.go`

**Interfaces:**
- Consumes: `agent.Service` from Tasks 2 and 3.
- Produces: all four existing MCP tools backed exclusively by the agent service.

- [ ] **Step 1: Construct the agent in `app.Open`**

Pass the same Ollama client, indexer, store, embedder, root, project ID, graph depth, and result budget to `agent.New`. Store it on `app.App`.

- [ ] **Step 2: Replace split MCP service interfaces**

```go
type CommandService interface {
    SearchContext(context.Context, core.SearchRequest, core.ProgressSink) (core.ContextResult, error)
    Impact(context.Context, core.ImpactRequest, core.ProgressSink) (core.ImpactResult, error)
    Refresh(context.Context, indexer.Mode, core.ProgressSink) (core.SyncResult, error)
    Status(context.Context, core.ProgressSink) (core.IndexStatus, error)
}
```

Each MCP handler performs only boundary validation and one `CommandService` call. `refresh_index` and `index_status` no longer invoke `Indexer` directly.

- [ ] **Step 3: Update CLI commands**

`search` uses the agent-backed search method. `status` and `index` keep their deterministic administrative CLI behavior; the model-first requirement applies to MCP commands, not local operator commands.

- [ ] **Step 4: Update the MCP contract test**

Keep the four registered tool names and typed schemas. Replace the old fake split services with one fake command service and assert correct argument forwarding and structured output.

- [ ] **Step 5: Run command and MCP tests**

Run: `go test ./cmd/codeweft ./internal/app ./internal/mcpserver ./internal/agent`

Expected: PASS.

### Task 5: Remove Obsolete Final-Answer Flow and Update Documentation

**Files:**
- Delete: `internal/retrieval/synthesis.go`
- Delete obsolete synthesis tests: `internal/retrieval/synthesis_test.go`
- Modify: `internal/retrieval/retrieval.go`
- Modify: `README.md`
- Modify: `docs/superpowers/specs/2026-09-01-codeweft-design.md`
- Modify: `docs/integrations/codex.md`
- Modify: `docs/integrations/claude.md`

**Interfaces:**
- Consumes: agent-backed MCP behavior from Task 4.
- Produces: one documented model-first execution path with no deterministic successful fallback.

- [ ] **Step 1: Remove unused deterministic command methods**

Keep reusable ranking, evidence validation, and store-facing helpers needed by internal tools. Remove local query expansion, synthesis, fallback summary generation, and direct raw-graph `Impact` as MCP completion paths.

- [ ] **Step 2: Remove only obsolete tests**

Delete tests whose sole contract is deterministic synthesis or direct impact completion. Keep parser, indexer, graph, store, security, freshness, and format tests.

- [ ] **Step 3: Update English documentation**

Document that every MCP command uses Qwen through Ollama, list internal capabilities conceptually, describe model-owned tool selection, state that Ollama unavailability fails MCP commands, and explain that graph/embeddings reduce local-model context rather than directly answer requests.

- [ ] **Step 4: Check documentation and formatting**

Run: `gofmt -w` on changed Go files, `git diff --check`, and scan changed documentation for contradictory deterministic-flow language.

Expected: no formatting errors and no active documentation describing deterministic MCP completion.

### Task 6: Verification Against the Real Project

**Files:**
- No production files beyond earlier tasks.

**Interfaces:**
- Verifies the complete MCP-to-Ollama-to-tools-to-MCP flow.

- [x] **Step 1: Run the maintained test suite**

Run: `go test ./...`

Run: `CODEWEFT_TEST_CLICKHOUSE_DSN=clickhouse://localhost:9000/codeweft go test -tags=integration ./internal/store ./integration`

Run: `go vet ./...`

Run: `go build -o codeweft ./cmd/codeweft`

- [x] **Step 2: Verify all four MCP tools against Ollama**

Start `codeweft serve` for `/Users/ratiborshugaev/Desktop/GO/crm-api` with `CODEWEFT_OLLAMA_URL=http://192.168.0.21:11434`. Call all four tools over MCP STDIO and confirm each result required at least one `/api/chat` turn.

- [x] **Step 3: Verify model-selected webhook investigation**

Call `search_context` for the webhook implementation and confirm the model independently uses code, documentation, graph, or exact-read tools as needed. The final result must contain concrete DTO, RabbitMQ consumer/publisher, controller route, SQL migration, and test locations without code snippets.

- [x] **Step 4: Verify model-owned impact analysis**

Call `impact_analysis` for `webhook.Service.SendEvent`. Confirm the Ollama trace contains graph/search/read tool decisions and the final MCP result contains concrete locations rather than package/file nodes or raw function bodies.

- [x] **Step 5: Inspect the final worktree**

Run: `git status --short`, `git diff --check`, and `git diff --stat`.

Expected: only intended uncommitted changes; no commit, staging, target-project edits, or generated credentials.
