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
- **Optional environment variables / flags:**
  - `NERO_DATA_DIR` / `--data-dir`: custom SQLite/files path
  - `NERO_URL` / `--url`: attach MCP directly to a running Docker or Linux server instance (e.g. `http://127.0.0.1:8787` over an SSH tunnel)
  - `NERO_AUTH_TOKEN` / `--auth-token`: Bearer/token authentication when connecting to a protected server
  - `NERO_BINARY_PATH`: explicit binary path for the npm launcher

---

## High-Signal MCP Capabilities

Nero Sandbox exposes **60+ MCP tools**, **5 live MCP Resources**, and **3 MCP Prompts**:

- **Fast Autonomous Debugging Tools**:
  - `debug_diagnose_bot`: Single-call health report (polling vs webhook state, pending updates, recent Telegram API errors with actionable root-cause hints, failed webhooks, active faults, privacy mode & permissions)
  - `bot_conversation_turn`: Atomic send-message / click-button + deterministic event-bus wait returning `bot_replies`, `inline_buttons`, `api_calls`, and `api_errors` in one call
  - `bot_wait_for_reply`: Event-bus blocking wait (zero flaky sleeps)
  - `bot_get_sdk_snippet`: Instant drop-in code for Rust (`teloxide`, `frankenstein`), Python, JS/TS, Go, C#, Java, Kotlin, Ruby, PHP, and `curl`
  - `bot_settings_get` / `bot_settings_update`, `chat_send_command`, `user_set_bot_access`, `webhook_deliveries_list`, `webhook_replay`, `inspector_summary`
- **Live MCP Resources**: `nero://status`, `nero://bots`, `nero://errors/recent`, `nero://inspector/summary`, `nero://sdk-guide`
- **Built-in MCP Prompts**: `debug-telegram-bot`, `audit-telegram-production-edge-cases`, `test-stars-payment-flow`
