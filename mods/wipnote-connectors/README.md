# wipnote-connectors (mod)

A Claude Code mod that starts a session with every claude.ai connector (Notion, Atlassian, Gmail and so on) off, and turns one on in the running session when it is needed. A connector that is off adds no tools and no instructions to the context.

- **Claude** gets one tool, `connect`. It calls it with a connector's name, and the connector's tools work in the same turn.
- **You** can run `/connectors` to list them, or `/connectors Notion` to turn one on. `/mcp enable` does not work on a held connector.
- A connector stays on until the session closes. A resumed session starts with all of them off again. Nothing is written to Claude Code's config, and other sessions are not affected.
- Only claude.ai connectors are held. Plugin and project MCP servers join as before.

The mod holds connectors only when `WIPNOTE_HOLD_CONNECTORS=1`, which `wipnote claude` sets. See `launch.claude.startup` in `docs/reference/cli.md` for how to turn it off.

A connector named in `denyMcpServers` or `deniedMcpServers` cannot be turned on in a session at all; `connect` and `/connectors` say so.

## Check it

```bash
claude plugin validate mods/wipnote-connectors
claude plugin test mods/wipnote-connectors     # 8 tests
tsc -p mods/wipnote-connectors                 # after a load lays .claude-plugin/types/
```
