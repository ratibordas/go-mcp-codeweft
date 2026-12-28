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

- Complete signed-in host checks, delegation comparisons and actual MCP-backed generation.
- Representative database load, writer contention, migration and rollback rehearsals.
- Read-only Python and Next.js comparisons, followed by the isolated workspace check.
- End-to-end cost, quality and latency evidence for each release candidate.

## Stage 1

The [skill smoke test](../../../internal/mcpserver/skills_test.go) used the typed SDK session with a synthetic command reply, followed by a real disconnect. The [sample proposal](../../../testdata/benchmark/skill-review.md) retains a seeded human decision, attributes the fallback and names the missing impact and document checks. This exercises the workflow manually with a replay fixture. Host skill discovery and live model generation remain open.

The [benchmark tests](../../../internal/benchmark/benchmark_test.go) reject a 10-token answer without the consumer, repeated evidence, a stale range and a changed file hash. Use `benchmark.Compare` separately per task and cache regime with independently reviewed deliverables. Count full primary and worker input including cached tokens once. Use explicit zero for unused workers and nil for unknown usage. The latter withholds both hosted totals and savings. Two synthetic paired samples gave a 4 ms median, 7 ms p95 and two distinct evidence sets. No measured savings are claimed.

Run `go test -count=1 -v ./internal/benchmark -run Frozen` against [delivery](../../../testdata/benchmark/delivery.json), [renamed parcel](../../../testdata/benchmark/parcel.json) and [library](../../../testdata/benchmark/library.json). Each adjacent module passed its own tests. One serial local parse and range check per fixture found 14 declarations covering all 12 required locations in 538, 503 and 543 ms respectively. These are oracle checks. Task 1.3 still needs matched targeted reads and current model-first sessions with full client telemetry.

`go test -tags integration ./...` passed on disposable ClickHouse 26.8.1.2041. Scoring reads the active manifest once per answer and hashes each cited file once within a rooted filesystem. The scoring path adds no store queries, writes, locks, schema or rollout changes.

## Stage 2 verification

The public MCP tests exercised all four typed tools, a cancelled refresh, two simultaneous scoped reads, deleted and changed files, stale candidate hashes, pending files, symlink rejection, inferred edge direction, invalid refinement refs, legacy validation and a 256-token payload with gaps. The ClickHouse integration test checks each of 12 required role and symbol pairs in English and Russian on three independent Go fixtures, with an HTTP server that fails any model request. All six searches passed.

On isolated copies, the existing direct benchmark reported no failures, stale ranges or budget violations. Each row includes one full index and 30 warm retrievals.

| Public project | Index ms | Warm p95 ms |
| --- | ---: | ---: |
| delivery | 2406 | 158 |
| parcel | 1507 | 118 |
| library | 1347 | 120 |

The regular and race-enabled MCP tests used one disposable local ClickHouse database. Direct search reuses two parallel lexical queries after delta synchronization, with up to 50 results each and the existing 5,000-row code pool. The default driver pool permits 10 open connections. Graph resolution stays in memory. Verification reads each selected file once per pass under a 32 MiB cap. There is no new migration, transaction or publication lock. The existing manifest-last writer remains in use. Cross-process contention, large-project load and complete hosted token counts remain unverified. Disable direct mode to return to legacy behavior.

## Stage 3 verification

The [ranking integration test](../../../internal/mcpserver/ranking_integration_test.go) used typed MCP, a disposable ClickHouse database and separate HTTP fixtures for chat and embeddings. Refresh sent one document batch and no chat. A search with no in-scope candidates sent no chat. Each eligible search used one ranking turn. Unknown references produced a warning and direct evidence. Adapter tests also covered Ollama tools, OpenAI-compatible tool IDs and string arguments, strict JSON, truncated responses, deadlines, redirects and rejection of an unsupported reasoning option.

The integrated `probe-chat` sent synthetic references only to Basalt `qwen4-35b-a3b`. Required tool submission with low reasoning returned the requested order in 1.605 seconds with 280 prompt and 47 completion tokens. Strict JSON schema took 1.733 seconds with 41 and 222 tokens. This shows the endpoint accepted the option. Its internal reasoning behavior is unverified. A separate 50 ms socket timeout stopped the client after 87 ms wall time. Usage for that attempt and remote cancellation are unknown.

The [shared delivery fixture](../../../docs/integrations/profiles.md) ran in direct mode. Signed-in Codex CLI 0.162.1 listed all four tools through an ephemeral app-server thread without a model turn. Status showed indexing, search returned ready evidence including `delivery.Confirm` in 33 ms and impact returned four matches in 100 ms. The serialized app-server results measured 706, 5,450 and 2,405 bytes respectively in the smoke harness. Claude Code 2.1.81 and OpenCode 1.18.16 both connected using isolated client settings. Claude reported signed out and OpenCode listed no saved login. These were connection checks only. Gemini CLI was unavailable. Tasks 3.3 and 3.4 remain open for full signed-in execution and a measured authorized worker comparison. No savings claim follows from these checks.

The existing retrieval and hash verification paths still own scope and freshness. One request can send up to 12,000 candidate bytes for one 1,024-token ranking turn under the 10-second refinement deadline. Provider calls run outside write transactions. No new SQL, migration, lock or deployment step is required. Production load and provider capacity remain unknown. Restart with `CODEWEFT_MODE=direct` to disable ranking and document embeddings.
