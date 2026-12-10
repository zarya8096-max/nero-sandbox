# Nero Sandbox Architecture

## Overview

Nero Sandbox is a single-binary, local-first Telegram Bot API emulator, interactive debugging studio, automated testing runner, and Model Context Protocol (MCP) server.

```
                         ┌──────────────────────────────────────────────┐
                         │                nero binary                   │
                         │                                              │
  Bot Code (any lang) ──►│  Telegram Bot API Emulator                   │
  http://127.0.0.1:8787  │   /bot<TOKEN>/<method>                       │
  /bot<TOKEN>/<method>   │   /file/bot<TOKEN>/<path>                    │
                         │        │                                     │
  Browser (Web UI)    ──►│  Embedded React + TS SPA + Control API       │
  http://127.0.0.1:8787  │   /api/v1/*  &  /ws (WebSocket)              │
                         │        │                                     │
  AI Coding Agent     ──►│  MCP Server (stdio, official Go SDK)         │
  nero mcp --stdio       │   connects to shared engine or SQLite/HTTP   │
                         │        │                                     │
  CLI / CI Runner     ──►│  CLI & Headless Scenario Runner              │
  nero test run ./tests  │   YAML/JSON scenarios, assertions, JUnit     │
                         │        │                                     │
                         │  ┌─────▼──────────────────────────────────┐  │
                         │  │             Core Engine                │  │
                         │  │  Permissions │ Payments │ Fault Engine │  │
                         │  │  Update Queue│ Webhooks │ API Inspector│  │
                         │  └─────┬──────────────────────────────────┘  │
                         │        │                                     │
                         │  ┌─────▼──────────────────────────────────┐  │
                         │  │   SQLite Storage (pure-Go, WAL mode)   │  │
                         │  │   + Local Blob Store (media uploads)   │  │
                         │  └────────────────────────────────────────┘  │
                         └──────────────────────────────────────────────┘
```

## Key Architectural Decisions

### 1. Single Go Binary with Embedded Frontend
- **Backend**: Go (`net/http` standard library router, zero heavy web framework).
- **Frontend**: React + TypeScript + Vite compiled into static assets and embedded via `//go:embed all:dist` in `internal/webui`.
- **Rationale**: Users run `nero serve` without installing Node.js or orchestrating two processes. Idle RSS stays low and startup is sub-second.

### 2. Pure-Go SQLite (`modernc.org/sqlite`)
- Enables `CGO_ENABLED=0` cross-compilation for `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, and `windows/amd64`.
- Configured with `PRAGMA journal_mode=WAL`, `PRAGMA foreign_keys=ON`, and `PRAGMA busy_timeout=5000` for safe concurrent reads/writes and crash recovery.
- Versioned SQL schema migrations run automatically on startup inside transactions.

### 3. Shared Instance Coordination (GUI + CLI + MCP)
- When `nero serve` starts, it writes an instance state file (`<data-dir>/instance.json`) containing `{pid, url, started_at, version}` and binds exclusively to `127.0.0.1:<port>` by default.
- When `nero mcp --stdio` or CLI commands execute:
  1. They check `<data-dir>/instance.json` and probe `/api/v1/health`.
  2. If a healthy Nero instance is already running for that data directory, they operate against the live instance via the local Control API (eliminating SQLite lock contention and ensuring real-time updates appear immediately in the Web UI!).
  3. If no instance is running, `nero mcp --stdio` can either auto-start an embedded local HTTP server bound to `127.0.0.1` (default port 8787 or an available local port) or let the user call `sandbox_start` explicitly, owning cleanup safely on shutdown.

### 4. Zero External Network Calls by Default
- Telegram Bot API calls are handled 100% locally. No requests ever leave the machine to `api.telegram.org`.
- Webhook delivery enforces a strict SSRF guard (`internal/security`) allowing only loopback addresses (`127.0.0.1`, `::1`, `localhost`) by default. Non-loopback targets require explicit user opt-in via `--allow-webhook-hosts`.

### 5. Security Hardening for Local Services
- Default bind address is `127.0.0.1:8787` (never `0.0.0.0` unless explicitly requested with `--host`).
- DNS Rebinding protection validates `Host` and `Origin` headers on Control API and WebSocket endpoints.
- Bot tokens are automatically redacted in Inspector logs, exported reports, and CLI log output by default.
- Uploaded files are stored under a sanitized UUID path inside `<data-dir>/files/` with configurable max size (default 20 MB), preventing path traversal and never executing uploaded payloads.

## Package Layout

| Package | Responsibility |
|---------|----------------|
| `cmd/nero` | CLI argument parsing, subcommands, exit codes |
| `internal/telegram` | Telegram Bot API JSON structs, error constructors, entity/parse helpers |
| `internal/storage` | SQLite connection pool, migrations, repositories, pagination, snapshots, log retention |
| `internal/security` | Host/Origin checks, SSRF webhook guard, path sanitization, token redaction |
| `internal/events` | Pub/sub event bus, WebSocket hub, per-bot long-polling update queues |
| `internal/permissions` | Chat membership, roles, granular Telegram ChatPermissions, Privacy Mode |
| `internal/payments` | Virtual invoices, PreCheckoutQuery, SuccessfulPayment, Stars ledger, refunds |
| `internal/faults` | Deterministic fault injection engine (HTTP errors, rate limits, latency, drop/dup/reorder updates, webhook failures) |
| `internal/inspector` | API request/response recording, latency tracking, redaction, filtering, JSON export |
| `internal/webhook` | Async webhook delivery queue, secret token headers, retry/backoff, delivery history |
| `internal/emulator` | HTTP server for Telegram Bot API (`/bot<TOKEN>/*`, `/file/bot<TOKEN>/*`), Control API (`/api/v1/*`), and `/ws` |
| `internal/assertions` | Timeout-aware assertion evaluators for messages, buttons, files, payments, API logs, chats, users |
| `internal/scenarios` | YAML/JSON scenario parser, schema validator, fixture setup, parallel suite runner, JSON & JUnit XML reporters |
| `internal/mcp` | Official MCP Go SDK stdio server with structured tool schemas and safe lifecycle management |
| `internal/app` | High-level application wiring, shared instance discovery, server startup/shutdown |
| `internal/webui` | Embedded static asset filesystem for the React + TypeScript UI |
