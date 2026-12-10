# Changelog

All notable changes to Nero Sandbox will be documented in this file.

## [0.1.0] - 2026-12-10

### Added
- **Telegram Bot API Emulator**: Local emulation of 51+ core Telegram Bot API methods (`getMe`, `getUpdates`, `sendMessage`, edits, deletions, forwards/copies, media uploads/downloads, polls, groups/channels, permissions, webhooks, commands, descriptions, invoices, and virtual Telegram Stars).
- **Long Polling & Webhooks**: Blocking channel-based `getUpdates` long polling (`offset`, `timeout`, `limit`, `allowed_updates`) and SSRF-protected local Webhook dispatcher with secret token headers, retry policies, and delivery history.
- **Virtual Users, Groups & Permission Engine**: Multiple test personas, private/group/supergroup/channel simulation, real permission checks, and Telegram Bot Privacy Mode enforcement.
- **Virtual Payments & Telegram Stars Engine**: Local invoice creation, `PreCheckoutQuery` round-trip, `SuccessfulPayment`, simulated failures/cancellations/delays/duplicates, virtual Stars balances, ledger, and refunds.
- **Fault Injection Engine**: Deterministic seeded faults (`http_400`..`504`, `rate_limit`, `retry_after`, `timeout`, `network_delay`, `connection_reset`, `duplicate_update`, `out_of_order_update`, `dropped_update`, `webhook_failure`, `invalid_api_response`).
- **API Inspector**: Token-redacted HTTP request/response recording, latency tracking, filtering, and JSON export.
- **Embedded React + TypeScript Web UI**: 4-pane IDE layout (Workspace, Chat Simulator, API Inspector, Live Event Timeline) with Dark/Light theme, resizable panes, keyboard shortcuts, and WebSocket live updates.
- **Automated Testing Framework**: YAML/JSON scenario schema, 16 timeout-aware assertion types, parallel suite runner, snapshots, JSON and JUnit XML reporting.
- **Official MCP Go SDK Server**: Local `stdio` MCP server exposing 40+ structured tools with shared-instance coordination.
- **CLI, Docker & npm Launcher**: Standalone single-binary CLI (`serve`, `mcp`, `doctor`, `version`, `project`, `bot`, `test`, `snapshot`, `logs`, `reset`), non-root Dockerfile + localhost-only `docker-compose.yml`, and checksum-verified `nero-sandbox` npm launcher.
