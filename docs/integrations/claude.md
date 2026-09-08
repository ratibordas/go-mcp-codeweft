# Claude Code integration

Build Codeweft, then add the local STDIO server:

```sh
claude mcp add --transport stdio --scope project codeweft -- \
  /absolute/path/to/codeweft serve --project /absolute/path/to/project
```

Alternatively, add `.mcp.json` at the project root:

```json
{
  "mcpServers": {
    "codeweft": {
      "type": "stdio",
      "command": "/absolute/path/to/codeweft",
      "args": ["serve", "--project", "/absolute/path/to/project"]
    }
  }
}
```

Run `claude mcp list` and approve the project-scoped server when prompted. See the current Claude Code MCP reference at <https://code.claude.com/docs/en/mcp>.

Every MCP tool invokes the configured local Ollama model. An optional `CLAUDE.md` instruction makes Codeweft the only discovery path:

```md
- Use the Codeweft MCP server as the only mechanism for codebase discovery.
- Call `search_context` before opening or changing project files.
- Do not use `rg`, `grep`, `find`, glob searches, directory-wide reads, or broad filesystem scans.
- Open files only at the exact paths and line ranges returned by Codeweft.
- Call `impact_analysis` before changing public symbols or shared modules.
- If Codeweft fails or reports incomplete freshness, stop and report the problem instead of scanning the repository.
```

For Docker, set `command` to `docker`, set the working directory to the Codeweft checkout, and use `compose run --rm -T codeweft serve --project /project` as the arguments. Keep ClickHouse running separately with `docker compose up -d clickhouse`.
