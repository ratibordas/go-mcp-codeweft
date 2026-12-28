# Codeweft redesign for lower-cost search and evidence-backed specs

## Problem Statement

I use a coding assistant to plan changes across code, tests and documentation. I want to spend less of my primary model budget without missing a required dependency. Repeated searches for the same feature have taken minutes and returned different evidence. A short response can still be expensive if I must repeat discovery or reopen most of the repository.

Codeweft currently makes every MCP command depend on Ollama, even index status. Documentation has vector search. Code uses lexical and structural search. Some expansions and validators assume a specific example application. Existing JavaScript and TypeScript indexing misses framework conventions. A single root cannot express an explicit workspace of cooperating repositories.

## Solution

Keep one local MCP interface. Make the index, validated graph and text search usable independently. Add optional code embeddings and a bounded local model or low-cost host worker for difficult queries. Provide a project workflow that carries evidence into a spec and shows where evidence is incomplete. Deliver single-repository support first. Add explicit multi-repository workspaces last.

## User Stories

1. As a developer, I want a fast exact lookup so that I can jump to a symbol without waiting for generation.
2. As a developer, I want a natural-language question in Russian or English to find the same required roles so that prompt wording does not decide correctness.
3. As a maintainer, I want to distinguish declarations, consumers, tests, mocks and wiring so that I can separate edits from checks.
4. As a reviewer, I want uncertain edges and unfilled roles identified so that I can verify them.
5. As an operator, I want refresh and status available during a model outage so that I can recover the index.
6. As an Ollama user, I want my existing setup to keep working so that I can upgrade incrementally.
7. As a Qwen4 user, I want a configurable OpenAI-compatible chat endpoint so that I can use my existing Basalt service.
8. As a workstation owner, I want independent chat and embedding providers so that I can allocate resources separately.
9. As a privacy-conscious developer, I want a local-only policy so that no fallback silently transmits repository content.
10. As a Codex user, I want to call Codeweft within my signed-in client so that planning stays in my normal workflow.
11. As a Claude Code user, I want the same MCP contracts so that I can reuse the same index.
12. As a Gemini CLI user, I want tested setup and a smoke check so that I can verify the client works.
13. As an OpenCode user, I want a portable search skill so that I can reuse the workflow across providers.
14. As a subscription user, I want optional delegation with a known budget so that hidden worker calls cannot erase savings.
15. As a Python developer, I want imports, aliases, decorated handlers and tests linked so that I can follow changes across packages.
16. As a Django developer, I want URL includes and views connected so that I can inspect an HTTP contract.
17. As a Next.js developer, I want App Router and Pages Router endpoints resolved so that file conventions lead to the right handler.
18. As a frontend developer, I want static client calls linked to routes and ambiguous calls marked so that I can check affected consumers.
19. As a spec author, I want accepted requirements and implementation evidence together so that decisions reflect current behavior.
20. As a reviewer, I want proposals and archived history distinguished from accepted requirements so that drafts cannot silently become policy.
21. As a spec author, I want evidence rechecked after edits so that old line numbers do not become requirements.
22. As a maintainer, I want code and document vectors invalidated selectively so that an unchanged project is cheap to query.
23. As a maintainer, I want matched quality and token measurements so that I can choose whether to enable a model.
24. As a release owner, I want failures, timeouts and skipped checks visible so that I can judge readiness.
25. As a workspace user, I want explicit repository scopes so that private projects stay outside unrelated queries.
26. As a cross-service developer, I want contract evidence from both sides so that similar names do not create fake dependencies.
27. As an operator, I want a pending repository isolated so that healthy projects remain searchable.
28. As a single-project user, I want the existing launch command preserved so that workspace support remains optional.

## Capabilities

### New Capabilities

- `evidence-search` — verified bounded discovery and change coverage
- `model-routing` — independent chat and client delegation
- `semantic-index` — versioned semantic code retrieval
- `python-analysis` — Python package and HTTP analysis
- `nextjs-analysis` — Next.js route and caller resolution
- `spec-evidence` — traceable requirements and refresh
- `evaluation` — paired quality and cost measurements
- `workspace-search` — isolated multi-repository discovery, delivered last

## Implementation Decisions

- Keep STDIO and the four typed tools `search_context`, `impact_analysis`, `index_status` and `refresh_index`. Preserve existing arguments, limits, result fields and code locations without raw source. Introduce optional intent, coverage, gap reasons and provenance through compatible extensions. Keep a legacy model-first option while measuring the replacement.
- Replace mandatory model orchestration in the new mode. Serve status, refresh, exact matches and resolved graph edges directly. Run scoped lexical search, graph expansion and optional semantic retrieval before one bounded rerank. Use stable tie-breaking, deduplication, cancellation and a shared deadline. Return verified partial results with reasons when a dependency fails. Preserve hash checks and pending freshness through every branch.
- Remove domain literals and magic prompt combinations from production ranking and validation. Derive required roles from explicit intent, framework and observed symbols. Introduce an optional change-analysis intent independent of prompt language. Distinguish missing evidence from a confirmed absence.
- Keep graphs deterministic and parser-owned. Let the search skill delegate one scoped read-only investigation to a cheaper host worker only when permitted and available. A worker can request index operations through MCP. It cannot invent authoritative edges or embeddings. Choose either a host worker or server-side model refinement for a request to avoid double inference.
- Split chat and embedding configuration. Retain Ollama and add an OpenAI-compatible chat adapter for Basalt model `qwen4-35b-a3b`. Configure endpoint and credentials outside the repository. Probe tool support, structured responses and reasoning options before use. Cap generation independently of the advertised context window. A chat endpoint alone establishes no embedding capability.
- Treat Codex, Claude Code, Gemini CLI and OpenCode as signed-in MCP hosts. Provide per-client setup, capability checks and a direct path without worker support. Leave authentication and subscription accounting with the host. Separate API-backed inference requires explicit configuration and authorization. Never read host session tokens or silently switch to paid or remote inference.
- Add optional symbol-level code vectors with independent versioned cache keys. Rank exact matches first. Fuse text, graph and vector candidates only within allowed scope. Preserve text and graph fallback when embeddings are unavailable or incompatible. Batch changed units and keep expensive calls outside index publication.
- Extend Python discovery with static module and import resolution, Django routes and simple FastAPI decorators. Extend current TypeScript and JavaScript resolution with Next.js route conventions, aliases and literal HTTP references. Never run application code to resolve dynamic constructs.
- Add project search and spec skills. Ground each changed behavior in verified implementation, callers, tests and relevant Markdown requirements. Record source, freshness, gaps, conflicts and a public acceptance scenario. Keep mutable references in the review. Retain the user's spec template and publication policy.
- Add workspace support only after single-repository acceptance. Select repositories by configured identifiers, maintain independent manifests and generations, bound fan-out and label each result. Confirm cross-project edges using explicit contracts or paired method and route evidence. Treat unresolved links as candidates.

## Testing Decisions

Test observable behavior at the existing typed MCP client boundary, then inspect the resulting spec and benchmark report. Reuse the in-memory client, simulated model server, changed-file integration test, ClickHouse fixtures and benchmark suite. Assert evidence, warnings and scope rather than internal prompts or tool order.

- Exercise old and new requests, malformed input, provider outage, cancellation, stale references, unsupported provider features and a client without delegation. Run a public fixture through each supported host before claiming compatibility.
- Use a Go delivery-status change plus a renamed equivalent and an unrelated held-out contract. Require the target status, registration, handler, interface, service, data access, model, DTOs, mock, test setup and wiring when present. A fixture alone cannot prove test coverage.
- Exercise Python imports and Django URL composition, Next.js route groups and dynamic segments, conflicting aliases, generated file exclusions, private roots and malformed source. Perform authorized read-only checks on real local projects. Publish only synthetic fixtures or aggregate results.
- Generate a spec, change one cited dependency in a disposable copy, then regenerate. Verify that unsupported claims are flagged, accepted requirements remain distinct from proposals and manual edits survive.
- Compare targeted local search, deterministic MCP, MCP with embeddings and MCP with optional refinement on the same revision. Require identical acceptance coverage and no stale or out-of-scope evidence. Compare full serialized results, follow-up reads, retries, worker overhead and final output using a common tokenizer. Report local inference separately. Mark unavailable usage as unknown.
- Proposed release targets are at least 20% median reduction in primary-model context through a verified spec, full required-role coverage on the fixed acceptance suite, zero stale or unauthorized references, warm fast-path p95 within 5 seconds and a 30-second deadline for optional refinement. Count failures and timeouts. Report cold indexing separately. Treat these as targets until measured.

## Out of Scope

- Changing any benchmark application's behavior, embedding its private code in the public suite or deploying infrastructure.
- Browser automation for authentication, copying subscription credentials, promising free external API calls or assuming every host supports model selection.
- Executing indexed projects, granting workers shell access through MCP, automatically editing repositories or declaring unverifiable dynamic relationships authoritative.
- A universal language server, a hosted multi-tenant platform or automatic discovery of sibling repositories.

## Further Notes

Deliver in order. Establish the baseline and project skills, decouple retrieval from chat, add provider and client support, evaluate code embeddings, add Python and Next.js, verify spec generation, then implement workspaces. Preserve the last known-good single-project configuration throughout rollout.

A historical single-task estimate suggested 11–15% lower context after reading source. It mixed token estimators and omitted some follow-up costs. It provides motivation only. Readiness requires new paired measurements and a documented fallback for every incomplete result.

## Review follow-up

Make workspace impact usable during planning. Attach selected decision traces to the author's spec and flag changes before implementation. Keep short ranked reading lists optional. Distinguish inferred hooks and reviewed handler mappings from parsed routes. Evaluate latency and correct consumer coverage before changing defaults.

## Workspace review follow-up

Authors need to open evidence in sibling checkouts and identify gaps before attaching a snapshot. Keep scoped paths stable and distinguish missing structural evidence from a claim of semantic completeness.

## Assisted workspace evidence

Recover missing declarations, connect client and server candidates, trace value transformations, compress repeated paths and optionally refine difficult searches with a local model. Keep the model-free path usable and retain explicit authority over repository selection.

## One-call spec context

Authors should be able to request verified workspace evidence using only a question and repository IDs, without guessing an origin or requiring a chat provider.
