# Audit confirmation

## Current contract

The handler returns the saved state as plain text. Switching to JSON would break callers expecting the plain state. Keep the accepted response while the separate JSON change is under review.

## Proposed requirement

Record an audit event on each successful confirmation.

## Scenario

When POST /deliveries/42/confirm succeeds, return delivered and record one event visible to the audit reader.

## Open questions

The service test covers the saved and returned state. HTTP and audit behavior need public tests. Decide what happens if recording fails.
