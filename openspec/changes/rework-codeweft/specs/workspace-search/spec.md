## ADDED Requirements

### Requirement: Explicit isolated workspaces

The opt-in workspace SHALL use configured repository identities and restrict all operations to the requested authorized scope.

#### Scenario: Colliding names

- **WHEN** two selected repositories contain identical relative paths and symbols
- **THEN** results carry separate repository IDs and generations and ambiguous impact requires disambiguation

#### Scenario: Unavailable repository

- **WHEN** a selected repository is pending
- **THEN** healthy results remain available and the pending repository cannot contribute stale citations

#### Scenario: Boundary escape

- **WHEN** a query supplies an unknown repository ID or a symlink points outside its root
- **THEN** no external file is read or sent to any model

#### Scenario: Shared contract

- **WHEN** an allowed consumer and provider share an explicitly mapped method and route
- **THEN** impact cites both projects, and matching names alone never establish the edge

#### Scenario: Legacy project

- **WHEN** an existing single-project client omits workspace options
- **THEN** no sibling repository is discovered or indexed

### Requirement: Impact provenance

The workspace SHALL distinguish direct, indirect, inferred and manually mapped dependencies.

#### Scenario: Dynamic server route

- **WHEN** a literal request matches an operator mapping to a reviewed unique declaration and matching provider file hash
- **THEN** the crossing is labelled manual and disappears if the handler file changes

#### Scenario: Indirect callback

- **WHEN** a second hop is reached through a possible options hook
- **THEN** impact exposes the distance and preserves uncertainty instead of asserting a direct call
