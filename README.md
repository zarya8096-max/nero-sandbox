<p align="center">
  <img src="docs/logo.svg" width="76" height="76" alt="Nero Sandbox Logo" />
</p>

<h1 align="center">Nero Sandbox</h1>

<p align="center">
  <strong>Build. Simulate. Test. Ship.</strong><br />
  An open-source, local-first Telegram Bot API emulator and automated testing environment with native MCP integration for AI coding agents.
</p>

---

## Why Nero Sandbox

Developing and testing Telegram bots usually requires creating real BotFather tokens, exposing local webhooks through tunnels, clicking around manually in Telegram clients, and avoiding production Telegram Stars or payment APIs.

**Nero Sandbox** replaces that entire loop with a single local binary:

- **100% local & offline-capable** — zero cloud dependency, zero telemetry, zero real BotFather tokens required.
- **Drop-in Telegram Bot API emulator** — point your existing bot in **any language** (Rust `teloxide`/`frankenstein`, Python `aiogram`/`python-telegram-bot`/`pyTelegramBotAPI`, JS/TS `Telegraf`/`grammY`/`node-telegram-bot-api`, Go `go-telegram-bot-api`/`Telebot`, C# `Telegram.Bot`, Java `TelegramBots`, Kotlin `ktgbotapi`, Ruby, PHP, or raw HTTP) to `http://127.0.0.1:8787/bot<TOKEN>/<method>`. Run `nero bot snippet --lang rust-teloxide` for instant copy-paste setup!
- **Native Model Context Protocol (MCP) server** — 60+ structured tools (including `debug_diagnose_bot`, `bot_conversation_turn`, `bot_wait_for_reply`, `bot_get_sdk_snippet`), 5 live MCP Resources, and 3 debugging Prompts for Claude Code, Claude Desktop, OpenAI Codex, Google Antigravity, Cursor, and OpenCode.
- **Embedded React + TypeScript Web UI** — compiled directly into the single Go binary (no separate Node.js runtime required to run).
- **Headless automated test runner** — declarative YAML/JSON scenarios with 16 timeout-aware assertions, snapshots, JSON & JUnit XML reports, and CI exit codes.

---

## Key Features

- **Telegram Bot API Emulator (up through Bot API 10.5)**: 111+ Bot API methods supporting JSON, `application/x-www-form-urlencoded`, and `multipart/form-data` uploads + `/file/bot<TOKEN>/<path>` downloads — including Rich Messages (`sendRichMessage`), HTML Widgets (`sendWidget`), Ephemeral Messages, `BotFullInfo`/`setMySettings`, Guest Mode, Checklists, Paid Media, Virtual Star Gifts, Business Connections, Communities, Forum Topics, Inline Queries, and a toggleable Strict Telegram Fidelity Engine. Unsupported methods explicitly return HTTP `404` (`ok: false`) — never fake success. See [docs/API_COMPATIBILITY.md](docs/API_COMPATIBILITY.md).
- **Long Polling & Local Webhooks**: Blocking channel-based `getUpdates` (`offset`, `timeout`, `limit`, `allowed_updates`, `409 Conflict` when webhook active) and an SSRF-protected local Webhook dispatcher with `X-Telegram-Bot-Api-Secret-Token`, configurable retries, and delivery history.
- **Virtual Users, Groups & Permission Engine**: Switch seamlessly between multiple test personas (premium, banned, no username, custom Star balances) and test real group, supergroup, channel, admin permission, and Bot Privacy Mode rules.
- **Virtual Payments & Telegram Stars (`XTR`)**: Simulate `sendInvoice`, `createInvoiceLink`, `PreCheckoutQuery`, `SuccessfulPayment`, failures, cancellations, delays, duplicates, virtual Star balances, transaction ledgers, and `refundStarPayment` without touching any real payment system.
- **Fault Injection Engine**: Seeded deterministic fault injection for HTTP `400`–`504`, `rate_limit` (`retry_after`), `network_delay`, `timeout`, `connection_reset`, `duplicate_update`, `out_of_order_update`, `dropped_update`, `webhook_failure`, and `invalid_api_response`.
- **API Inspector**: Token-redacted HTTP request/response capture, latency metrics, filtering, live WebSocket timeline, and JSON export.
- **SQLite Persistence & Snapshots**: Pure-Go SQLite (WAL mode) with versioned migrations, isolated projects, and instant state snapshot/restore.

---

## Quick Start

### 1. One-Command Install on Linux & macOS

```bash
curl -fsSL https://raw.githubusercontent.com/zarya8096-max/nero-sandbox/main/scripts/install.sh | bash
nero serve
```

For headless **Linux Servers** (`systemd` service, `.deb` packages for Debian/Ubuntu, SSH tunneling, and reverse-proxy auth), see [docs/LINUX_SERVER.md](docs/LINUX_SERVER.md).

### 2. Run from Source (Go 1.26+)

```bash
git clone https://github.com/zarya8096-max/nero-sandbox.git
cd nero-sandbox
CGO_ENABLED=0 go build -o bin/nero ./cmd/nero
./bin/nero serve
```

Open **http://127.0.0.1:8787** in your browser. Nero Sandbox seeds a default local bot and two virtual test personas automatically.

### 2. Run via Docker Compose

```bash
docker compose up -d
```

Binds strictly to `127.0.0.1:8787`, runs as a non-root user (`uid 10001`), and persists SQLite data in the `nero_data` volume.

### 3. Run via npm Launcher (once release artifacts are published)

```bash
npx -y nero-sandbox serve
```

The launcher verifies `SHA256SUMS.txt` over HTTPS and caches the binary locally for offline execution. You can also point it to a locally built binary via `NERO_BINARY_PATH=./bin/nero`.

---

## Connecting Your Bot

Copy the local bot token from the Web UI or CLI (`nero bot list`) and configure your bot's API base URL:

```bash
# Run the included Python Telegram Stars Shop Bot example
NERO_BASE_URL=http://127.0.0.1:8787 \
NERO_BOT_TOKEN=<LOCAL_TOKEN> \
python3 examples/bots/python-shop-bot/bot.py
```

```python
# aiogram v3 example
from aiogram import Bot
from aiogram.client.session.aiohttp import AiohttpSession
from aiogram.client.telegram import TelegramAPIServer

session = AiohttpSession(api=TelegramAPIServer.from_base("http://127.0.0.1:8787", is_local=True))
bot = Bot(token=BOT_TOKEN, session=session)
```

See [docs/LIBRARY_COMPATIBILITY.md](docs/LIBRARY_COMPATIBILITY.md) for copy-paste examples covering **Rust** (`teloxide`, `frankenstein`), **Python** (`aiogram`, `python-telegram-bot`, `pyTelegramBotAPI`), **JS/TS** (`Telegraf`, `grammY`, `node-telegram-bot-api`), **Go** (`go-telegram-bot-api`, `Telebot`), **C#** (`Telegram.Bot`), **Java** (`TelegramBots`), **Kotlin** (`ktgbotapi`), **Ruby**, **PHP**, and `curl` — or run `nero bot snippet --lang <sdk>`.

---

## Connecting AI Coding Agents (MCP)

Nero Sandbox implements the official Model Context Protocol over `stdio` (`nero mcp --stdio`) using `github.com/modelcontextprotocol/go-sdk/mcp`.

Standard MCP JSON configuration (Claude Desktop, Claude Code `.mcp.json`, Cursor, Google Antigravity):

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

> **Note:** Different MCP clients use different config formats (e.g., OpenAI Codex uses TOML in `.codex/config.toml`; OpenCode uses `"mcp"` with `"type": "local"` in `opencode.json`). See [docs/MCP_CLIENTS.md](docs/MCP_CLIENTS.md) for exact copy-paste configurations for every client.

If `nero serve` is already running, `nero mcp --stdio` attaches to that live instance automatically so you can watch agent-driven interactions live in the Web UI.

---

## Automated Headless Testing

Write declarative YAML or JSON test scenarios (see [docs/SCENARIOS.md](docs/SCENARIOS.md)):

```yaml
name: Bot onboarding and subscription
reset_before: true
seed: 42
steps:
  - action: create_user
    alias: customer
    username: test_customer
    star_balance: 500
  - action: send_message
    user: customer
    text: /start
  - assert:
      type: message_contains
      text: Welcome
      from_bot_only: true
      timeout_ms: 5000
  - action: click_button
    user: customer
    text: Buy Subscription
  - assert:
      type: invoice_exists
      currency: XTR
  - action: simulate_payment
    user: customer
    status: success
  - assert:
      type: message_contains
      text: Subscription activated
      from_bot_only: true
```

Run headlessly in CI with JUnit XML or JSON output:

```bash
nero test run ./examples/scenarios --format junit
nero test run ./examples/scenarios --format json --parallel
```

---

## CLI Reference

```bash
nero serve [--host 127.0.0.1] [--port 8787] [--headless] [--data-dir ~/.nero-sandbox]
nero mcp --stdio [--data-dir ~/.nero-sandbox] [--port 8787]
nero doctor
nero version
nero project create <name>
nero project list
nero bot create --username <name>
nero bot list
nero test run <path> [--format text|json|junit] [--parallel]
nero snapshot create [--name <name>]
nero snapshot list
nero snapshot restore <id-or-name>
nero logs [--method sendMessage] [--errors] [--limit 50]
nero reset [--keep-entities]
```

---

## Architecture & Security

- Full system design: [ARCHITECTURE.md](ARCHITECTURE.md)
- API compatibility table: [docs/API_COMPATIBILITY.md](docs/API_COMPATIBILITY.md)
- Measured benchmarks: [benchmarks/RESULTS.md](benchmarks/RESULTS.md)
- Security model: [SECURITY.md](SECURITY.md)

**Important Security Disclaimer:** Nero Sandbox is a local Telegram Bot API emulator for development and testing. It is **not** a security sandbox for executing untrusted or malicious bot code.

---

## Current Limitations & Roadmap

- Inline queries, forum topics, Telegram Mini App `WebApp` iframes, message reactions, and Bot API 10.5 `sendMessageDraft` are not yet implemented in v0.1.0 and explicitly return HTTP `404`.
- See [ROADMAP.md](ROADMAP.md) for upcoming milestones.

---

## Contributing & License

Contributions are welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md) and [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

Released under the [MIT License](LICENSE).
