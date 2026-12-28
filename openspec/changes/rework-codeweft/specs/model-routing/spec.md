## ADDED Requirements

### Requirement: Independent providers

Codeweft SHALL support existing Ollama configuration and an independently configured OpenAI-compatible Qwen4 chat endpoint.

#### Scenario: Basalt profile

- **WHEN** the profile allows tool calling but rejects a reasoning option
- **THEN** the unsupported option is omitted on capability negotiation and valid tool references still resolve

#### Scenario: Provider failure

- **WHEN** chat times out or submits unknown references
- **THEN** the bounded mode returns only verified evidence with a warning within its deadline and sends nothing to an alternate service

### Requirement: Subscription workflow

The search skill SHALL support Codex, Claude Code, Gemini CLI and OpenCode using the client's normal MCP session.

#### Scenario: Host delegation

- **WHEN** a cheaper authorized worker is available and selected
- **THEN** one scoped investigation returns deduplicated evidence without a second model refinement

#### Scenario: No worker or API key

- **WHEN** a signed-in client has MCP tools but lacks delegation and provider keys
- **THEN** direct local search remains available and does not request subscription credentials

### Requirement: Adaptive workspace ranking

The workspace SHALL default to deterministic retrieval and permit opt-in loopback ranking for complex queries.

#### Scenario: Adaptive workspace ranking

- **WHEN** the provider times out or supplies invalid references
- **THEN** the server returns reverified deterministic results, reports fallback and suppresses immediate retries
