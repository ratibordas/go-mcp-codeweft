# Codeweft SpecOps

Start with the [active redesign](openspec/changes/rework-codeweft/proposal.md). The [model-first design](docs/superpowers/specs/2026-09-08-model-first-mcp-design.md) describes the current command policy. Proposed behavior remains pending until verified and archived.

Use [codeweft-search](.agents/skills/codeweft-search/SKILL.md) for bounded discovery and [codeweft-spec](.agents/skills/codeweft-spec/SKILL.md) to connect evidence to requirements. Clients without project skill discovery can read the same instructions directly. Keep host settings local.

For observable changes, keep a proposal, design, capability deltas, ordered tasks and review together under one OpenSpec change. Check accepted specs and active changes first. A proposal describes intent. Only archived requirements count as accepted behavior.

Use OpenSpec 2.4.1 with telemetry disabled. Run `openspec validate <change-id> --strict` from the repository root. Record the public MCP checks and benchmark results in the review before marking tasks done. Verify stale references again after edits. Keep private repositories, absolute user paths, endpoints and provider credentials out of published artifacts.

Use GitHub Issues in `ratibordas/go-mcp-codeweft` for the approved public proposal. The label `ready-for-agent` means specified for implementation. It carries no release approval. Publish only when authorized.
