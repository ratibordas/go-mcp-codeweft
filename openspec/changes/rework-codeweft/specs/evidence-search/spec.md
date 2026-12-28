## ADDED Requirements

### Requirement: Model-independent commands

Codeweft SHALL retain the four existing tools and expose a bounded retrieval mode without mandatory generation.

#### Scenario: Chat offline

- **WHEN** the client requests index status, a delta refresh, a known symbol or resolved impact with chat disabled
- **THEN** the command returns its typed result with freshness and no chat call

#### Scenario: Invalid scope

- **WHEN** a caller supplies an escaped path, both impact origins or an invalid depth
- **THEN** the server rejects the input before accessing a provider

### Requirement: Grounded change coverage

Search SHALL report verified roles and explicit gaps within the requested budget.

#### Scenario: Independent domain

- **WHEN** a Russian or English change request targets a renamed implementation with a different route
- **THEN** the same required roles resolve by current evidence independent of example names

#### Scenario: Insufficient evidence

- **WHEN** an interface is missing or the budget cuts off an essential role
- **THEN** the response identifies the unresolved role and cause without claiming completeness

#### Scenario: Concurrent edit

- **WHEN** a selected file changes before delivery
- **THEN** stale ranges disappear and pending freshness is visible
