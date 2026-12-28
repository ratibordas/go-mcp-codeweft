## ADDED Requirements

### Requirement: Next.js routing

Codeweft SHALL distinguish URL paths, HTTP methods, server handlers and client references for App and Pages Router.

#### Scenario: Grouped dynamic route

- **WHEN** a nested route group contains a dynamic segment and named GET and POST handlers
- **THEN** GET search omits group names from the URL and resolves the requested method and static caller

#### Scenario: Legacy API

- **WHEN** a Pages Router API handler imports a service through a configured alias
- **THEN** impact finds the matching handler and service while excluding build output

#### Scenario: Ambiguous client

- **WHEN** a computed URL may reach two endpoints
- **THEN** the result exposes uncertainty without asserting either exact edge
