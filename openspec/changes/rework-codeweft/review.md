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
- The isolated workspace check after single-project acceptance.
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

## Stage 4 verification

Disposable ClickHouse 26.8.1.2041 accepted a fresh schema and a replay of every applied prefix after each of seven statements. The seventh creates [code_vectors](../../../internal/store/migrations/003_code_vectors.sql) without altering existing data. A populated upgrade retained 10,000 manifest rows, 100,000 code units and 10,000 document chunks. The earlier 8140c02 store integration test could still migrate, write, search and purge a separate project on that database. The new purge emptied all six tables on the isolated MCP database. Drain writers before a binary rollback and leave the additive table in place. Older versions cannot purge it.

The [MCP tests](../../../internal/mcpserver/vectors_integration_test.go) reproduced two simultaneous refreshes claiming generation 1. With a local directory lock and a generation check they returned 1 and 2, then both read 2. Each file activates after its derived rows. ClickHouse has no transaction around the refresh. The writer releases its lock for embedding calls and checks the generation again before publishing. The directory lock ran on macOS. Linux and Windows project packages cross-compiled. Windows uses a per-user cache lock. Cross-host and replicated operation remain unverified.

The same tests observed two batches for 17 declarations, one re-embedding after an adjacent edit, no re-embedding on reconnect, and separate caches by revision and width. Invalid vectors preserved exact evidence with a warning. Deleting and fully refreshing a file invalidated its cache. A bounded anti-join fetches missing symbols. Up to 16 sequential batches per pass each perform one generation query and one insert. The code backfill has a five-second deadline, the query embedding and search share three seconds, and each vector query caps memory at 768 MiB. Search uses one exact cosine query with at most 50 results alongside the existing text and graph paths.

The 10-connection default pool served two local clients. On synthetic 1,024-dimensional data with 100,000 vectors each for two projects, `EXPLAIN indexes=1` selected 41/82 vector granules for one project and 2/82 for one path. Both plans read 13/13 code-unit granules. The broad query read 215,171 rows and 458.84 MiB, peaked at 533 MiB and took 318 ms alone or 617–620 ms paired. The scoped query read 115,171 rows and 25.28 MiB, peaked at 49 MiB and took 20 ms alone or 22 ms paired. These are individual plan checks, with production workload and replication unknown.

For the [six paraphrases](../../../internal/mcpserver/semantic_darwin_test.go), set `CODEWEFT_TEST_CLICKHOUSE_DSN` to a disposable instance. On macOS with the English sentence encoder and Swift, run `CODEWEFT_TEST_APPLE_EMBEDDINGS=1 go test -tags integration -count=1 -v ./internal/mcpserver -run TestSemanticHeldOut`. The [local proxy](../../../testdata/benchmark/semantic.swift) used Apple English revision 1, 512 dimensions, behind the Ollama wire protocol. Ollama itself was unavailable. Each mode ran five times per question in alternating order through MCP.

| Mode | First call ms | Warm median / p95 ms | Recall@1 | Recall@3 | Estimated location budget per call |
| --- | ---: | ---: | ---: | ---: | ---: |
| Text and graph | 140 | 105 / 114 | 0/30 | 0/30 | 14 |
| Plus local code vectors | 278 | 142.5 / 152 | 10/30 | 30/30 | 214 |

The vector client reused the lexical index on its first call. It embedded six declarations once and one question per call. All six candidates fit the budget. These are local payload estimates with no chat or hosted calls. Encoder token counts and actual client consumption are unknown. The small proxy result supports keeping the feature opt-in.

## Stage 5.1 Python verification

The [MCP fixtures](../../../internal/mcpserver/python_test.go) exercise relative imports, local aliases, package re-exports, methods, tests, prefixed Django includes and nested FastAPI prefixes. A runtime import reports an unresolved downstream location. After restart, moving a service refreshed the service and its two dependents and left the unrelated module unchanged. Removing and restoring the service removed and restored its edge.

The [direct search check](../../../internal/mcpserver/python_integration_test.go) used one disposable ClickHouse database and a four-file fixture. A PUT query returned registration, handler and service, omitted the GET handler on the same path and reported the missing test. Exact route lookup uses the in-memory graph after freshness checks. Import resolution reuses active source strings and the existing graph reload. No new SQL, migration or transaction lock is needed. Production load remains unmeasured. The independent Python smoke check used the local parser only. Private evidence stays local and task 5.3 still requires independent Next.js validation.

## Stage 5.2 Next.js verification

The [direct MCP search](../../../internal/mcpserver/next_integration_test.go) used a fresh disposable ClickHouse database. A concrete GET URL matched a grouped App Router pattern, its GET handler and static caller while excluding both POST locations. The [impact and refresh fixtures](../../../internal/mcpserver/next_test.go) covered Pages API aliases, re-exports, catch-all and optional segments, callback calls, generated output, conflicting routes and unresolved requests. An unchanged client switched to a new static route and back on deletion. Changing the alias mapping removed the old service after restart.

The parser version upgrade refreshed two scripts and skipped an unchanged document. A rollback to the earlier parser likewise reindexes the affected scripts. Route matching uses a prefix tree built from active project units during the existing graph reload. It adds no per-request SQL, migration or transaction lock. Initial reindex cost on production projects remains unknown. `go test -race -count=1 -tags integration ./...`, `go vet ./...` and strict OpenSpec validation passed.

## Stage 5.3 Independent project checks

The Python parser check in stage 5.1 and a separate read-only Next.js parser and in-memory graph check both passed. The latter found registrations, exported handlers, local imports and matching literal client calls. Generated output was absent. The checks used local static analysis only. No application code or external inference ran. Private paths, source and detailed results stay local. Runtime dispatch and complete recall remain unverified.

## Stage 6.1 Evidence review

The [typed MCP test](../../../internal/mcpserver/spec_integration_test.go) on disposable ClickHouse 26.8.1.2041 linked the [audit proposal](../../../testdata/spec/proposal.md) to the current confirmation handler, service, store and test. The accepted plain response conflicts with a pending JSON delta. The generated review attributed both quotes and flagged the difference under the same requirement despite different parent headings. Semantic review remains with the author. A service edit at the same lines invalidated the old hash. After a move and new search the review pointed to the renamed file and retained a human idempotency decision and release gate.

The [offline command](../../../docs/integrations/spec.md) requires an explicit manual fallback for unattributed results. The tests reject a different project, traversal, a symlink, exclusions and pending paths as support for a decision. Hashes are opt-in and budgeted. Verification uses the existing discovery policy, caches one bounded source per file after inspection and caps total source reads at 32 MiB. The command reads the local project and prints Markdown. There are no new SQL queries, transactions, deployment actions or migrations. Regular and race-enabled checks used one local database. Production concurrency and replication remain unmeasured.

## Stage 6.2 Local paired measurements

On macOS set `CODEWEFT_TEST_CLICKHOUSE_DSN` to a disposable store and run `CODEWEFT_TEST_APPLE_EMBEDDINGS=1 go test -tags integration -count=1 -v ./internal/mcpserver -run TestPairedSpecs`. The [matrix](../../../internal/mcpserver/paired_darwin_test.go) on the stage 5.1 base used separate copies, one cold search including any first index build and 30 warm calls per cell in rotating order. Each call rendered a review of a fixed audit scenario and checked paths, symbols, 12 required locations, stale ranges and preservation of the scenario. The local baseline parsed declarations in the affected Go package. Both MCP modes requested hashes within 1,200 tokens. Vectors used Apple English revision 1 as in stage 4.

Times are cold / warm median / warm p95 in milliseconds. Cold includes retrieval and rendering. Stage 2 measured index-only time separately.

| Fixture | Local package | Direct MCP | Direct with vectors |
| --- | ---: | ---: | ---: |
| Delivery | 889 / 667 / 856 | 2196 / 123 / 147 | 2219 / 154 / 192 |
| Parcel | 761 / 606 / 660 | 1517 / 85 / 121 | 1747 / 146 / 182 |
| Library | 955 / 548 / 644 | 2119 / 58 / 126 | 1640 / 146 / 195 |

An initial harness rejected all 186 MCP samples because fixture copies lack Git metadata. Filesystem discovery was expected. After allowing just the two Git discovery and HEAD warnings, all 279 samples passed with one distinct warm location set per cell. The runs shared a workstation with other checks. Cold structured JSON measured 1,865–1,908 bytes locally and 3,689–3,733 bytes through MCP. The resulting Markdown measured 962–1,104 bytes. These are payload sizes only.

This local check used no hosted model or worker. Actual primary consumption through a host-authored spec, embedding tokens, model-first and live refinement comparisons remain unknown. The [comparison command](../../../docs/integrations/spec.md#compare-matched-runs) keeps savings unknown for missing telemetry or failed reviews. Task 6.2 stays open and defaults remain unchanged.

## 7. Isolated workspaces

The [workspace launch option](../../../docs/integrations/workspace.md) followed the functional single-project gate. It requires direct mode without model calls. The [typed MCP tests](../../../internal/mcpserver/workspace_integration_test.go) used disposable ClickHouse 26.8.1.2041. Two roots with the same path and symbol retained separate citations under one 256-token budget. An invalid selection failed before refresh. A single-root server rejected workspace options. A missing root yielded a partial answer. A blocked writer exposed a stale citation when the faster project changed before the slow project finished. Verification now runs after retrieval across all selected projects. The regression returned only the healthy location.

The impact check traced a mapped GET fetch to its route and back. Changing the method to POST removed the crossing. An unselected caller, an unmapped third project and ambiguous origins gave no spurious matches. Nine invalid launch cases covered nested or aliased roots, malformed and repeated IDs, relative roots, a symlinked policy file, incompatible mode or vectors and mixed launch flags.

Three blocked projects produced two progress starts and cancellation stopped the request. The workspace shares two active job slots across clients. Each opened project retains its existing connection pool. The lexical path uses up to two parallel queries per active repository and divides the 5,000 code and 50 document row limits, ranking and file verification budgets. Initial indexing and graph memory still scale with repository size. The same manifest, writer lock and single-project purge paths apply. No new SQL shape, DDL, transaction or deployment step is required. Production throughput, replication and cross-host locking remain unverified.

Two authorized applications supplied three small read-only source copies each. Direct STDIO used two lookup queries after a full refresh. Workspace searches took 199 and 154 ms and returned six and three locations. All four project/query sets matched isolated searches after reverting to single-project launch. Restart after purging one index preserved the other generation. No private data went to a model. Earlier exploratory samples produced a degraded index, an empty result and a difference between shared and independent budgets. This bounded smoke test establishes isolation on the checked subset only.

The public single-project matrix passed 279/279 again. All warm cells had one evidence set. Direct p95 ranged from 135 to 161 ms and the optional local vector comparison from 162 to 275 ms. Only public fixtures used the local encoder. Hosted usage and savings remain unknown. The integration race suite, Go vet and strict OpenSpec validation passed.

## Review fixes

See the [benchmark report on the public proposal](https://github.com/ratibordas/go-mcp-codeweft/issues/1#issuecomment-8144597460). These follow-up checks used synthetic or public fixtures and a disposable ClickHouse 26.8.1.2041 instance.

- An MCP refresh reproduced an excluded Python declaration reaching a fake encoder via a symlink. Discovery, hashing and capture now reject symlink components before reading. A mixed Go, JS, TS and Markdown project reopened in delta mode and retained generation 1.
- Spec rendering and benchmark scoring check generated Next.js URLs against exported methods and cropped Go ranges against enclosing declarations. Python routes are reconstructed from cited files with verified hashes. Missing dependencies leave mounted routes unverified. The FastAPI fixture accepted the mounted PUT and rejected a fabricated DELETE. A path alone cannot satisfy a required role. Unlabelled local baselines still need a matching declaration for each consumer.
- A fake Ollama service delayed each request by seven seconds. The same cold search fell from 14.2 to 4.2 seconds locally and returned Markdown text with both embedding warnings. Query embedding gets two seconds. All rerank-mode document batches share four seconds, including the provider queue. Failed chunks remain pending. Provider calls still run outside the project writer lock.
- Migration 004 adds an empty-by-default profile without rewriting existing chunks. Fresh startup, replay and upgrade preserved the seeded 1,024-wide vector with an empty profile. A store test binary built before migration 004 passed on the upgraded schema. The restart test reused a matching encoder, excluded same-width incompatible vectors before refresh and rebuilt them after a revision or model change.

The cache lookup, pending check and vector search each use one project-scoped query with the encoder filter. With 10,000 synthetic Markdown chunks, half lacking a profile, the pending check found exactly 5,000. A single-path search returned one result and a broad search returned 50, all matching the selected profile. Each read about 20,000 rows across chunks and active files. The respective reads were 11.6 and 43.1 MB in 19 and 61 ms. The primary key narrowed the project. Path filtering still scanned project chunks. These are single local observations. Production load, replication and hosted usage remain unmeasured.

For each local installation, drain old writers before upgrading. Startup applies the additive migration. Configure the embedding revision when replacing a mutable model tag and repeat delta refreshes for pending Markdown. Rollback can retain the column, but older binaries do not enforce profile isolation. Keep document embeddings disabled during rollback if profiles may differ.

The paired Go fixture matrix with the local Apple encoder passed all 279 samples after the role scoring and document profile changes. The full race-enabled integration suite passed again after the Python and Next.js citation checks. Both Go vet and strict OpenSpec validation passed. External acceptance remains open.

## Follow-up verification, December 2026

The review fixes cover generation and mounted source freshness, declaration ownership, Markdown for literal routes, shadowed Python parameters, exact ranking, caller and setup gaps, shared embedding concurrency, vector deduplication and Next.js export ranges. The workspace accepts qualified symbols and reports distinct recovery actions. See [decision snapshots](../../../docs/integrations/spec.md#repeatable-workspace-snapshots) and [research](../../../docs/research/code-graph-context.md).

- On Apple M1 Pro with Go 1.27, run `go test ./internal/graph -run '^$' -bench BenchmarkServiceGraph -benchmem -benchtime=3x -count=3`. For 3,000 units and 21,000 edges, median build fell from 163.06 to 19.23 ms, allocated bytes from about 66.4 to 18.5 MB. The final two-hop impact median was 94 µs. This is a small synthetic benchmark. Full indexing includes database, discovery and parsing costs.
- A read-only three-root selection of 288 files refreshed without failed files. Thirty warm repetitions of each of four public MCP calls produced identical results with timing removed. The final snapshot reproduced after rebuilding the binary. The changed-file integration case triggered a review despite stable line numbers. A separate dynamic HTTP contract needed a manual mapping. Its handler hash was checked in both directions. No private source, identifiers or prompts are included here.
- Public fixture tests used disposable ClickHouse 26.8.1.2041. Running mixed embedding dimensions exposed an array length error before profile filtering. Protect both distance expressions and retain exact size filters. After the fix, the race suite and the separately enabled Apple tests passed. Across delivery, parcel and library, direct and vector-assisted modes each passed 30 warm proposal checks per fixture. On six repeated paraphrases, the correct symbol appeared in the first three results 30/30 times with local vectors and 0/30 without them. Top one was 10/30 with vectors. This measures retrieval, not hosted model savings.
- In a separate spec exercise, a short selection reduced uncached host usage on two clients in one pass, but it started from known decision points. Autonomous MCP results varied by model. Callers and error behavior still required manual review. Two different builds and task orders are insufficient for the five-run gate. No production or subscription savings claim follows.

Before upgrade, drain writers and refresh changed Python and script parsers in delta mode. Budget for rereading all affected modules. The active project writer lock remains in force. Status reads no longer hold the graph construction or startup database wait. No schema migration, transaction or new long-lived worker is required. On rollback remove optional handler mappings, restore the previous binary and refresh the old parsers. Existing snapshots require regeneration. CI was exercised locally, hosted execution and production load remain open.

## Workspace navigation

The public MCP integration fixtures exercise sibling aliases, repeated directory names, identical files across repositories, mismatched origins and a 256-token location budget. Non-sibling roots omit read paths. These checks run in direct mode without an inference provider.

## Structural coverage

Verified post-budget checks in public workspace MCP results and the full snapshot CLI. The integration tests cover a valid reverse contract, missing peer, unmapped origin, empty selection results, old single-project behavior, stable refresh and JSON preservation on strict failure. Unit tests exercise stale generations, truncation, test locations, disconnected subgraphs, inferred edges, references and second hops. The checker introduces no SQL, migration, new lock or inference call. Recreate attachments with the active binary when switching versions because strict readers may reject newer JSON fields.

A private replay of 22 calls on the same two source slices retained both repositories in 12 of 12 searches, previously 11. Adding explicit paths reduced retained search locations from 210 to 164. In five blind runs per arm the stronger client found a secondary path in five assisted drafts versus four unassisted. Median coverage was eight of ten in both arms. Total tokens rose while uncached tokens fell. The weaker client often declined unassisted tasks and lost coverage with MCP when both arms received a directory hint. No quality-adjusted savings claim is supported.

## Workspace evidence improvements

Direct MCP integration fixtures exercise inferred HTTP matches in both directions, route invalidation, two-hop grouping keys, TypeScript assignments, compact path collisions, fallback and a concurrent source edit during ranking. A disposable two-repository probe located the server action from the client and both client mutations from the action. The grouping-key declaration was reachable at depth two. Search and impact reuse the active graph and existing SQL reads. No migration or new transaction is necessary. Optional ranking rechecks files after the call, with no writer gate held. The private comparison is tracked separately.

Five runs per arm, two clients and a separate directory-hint control yielded 30 drafts without local chat. The stronger client's supported facts rose from 39 to 44 of 50 with MCP. Its median gross tokens increased 53.6% and uncached input plus output increased 9.9%. With the directory hint the other client dropped from 31 to 20 facts, despite a 12.7% decrease in median uncached usage. The quality gate did not establish savings. Replaying 23 valid requests with compact formatting reduced text characters by 47.6% without changing selected locations. This measures response size only.

A snapshot exposed a false positive in a JS test file. Recovery and coverage now reject helpers as proof of a test. The strict snapshot failed with the additional test gap and preserved identical JSON on repeat. All 38 recorded MCP calls from the drafts reproduced on the corrected binary, including three rejected origins, with equal text and structured results excluding timing. No private examples or model transcripts are stored here.

## Automatic spec context

The typed workspace integration test checks a two-repository change with a third repository excluded. The test covers a dynamic inferred handler, local call sites, a real test, changed routing, budget pressure, invalid selections, repeatability, no source excerpts and zero requests to a configured local ranker. An initial parser warning exposed a cold-start issue. A degraded index without pending files now provides verified locations while still failing freshness.

The final build also passed public workspace fixtures, concurrent clients and a real parsed cross-project contract. A race-enabled run exposed a crash in the deprecated tree-sitter cancellation callback. Both users now check cancellation synchronously before and after each bounded parse. This can delay cancellation until the current parse finishes. Repeated parser shutdown tests and the full race-enabled integration suite passed on disposable ClickHouse, alongside unit tests, vet and strict OpenSpec validation.

The call reuses workspace change search, coverage and file verification. It issues no per-origin database search. The traversal uses the active graphs and shared request slots outside writer gates. No new tables, migration, transaction or pre-deploy data operations are required. Enable the tool in workspace clients after upgrading the server. Older clients retain search and impact, which also provide a rollback path.

### Private comparison

Five runs per client and mode on the same two fixed source slices yielded 50 drafts. All runs used direct retrieval or local file reads, without a local model. The prompt supplied no decision symbols. The ranking was developed using this task, so the results describe a repeated workload.

| Mode | Supported facts / 100 | Input plus output | After subtracting cached input | MCP calls |
|---|---:|---:|---:|---:|
| Local reads | 57 | 1,435,757 | 180,227 | 0 |
| Search and impact | 51 | 2,035,738 | 195,979 | 25 |
| Automatic walk | 73 | 1,321,615 | 163,590 | 10 |
| Walk with reading guidance | 75 | 1,571,256 | 168,245 | 13 |
| Final tool with query alias | 75 | 1,459,044 | 157,559 | 10 |

The final requests succeeded once per draft. Nine returned both an inferred HTTP link and a grouping hint. Seven drafts cited the grouping declaration, up from zero with local reads. All ten responses warned of structural gaps. The manually scored total falls to 70 when discarding one draft with file-only references and to 62 when also discarding a different draft over the tool limit. Usage includes all attempts. Only one final draft met the complete rubric within budget. The benchmark therefore withholds a quality-gated savings estimate.

Across the final five runs per client, one client gained five supported facts and used 15.2% fewer total tokens than local reads. The other gained thirteen but used 23.0% more. The combined total increased 1.6% while the total excluding cached input fell 12.6%. These figures do not measure subscription cost.

All ten recorded calls reproduced after the cancellation fix with identical text, structured data excluding timings, and status. Thirty warm repeats of one fixed request yielded identical output with a median of 305.5 ms and nearest-rank p95 of 355 ms. This is a single-machine observation. Private prompts, identifiers, graphs and transcripts remain outside the project.
