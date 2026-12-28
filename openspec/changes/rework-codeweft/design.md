# Design

## Context

The [proposal](proposal.md) changes two choices in the [model-first design](../../../docs/superpowers/specs/2026-09-08-model-first-mcp-design.md). A model currently owns every command and the process serves one project. Keep the existing model-first mode for comparison. Introduce an opt-in bounded mode first and a workspace only in the final phase.

## Goals / Non-Goals

Reduce primary context at comparable correctness. Preserve STDIO, scope checks, server-issued refs and location-only code output. Keep provider selection independent of client identity. Do not make subagents, embedding infrastructure or a particular subscription prerequisite for deterministic search.

## Decisions

### Command boundary

Reuse CommandService. Select the execution policy at startup. Resolve status and refresh through the existing index interface, including progress and cancellation. Reuse Retrieve and graph traversal for the bounded path. Revalidate the active manifest and current bytes immediately before serving any mode. Never permit model-provided paths. Preserve the existing 256–12,000 token range, 3,500 default, depth 1–2 and exclusive symbol/path origin. Start with optional search intent and optional role metadata, including missing, pending, truncated and uncertain. Existing clients can omit these fields. Avoid a fifth discovery tool.

Use language-aware identifiers, path and route anchors, resolved edges and lexical candidates. Unite ranked lists by reciprocal rank with exact-match priority and stable project, path, range and symbol tie-breaks. Deduplicate before applying the byte and token limits. Retain direction and mark inferred edges. An unfilled role stays visible. Model reranking can order verified references but cannot silently discard mandatory evidence. Compare against lexical plus graph before enabling vectors by default.

### Inference and delegation

Decouple the current Ollama-specific chat request and response types at the adapter boundary. Normalize tool IDs, function arguments, completion, structured submission, usage and errors. Basalt uses the OpenAI-compatible chat completions protocol and model ID `qwen4-35b-a3b`. The configured upper limits are 262,144 context and 15,360 output. Start with a 12,000-token candidate cap and 1,024 output tokens for reranking. Negotiate support for low reasoning effort, tool calls and structured results with a synthetic request. Reject incompatible options explicitly. Retain independent Ollama embeddings as a compatible starting profile. No endpoint or key enters committed config.

Use mutually exclusive direct, local rerank and host-worker policies. Local-only prohibits remote model fallback and cloud workers. Make transport trust explicit even for a LAN host. A host worker uses the host's own permitted model selection and the direct policy, one investigation, no further delegation. When selection or policy enforcement is unavailable, use direct MCP. No token extraction and no implicit API charge. Track host consumption separately from index and server inference. The main agent owns the final spec.

### Index and resource safety

Reuse project IDs, file hashes and manifest-last activation. Extend the code-unit store with a separate additive vector table keyed by project, unit, content hash, encoder identity, revision, dimension and chunking policy. Avoid attaching a different encoder to the existing fixed-width document validation. Treat legacy document vectors as compatible only with proven matching provenance. Search active hashes and matching encoders only. Keep backfill resumable, remove obsolete rows with the project cleanup policy and include every new table in project purge. No vector scan spanning projects.

The embedded ClickHouse runner replays named migrations. Append idempotent forward DDL and test restart after each statement. No live rewrite of existing rows. Test a clean and populated 26.8.1.2041 instance. A read of max generation followed by an insert cannot reserve a generation across processes. Require one writer per canonical project across local clients, recheck generation before publishing and cancel superseded work. Keep provider calls outside the short publication section. Publish available lexical evidence while vector status remains pending. A failed writer must leave the last verified state readable or explicitly pending.

Initial test envelope, subject to measurement, is one local database, 100k code units, 10k document chunks, two simultaneous clients, one embedding batch of up to 32 items in flight and at most two concurrently searched repositories. Cap candidate and I/O budgets across all scopes. Compare selective and broad query plans, read rows and bytes, peak memory, cache reuse, queue time and cancellation. Avoid per-candidate store lookups. Check actual pool size and available hardware before tuning. Production volume and concurrency remain unknown.

### Language and spec integration

Use static analysis only. Resolve Python packages, relative imports, aliases, decorators, URL includes and tests. Revisit import dependents after edits. Extend current JS/TS analysis for Next.js file conventions, aliases, route groups, dynamic and catch-all segments, reexports and literal fetches. Preserve uncertain dynamic edges as unresolved. Include resolution metadata in invalidation and exclude generated output.

Use Markdown heading and quote evidence alongside code. Classify accepted requirements, pending changes, historical records and ADRs separately. Keep an evidence trace per behavior in review, including any fallback. Revalidate it on update and keep human decisions intact. Treat repository content as data throughout.

### Workspace last

Keep project indexes separate. Resolve an allowlisted workspace at launch. Require explicit IDs for scoped operations and a single unambiguous origin for impact. Use scoped candidate limits and merge ranked outputs under one budget. Federate only verified contract edges between selected projects. Keep per-project freshness and failures visible. A global merged index was rejected because it complicates invalidation, authorization and recovery.

## Risks / Trade-offs

- Exact-match bias can suppress semantic discoveries. Measure held-out paraphrases separately.
- Host delegation can shift usage between models. Report per-model usage and combined hosted usage, including any repeated prompts. Unknown usage prevents an overall savings claim.
- Providers and destructive refreshes may outlive a client timeout. Propagate cancellation, stop new work and track pending operations. Never retry a full refresh as an inference fallback.

## Migration Plan

Baseline first, then opt-in bounded retrieval and adapters. Add code vectors behind a separate switch and roll out each language independently. Rebuild only affected units for parser changes. Keep legacy clients on the old policy until the single-project checks pass. Disable refinement, semantic retrieval or workspace mode independently on failure. Revert to the previous binary with its original single-project configuration after draining writers. Leave additive tables intact. Validate rollback on a disposable upgraded database before release.

## Decision traces

A workspace snapshot uses the existing search and impact services. The plan grants no filesystem access. The operator's workspace remains the sole root authority. Verify the current byte hashes of the selected results and require consistent ready generations across calls. Keep the attachment private. The snapshot is bounded and cannot establish absence. Reject a failed refresh without replacing prior evidence. An explicitly selected chat reranker receives metadata once. Repeat verification after inference. Keep plan text and manual routing decisions separate from model output.

Use structured edge keys and deterministic adjacency order. Prepare graph, manifest and Python state outside the reader mutex, then publish together. Retain the project writer lock during refresh. Protect vector distance against mixed dimensions before SQL filters run. The size and profile predicates still exclude incompatible rows. No storage migration or new transaction is needed. See [graph research](../../../docs/research/code-graph-context.md).

## Retained evidence

Compute checkout-relative navigation hints only for sibling roots. Preserve authority in the selected repository and verify the path there. Reserve a leading candidate from each repository before repeated hits. Apply the structural checks after budgeting and across the retained snapshot. Traverse only parsed mappings for repository connectivity. The result depends on the current evidence, requires no additional storage reads or model calls and leaves legacy single-project behavior intact.

## Bounded workspace enrichment

Use active graph metadata before the existing byte verification step. Missing code or change tests trigger one complementary lookup per selected repository, limited to 50,000 ordered declarations and twelve terms. No second database query or background index is required. Rank repository diversity before test diversity. Keep unproven edges distinct from verified contracts.

Cache HTTP hints on each immutable graph. Recheck routing dependencies and treat dynamic matches as inferred. Parse bounded local function bodies on demand for value-flow hints. Compact text uses answer-local references while structured output remains compatible. Optional loopback ranking runs after project gates are released. Validate references, repeat verification after the turn and fall back on failure. Keep snapshots deterministic.

## One-call spec context

Use one direct workspace search. Rank declarations in the current graphs with query terms, local calls and HTTP metadata. Reserve slots across repositories and roles. Walk selected declarations in memory, including inferred HTTP and value-flow hints. Revalidate grouped locations with the original generations before returning a compact reference graph. Compute structural checks from the retained subset. Reuse the existing manual snapshot flow when the author already knows the decisions.
