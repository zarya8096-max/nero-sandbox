# MCP Client Configuration Guide

Nero Sandbox ships with a native **Model Context Protocol (MCP)** server built on the official Go SDK (`github.com/modelcontextprotocol/go-sdk/mcp`) running over local `stdio`.

- **Zero cloud calls**: Everything runs locally on your machine.
- **Shared instance coordination**: If `nero serve` is already running in your browser, `nero mcp --stdio` automatically attaches to that live instance so you can watch your AI coding agent test your bot in real time. Otherwise it starts an isolated local server automatically on `127.0.0.1` and shuts it down cleanly on exit.
- **Pure stdio framing**: `stdout` carries exclusively MCP JSON-RPC frames; diagnostic messages write to `stderr`.

You can run MCP either via the standalone `nero` binary (recommended for instant offline startup) or via `npx -y nero-sandbox mcp --stdio`.

---

## Claude Code

**CLI command (project or user scope):**
```bash
claude mcp add nero-sandbox -- nero mcp --stdio
# Or via npm launcher:
claude mcp add nero-sandbox -- npx -y nero-sandbox mcp --stdio
```

**Project file (`.mcp.json` in repository root) or User file (`~/.claude.json`):**
```json
{
  "mcpServers": {
    "nero-sandbox": {
      "command": "npx",
      "args": ["-y", "nero-sandbox", "mcp", "--stdio"]
    }
  }
}
```

---

## Claude Desktop

- **macOS:** `~/Library/Application Support/Claude/claude_desktop_config.json`
- **Windows:** `%APPDATA%\Claude\claude_desktop_config.json`

```json
{
  "mcpServers": {
    "nero-sandbox": {
      "command": "npx",
      "args": ["-y", "nero-sandbox", "mcp", "--stdio"]
    }
  }
}
```

---

## OpenAI Codex (CLI / IDE)

OpenAI Codex uses **TOML** in `~/.codex/config.toml` (global) or `.codex/config.toml` (project).

```toml
[mcp_servers.nero-sandbox]
command = "npx"
args = ["-y", "nero-sandbox", "mcp", "--stdio"]
```

Or via Codex CLI:
```bash
codex mcp add nero-sandbox -- npx -y nero-sandbox mcp --stdio
```

---

## Google Antigravity

Add to your Antigravity MCP configuration (`~/.gemini/antigravity/mcp_config.json` or project MCP settings):

```json
{
  "mcpServers": {
    "nero-sandbox": {
      "command": "nero",
      "args": ["mcp", "--stdio"]
    }
  }
}
```

---

## Cursor

- **Global:** `~/.cursor/mcp.json`
- **Project:** `.cursor/mcp.json`

```json
{
  "mcpServers": {
    "nero-sandbox": {
      "command": "npx",
      "args": ["-y", "nero-sandbox", "mcp", "--stdio"]
    }
  }
}
```

---

## OpenCode

OpenCode uses `"mcp"` with `"type": "local"` and a single `"command"` array in `~/.config/opencode/opencode.json` or project `opencode.json`:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "nero-sandbox": {
      "type": "local",
      "command": ["npx", "-y", "nero-sandbox", "mcp", "--stdio"]
    }
  }
}
```

---

## Standard / Generic MCP Clients

For any MCP-compliant stdio client:

- **Transport:** `stdio`
- **Command:** `nero` (or `npx`)
- **Args:** `["mcp", "--stdio"]` (or `["-y", "nero-sandbox", "mcp", "--stdio"]`)
- **Optional environment variables:** `NERO_DATA_DIR` (custom SQLite/files path), `NERO_BINARY_PATH` (explicit binary path for the npm launcher).
