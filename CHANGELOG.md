# Changelog

All notable changes to Nero Sandbox will be documented in this file.

## [Unreleased] — Bot API 10.5 Full Parity & Strict Telegram Fidelity Engine

### Added
- **Telegram Bot API 8.x–10.5 Parity (111 methods + 2 aliases)**:
  - **Rich Messages (Bot API 10.1–10.4)**: `sendRichMessage`, `sendRichMessageDraft`, `editMessageRichMessage` with strict mutual exclusivity (`markdown`/`html`/`blocks`), 32,768-char ceiling, `InputRichMessageMedia` ID validation, structured block parser (headings, tables, lists, checklists, code, math, blockquotes), and rich rendering in Web UI.
  - **HTML Widgets (Bot API 10.4)**: `sendWidget` rendered safely in sandboxed `<iframe sandbox="">` inside Web UI.
  - **Ephemeral Messages (Bot API 10.2–10.5)**: `receiver_user_id` & `callback_query_id` targeting on `sendMessage`/media, `editEphemeralMessageText`, `editEphemeralMessageCaption`, `editEphemeralMessageMedia`, `editEphemeralMessageReplyMarkup`, `deleteEphemeralMessage`, and strict rejection of ephemeral messages by standard `editMessage*`/`deleteMessage`.
  - **BotFullInfo, Settings & Guest Mode (Bot API 10.0–10.5)**: `getMe` returns `BotFullInfo`; `setMySettings` controls `inline_mode_enabled`, `has_topic_sidebar`, `callback_query_mode` (`inline_message_id`), and `guest_mode_enabled` (allowing non-member bots to receive `@mention` updates in groups).
  - **Checklists, Paid Media & Virtual Star Gifts**: `sendChecklist`, `editMessageChecklist`, interactive Web UI/MCP checklist toggling; `sendPaidMedia` + virtual Stars unlock (`purchased_paid_media` updates); `getAvailableGifts` & `sendGift`.
  - **Business Connections & Communities**: `getBusinessConnection`, `readBusinessMessage`, `deleteBusinessMessages`, `setBusinessAccountName`/`Bio`/`Username`, `getBusinessAccountStarBalance`, and Bot API 10.5 `Community` linking (`community_chat_added`).
  - **Extended Standard Bot API Methods**: `setMyName`/`getMyName`, `setChatMenuButton`/`getChatMenuButton`, `setMyDefaultAdministratorRights`/`getMyDefaultAdministratorRights`, `savePreparedInlineMessage`, `answerWebAppQuery`, `sendDice`, `sendVenue`, `sendVideoNote`, `editMessageMedia`, `editMessageLiveLocation`, `stopMessageLiveLocation`, `createChatInviteLink`, `exportChatInviteLink`, `revokeChatInviteLink`, `approveChatJoinRequest`, `declineChatJoinRequest`, `setChatTitle`/`Description`/`Permissions`/`AdministratorCustomTitle`, `getUserProfilePhotos`, `getUserChatBoosts`, `editForumTopic`, `deleteForumTopic`, `unpinAllChatMessages`, `unpinAllForumTopicMessages`, `leaveChat`, `logOut`, `close`.
  - **5 New MCP Tools**: `paid_media_purchase`, `checklist_toggle_task`, `business_connection_create`, `chat_join_request_send`, `community_create_and_link`.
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
