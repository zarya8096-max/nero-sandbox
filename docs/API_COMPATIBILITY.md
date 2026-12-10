# Telegram Bot API Compatibility Matrix

Nero Sandbox emulates **Telegram Bot API up through v10.5** (JSON, `application/x-www-form-urlencoded`, and `multipart/form-data`) locally at `http://127.0.0.1:8787/bot<TOKEN>/<method>`.

> **Policy on Unsupported Methods:** Nero Sandbox **never** returns fake `{"ok": true}` responses for unimplemented methods. Any unsupported method explicitly returns HTTP `404` with `{"ok": false, "error_code": 404, "description": "Not Found: method \"...\" is not implemented in Nero Sandbox"}`.

## Implemented Methods (111 methods + 2 legacy aliases)

### Bot Identity, Settings & Lifecycle
| Method | Status | Notes & Simulated Scope |
|--------|--------|-------------------------|
| `getMe` | Supported | Returns Bot API 10.5 `BotFullInfo` (`active_usernames`, `can_join_groups`, `can_read_all_group_messages`, `supports_inline_queries`, `inline_query_placeholder`, `has_topic_sidebar`, `can_connect_to_business`, etc.) |
| `setMySettings` | Supported | Bot API 10.5 bot configuration: `inline_mode_enabled`, `privacy_mode_enabled`, `can_join_groups`, `has_topics_enabled`, `has_topic_sidebar`, `callback_query_mode` (`default` / `inline_message_id`), `guest_mode_enabled` (Bot API 10.0) |
| `setMyName` / `getMyName` | Supported | Updates/returns bot display name (`BotName`) |
| `setMyCommands` / `getMyCommands` / `deleteMyCommands` | Supported | Persists & validates `BotCommand[]` (surfaced in Web UI composer shortcuts) |
| `setMyDescription` / `getMyDescription` | Supported | Persists bot description |
| `setMyShortDescription` / `getMyShortDescription` | Supported | Persists bot short description |
| `setChatMenuButton` / `getChatMenuButton` | Supported | Persists `MenuButton` configuration (`default`, `commands`, `web_app`) |
| `setMyDefaultAdministratorRights` / `getMyDefaultAdministratorRights` | Supported | Persists default `ChatAdministratorRights` |
| `logOut` / `close` | Supported | Local bot session logout / server close handshake |

### Updates, Long Polling & Webhooks
| Method | Status | Notes & Simulated Scope |
|--------|--------|-------------------------|
| `getUpdates` | Supported | Blocking channel long polling (`offset`, `limit`, `timeout`, `allowed_updates`); returns `409 Conflict` on active webhook or concurrent poller |
| `setWebhook` | Supported | Validates SSRF loopback-only policy by default; stores `secret_token`, `allowed_updates`, `drop_pending_updates` |
| `deleteWebhook` | Supported | Removes webhook and optionally drops pending updates |
| `getWebhookInfo` | Supported | Returns URL, pending update count, last error date & message |

### Rich Messages, HTML Widgets & Ephemeral Messages (Bot API 10.1–10.5)
| Method | Status | Notes & Simulated Scope |
|--------|--------|-------------------------|
| `sendRichMessage` | Supported | Enforces strict mutual exclusivity (`markdown` / `html` / `blocks`), 32,768-char ceiling, `InputRichMessageMedia` ID regex (`^[A-Za-z0-9_-]{1,64}$`); renders headings, tables, lists, checklists, code, math & quotes in Web UI |
| `sendRichMessageDraft` | Supported | Streams Bot API 10.4 rich draft updates live over WebSocket |
| `editMessageRichMessage` | Supported | Edits rich message content and updates `edit_date` |
| `sendWidget` | Supported | Bot API 10.4 interactive HTML widgets (64 KB ceiling; rendered in sandboxed `<iframe sandbox="">` in Web UI) |
| `sendMessageDraft` | Supported | Bot API 9.x/10.x streaming plain-text draft replies broadcast live to Web UI |
| `editEphemeralMessageText` | Supported | Edits ephemeral messages sent with `receiver_user_id` or `callback_query_id` (supports text or `rich_message`) |
| `editEphemeralMessageCaption` | Supported | Edits ephemeral message caption |
| `editEphemeralMessageMedia` | Supported | Edits ephemeral message media object |
| `editEphemeralMessageReplyMarkup` | Supported | Edits ephemeral message inline keyboard |
| `deleteEphemeralMessage` | Supported | Deletes ephemeral message (standard `editMessage*`/`deleteMessage` strictly reject ephemeral messages) |

### Core Messaging, Media & Interactive Components
| Method | Status | Notes & Simulated Scope |
|--------|--------|-------------------------|
| `sendMessage` | Supported | Text, strict `HTML`/`MarkdownV2`/`Markdown` parsing with UTF-16 `MessageEntity` offsets, `reply_parameters`, `receiver_user_id`/`callback_query_id` ephemeral targeting, keyboards, permission checks |
| `editMessageText` / `editMessageCaption` / `editMessageMedia` / `editMessageReplyMarkup` | Supported | Edits messages with ownership, media-type, ephemeral rejection, and `400 message is not modified` checks |
| `deleteMessage` / `deleteMessages` | Supported | Single or batch (up to 100) deletion with 48h window & `can_delete_messages` enforcement |
| `forwardMessage` / `copyMessage` | Supported | Preserves or strips `forward_origin` across chats |
| `answerCallbackQuery` | Supported | Records answer (`text`, `show_alert`, `url`), enforces 60s TTL & duplicate rejection |
| `sendPhoto` / `sendVideo` / `sendAudio` / `sendVoice` / `sendDocument` / `sendAnimation` / `sendSticker` / `sendVideoNote` | Supported | Multipart upload or per-bot `file_id`, local blob store, Cloud vs Local size caps, ephemeral targeting |
| `sendMediaGroup` | Supported | 2–10 items (`attach://` multipart or `file_id`), shared `media_group_id`, rejects `reply_markup` |
| `sendLocation` / `editMessageLiveLocation` / `stopMessageLiveLocation` | Supported | Static & live location updates |
| `sendVenue` / `sendContact` / `sendDice` | Supported | Venue metadata, vCard contacts, dice/dart/bowling/basketball/slot rolls |
| `sendPoll` / `stopPoll` | Supported | Regular and quiz polls (2–10 options), interactive voting via Web UI/Control API |
| `sendChecklist` / `editMessageChecklist` | Supported | Bot API 9.x/10.2 interactive checklists (1–30 tasks, clickable in Web UI & MCP `checklist_toggle_task`) |
| `setMessageReaction` | Supported | Emits `message_reaction` updates (respects `allowed_updates` opt-in) |
| `sendChatAction` | Supported | Real-time `chat_action` indicator in Web UI |
| `getFile` | Supported | Per-bot `file_id` resolution, downloadable via `/file/bot<TOKEN>/<file_path>` |
| `getUserProfilePhotos` / `getUserChatBoosts` | Supported | Returns virtual user profile photos / chat boosts structure |

### Payments, Telegram Stars, Paid Media & Virtual Gifts
| Method | Status | Notes & Simulated Scope |
|--------|--------|-------------------------|
| `sendInvoice` / `createInvoiceLink` | Supported | 100% virtual invoices (`XTR` Stars empty `provider_token` + single price rule enforced) |
| `answerPreCheckoutQuery` | Supported | Approves or declines simulated `PreCheckoutQuery` |
| `refundStarPayment` | Supported | Validates charge/user & balance, reverses virtual Stars ledger, emits `RefundedPayment` |
| `getStarTransactions` / `getMyStarBalance` | Supported | Paginated virtual Telegram Stars ledger and balance |
| `sendPaidMedia` | Supported | Bot API 7.6+ paid media (1–25,000 virtual Stars); unlockable via Web UI / Control API / MCP `paid_media_purchase` emitting `purchased_paid_media` |
| `getAvailableGifts` / `sendGift` | Supported | Virtual Telegram Star Gifts catalog & sending (deducts bot's virtual Star balance) |

### Inline Mode, Prepared Inline Messages & Mini Apps
| Method | Status | Notes & Simulated Scope |
|--------|--------|-------------------------|
| `answerInlineQuery` | Supported | Validates ≤50 results, ≤64B `next_offset`, 30s TTL; triggered via Control API / MCP `inline_query_send` |
| `savePreparedInlineMessage` | Supported | Stores prepared inline message returning `PreparedInlineMessage` ID & expiration |
| `answerWebAppQuery` | Supported | Returns `SentWebAppMessage` (`inline_message_id`); authentic HMAC-SHA256 `WebApp` `initData` signing available via `/api/v1/webapp/init-data` & MCP `webapp_sign_init_data` |

### Groups, Supergroups, Channels, Communities & Forum Topics
| Method | Status | Notes & Simulated Scope |
|--------|--------|-------------------------|
| `getChat` / `getChatMember` / `getChatMemberCount` (`getChatMembersCount`) / `getChatAdministrators` | Supported | Numeric ID or `@username`, pinned message, permissions, `Community` attachment, migration redirect |
| `setChatTitle` / `setChatDescription` / `setChatPermissions` / `setChatAdministratorCustomTitle` | Supported | Admin-verified chat metadata & default permissions updates |
| `pinChatMessage` / `unpinChatMessage` / `unpinAllChatMessages` | Supported | Enforces `can_pin_messages` |
| `banChatMember` (`kickChatMember`) / `unbanChatMember` / `restrictChatMember` / `promoteChatMember` / `leaveChat` | Supported | Real permission checks, creator protection, `chat_member` updates |
| `exportChatInviteLink` / `createChatInviteLink` / `revokeChatInviteLink` | Supported | Invite link creation, join-request flag, revocation |
| `approveChatJoinRequest` / `declineChatJoinRequest` | Supported | Processes simulated `chat_join_request` updates (triggered via Control API / MCP `chat_join_request_send`) |
| `createForumTopic` / `editForumTopic` / `closeForumTopic` / `reopenForumTopic` / `deleteForumTopic` / `unpinAllForumTopicMessages` | Supported | Full forum topic lifecycle in `is_forum: true` supergroups |

### Telegram Business Connections (Bot API 7.2–10.x)
| Method | Status | Notes & Simulated Scope |
|--------|--------|-------------------------|
| `getBusinessConnection` | Supported | Returns virtual `BusinessConnection` (created via Control API / MCP `business_connection_create`) |
| `readBusinessMessage` / `deleteBusinessMessages` | Supported | Marks business messages read / deletes messages and emits `deleted_business_messages` |
| `setBusinessAccountName` / `setBusinessAccountBio` / `setBusinessAccountUsername` | Supported | Updates virtual business account profile fields |
| `getBusinessAccountStarBalance` | Supported | Returns virtual business account `StarAmount` |

## Strict Telegram Fidelity Rules

Nero Sandbox enforces authentic Telegram production constraints (toggleable via `--strict-telegram`, `/api/v1/fidelity`, UI Settings, or MCP `fidelity_configure`):
- **Markup Parsers (`HTML`, `MarkdownV2`, `Markdown`)** with UTF-16 `MessageEntity` offsets and `400 can't parse entities` errors
- **Hard Limits**: 4096-char text, 1024-char caption, 32,768-char Rich Message, 64 UTF-8 byte `callback_data`, 200-char callback answer, `pay: true` button positioning, `XTR` empty `provider_token` + single price item, Cloud Bot API file caps (10/50/20 MB) vs Local Bot API mode
- **State Machines**: Concurrent `getUpdates` poller lock (`409`), `allowed_updates` default exclusion of `chat_member`/`message_reaction`, 48h `deleteMessage` window, 60s `callback_query` expiration & duplicate rejection, edit ownership & media-type mismatch, per-bot `file_id` isolation, uninitiated DM block (`403`), deactivated user (`403`), bot-to-bot block (`403`), Group → Supergroup `migrate_to_chat_id`, Anonymous Admin (`1087968824`), Guest Mode (`@bot` mention without group membership), `callback_query_mode: "inline_message_id"`, Communities (`community_chat_added`), Webhook reply-in-HTTP-200-body execution, and optional automatic Token-Bucket Flood Control (`429 + retry_after`).

## Explicitly Unsupported / Deferred Capabilities

The following Telegram Bot API features are **not yet implemented** and return HTTP `404` if called:

- Telegram Passport (`setPassportDataErrors`)
- Bot HTML5 Games (`sendGame`, `setGameScore`, `getGameHighScores`)
- Sticker set authoring (`createNewStickerSet`, `addStickerToSet`, `uploadStickerFile`, `setStickerSetTitle`)
- Stories posting & Giveaways (`postStory`, `editStory`, `deleteStory`)
- Remote URL fetching when passing an external `https://...` URL to `sendPhoto`/`sendDocument` (intentionally disabled to prevent SSRF)
