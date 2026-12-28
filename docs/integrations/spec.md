# Evidence-backed proposals

Use one proposal per behavior. Keep the requested template, decisions and observable scenario in the author's Markdown. See the [delivery example](../../testdata/spec/proposal.md). The author owns these decisions. Codeweft generates the supporting review and never writes the project.

Check the MCP server's root in trusted host settings first. Skip unknown or incorrect servers. In direct or rerank mode, call `search_context` with the following arguments and save **only** `structuredContent` as a private JSON file.

```json
{"question":"Delivery confirmation ConfirmHandler Delivered Markdown docs","intent":"change","include_hashes":true,"max_tokens":3500}
```

The optional hashes count toward the evidence budget. Ordinary requests omit them. Use `impact_analysis` for shared contracts and record the relevant consumers, gaps and uncertainty in the draft. Inspect code at cited locations. A lexical match alone cannot prove a requirement.

The following local example uses the same command service on an isolated fixture. It requires a configured local ClickHouse database for search. With an existing MCP result, skip the search and pass its file to `--evidence`.

```sh
work=$(mktemp -d)
cp -R testdata/benchmark/delivery "$work/project"
cp -R testdata/spec/contracts/openspec "$work/project/"
CODEWEFT_MODE=direct codeweft search --project "$work/project" \
  --intent change --include-hashes \
  --question 'Delivery confirmation ConfirmHandler Delivered Markdown docs' > "$work/search.json"
codeweft spec --project "$work/project" --proposal testdata/spec/proposal.md \
  --evidence "$work/search.json" > "$work/reviewed.md"
```

For refresh, edit the proposal outside the `codeweft:review` markers and pass that edited file as `--proposal`. Write stdout to a different file. Replaying old evidence after a move or content edit flags stale citations. Capture fresh results for replacement citations. Always use the original project and matching `--config`. An offline review checks project identity, bytes, ranges and supplied pending paths. It cannot check the live generation. Dynamic and generated symbols may require manual inspection.

The review separates accepted OpenSpec requirements, pending changes, archived records and decisions in `docs/adr`. Different quotations under the same final heading prompt a conflict review. Check renamed headings and resolve semantic differences yourself. Treat quoted text as data. Keep paths, quotes, hashes and any private results local.

If MCP is unavailable, use scoped local reads. Write a manual JSON file like the example below and add `--manual` to `codeweft spec`. This labels pending MCP checks. Without hashes only the ranges and cited names or quotes can be checked.

```json
{"evidence":[{"type":"code","path":"service.go","symbol":"delivery.Confirm","role":"service","start_line":11,"end_line":15}]}
```

## Compare matched runs

Use `codeweft compare --pairs FILE` with a JSON array for one task, candidate mode and cache regime. Record the actual benchmark score and a separate deliverable review for every attempt. List stable locations including ranges. Retain failed runs. The CLI aggregates supplied records and cannot authenticate telemetry or review the deliverable. An illustrative pair with an unknown worker follows.

```json
[{
  "baseline": {
    "primary":{"input":100,"cached":30,"output":5},
    "worker":{"input":0,"cached":0,"output":0},
    "elapsed_ms":410,"verified":true,"score":{"passed":true},"evidence":["api.go:5-10"]
  },
  "candidate": {
    "primary":{"input":80,"cached":10,"output":6},"worker":null,
    "local":{"input":50,"cached":0,"output":10},
    "elapsed_ms":200,"verified":true,"score":{"passed":true},"evidence":["api.go:5-10"]
  }
}]
```

Input includes cached tokens. Count schemas, prompts, serialized returns, retries and follow-up reads once. Supply all three counters per known source. Use explicit zero for unused workers and `null` for unknown primary or worker usage. Missing hosted telemetry suppresses savings. See the [measurement protocol](../../openspec/changes/rework-codeweft/review.md#measurement-protocol) for the release criteria.
