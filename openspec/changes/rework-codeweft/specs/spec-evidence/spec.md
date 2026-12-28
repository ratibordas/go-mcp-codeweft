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

### Requirement: Reproducible workspace evidence

The snapshot command SHALL bind named decisions to verified locations in selected repositories, detect changes against a private previous snapshot and keep the author's proposal untouched.

#### Scenario: Rechecking a decision

- **WHEN** a cited file changes while its line numbers stay constant
- **THEN** rechecking flags the affected evidence or rejects a stale origin

#### Scenario: Partial refresh

- **WHEN** a repository is pending or changes generation while collecting a trace
- **THEN** the command rejects the inconsistent attachment

#### Scenario: Optional short selection

- **WHEN** the operator explicitly requests a ranked brief
- **THEN** only supplied references can be selected, origins remain visible and evidence is checked again before output

### Requirement: Automatic checks on retained workspace evidence

The workspace tools and full snapshots SHALL report missing structural evidence using only retained verified locations, without requiring model access.

#### Scenario: Limited search

- **WHEN** the budget excludes a repository or its only test location in a change search
- **THEN** the response identifies the omitted coverage by repository and flags truncation

#### Scenario: Disconnected decisions

- **WHEN** a snapshot has only references, manual mappings or disconnected groups of parsed contracts
- **THEN** unproven directions or missing repository links remain visible and strict mode exits unsuccessfully after emitting the snapshot

#### Scenario: Ordinary partial review

- **WHEN** a consistent snapshot misses an upstream caller
- **THEN** the ordinary command succeeds and reports the gap by decision name
