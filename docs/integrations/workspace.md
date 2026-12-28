# Workspace MCP

Use a workspace when a task spans several trusted local checkouts. An operator supplies the following JSON outside the repositories. Keep this file and its parent directory under operator control.

```json
{
  "repositories": [
    {"id": "web", "root": "/work/client"},
    {"id": "api", "root": "/work/server"}
  ],
  "contracts": [
    {"consumer": "web", "provider": "api", "method": "GET", "route": "/api/orders"}
  ]
}
```

Configure the existing ClickHouse environment, unset `CODEWEFT_CODE_VECTORS` and start the server.

```sh
CODEWEFT_MODE=direct codeweft serve --workspace /local/settings/workspace.json
```

Choose one to eight distinct, existing, non-overlapping roots. IDs are case sensitive and use up to 48 ASCII letters, digits, underscores or hyphens, starting with a letter or digit. Each repository's regular `.codeweft.yaml` can set its usual exclusions and retrieval policy. It cannot nominate repositories or providers. Repository IDs belong to the server session. A caller who can use the server can select **any** configured repository. Use separate servers for separate trust boundaries.

## Calls

The workspace adds `spec_context` to the four single-project tools. Every call requires a nonempty `repository_ids` array without duplicates. Each path is relative to each selected root. No background scan starts on launch.

| Tool | Example arguments |
| --- | --- |
| `spec_context` | `{"repository_ids":["web","api"],"question":"order cancellation and refunds"}` |
| `search_context` | `{"repository_ids":["web","api"],"question":"GET /api/orders","max_tokens":1200}` |
| `impact_analysis` | `{"repository_ids":["web","api"],"origin_repository_id":"api","symbol":"GET /api/orders","direction":"upstream","depth":1}` |
| `index_status` | `{"repository_ids":["web","api"]}` |
| `refresh_index` | `{"repository_ids":["api"],"mode":"delta"}` |

Impact requires a single selected origin ID and exactly one of `symbol`, `path` or `read_path`. For sibling checkout roots the result includes `read_path` relative to their common parent. From that directory, read this path verbatim. A root named `server` holding `server/orders.py` returns `read_path: server/server/orders.py` even if its ID is `api`. Pass that value unchanged as `read_path` or pass `path: server/orders.py` to impact. For non-siblings use configured roots and repository-relative paths. Never infer a directory from an ID. Depth 1–2 applies to local traversal. Crossings are direct from the origin only. An exact, static JS/TS `fetch` method and path must correspond to an unambiguous parsed route in the mapped provider. The reverse direction works from the provider route. Names, interpolated URLs and coincident paths cannot establish a contract. Use at most 128 mappings.

Check `repositories` in every result. Search and impact label each citation with `repository_id` and `generation`. There is no workspace-wide generation. Impact's top-level generation belongs to its origin. Pending or unavailable projects contribute no citations. An unusable origin fails impact. Larger repositories may require an explicit refresh before search. Queueing and index work share a 15-second deadline for each search, impact and status job or five minutes for refresh. Caller cancellation applies throughout.

Search interleaves per-project rankings in repository ID order. Across repositories, exact symbol or path matches come first, then locations matching multiple distinct query terms in their metadata. After ranking, the leading hit for each repository is considered before repetitions, subject to the shared evidence budget. It divides the 5,000 code and 50 document SQL row caps, 50 ranked results per lexical list, 12,000 candidate tokens and 32 MiB file verification allowance across the selection. The merged evidence uses one 256–12,000 token budget, default 3,500. Metadata is separate. A workspace can return fewer locations than independent searches. Narrow the selection for additional coverage. Workspace text carries the structured JSON, including repository labels. For offline `spec` use single-project search with hashes.

### Reviewed dynamic routes

If the server constructs URLs dynamically, an operator can add both `handler` (for example `views.Profiles.current`) and `file_hash` (lowercase SHA-256 of the provider source file) to the mapping. Inspect the router, method, path and declaration first. The caller must still be a parsed literal fetch. The target must be a unique function or method in the selected provider. The edge is marked `resolution: manual` in either direction. A changed handler file disables the mapping until reviewed. Changes to separate routing files require independent review. Omit both fields for normal parsed routes.

## Recovery

Stop workspace clients and let writers drain. Restart with `serve --project /work/server` and the prior environment. Existing per-project indexes remain usable. To remove one index, use the existing confirmed single-project `purge` command for that canonical root after stopping its writers. The workspace has no bulk purge operation.

## Reading coverage

Workspace `search_context` and `impact_analysis` return `coverage.status` after applying the location budget. An `incomplete` response lists `missing` checks and suggests a next step. Coverage is metadata outside the location budget. The checker reads no additional files or database rows and needs no chat provider.

- `ID/freshness` requires a ready generation with no pending files. Recheck index status before retrying.
- Search requires a current non-test code location per selected repository (`ID/code`). Change intent also requires a test location (`ID/test`). Only Go test names in `_test.go` and Python `test_` declarations count as test candidates. The current JS/TS index cannot prove `it` or `test` registrations from helper names in a test file. Review these manually even when the file itself appears in the results. Inspect actual assertions and review the separate role-specific `gaps`.
- Impact checks each requested direction (`impact/upstream`, `impact/downstream`). A local direct call needs a verified call line. An exact mapped fetch can also satisfy its direction. References, inferred edges, manual links, tests and indirect calls alone cannot prove it.
- `ID/contract` means that the graph has no retained parsed contract connecting that repository to the origin. Compare client and server definitions locally, especially for dynamic dispatch. Never infer a link from two search hits.
- `search/truncated` or `impact/truncated` means the budget omitted candidates. Narrow the query or inspect the source.

`covered` refers only to those structural checks for the current response. It cannot establish completeness of a specification, absence of other callers, runtime behavior or relevance to the task. For combined evidence use a [snapshot](spec.md#repeatable-workspace-snapshots).

## HTTP hints

Workspace impact can suggest a peer for common JS/TS HTTP calls using literal paths, simple template segments and local constant URLs. It compares methods and parameter shapes against dynamic routes, DRF router registrations with list/create methods or explicit actions, and optional OpenAPI 3 operation IDs. A DRF route can match a suffix if the deployment prefix is missing. Multiple targets suppress the suggestion. These declaration-text heuristics can miss aliases or match inactive code. Inspect the URL registration, client and handler.

Set an optional absolute `openapi` file path on a provider repository in the operator workspace JSON. The server reads a local JSON or YAML document up to 4 MiB and 2,048 operations on startup. Restart after edits. External references are ignored. Only an operationId resolving to one function or method is eligible. No endpoint call is made.

At most twelve inferred locations per selected peer are considered before verification and budgeting. A match is marked `http_candidate` and `inferred`. It never proves a contract. Existing explicit contracts keep priority. An inferred handler is distinct from the parsed route itself.

## Local data flow

For downstream or bidirectional impact, use depth 2 to follow a locally constructed receiver into a method and inspect its grouping logic. Python and JS/TS use tree-sitter to track simple assignments, copies, call arguments and key-producing functions. Look for `flow` values `returns_to:NAME`, `receives_from:NAME`, `receiver` and `group_key`. A hint on an existing direct call preserves that call's line and resolution. Added `data_flow` links are inferred. Flow hints do not guarantee runtime behavior, branch feasibility or the full propagation of aliases. Check the key and each transformation in source. Analysis is limited to 32 declarations, 256 KiB and twelve hints per impact.

## Compact workspace text

Set `CODEWEFT_COMPACT=true` before starting the workspace server. Search and impact text contain a per-answer file dictionary keyed by repository, path, read path and optional hash. Look up `F1:42` in that dictionary, then use the actual path for a new request. The text retains the selected generations, pending files, gaps, graph provenance, flow hints and budget. Structured content is unchanged. Clients that read only structured content may see no token reduction. With compact mode off, text mirrors structured JSON.

## One-call spec context

Call `spec_context` with selected `repository_ids` and a short `question` in the source language (up to 4096 bytes). It always uses direct retrieval, even with adaptive ranking enabled. The compatibility alias `query` is accepted in place of `question`. Two nonempty values are rejected. No origin, model, source upload, refresh request or additional configuration is required. Existing project-only clients continue using search and impact.

The compact text and structured graph describe the same locations. In `links`, `direction` is relative to `origin`. An upstream target is a caller. `call_line` belongs to the caller. Use `read_path` from the sibling parent. Only reuse N and F references within one response. Save structured content privately with `include_hashes: true` for a point-in-time attachment. Use named snapshot plans for CLI comparisons. No source excerpts are returned.

The server runs one bounded change search. It examines up to 50,000 units per graph, picks up to four origins per project and eight overall, then follows direct neighbors, mapped or inferred HTTP endpoints and value-flow hints up to two steps. It considers up to 16 neighbors per origin and verifies retained files together with another shared 32 MiB read allowance. Total deadline 30 seconds. The usual workspace `max_tokens` bounds estimated serialized location and link bytes divided by four. Status and coverage are separate. Compact text is always enabled for this tool.

Inspect `coverage.missing` including missing origins, directions by node reference, tests, freshness, truncation and cross-project contracts. A partial index with parse warnings may provide hash-checked navigation while failing freshness. Pending roots contribute no locations. A generation change during verification can require a retry. Read the key declarations and tests locally before drafting. Structural coverage cannot prove business behavior.

Spec ranking considers page components, background tasks and call fan-out. For a Python workflow, a repeatedly accessed, uniquely resolved ORM class in the same file can inform a second in-memory ranking pass. The `file_model` hint is file-level and inferred. Check imports and actual access in source. Each ranking pass considers up to 50,000 graph units and 8 MiB of body prefixes per repository. No additional database search is issued.

The optional `checks` list is a reading order, separate from coverage. It names retained references for grouping keys, ORM access and HTTP boundaries. Inspect the cited code and record what it actually does. High-degree graph nodes omit directions with more than 1,024 local edges and mark the response truncated.
