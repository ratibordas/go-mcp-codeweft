---
name: codeweft-spec
description: Use Codeweft MCP before drafting a spec, OpenSpec change or implementation plan. Trace affected callers and optionally attach a private graph snapshot.
---

# Codeweft evidence for specs

Keep the requested template and publication policy. In Codeweft, follow [SpecOps](../../../SPECOPS.md). Read accepted requirements, active proposals and relevant decisions first. Preserve conflicts for review.

For a trusted workspace, start with one `spec_context` call. Select only the configured repositories needed. Describe the behavior in a few source-language terms. No prepared symbols are required. Use the response-local references, inspect `coverage.missing` and open the critical `read_path` ranges locally. Follow group keys, HTTP candidates, alternate paths and actual test assertions. Save structured content privately with `include_hashes` if requested. Avoid repeating discovery. When the tool is unavailable, use [codeweft-search](../codeweft-search/SKILL.md) and trace a decision point with `impact_analysis`. Check the caller, the write or read boundary, and an existing test in source. Search requirements separately if a route query only found code. Reuse current results. Prioritize evidence that can change a decision over a smaller token count.

For a requested snapshot, follow [Attach a graph snapshot](../../../docs/integrations/spec.md#attach-a-graph-snapshot). Link the private attachment from the plan or spec. If files cannot be saved, include the same trace inline. Keep the plan usable without the attachment. Recheck its anchors before implementation.

For a repeatable [local review](../../../docs/integrations/spec.md), request `intent: "change"` and `include_hashes: true` with direct or rerank search. Save the structured result privately. Draft the human decisions and scenario first. Run `codeweft spec` on the draft or the previous proposal, keeping edits outside the generated review. Use `--manual` only for locally inspected ranges. Review conflicts and check missing roles yourself before accepting the output.

For a reusable workspace plan, run [snapshot](../../../docs/integrations/spec.md#repeatable-workspace-snapshots) after discovering decision symbols. Keep one decision for the actual write and one for any shared guard. Compare the private attachment with `--previous` on refresh. Use `--brief` only with an approved provider. Always open the write, replay or error branch, caller and a test assertion before trusting a short selection. A missing consumer is a reason to inspect the full trace.

For each changed behavior record a compact trace in the design or private review:

- Current observable contract and supporting evidence, including project, generation, symbol or heading and verified range.
- Requested change, consumers at risk and an externally observable acceptance scenario.
- Missing evidence, stale data, contradictions and assumptions. Separate a test fixture from a test proving the behavior.

When MCP cannot run, mark the source as manual and list the remaining MCP checks. Never present a missing hit as proof of absence. Keep mutable line references out of normative decisions. Exclude private identifiers, code, local settings and raw prompts from public issues.

Check every required role against the trace before marking coverage complete. On refresh, replace invalid citations and flag decisions that lost their basis. Preserve human-authored requirements. Validate the change using the project's normal command. A valid document does not establish runtime readiness.

For a workspace, read `coverage.missing` on search and impact. Follow up locally on missing repositories, tests, contract pairs and truncated or unproven directions. Compare every client request with its handler. In a full snapshot, use the combined coverage report and record unresolved checks beside the affected decision. Use `--require-coverage` for an optional strict structural check. Even with `covered`, verify that the cited branches and test assertions support the actual requirement.

For a multi-repository change, compare client requests with server declarations including inferred HTTP candidates. When a requirement is scoped to a user, tenant or other key, inspect how records are grouped and filtered before the final write or send. Use depth 2 to follow data flow. Record the scope actually preserved by each key, with a test for mixed groups.
