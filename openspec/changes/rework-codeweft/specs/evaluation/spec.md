## ADDED Requirements

### Requirement: Paired cost and coverage

The benchmark SHALL score expected paths, symbols, required roles, freshness, latency and primary-model usage through a verified deliverable.

#### Scenario: Short incomplete answer

- **WHEN** a response fits the budget but omits a required consumer
- **THEN** the run fails coverage and cannot be reported as a saving

#### Scenario: Partial telemetry

- **WHEN** local generation tokens are known but a host worker reports no usage
- **THEN** the report separates local work and marks unknown host usage without claiming a total cost reduction

#### Scenario: Repeated requests

- **WHEN** the same question runs across warm and cold conditions
- **THEN** the report shows sample size, median, p95, failures and evidence variation for each mode
