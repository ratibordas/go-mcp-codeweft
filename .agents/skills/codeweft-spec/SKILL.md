---
name: codeweft-spec
description: Ground a new or revised OpenSpec change or to-spec proposal in Codeweft evidence. Use when writing requirements, acceptance scenarios or implementation decisions from repository behavior.
---

# Codeweft evidence for specs

Keep the requested template and publication policy. In Codeweft, follow [SpecOps](../../../SPECOPS.md). Read accepted requirements, active proposals and relevant decisions first. Preserve conflicts for review.

Use [codeweft-search](../codeweft-search/SKILL.md) with the feature name, current behavior, target behavior and “Markdown docs”. Reuse existing results from this task after checking freshness. For shared contracts include impact. Request only missing evidence when the first pass lacks an essential role.

For a repeatable [local review](../../../docs/integrations/spec.md), request `intent: "change"` and `include_hashes: true` with direct or rerank search. Save the structured result privately. Draft the human decisions and scenario first. Run `codeweft spec` on the draft or the previous proposal, keeping edits outside the generated review. Use `--manual` only for locally inspected ranges. Review conflicts and check missing roles yourself before accepting the output.

For each changed behavior record a compact trace in the design or private review:

- Current observable contract and supporting evidence, including project, generation, symbol or heading and verified range.
- Requested change, consumers at risk and an externally observable acceptance scenario.
- Missing evidence, stale data, contradictions and assumptions. Separate a test fixture from a test proving the behavior.

When MCP cannot run, mark the source as manual and list the remaining MCP checks. Never present a missing hit as proof of absence. Keep mutable line references out of normative decisions. Exclude private identifiers, code, local settings and raw prompts from public issues.

Check every required role against the trace before marking coverage complete. On refresh, replace invalid citations and flag decisions that lost their basis. Preserve human-authored requirements. Validate the change using the project's normal command. A valid document does not establish runtime readiness.
