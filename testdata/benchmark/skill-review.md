# Delivery confirmation proposal

## Human decision (fixture)

Keep the response body unchanged. Record an audit event for each successful confirmation.

## Scenario

When a client posts to `/deliveries/42/confirm`, it receives `delivered`. A future audit reader should find one corresponding confirmation event. Audit storage and failure behavior still need a decision.

## Evidence before disconnect

MCP generation 1 returned `delivery.Confirm` at `service.go:11–15` in the delivery fixture. This synthetic command reply was passed through the typed MCP client. The impact reply supplied no matches. Consumers remain unresolved by that call.

## Evidence after disconnect

Manual fallback verified the state assignment and save at `service.go:11–15`. The registration and response writer are in `api.go:5–14`. The service test at `api_test.go:9–15` checks the returned and saved state. It does not exercise HTTP or auditing. The event is proposed. No accepted audit requirement was supplied.

Pending MCP checks include refreshing the generation and verifying consumers and documentation against a live index. The human decision above survives this refresh.
