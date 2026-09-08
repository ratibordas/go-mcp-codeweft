# Model-First MCP Orchestration Design

- Status: Approved in chat
- Date: 2026-09-08
- Repository: `https://github.com/ratibordas/go-mcp-codeweft`
- Supersedes: deterministic command execution and synthesis in the MVP design

## Summary

Every Codeweft MCP tool is an instruction to the local Ollama model. The model owns the workflow: it decides whether to refresh the index, search code, search documentation, inspect graph neighborhoods, or read exact source locations. Codeweft executes those bounded internal tools, feeds their results back to the model, validates the model's structured final answer, and returns it to Codex or Claude.

The code graph, full-text indexes, and documentation embeddings are context-reduction mechanisms for the local model. They are not final-answer generators.

## Goals

- Route every MCP tool call through `qwen3.6:35b-a3b-q4_K_M`.
- Let the model choose and sequence internal repository tools.
- Keep the existing external MCP tool names.
- Keep repository access bounded to the configured project root.
- Preserve incremental freshness and indexing progress.
- Give the model exact source content internally while returning compact, validated results externally.
- Return command-specific JSON that Codex and Claude can consume without parsing prose.
- Keep orchestration in Go using Ollama's native chat tool-calling API.

## Non-goals

- Giving the model shell access.
- Letting the model read outside the configured project root.
- Letting the model invent paths, line ranges, symbols, quotes, index state, or generation numbers.
- Sending the entire graph, repository, or documentation corpus in one prompt.
- Adding LangChain or LangGraph while a small native loop is sufficient.
- Supporting multiple projects in one process.
- Persisting conversations between independent MCP calls.

## External MCP API

The external tools remain:

- `search_context`
- `impact_analysis`
- `refresh_index`
- `index_status`

Each handler passes the tool name, validated arguments, command instructions, project identity, and output contract to the same model agent. Handlers do not independently calculate the final answer.

The existing input fields remain stable for the first migration:

- `search_context`: `question`, optional `paths`, optional `max_tokens`
- `impact_analysis`: exactly one of `symbol` or `path`, `direction`, `depth`, optional `max_tokens`
- `refresh_index`: `mode`
- `index_status`: no arguments

The result shapes remain compatible with the current Go domain types. Model-produced fields are accepted only after validation against tool observations and the active manifest.

## Runtime Architecture

```text
Codex / Claude
      |
      | MCP tool call
      v
command-specific agent request
      |
      v
Ollama /api/chat
      |
      | zero or more tool calls
      v
bounded internal repository tools
      |
      | compact observations
      +---------------------> Ollama /api/chat
                                  |
                                  | submit_result
                                  v
                         validation and budgeting
                                  |
                                  v
                              MCP result
```

The implementation uses Ollama's native `/api/chat` tool calling. No workflow framework is required. The loop is serialized by the existing Ollama client semaphore so generation and embedding requests do not compete for memory.

The default model context is 65,536 tokens and each agent turn may produce up to 8,192 tokens, matching the proven OpenCode configuration and avoiding truncated location lists.

## Agent Loop

For every MCP request:

1. Validate the external arguments at the MCP boundary.
2. Create a fresh conversation with a command-specific system message and the original request.
3. Send the conversation and the allowed internal tools to Ollama.
4. Execute every valid tool call returned by the model.
5. Append compact tool observations to the conversation.
6. Repeat until the model calls the command-specific `submit_result` tool.
7. Validate and budget the submitted result.
8. Return the validated result through MCP.

The default maximum is eight Ollama turns per MCP request. Repeated identical tool calls are rejected. The request context controls cancellation and the existing ten-minute HTTP timeout remains the outer bound.

Returning plain assistant text is not completion. If the model returns text without tool calls, Codeweft adds one corrective message requiring `submit_result`. A second invalid completion fails the MCP call with a concise orchestration error.

## Internal Tools

### `project_index_status`

Returns current state, phase, progress, generation, throughput, ETA, pending paths, warnings, and last error. It performs no mutation.

### `project_refresh`

Runs or joins a delta or full index refresh. It returns generation, changed, deleted, skipped, failed, pending, warnings, and timing. Progress is forwarded through the outer MCP progress token.

### `search_code`

Searches active Go, JavaScript, JSX, TypeScript, TSX, and SQL records. Inputs are a query, optional project-relative paths, and a bounded limit. Results contain IDs, paths, symbols, kinds, relations, extensions, line ranges, and source content for the local model.

Source content from this tool is internal context only. It is never copied automatically into the MCP response.

### `search_docs`

Searches Markdown and Obsidian chunks using full-text and vector retrieval. Inputs are a query, optional project-relative paths, and a bounded limit. Results contain path, heading, line range, exact content, match type, and score.

The tool uses embeddings when available and reports vector-search degradation in its observation instead of silently hiding it.

### `graph_neighbors`

Returns a bounded code-graph neighborhood for an exact symbol or path. Inputs are origin, direction, depth of one or two, optional relation filters, and a bounded limit. Results contain concrete symbols and their relationships. File nodes, package nodes, `contains`, and `imports` are omitted unless explicitly requested by the model.

### `read_locations`

Reads exact project-relative locations selected by the model. Each request contains a path and line range. Codeweft checks the root boundary, active file hash, range validity, file size policy, and current content hash before returning text.

This tool lets the model inspect a specific function or documentation passage without requesting a broader search again.

### `submit_result`

This is the only successful terminal action. Its parameter schema is replaced per external MCP command with that command's exact result schema. It is not executed against the repository; it hands the candidate final response to the validator.

## Command Contexts

### `search_context`

The model is instructed to find the smallest sufficient set of current locations that answers the user's question. It may combine code search, documentation search, graph traversal, and exact reads. Code evidence contains metadata only. Markdown evidence may contain exact quotes.

### `impact_analysis`

The model is instructed to investigate likely change impact rather than return a raw graph traversal. It starts from the requested symbol or path, chooses graph directions and supporting searches within the caller's maximum depth, reads ambiguous locations, and submits concrete affected symbols with short relationship labels.

### `refresh_index`

The model receives the requested mode and current project context. It normally checks status, invokes `project_refresh`, checks the resulting status when necessary, and submits the observed synchronization result. It cannot claim a refresh that was not observed.

### `index_status`

The model receives the status-reporting contract. It calls `project_index_status` and submits a structured status derived from that observation. It may not start indexing unless status indicates that the initial index has never completed or an interrupted run requires recovery.

## Freshness

The model controls which repository capability to use, but freshness remains a service invariant.

- `search_code`, `search_docs`, `graph_neighbors`, and `read_locations` call the freshness coordinator before returning data.
- Tool observations include their active generation.
- A request records every generation observed by the model.
- `submit_result` is rejected if its evidence refers to an older generation or if relevant paths remain pending.
- Exact code and documentation locations are checked against the current filesystem before the MCP response is returned.

This prevents a model decision from weakening the existing stale-data guarantees.

## Context Management

The local model has a 65,536-token context, but internal observations use a smaller working budget.

- Search and graph tools have strict item limits.
- Source reads are line-bounded and size-bounded.
- Tool observations are compact JSON.
- Older observations remain in the conversation because later model decisions may depend on them.
- Before each Ollama call, Codeweft estimates the conversation size and fails clearly if the configured context cannot hold another observation.
- The external `max_tokens` limits the submitted MCP result, not the model's internal investigation budget.

No automatic summarization layer is added in the first version. The model can request narrower searches when a tool observation is too broad.

## Output Validation

Codeweft treats model output as untrusted.

- Paths must be project-relative, active, and inside the configured root.
- Code symbols and line ranges must exist in the active graph or search observations.
- Documentation quotes must exactly match the current file at the submitted range.
- Generations, status fields, progress, and refresh counts must match internal tool observations.
- Evidence IDs are assigned or normalized by Codeweft.
- Unknown fields and malformed result shapes are rejected.
- Token budgets remove complete trailing records; records are never cut in the middle.

The validator may normalize ordering and identifiers but does not invent missing evidence on the model's behalf.

## Failure Behavior

- Ollama unavailable: the MCP command fails. There is no deterministic final-answer fallback because every command is model-owned.
- Tool call malformed: return a tool error observation so the model can correct it within the turn limit.
- Unknown tool: return a tool error observation.
- Repeated identical call: return a loop-prevention error observation.
- Indexing degraded: expose pending paths and warnings to the model; reject freshness-dependent final results when relevant files are pending.
- Embeddings unavailable: `search_docs` reports the degradation and retains full-text results.
- Turn limit reached: fail with the number of completed turns and last tool name.
- Invalid `submit_result`: return validation details to the model once; a second invalid submission fails the MCP call.
- Cancellation: stop the active Ollama request and repository operation immediately.

## Observability

Each result retains timing and budget information. Agent execution additionally records:

- Ollama turns;
- internal tool calls by name;
- tool duration;
- model prompt and completion token counts when Ollama supplies them;
- final validation retries;
- total elapsed time.

MCP progress messages report the active stage, such as model planning, indexing, code search, documentation search, graph traversal, exact reads, and final validation. Prompts, source content, and documentation text are not logged by default.

## Security Boundaries

- The model receives no shell, process, network, Git mutation, or arbitrary SQL tool.
- Internal tools use parameterized ClickHouse queries.
- Requested paths pass the existing root and exclusion checks.
- Secret and ignored-file policies apply to searches and exact reads.
- Model tool arguments are validated before execution.
- The project root cannot be changed by a model call.

## Migration

1. Add Ollama chat message and tool-call types beside the existing embedding client.
2. Introduce one model agent service with a command definition, internal tool registry, loop guard, and final validator.
3. Expose current index, store, graph, and filesystem capabilities as bounded internal tools.
4. Route all four MCP handlers through the agent service.
5. Remove deterministic final-answer synthesis and raw graph impact responses after parity tests pass.
6. Update README and integration guides to describe model-owned command execution.

The current index schema and existing indexed data remain valid. No ClickHouse migration is required for orchestration.

## Testing

- Ollama client tests cover chat messages, tool definitions, tool calls, tool results, cancellation, and malformed responses.
- Agent-loop tests cover zero, one, multiple, malformed, repeated, and over-limit tool-call sequences.
- Each internal tool has direct tests for validation, freshness, bounded output, and project isolation.
- Command tests verify distinct prompts and `submit_result` schemas for all four MCP tools.
- Validator tests reject invented paths, stale ranges, altered documentation quotes, and fabricated index status.
- MCP integration tests prove that every external tool causes at least one Ollama chat request.
- Real-project acceptance tests verify that webhook context and impact require model-selected searches and produce compact, current results.

## Acceptance Criteria

- Every external MCP tool performs an Ollama chat call before returning success.
- The model can invoke multiple internal tools and use their observations in later turns.
- `impact_analysis` uses the model agent and is not a direct graph response.
- Graph and embeddings are accessible only as bounded internal context tools.
- The only successful completion path is a valid command-specific `submit_result` call.
- No successful result contains unverified paths, ranges, symbols, quotes, generation data, or index status.
- No deterministic fallback returns a successful semantic result when Ollama is unavailable.
- Existing incremental indexing, progress, ETA, security, and single-project constraints remain intact.
- All documentation and user-facing strings are English.
- No new orchestration dependency is introduced.
