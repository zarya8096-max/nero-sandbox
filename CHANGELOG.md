# Changelog

All notable changes to Nero Sandbox will be documented in this file.

## [Unreleased] — Strict Telegram Fidelity Engine

### Added
- **Strict Markup Parsers**: Authentic `HTML`, `MarkdownV2`, and legacy `Markdown` parsers producing UTF-16 `MessageEntity` arrays and real `400 Bad Request: can't parse entities` errors.
- **Hard Telegram Limits & Validators**: 64-byte UTF-8 `callback_data` (`BUTTON_DATA_INVALID`), 1024-char captions, 200-char callback answers, `pay: true` button positioning, `sendMediaGroup` no-`reply_markup`, `setMyCommands` validation, `XTR` empty `provider_token` + single-price rule, Cloud vs Local Bot API file limits, and per-bot `file_id` isolation.
- **Real Telegram State Machines**: Concurrent `getUpdates` poller lock (`409`), `allowed_updates` default exclusion of `chat_member`/`message_reaction`, 48-hour `deleteMessage` window + message aging helper, 60-second `callback_query` expiration & duplicate rejection, reply-to-deleted check (`allow_sending_without_reply`), edit ownership & media-type validation, "bot can't initiate conversation" (`403`), deactivated user (`403`), bot-to-bot block (`403`), Group → Supergroup migration (`migrate_to_chat_id`), Anonymous Admin (`1087968824`), Channel Post (`from: nil`, `sender_chat`), Privacy Mode `/cmd@otherbot` filtering, and Webhook reply-in-HTTP-200-body execution.
- **Automatic Token-Bucket Rate Limiter**: Realistic Telegram flood limits (`30 msg/s` global, `1 msg/s` private, `20 msg/min` group) returning `429 + retry_after`.
- **Additional Bot API 9.x/10.x Methods & Mini App Auth**: `answerInlineQuery`, `setMessageReaction`, `createForumTopic`, `closeForumTopic`, `reopenForumTopic`, `sendMessageDraft`, and HMAC-SHA256 `WebApp` `initData` generator.
- **CLI, Control API, Web UI & MCP Fidelity Controls**: `--strict-telegram` CLI flag, `/api/v1/fidelity`, UI Settings toggles, and 6 new MCP tools (`fidelity_get`, `fidelity_configure`, `chat_migrate_supergroup`, `inline_query_send`, `message_age`, `webapp_sign_init_data`).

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
