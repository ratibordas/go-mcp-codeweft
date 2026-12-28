# Codeweft

Codeweft is a local MCP server that gives coding agents compact, current repository context. By default it serves one project and a local Ollama model handles each MCP command. The model chooses bounded code search, documentation search, graph traversal, and incremental indexing tools, then returns a validated result to Codex or Claude.

For multiple repositories, [configure a direct workspace](docs/integrations/workspace.md). This opt-in mode requires explicit repository IDs for every call.

In workspace mode call [`spec_context`](docs/integrations/workspace.md#one-call-spec-context) with the repository IDs and a short question for a verified graph and remaining checks in one request. For a spec or implementation plan, use [codeweft-spec](.agents/skills/codeweft-spec/SKILL.md) to trace the decision before drafting and optionally [attach a private graph snapshot](docs/integrations/spec.md#attach-a-graph-snapshot).

For the proposed redesign, project search and spec skills, see [SpecOps](SPECOPS.md) and [issue #1](https://github.com/ratibordas/go-mcp-codeweft/issues/1). The setup below describes the current server.

## Prerequisites

- Go 1.27 for native builds
- ClickHouse 26.8.1.2041
- For legacy mode, Ollama with enough combined GPU and system memory for the selected models
- Git for the fast incremental-change path; filesystem metadata and hashes remain the authority

## Quick start

```sh
cp .env.example .env
# Set CODEWEFT_PROJECT_PATH in .env.
ollama pull qwen3.6:35b-a3b-q4_K_M
ollama pull qwen3-embedding:0.6b
docker compose up -d clickhouse
docker compose run --rm -T codeweft index --full --project /project
```

Then connect Codex or Claude Code to `codeweft serve --project /absolute/path/to/project`. See [Codex](docs/integrations/codex.md) and [Claude Code](docs/integrations/claude.md).

## Direct search

Set `CODEWEFT_MODE=direct` in the server process environment to run all four tools with ClickHouse and no chat or embedding requests. In Compose, pass `-e CODEWEFT_MODE=direct` to `docker compose run`. Omit the variable or set it to `legacy` to restore the model-first policy.

For change coverage, call `search_context` with a concrete identifier or route in the question and `"intent":"change"`. Use `"intent":"lookup"` for ordinary search. Omitting intent allows simple English and Russian change terms to trigger coverage. Codeweft checks the current bytes and index hash for each location. Role labels use static patterns. Check `gaps` for missing, pending, uncertain or truncated roles and `freshness.pending` for excluded files. The estimated token budget covers the summary, locations and gaps. Timing, freshness and protocol overhead count separately toward actual client usage.

### Compact MCP text

Set `CODEWEFT_COMPACT=true` in the server environment before startup to get one line per location in the text of successful `search_context` and `impact_analysis` results. For example, `C1 api.go:9-12 delivery.ConfirmHandler role=handler` identifies a cited range. Single lines use `path:line`. Paths containing spaces or colons are quoted. The text keeps Markdown quotes, graph direction and resolution, coverage gaps, warnings, freshness and the existing evidence budget.

The typed `structuredContent` still carries every field, including timings. When you request `include_hashes` in direct or rerank mode, save `structuredContent` for [proposal review](docs/integrations/spec.md). The compact text omits the project ID and file hashes. Clients that parse JSON from text should leave the option unset. Unset it and restart to restore the default JSON text.

In one offline SDK replay of the English [delivery question](testdata/benchmark/delivery.json), text shrank from 2,544 to 870 bytes and the serialized MCP result from 5,632 to 3,497 bytes. Both formats used identical evidence with all 12 required roles. Client token usage depends on what the host forwards. Run `go test -tags integration ./internal/mcpserver -run TestOfflineChangeCoverage -v` with `CODEWEFT_TEST_CLICKHOUSE_DSN` pointing at a disposable database to compare both formats on three fixtures.

## Optional code vectors

In direct or rerank mode, set `CODEWEFT_CODE_VECTORS=ollama` and `CODEWEFT_CODE_REVISION` to the immutable revision of your installed encoder. Update the revision whenever the encoder changes. `CODEWEFT_CODE_MODEL` defaults to `qwen3-embedding:0.6b` and `CODEWEFT_CODE_DIMENSIONS` to 1024. This sends queries and up to the first 4,096 bytes of each indexed declaration to the configured Ollama service. A non-loopback endpoint requires explicit `CODEWEFT_OLLAMA_TRUSTED=true`. Enable it only for a service authorized to receive the source. Document embeddings remain independent.

Each refresh or search can fill up to 256 missing code vectors in batches of 16. Repeat a delta refresh while `code vectors pending` appears. Check the model, revision and dimensions if the warning persists. A full refresh also cleans up obsolete symbol hashes. Unset `CODEWEFT_CODE_VECTORS` and restart to disable code embeddings. Drain existing writers before upgrading or rolling back. Clients must share a local filesystem with working advisory locks. See [measurements](openspec/changes/rework-codeweft/review.md#stage-4-verification) before enabling this on a large checkout.

## Graph updates

Use [incremental refresh, personalized PageRank and optional SCIP references](docs/integrations/graph.md) for direct evidence. Check the running build with `codeweft version`. A user and password embedded in `CODEWEFT_CLICKHOUSE_DSN` are preserved unless the corresponding environment overrides are set. An explicit user replaces the credential pair.

## Optional ranking and client profiles

In rerank mode, set `CODEWEFT_EMBEDDINGS=ollama` to include Markdown vectors. Query embedding has two seconds and all document batches in a refresh share four seconds. If either expires, text search remains available and missing document vectors can be retried by a delta refresh.

Migration 004 adds a profile to document rows. Existing vectors without a profile remain excluded until refreshed. Reuse requires the same Ollama endpoint, model, width and configured `CODEWEFT_EMBEDDING_REVISION` in both legacy and rerank mode. Set this optional variable to an immutable revision and change it whenever the weights behind a model tag change. Codeweft cannot detect a silent replacement behind an unchanged tag and revision.

Set `CODEWEFT_MODE=rerank` for direct retrieval with up to one chat request to reorder verified search locations. Keep host delegation disabled in this mode. Ollama is the default ranking provider. For a trusted OpenAI-compatible service such as Basalt Qwen4, run the synthetic `codeweft probe-chat` check first. See [client setup and model policy](docs/integrations/profiles.md) for environment variables, trust settings, document embeddings and the same public fixture for Codex, Claude Code, Gemini CLI and OpenCode.

## Ollama models

The default generation model is `qwen3.6:35b-a3b-q4_K_M`; the default 1,024-dimension embedding model is `qwen3-embedding:0.6b`. Model calls use Ollama's native `/api/chat` tool calling with a 65,536-token context and an 8,192-token per-turn output limit. Calls are serialized with embedding requests so they do not compete for GPU and system memory. Legacy MCP commands require the generation model. Document-vector failure degrades only the model's `search_docs` capability to Markdown full-text search.

## Docker Compose

Compose starts ClickHouse but deliberately does not start Ollama. Ollama stays on the host:

```sh
docker compose up -d clickhouse
docker compose run --rm -T codeweft serve --project /project
```

Do not run the MCP process detached: its standard input and output belong to the MCP client. The project mount is read-only. On Linux, `extra_hosts: host.docker.internal:host-gateway` is already present in `compose.yaml`; keep it if Ollama runs on the host.

## Native install

```sh
go build -o codeweft ./cmd/codeweft
export CODEWEFT_CLICKHOUSE_DSN=clickhouse://localhost:9000/codeweft
./codeweft index --full --project /absolute/path/to/project
```

## CLI

```text
codeweft serve --project PATH [--config FILE]
codeweft index --project PATH [--config FILE] [--full]
codeweft search --project PATH [--config FILE] --question TEXT [--max-tokens N] [--intent change] [--include-hashes]
codeweft spec --project PATH [--config FILE] --proposal FILE --evidence FILE [--manual]
codeweft snapshot --workspace FILE --plan FILE [--check | --previous FILE | --brief]
codeweft compare --pairs FILE
codeweft status --project PATH [--config FILE]
codeweft benchmark --project PATH [--config FILE] --suite FILE
codeweft purge --project PATH [--config FILE] --yes
```

Progress logs go to stderr. JSON results and MCP frames go to stdout. `purge` prints the canonical root and its SHA-256 project identity before deleting only that project's ClickHouse rows.

`spec` writes Markdown to stdout. See the [proposal and comparison walkthrough](docs/integrations/spec.md) for reusing MCP results, checking a changed dependency and comparing verified runs. Both `spec` and `compare` work offline.

`snapshot` uses direct workspace search and impact to [attach a decision trace](docs/integrations/spec.md#repeatable-workspace-snapshots). Only `--brief` sends metadata to an explicitly configured chat provider. Reindex changed parser versions with a delta refresh before measuring latency.

## MCP tools

- `search_context`: ask the local model to investigate a question and return a compact cited context pack. Code evidence contains only paths, symbols, relations, and line ranges; Markdown evidence also contains exact quotes.
- `impact_analysis`: ask the local model to investigate upstream, downstream, or bidirectional impact and return only concrete code locations.
- `refresh_index`: ask the local model to control and verify a delta or full refresh.
- `index_status`: ask the local model to inspect generation, phase, elapsed time, throughput, ETA, pending files, and warnings.

Legacy commands use the same model-owned loop with up to three investigation turns followed by one schema-constrained final turn. The model can call `project_index_status`, `project_refresh`, `search_code`, `search_docs`, and `graph_neighbors` internally. Graph rows, short search excerpts, and embeddings reduce the amount of repository text sent to the local model; they do not bypass the model or become the final MCP answer. Consumed source excerpts are removed from later model turns while their location metadata and short server-issued refs remain available. The model submits only those refs; Codeweft resolves them to paths, symbols, relations, and line ranges that still match the active file hash. Unknown or stale refs are omitted with a warning instead of discarding the verified subset.

Search and impact timing includes `model_turns`, `prompt_tokens`, and `output_tokens`. These are server-side provider counters. Host and worker usage are separate. A provider response with no counters reports zero, so treat those costs as unknown.

## Using Codeweft from an agent

Ask the agent to call the tool by name; there is no separate slash command:

```text
Call Codeweft search_context before doing anything else.
Do not use rg, grep, find, glob, or broad filesystem scans.

Task: add an endpoint for exporting customers.
```

Use `search_context` for discovery and `impact_analysis` before changing shared code. Open only the exact paths and line ranges returned as evidence. The next `search_context` call automatically detects and indexes edits through Git candidates and content hashes, so `refresh_index` is normally unnecessary.

To make MCP-only discovery the project default, add this to `AGENTS.md` for Codex or `CLAUDE.md` for Claude Code:

```md
## Codebase discovery

- Use the Codeweft MCP server as the only mechanism for codebase discovery.
- Call `search_context` before opening or changing project files.
- Do not use `rg`, `grep`, `find`, glob searches, directory-wide reads, or broad filesystem scans.
- Open files only at the exact paths and line ranges returned by Codeweft evidence.
- If evidence is insufficient, call `search_context` again with a narrower question or `paths` scope.
- Call `impact_analysis` before changing public symbols or shared packages.
- After editing files, rely on the next `search_context` call to perform incremental synchronization.
- If Codeweft is unavailable or reports incomplete freshness, stop and report the problem instead of falling back to repository-wide scanning.
```

## Configuration

Copy `.codeweft.example.yaml` to `.codeweft.yaml` in the indexed project. This file contains only indexing and retrieval policy. Connections and credentials use environment variables:

```text
CODEWEFT_CLICKHOUSE_DSN
CODEWEFT_CLICKHOUSE_USER
CODEWEFT_CLICKHOUSE_PASSWORD
CODEWEFT_OLLAMA_URL
CODEWEFT_OLLAMA_TOKEN
```

`max_tokens` accepts 256 through 12,000 and defaults to 3,500 for both context search and impact analysis. Graph depth accepts 1 or 2. Files default to a 2 MiB limit.

## Freshness guarantees

Git status and diffs produce a cheap candidate set. Metadata narrows hashing, but SHA-256 content hashes are authoritative. Changed files, affected reverse dependencies, resolution files, renames, and deletions receive a new generation. Derived rows are written first; the active file hash is changed last. A retrieval waits for its relevant refresh or reports pending freshness instead of returning known-stale evidence.

Before returning evidence, Codeweft reads the current file again and verifies both the active manifest hash and the current SHA-256. Code and SQL evidence contains a path, symbol when available, relation, extension, and exact line range without source text. Markdown evidence also contains an exact quote and heading.

## Degraded behavior

- An unavailable generation model causes legacy MCP commands to fail. Direct mode runs independently.
- Missing embeddings or vector search: the local model can still use code, SQL, Markdown full-text search, and graph traversal.
- Parser or mid-index file change: the affected path is reported as pending or contributes no stale structural rows.
- Incomplete graph resolution: conservative results and warnings; direct file inspection remains the fallback.

## Supported files

Structural indexing supports `.go`, `.py`, `.js`, `.jsx`, `.mjs`, `.cjs`, `.ts`, `.tsx`, and `.d.ts`. Documentation indexing supports `.md`, including Obsidian headings, tags, aliases, and wiki-links. `.sql` files are line-aware full-text evidence and are not embedded or structurally parsed. Other formats are ignored in the MVP.

Python analysis reads source without starting an interpreter. It follows imports and aliases under the project root and `src/`, Django `path` and literal `include` calls, and FastAPI method decorators and router prefixes. In direct mode, search for the declared pattern, such as `PUT /orders/{key}`. Use `impact_analysis` with a qualified function or method to trace callers and dependencies. Dynamic imports and computed route expressions can produce unresolved locations. Custom import hooks and runtime dispatch require manual verification.

Next.js analysis recognizes `app/` and `pages/` under the project root or `src/`. In direct mode, search for `GET /api/orders/42` or `GET /api/orders/[key]` to find the App Router registration, exported handler and literal `fetch` callers. Pages API routes register a bare path because their default export dispatches methods internally. Use `impact_analysis` on the client symbol to see unresolved computed requests. Aliases use the root `tsconfig.json` or `jsconfig.json`. Check runtime wrappers, redirects, rewrites and custom routing conventions manually.

## Exclusions

Secrets, common dependency/build/cache directories, generated Go other than generated mocks, minified assets, binary files, and files above the configured limit are excluded. Generated mocks remain searchable because interface changes frequently require regenerating them. Tests are indexed by default and can be disabled with `index.include_tests: false`. Exact path, directory-name, and filename exclusions are configurable. Expected policy exclusions are not index warnings. Codeweft does not run tests, generators, builds, package downloads, or project binaries while indexing.

## Benchmarking

The checked-in suite contains neutral expected paths and symbols:

```sh
codeweft benchmark \
  --project /absolute/path/to/project \
  --config testdata/benchmark/crm-api.yaml \
  --suite testdata/eval/queries.json
```

The runner performs one full index, at least 30 deterministic warm retrieval measurements, and one model-agent search per query. It never mutates the target project. Mutation latency belongs in a copied fixture or the integration suite.

## Security

The project root is canonicalized once and is not accepted from MCP inputs. Evidence paths must remain under that root, symlink escapes are rejected, SQL values are parameterized, and secrets are excluded before content reads. Keep credentials in environment variables, not `.codeweft.yaml`. Review any local MCP server before granting it access to a repository.

## Limitations

- One project per process.
- STDIO transport only.
- Go analysis uses cached dependencies with network access disabled.
- JavaScript/TypeScript resolution is syntax-level and intentionally conservative.
- No filesystem watcher; synchronization happens before retrieval or on explicit refresh.
- Local generation latency depends heavily on GPU/RAM offload and has no hard target.

## License

MIT. See [LICENSE](LICENSE).
