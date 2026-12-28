# Planning review

Status: ready-for-agent

Public proposal: [GitHub issue #1](https://github.com/ratibordas/go-mcp-codeweft/issues/1).

The user selected MCP calls, generated specifications and the existing benchmark as acceptance boundaries. This review covers the proposed work. All runtime gates remain open.

## Evidence at revision badad94

Manual inspection was used because the configured MCP launch paths were obsolete. No Codeweft generation or live model response is claimed.

| Behavior | Observed evidence | Acceptance check |
|---|---|---|
| Four typed tools share a command service | [Tool registration](../../../internal/mcpserver/tools.go) and [client tests](../../../internal/mcpserver/server_test.go) | Exercise legacy and bounded requests with chat offline |
| Chat and embeddings share an Ollama client | [App construction](../../../internal/app/app.go) and [agent configuration](../../../internal/agent/agent.go) | Swap chat while leaving embeddings intact |
| Strict mode depends on English markers and some searches use domain-specific strings | [Intent](../../../internal/agent/agent.go), [expansion](../../../internal/agent/tools.go), [validation](../../../internal/agent/validate.go) | Compare a renamed sample and a held-out domain with both prompt languages |
| Expected paths and symbols are parsed but omitted from quality scoring | [Benchmark](../../../internal/benchmark/benchmark.go) | Prove a short wrong answer fails |
| Store supports document vectors and activates file hashes separately | [Schema](../../../internal/store/migrations/001_init.sql), [store](../../../internal/store/store.go), [freshness regression](../../../integration/e2e_test.go) | Rehearse interruption, encoder change and concurrent publication |
| Discovery supports JS and TS and lacks Python | [Discovery](../../../internal/project/discover.go) and [resolver](../../../internal/tsparser/resolve.go) | Check public route-to-handler scenarios per language |

## Measurement protocol

Freeze checkout, fixtures, task, expected roles, final spec rubric, primary model, tokenizer, cache regime and limits before testing. Use isolated sessions and alternate order. Include failed calls and targeted recovery. Count what reaches the client once, including tool schemas, arguments, serialized returns, additional reads and spec inputs. Track generated output, cached input, local inference, worker input and output and paid API usage separately. Avoid adding the same response as both a tool result and a later prompt. Prefer actual host usage. Label estimates and avoid billing claims based on location budgets.

For each paired run compute 100 × (baseline primary input − candidate primary input) / baseline primary input. Report median of paired savings, sample count, absolute counts, total hosted usage, failures and quality. A failed quality gate disqualifies a mode from a savings claim. Include at least 30 warm retrieval samples per mode and five end-to-end repetitions per task. Report cold indexing independently. Publish the spread and evidence overlap. The proposed thresholds in the proposal are evaluation criteria only.

## Pending verification

- Live Qwen4 capability negotiation, host-specific smoke checks and actual MCP-backed generation.
- Representative database load, writer contention, migration and rollback rehearsals.
- Read-only Python and Next.js comparisons, followed by the isolated workspace check.
- End-to-end cost, quality and latency evidence for each release candidate.

## Stage 1

The [skill smoke test](../../../internal/mcpserver/skills_test.go) used the typed SDK session with a synthetic command reply, followed by a real disconnect. The [sample proposal](../../../testdata/benchmark/skill-review.md) retains a seeded human decision, attributes the fallback and names the missing impact and document checks. This exercises the workflow manually with a replay fixture. Host skill discovery and live model generation remain open.

The [benchmark tests](../../../internal/benchmark/benchmark_test.go) reject a 10-token answer without the consumer, repeated evidence, a stale range and a changed file hash. Use `benchmark.Compare` separately per task and cache regime with independently reviewed deliverables. Count full primary and worker input including cached tokens once. Use explicit zero for unused workers and nil for unknown usage. The latter withholds both hosted totals and savings. Two synthetic paired samples gave a 4 ms median, 7 ms p95 and two distinct evidence sets. No measured savings are claimed.

Run `go test -count=1 -v ./internal/benchmark -run Frozen` against [delivery](../../../testdata/benchmark/delivery.json), [renamed parcel](../../../testdata/benchmark/parcel.json) and [library](../../../testdata/benchmark/library.json). Each adjacent module passed its own tests. One serial local parse and range check per fixture found 14 declarations covering all 12 required locations in 538, 503 and 543 ms respectively. These are oracle checks. Task 1.3 still needs matched targeted reads and current model-first sessions with full client telemetry.

`go test -tags integration ./...` passed on disposable ClickHouse 26.8.1.2041. Scoring reads the active manifest once per answer and hashes each cited file once within a rooted filesystem. The scoring path adds no store queries, writes, locks, schema or rollout changes.
