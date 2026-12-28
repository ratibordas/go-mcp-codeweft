## ADDED Requirements

### Requirement: Static Python resolution

Codeweft SHALL trace Python imports, aliases, functions, methods and router registration without running the application.

#### Scenario: Django inclusion

- **WHEN** a prefixed URL include resolves to a view importing an aliased service
- **THEN** impact identifies registration, handler, service and relevant test locations

#### Scenario: Decorated route

- **WHEN** a FastAPI router with a literal prefix and method decorator is included in the application
- **THEN** a query by method and path identifies the handler and registration

#### Scenario: Dynamic import

- **WHEN** the target depends on runtime data
- **THEN** the result marks resolution incomplete and does not claim a concrete target
