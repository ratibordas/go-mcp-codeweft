## ADDED Requirements

### Requirement: Traceable proposals

The spec workflow SHALL link current contracts, accepted requirements, affected consumers and observable scenarios while preserving the requested template.

#### Scenario: Contradictory evidence

- **WHEN** an active proposal conflicts with accepted behavior and source
- **THEN** the review records the conflict and separates planned from verified behavior

#### Scenario: Missing MCP

- **WHEN** the server is inaccessible or points to the wrong checkout
- **THEN** the review labels manual evidence and pending checks without sending project data to that server

#### Scenario: Regeneration

- **WHEN** a cited dependency moves after a human edits a requirement
- **THEN** the review replaces or flags the stale citation and preserves the human decision
