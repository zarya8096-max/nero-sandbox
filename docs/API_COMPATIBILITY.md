# Telegram Bot API Compatibility Matrix

Nero Sandbox targets core **Telegram Bot API 9.x / 10.x** JSON, form-urlencoded, and `multipart/form-data` contracts locally at `http://127.0.0.1:8787/bot<TOKEN>/<method>`.

> **Policy on Unsupported Methods:** Nero Sandbox **never** returns fake `{"ok": true}` responses for unimplemented methods. Any unsupported method explicitly returns HTTP `404` with `{"ok": false, "error_code": 404, "description": "Not Found: method \"...\" is not implemented in Nero Sandbox"}`.

## Implemented Methods

| Method | Status | Notes & Simulated Scope |
|--------|--------|-------------------------|
| `getMe` | Supported | Returns bot `User`/`BotFullInfo` fields (`can_join_groups`, `can_read_all_group_messages`, `supports_inline_queries`) |
| `getUpdates` | Supported | Long polling with `offset`, `limit`, `timeout` (blocking channel wakeup), `allowed_updates`; returns `409 Conflict` if webhook is active |
| `sendMessage` | Supported | Text, UTF-16 entity extraction, `reply_to_message_id` / `reply_parameters`, `InlineKeyboardMarkup`, `ReplyKeyboardMarkup`, `ReplyKeyboardRemove`, `ForceReply`, permission enforcement |
| `editMessageText` | Supported | Edits text & reply markup; returns `400 message is not modified` on identical content |
| `editMessageCaption` | Supported | Edits media caption & reply markup |
| `editMessageReplyMarkup` | Supported | Updates inline keyboard markup |
| `deleteMessage` | Supported | Marks message deleted; enforces `can_delete_messages` for non-bot group messages |
| `deleteMessages` | Supported | Batch deletion up to 100 message IDs with permission checks |
| `forwardMessage` | Supported | Preserves `forward_origin` metadata and content across chats |
| `copyMessage` | Supported | Copies message content without `forward_origin`, returns `MessageId` |
| `answerCallbackQuery` | Supported | Records callback answer (`text`, `show_alert`, `url`) and broadcasts toast/alert to Web UI |
| `sendPhoto` | Supported | Multipart upload or existing `file_id`; stored safely in local blob store |
| `sendVideo` | Supported | Multipart upload or `file_id`, duration/caption metadata |
| `sendAudio` | Supported | Multipart upload or `file_id`, performer/title/duration metadata |
| `sendVoice` | Supported | Multipart upload or `file_id`, duration metadata |
| `sendDocument` | Supported | Multipart upload or `file_id`, MIME detection & filename sanitization |
| `sendAnimation` | Supported | Multipart upload or `file_id` |
| `sendSticker` | Supported | Multipart upload or `file_id`, optional emoji metadata |
| `sendMediaGroup` | Supported | 2–10 items (`attach://` multipart or `file_id`), shared `media_group_id` |
| `sendLocation` | Supported | Latitude & longitude coordinates |
| `sendContact` | Supported | Phone number, first/last name, vCard |
| `getFile` | Supported | Returns `File` with `file_path` downloadable via `/file/bot<TOKEN>/<file_path>` |
| `sendChatAction` | Supported | Emits real-time `chat_action` indicator to Web UI via WebSocket |
| `setWebhook` | Supported | Validates SSRF loopback-only policy by default, stores `secret_token`, `allowed_updates`, `drop_pending_updates` |
| `deleteWebhook` | Supported | Removes webhook and optionally drops pending updates |
| `getWebhookInfo` | Supported | Returns URL, pending update count, last error date & message |
| `getChat` | Supported | Resolves by numeric `chat_id` or `@username`; includes pinned message & permissions |
| `getChatMember` | Supported | Returns `ChatMember` status & granular permissions |
| `getChatMemberCount` | Supported | Counts active members (`getChatMembersCount` alias also supported) |
| `getChatAdministrators` | Supported | Returns `creator` and `administrator` chat members |
| `setMyCommands` | Supported | Persists bot commands (surfaced in Web UI composer shortcuts) |
| `getMyCommands` | Supported | Returns persisted `BotCommand[]` |
| `deleteMyCommands` | Supported | Clears bot commands |
| `setMyDescription` | Supported | Persists bot description |
| `getMyDescription` | Supported | Returns `BotDescription` |
| `setMyShortDescription` | Supported | Persists bot short description |
| `getMyShortDescription` | Supported | Returns `BotShortDescription` |
| `pinChatMessage` | Supported | Enforces `can_pin_messages` permission |
| `unpinChatMessage` | Supported | Enforces `can_pin_messages` permission |
| `banChatMember` | Supported | Enforces `can_restrict_members`, prevents banning `creator`, emits `chat_member` update |
| `unbanChatMember` | Supported | Enforces `can_restrict_members`, supports `only_if_banned` |
| `restrictChatMember` | Supported | Enforces `can_restrict_members`, persists granular `ChatPermissions` |
| `promoteChatMember` | Supported | Enforces `can_promote_members`, promotes/demotes administrators |
| `sendPoll` | Supported | Regular and quiz polls (2–10 options), interactive voting via UI/API |
| `stopPoll` | Supported | Closes poll and returns final `Poll` counts |
| `sendInvoice` | Supported | Creates 100% virtual invoice (XTR Stars or fiat test currency) |
| `createInvoiceLink` | Supported | Returns local virtual invoice URL |
| `answerPreCheckoutQuery` | Supported | Completes or rejects pending simulated `PreCheckoutQuery` |
| `refundStarPayment` | Supported | Validates charge/user, checks balance, reverses virtual Stars ledger, emits `RefundedPayment` |
| `getStarTransactions` | Supported | Paginated virtual Telegram Stars ledger (`offset`, `limit`) |
| `getMyStarBalance` | Supported | Returns bot's virtual `StarAmount` |

## Explicitly Unsupported / Deferred Capabilities

The following Telegram Bot API features are **not yet implemented** in v0.1.0 and return HTTP `404` if called:

- Inline queries (`answerInlineQuery`) and chosen inline results
- Forum topics (`createForumTopic`, `editForumTopic`, `closeForumTopic`, `reopenForumTopic`)
- Telegram Mini Apps (`answerWebAppQuery`, `setChatMenuButton` web_app launch)
- Message reactions (`setMessageReaction`), giveaways, boosts, stories, and business connections
- Sticker set authoring (`createNewStickerSet`, `addStickerToSet`, `uploadStickerFile`)
- Telegram Passport, Bot Games (`sendGame`, `setGameScore`), and Telegram Gifts
- Bot API 10.5 `setMySettings` and `sendMessageDraft` streaming (planned on Roadmap)
- Remote URL fetching when passing an external `https://...` URL to `sendPhoto`/`sendDocument` (intentionally disabled to prevent SSRF; Nero stores a synthetic local placeholder record instead of making outbound network calls)
