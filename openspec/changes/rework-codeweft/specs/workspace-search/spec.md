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

### Requirement: Sibling checkout navigation

The workspace SHALL distinguish filesystem read paths from repository-relative MCP scopes without disclosing absolute paths or granting access to another root.

#### Scenario: Directory repeated inside checkout

- **WHEN** sibling checkouts contain the same path and the directory name differs from the configured ID
- **THEN** search and impact include the directory-prefixed read path and preserve the complete original path, even when a component repeats

#### Scenario: Wrong origin

- **WHEN** a read path belongs to another selected repository or contains traversal
- **THEN** the server rejects it without switching repositories

### Requirement: Bounded evidence recovery

Search SHALL attempt a scoped graph lookup for missing implementation or change tests without requiring a provider.

#### Scenario: Bounded evidence recovery

- **WHEN** a relevant declaration was absent from the first pass
- **THEN** any recovered candidate must pass the original path, generation, hash and budget checks

### Requirement: HTTP contract hints

Workspace impact SHALL label inferred method and path matches separately from operator contracts.

#### Scenario: HTTP contract hints

- **WHEN** an interpolated TypeScript request matches a DRF action or unique OpenAPI operation
- **THEN** impact can show the peer in both directions while preserving the missing contract check

### Requirement: Data flow evidence

Workspace impact SHALL expose bounded local value-flow hints while preserving direct call provenance.

#### Scenario: Data flow evidence

- **WHEN** a function result reaches another call or is used as a mapping key
- **THEN** downstream impact identifies the producer or receiver within the requested depth and added heuristic links cannot satisfy direct call checks

### Requirement: Compact response dictionary

An opt-in workspace renderer SHALL reuse file references in text and preserve structured JSON.

#### Scenario: Compact response dictionary

- **WHEN** two repositories contain the same file name
- **THEN** their references are distinct and include both scope and coverage information
