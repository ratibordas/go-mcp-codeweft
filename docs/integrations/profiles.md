# MCP clients and optional ranking

Start the same STDIO server in each client. Choose the project and the execution policy in trusted host settings. Keep credentials outside the repository. Sign in through the host's own normal workflow. Codeweft does not need a host session token, and a subscription does not imply API access.

## Direct search in each host

Set `CODEWEFT_MODE=direct` in the server process. Leave model settings unset. A direct server can serve a signed-in client with no worker or API key.

- [Codex](codex.md) uses an `env` table under the named MCP server. Inspect it with `/mcp`.
- [Claude Code](claude.md) uses `env` in the project server definition. Review trust and check `claude mcp list`.
- [Gemini CLI](https://geminicli.com/docs/tools/mcp-server/) uses a project `.gemini/settings.json`. Check `/mcp` in a trusted session.

```json
{
  "mcpServers": {
    "codeweft": {
      "command": "/absolute/path/to/codeweft",
      "args": ["serve", "--project", "/absolute/path/to/project"],
      "env": {"CODEWEFT_MODE": "direct"},
      "trust": false
    }
  }
}
```

[OpenCode](https://opencode.ai/docs/mcp-servers/) uses `opencode.jsonc`. The example targets 1.x. For 2.x put the named server under `mcp.servers`. Inspect it with `opencode mcp list`.

```json
{
  "mcp": {
    "codeweft": {
      "type": "local",
      "command": ["/absolute/path/to/codeweft", "serve", "--project", "/absolute/path/to/project"],
      "environment": {"CODEWEFT_MODE": "direct"}
    }
  }
}
```

### Shared smoke check

Use the absolute path to [the public delivery fixture](../../testdata/benchmark/delivery) as the project in each host. Use a disposable local ClickHouse database. Verify the four tools, then ask the host to run the following without delegation.

1. Read `index_status` and wait for a ready generation.
2. Call `search_context` with `{"question":"Trace delivery.Confirm and Delivered","max_tokens":1200}`. Verify `delivery.Confirm` in `service.go`, freshness, and zero server model turns.
3. Call `impact_analysis` on the exact returned symbol with direction `both` and depth 1. Check ranges against the fixture. Record gaps and warnings.
4. Record the host version, sign-in state, serialized results, elapsed time and usage separately. Discovery alone does not verify the host's tool execution. Record unavailable token counters as unknown.

## Pick one policy

| Policy | Server mode | Host action |
|---|---|---|
| Direct | `direct` | Primary agent calls MCP |
| Server ranking | `rerank` | Primary agent calls MCP without delegation |
| Authorized worker | `direct` | One scoped read-only investigation by the selected worker |
| Existing model-first comparison | `legacy` (default) | Keep the existing Ollama workflow |

A worker is optional and is selected by the host. Use the [search skill](../../.agents/skills/codeweft-search/SKILL.md) to pass scope, question, roles and a single output budget. Require a verified direct server, known model, explicit authorization, read-only access and no nested delegation. Use direct search yourself if any condition is missing. Never run a cloud worker under local-only policy. Check worker usage separately. Codeweft cannot enforce settings in the host.

## Optional ranking

With `CODEWEFT_MODE=rerank`, `CODEWEFT_CHAT_PROVIDER=ollama` uses the existing Ollama generation settings. Document embeddings are off by default in this mode. To enable them independently set `CODEWEFT_EMBEDDINGS=ollama`. Use `CODEWEFT_OLLAMA_URL` and `CODEWEFT_OLLAMA_TOKEN` only for Ollama. A non-loopback Ollama endpoint in this mode requires `CODEWEFT_OLLAMA_TRUSTED=true`.

For Basalt or another authorized OpenAI-compatible service, configure the following through a private launcher.

- Set `CODEWEFT_CHAT_PROVIDER=openai` and supply `CODEWEFT_CHAT_BASE_URL` including the API version prefix. Set `CODEWEFT_CHAT_API_KEY` if required. The default `CODEWEFT_CHAT_MODEL` is `qwen4-35b-a3b`.
- Keep non-loopback destinations disabled under local-only policy. Set `CODEWEFT_CHAT_TRUSTED=true` only for an explicitly approved endpoint, including a LAN host. Prefer HTTPS. Plain HTTP exposes credentials and request data to the network. The built-in clients refuse redirects and bypass environment proxies.
- Before enabling ranking, run `codeweft probe-chat` with these settings. This sends synthetic requests only. It checks a required tool and a strict JSON result within 30 seconds. Only an explicit rejection of `reasoning_effort` permits retrying a probe without it. If `low_reasoning` is true, optionally set `CODEWEFT_CHAT_REASONING=low`. Otherwise leave it unset. Recheck when the provider changes. Probe requests may incur charges.
- Enable `CODEWEFT_MODE=rerank` for that server after successful verification. To disable it restart in `direct` mode.

Only search can request ranking. The model receives the question and verified location metadata, including relative paths, symbols and headings. Source excerpts and file hashes stay out of the ranking request. The candidate cap is 12,000 UTF-8 bytes and output is limited to 1,024 tokens. A single chat request can reorder supplied references. Missing references retain their relative order. Invalid output or timeout leaves verified direct results with a warning. No retry, additional worker, or fallback provider is used for project data.

## Optional adaptive workspace search

Keep `CODEWEFT_MODE=direct`. Workspace search defaults to deterministic local retrieval. To allow one ranking turn on an already running local OpenAI-compatible endpoint, set these server environment variables and restart. Adjust the port and model ID for the local server.

```sh
export CODEWEFT_WORKSPACE_ADAPTIVE=true
export CODEWEFT_CHAT_PROVIDER=openai
export CODEWEFT_CHAT_BASE_URL=http://127.0.0.1:8000/v1
export CODEWEFT_CHAT_MODEL=qwen4-35b-a3b
```

Only a loopback endpoint is accepted, including when remote trust is configured. The existing API key option applies. No service is started. A ready search with at least two hits can be ranked for changes or likely truncation. Exact symbol, file and literal route lookups skip ranking. Only the question and verified candidate metadata are sent. References are validated and the selected files are checked again after a turn. Allow one extra verification pass of up to 32 MiB. Only one local turn per workspace may be in flight. Timeout is four seconds, followed by a minute of direct retrieval after failure. Fallback is visible in warnings and usage is in timing. Indexing, impact and reproducible snapshots stay deterministic. The separate explicit snapshot brief retains its own provider policy. Unset the adaptive flag for fully direct search.
