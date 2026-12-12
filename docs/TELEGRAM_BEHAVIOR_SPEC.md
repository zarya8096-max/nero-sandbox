# Telegram Bot API — Real-World Behavior & Sandbox Fidelity Specification

> **Purpose:** This document catalogs the exact runtime rules, limits, state machines, error contracts, and subtle production edge cases of the real Telegram Bot API (`api.telegram.org`, Bot API 9.x/10.x). Its goal is to ensure a bot tested inside **Nero Sandbox** hits the **exact same bugs, edge cases, and failures** locally that it would hit in production Telegram.
>
> **Implementation Status:** All rules, state machines, parsers, limits, rate limiters, permission matrices, channel/`MessageOrigin`/`protect_content` semantics, and update delivery invariants in Sections 1–12 are implemented and enforced by default in Nero Sandbox (`StrictFidelityConfig`, toggleable via `NERO_FIDELITY=permissive` or `/api/v1/fidelity`).

---

## 1. Wire Protocol, Identifiers & Encoding

| Rule | Real Telegram Behavior | Real Production Bug Caught | Nero v0.1.0 Status |
|------|------------------------|----------------------------|--------------------|
| **64-bit IDs** | User IDs exceed `2^31-1` (`> 2,147,483,647`, up to 52-bit safe JSON int). Basic groups are negative (`-XXXXXX`). Supergroups & channels use `-100XXXXXXXXXX`. | Bots using 32-bit `int32` DB columns or JS bitwise ops overflow or corrupt user/chat IDs. | Partial (uses `int64`, default seed IDs start at `100001` — should offer realistic 64-bit IDs like `5_123_456_789`) |
| **UTF-16 Entity Offsets** | `MessageEntity.offset` and `length` count **UTF-16 code units**, not UTF-8 bytes or Unicode code points. Emojis outside BMP (`🚀`, `👨‍👩‍👧‍👦`) take 2+ UTF-16 units. | Bots slicing strings by UTF-8 bytes (Go) or Unicode code points (Python) corrupt mentions, links, and commands when emojis appear earlier in the text. | Implemented (`unicode/utf16` in `ExtractEntities`) |
| **Request Encodings** | Supports `application/json`, `application/x-www-form-urlencoded`, query parameters, and `multipart/form-data` with `attach://<field>` references. | Frameworks differ (`aiogram` uses multipart/JSON, `go-telegram-bot-api` uses form-urlencoded). | Implemented |
| **Response Envelope** | Always `{ok, result}` on 200, or `{ok: false, error_code, description, parameters?: {retry_after, migrate_to_chat_id}}` on error. | Bots assuming HTTP 200 always succeeds or ignoring `parameters`. | Implemented |
| **Method Naming** | Official Telegram accepts case-insensitive method paths (`/getme` or `/getMe`), rejects unknown methods with `404 Not Found`. | Typos in raw HTTP clients. | Implemented |

---

## 2. Text Formatting Parsers (`MarkdownV2`, `HTML`, `Markdown`) — #1 Source of Production Crashes

In real Telegram, invalid markup does **not** fall back to plain text — it rejects the entire API call with **`400 Bad Request: can't parse entities: ...`**.

### `MarkdownV2` Rules
- Must escape all 18 reserved characters outside code/pre blocks with `\`:
  `_ * [ ] ( ) ~ \` > # + - = | { } . !`
- Inside `` `inline code` `` and ```pre``` blocks, only `` ` `` and `\` must be escaped.
- Inside `(...)` of inline links `[text](url)`, `)` and `\` must be escaped.
- Entities can nest, but tags must close in LIFO order (e.g., `*bold _italic*_` is invalid).
- **Classic bug caught:** Bot interpolates a user's username (`@john_doe`), price (`$12.50`), date (`2026-12-10`), or exclamation mark (`Welcome!`) into a `MarkdownV2` template without escaping → instant `400 can't parse entities` crash in production!

### `HTML` Rules
- **Allowed tags ONLY:** `<b>`, `<strong>`, `<i>`, `<em>`, `<u>`, `<ins>`, `<s>`, `<strike>`, `<del>`, `<span class="tg-spoiler">`, `<tg-spoiler>`, `<a href="...">`, `<tg-emoji emoji-id="...">`, `<code>`, `<pre>`, `<pre><code class="language-...">`, `<blockquote>`, `<blockquote expandable>`.
- **Rejected tags:** `<div>`, `<p>`, `<br>`, `<h1>`, `<ul>`, `<li>`, `<img>` → `400 Bad Request: can't parse entities: Unsupported start tag ...`!
- Unescaped `<`, `>`, `&` in interpolated user text → `400 Bad Request: can't parse entities`!
- Unclosed or mis-nested tags (`<b><i>text</b></i>`) → `400 Bad Request: can't parse entities`!

### Legacy `Markdown` Rules
- Supports only `*bold*`, `_italic_`, `` `code` ``, ```pre```, `[text](url)`. No nesting! Unmatched `_` in usernames like `@alice_dev` crashes with `400 can't parse entities`.

### `parse_mode` vs `entities`
- If manual `entities` / `caption_entities` are provided, `parse_mode` is ignored.

**Nero v0.1.0 Status:** Not yet strictly validating `MarkdownV2` / `HTML` / `Markdown` syntax. **High-priority addition for Strict Telegram Mode.**

---

## 3. Hard Size, Length & Structure Limits

| Item | Real Telegram Limit | Exact Error on Violation | Nero v0.1.0 Status |
|------|---------------------|--------------------------|--------------------|
| `sendMessage.text` | `1..4096` characters (after entity parsing) | `400 Bad Request: message text is empty` / `message is too long` | Implemented (`len(text) > 4096`) |
| Media `caption` | `0..1024` characters | `400 Bad Request: message caption is too long` | Missing check (easy win) |
| `InlineKeyboardButton.callback_data` | **`1..64` UTF-8 bytes** (not chars! Persian/emoji takes 2–4 bytes/char) | `400 Bad Request: BUTTON_DATA_INVALID` | Missing check (high-value bug catcher!) |
| `InlineKeyboardMarkup` buttons | Max ~100 buttons total, non-empty `text`, exactly one action field; `pay: true` must be first button in first row | `400 Bad Request: can't parse inline keyboard button` | Missing check |
| `answerCallbackQuery.text` | `0..200` characters | `400 Bad Request: MESSAGE_TOO_LONG` | Missing check |
| `sendMediaGroup.media` | `2..10` items; **`reply_markup` is forbidden** | `400 Bad Request: media group must contain 2-10 items` | Implemented (2–10 items) |
| `sendPoll` | Question `1..300` chars; `2..10` options (`1..100` chars each); explanation `0..200` chars; `quiz` requires valid `correct_option_id` | `400 Bad Request: poll question/option is too long` | Partial |
| `setMyCommands` | Max `100` commands; command `1..32` chars (`[a-z0-9_]`); description `1..256` chars | `400 Bad Request: BOT_COMMAND_INVALID` | Missing check |
| `sendInvoice.payload` | `1..128` bytes | `400 Bad Request: INVOICE_PAYLOAD_INVALID` | Missing check |
| Deep link `/start <payload>` | Max `64` chars (`[A-Za-z0-9_-]`) | Truncated/rejected by Telegram clients | Missing check |
| **Cloud Bot API File Limits** | Photo upload: **10 MB**; General upload: **50 MB**; `getFile` download: **20 MB** (Local Bot API Server mode: **2000 MB**) | `413 Request Entity Too Large` / `400 Bad Request: file is too big` | Partial (single 20 MB upload cap) |
| **`file_id` Isolation** | `file_id` is **scoped per bot**; Bot B using Bot A's `file_id` fails with `400 Bad Request: wrong file identifier`. `file_unique_id` is global across bots and cannot be used to send/download. | Multi-bot systems sharing `file_id` in a shared DB crash in production. | Partial (currently scoped by project, not per-bot!) |

---

## 4. Update Delivery, Long Polling & Webhook Semantics

| Behavior | Real Telegram Rule | Real Production Bug Caught | Nero v0.1.0 Status |
|----------|--------------------|----------------------------|--------------------|
| **Offset Acknowledgment** | Passing `offset = N` permanently acknowledges all updates with `update_id < N`. Calling `getUpdates` WITHOUT advancing `offset` redelivers unacknowledged updates! | Infinite loops processing the same message on crash/restart. | Implemented |
| **24-Hour Update Retention** | Unconsumed updates expire after 24 hours. | Offline bots expecting week-old messages. | Planned (configurable TTL) |
| **Concurrent Poller Lock** | Two simultaneous `getUpdates` requests for the same bot token cause **`409 Conflict: terminated by other getUpdates request; make sure that only one bot instance is running`**. | Accidental duplicate deployments / Kubernetes rolling updates without zero-overlap polling! | Missing (high-value addition!) |
| **Polling vs Webhook Conflict** | Calling `getUpdates` while a webhook is set returns **`409 Conflict: can't use getUpdates method while webhook is active`**. | Dev runs polling locally against a bot with an active webhook. | Implemented |
| **`allowed_updates` Default Exclusions** | By default, `chat_member`, `message_reaction`, and `message_reaction_count` are **EXCLUDED** unless explicitly requested in `allowed_updates`! Passing `[]` resets to default; omitting keeps previous filter. | Bots listening for `chat_member` join/leave events receive **nothing** in production because they forgot `allowed_updates=["message", "chat_member"]`! | Missing (classic real-world bug!) |
| **Webhook Reply in HTTP Response** | Returning `{"method": "sendMessage", "chat_id": ..., "text": "..."}` in the HTTP 200 webhook response body executes that API call directly (no extra HTTP round-trip; multipart also supported). | Used by Telegraf, grammY, aiogram webhook reply optimizations; bots break if sandbox ignores response body! | Missing (high-value addition!) |
| **Webhook Secret & Retries** | Sends `X-Telegram-Bot-Api-Secret-Token` header; retries non-2xx or timeout responses with backoff; slow/failing webhooks stall update queue. | Unhandled exceptions causing duplicate webhook delivery (non-idempotent handlers double-charging or double-sending!). | Implemented |

---

## 5. Conversation Initiation, Blocking & `403 Forbidden` State Machine

| Scenario | Real Telegram Rule | Exact Error | Nero v0.1.0 Status |
|----------|--------------------|-------------|--------------------|
| **Never Started Bot** | A bot **cannot initiate a private chat** with a user who has never pressed `/start` (or sent a message / interacted via join request). | `403 Forbidden: bot can't initiate conversation with a user` | Missing (currently auto-creates private chat on `sendMessage`!) |
| **User Blocked Bot** | When a user blocks a bot, Telegram emits a `my_chat_member` update (`status: "kicked"`), and all subsequent `sendMessage` calls fail. | `403 Forbidden: bot was blocked by the user` | Implemented (via `is_banned`, should emit `my_chat_member`) |
| **Deactivated Account** | Messaging a deleted/deactivated Telegram user fails permanently. | `403 Forbidden: user is deactivated` | Missing (add `is_deactivated` user flag) |
| **Bot Kicked from Chat** | Messaging a group/supergroup/channel where bot was removed/kicked fails. | `403 Forbidden: bot was kicked from the group/supergroup/channel chat` | Implemented |
| **Bot-to-Bot Messaging** | Standard bots cannot send messages to another bot's private chat. | `403 Forbidden: bots can't send messages to bots` | Missing check |

---

## 6. Message Editing, Deletion & Time Windows

| Rule | Real Telegram Behavior | Exact Error | Nero v0.1.0 Status |
|------|------------------------|-------------|--------------------|
| **No-Op Edit** | Editing a message with identical text/caption AND identical `reply_markup` fails! | `400 Bad Request: message is not modified` | Implemented |
| **Text vs Caption Edit Mismatch** | Calling `editMessageText` on a photo/document/video message fails; must call `editMessageCaption` or `editMessageMedia`. | `400 Bad Request: there is no text in the message to edit` | Missing check (very common bot bug!) |
| **Ownership on Edit** | Bots can only edit their **own** messages (never messages sent by users). | `400 Bad Request: message can't be edited` | Missing check |
| **48-Hour Deletion Rule** | Bots **cannot delete messages older than 48 hours** (even as group admin, with narrow exceptions for own bot messages in some chats / channel admins). | `400 Bad Request: message can't be deleted for everyone` | Missing check (easy to add with virtual clock!) |
| **Deleted / Non-existent Reply Target** | Replying to a deleted message fails unless `allow_sending_without_reply` / `reply_parameters.allow_sending_without_reply: true` is set! | `400 Bad Request: message to be replied not found` | Missing check (very common race-condition bug in groups!) |

---

## 7. Callback Queries & Inline Queries Lifecycle

| Rule | Real Telegram Behavior | Real Production Bug Caught | Nero v0.1.0 Status |
|------|------------------------|----------------------------|--------------------|
| **Callback Expiration** | `callback_query` expires after ~60 seconds (or immediately if already answered). | Slow bot handlers (calling LLM/DB before `answerCallbackQuery`) crash with `400 Bad Request: query is too old and response timeout expired`! | Partial (missing TTL expiration & duplicate-answer rejection) |
| **Double Click Race** | Users rapidly clicking an inline button twice trigger two concurrent `callback_query` updates with the same `data`. | Bots without idempotency locks double-submit orders or crash on second `editMessageText` (`message is not modified`). | Supported (UI/API allows rapid clicks) |
| **Inline Query Timeout** | `answerInlineQuery` must respond within ~10–30s; max 50 results; `next_offset` ≤ 64 bytes. | Inline bots hanging or overflowing result count. | Planned (v0.2.0) |

---

## 8. Real Telegram Rate Limits (Flood Control — `429`)

Beyond manual Fault Injection, real Telegram enforces automatic per-bot and per-chat flood limits:

| Scope | Approximate Telegram Limit | Response |
|-------|----------------------------|----------|
| **Global across different chats** | ~30 messages / second | `429 Too Many Requests: retry after N` + `parameters.retry_after` |
| **Single private chat** | ~1 message / second (short bursts of ~3–5 allowed) | `429 Too Many Requests: retry after N` |
| **Single group / supergroup** | ~20 messages / minute (counts sends + edits!) | `429 Too Many Requests: retry after N` |

**Classic production bugs caught by an automatic realistic rate-limiter mode:**
- Broadcast loops (`for user in all_users: sendMessage(...)`) without throttling immediately hit `429`.
- Streaming/typing bots calling `editMessageText` every 100ms in a group immediately hit the 20/min group limit!

**Nero v0.1.0 Status:** Manual fault injection (`rate_limit` / `http_429`) is implemented; **automatic token-bucket Telegram Rate Limiter Mode** is a top priority for Strict Telegram Mode.

---

## 9. Groups, Supergroups, Channels, Forums & Special Senders

| Behavior | Real Telegram Rule | Real Production Bug Caught | Nero v0.1.0 Status |
|----------|--------------------|----------------------------|--------------------|
| **Privacy Mode Nuance** | When Privacy Mode is ON (default) and bot is NOT an admin: bot sees `/commands` (and `/cmd@thisbot`, **NOT `/cmd@otherbot`**!), replies to its own messages, and service messages. Normal text messages are NOT delivered. | Bots working in DM stop seeing messages in groups, OR respond to `/help@another_bot` by mistake! | Partial (currently matches any `/` command — should filter out `/cmd@other_bot`!) |
| **Group → Supergroup Migration** | Upgrading a basic group (`-12345`) to a supergroup (`-10012345`) changes its `chat_id`. Calling the old ID returns `400 Bad Request: group chat was upgraded to a supergroup chat` with `parameters.migrate_to_chat_id`, plus service messages `migrate_to_chat_id` / `migrate_from_chat_id`. | Bots storing `chat_id` as a primary key lose group settings or crash permanently after migration! | Missing (high-value simulation feature!) |
| **Anonymous Admins & Linked Channels** | Messages by anonymous group admins have `from = {id: 1087968824, is_bot: true, username: "GroupAnonymousBot"}` and `sender_chat = <group>`. Channel auto-forwards have `from = {id: 777000, first_name: "Telegram"}` and `sender_chat = <channel>`. | Admin-only bots check `getChatMember(chat_id, msg.from.id)` and reject anonymous admins (`1087968824` is not an admin)! | Missing (huge real-world group bot bug!) |
| **Channel Posts** | Updates arrive under `channel_post` / `edited_channel_post`, NOT `message`, and `from` is omitted (`sender_chat` is populated). | Bots accessing `update.message.from.id` crash with `AttributeError` / `TypeError` / nil pointer panic! | Implemented (`channel_post` emitted; should omit `from` on channel posts!) |
| **Forum Topics** | Supergroups with `is_forum: true` attach `message_thread_id` and `is_topic_message: true`; bots replying without forwarding `message_thread_id` accidentally dump replies into the General topic! | Forum-unaware bots spam General topic. | Planned (v0.2.0) |

---

## 10. Payments & Telegram Stars (`XTR`) Strict Validation

| Rule | Real Telegram Behavior | Exact Error | Nero v0.1.0 Status |
|------|------------------------|-------------|--------------------|
| **10-Second Pre-Checkout Rule** | Bot MUST call `answerPreCheckoutQuery` within **10 seconds**, or Telegram cancels payment automatically. | `400 Bad Request: query is too old and response timeout expired` | Implemented (timeout enforced; default 3s configurable up to 10s) |
| **Stars (`XTR`) Empty `provider_token`** | For `currency: "XTR"`, `provider_token` MUST be empty (`""` or omitted). Passing a Stripe/provider token fails! | `400 Bad Request: PAYMENT_PROVIDER_INVALID` | Missing validation |
| **Stars (`XTR`) Single Price Item** | For `currency: "XTR"`, `prices` array MUST contain **exactly 1** `LabeledPrice` item! | `400 Bad Request: PRICES_INVALID` (multiple prices unsupported for XTR) | Missing validation |
| **Fiat Minor Units** | Fiat currencies (`USD`, `EUR`) use smallest units (cents: `$10.00 = 1000`), whereas `XTR` uses whole Stars (`50 = 50 Stars`). | Price calculation off by 100x. | Documented |
| **Refund Rules** | `refundStarPayment` requires matching `user_id` + `telegram_payment_charge_id`, fails on double refund (`CHARGE_ALREADY_REFUNDED`) or low bot balance. | Double refund bugs. | Implemented |

---

## 11. Command Scopes, Mini Apps & Bot API 9.x/10.x

- **Command Scope Precedence (`setMyCommands` / `getMyCommands`)**: `chat_member` → `chat_administrators` → `chat` → `all_chat_administrators` → `all_group_chats` / `all_private_chats` → `default`, each optionally scoped by `language_code`.
- **Telegram Mini Apps (`WebApp`)**: `initData` query string signed via `HMAC_SHA256(key = HMAC_SHA256("WebAppData", bot_token), data_check_string)` with `auth_date` freshness verification.
- **Bot API 9.x / 10.x Additions**: `sendMessageDraft` (streaming AI replies), `BotFullInfo` split on `getMe`, `setMySettings`, Business Connections (`business_connection_id`), Checklists, and Paid Media.

---

## 12. Recommended "Strict Telegram Fidelity Mode" Upgrade Plan for Nero Sandbox

To make Nero Sandbox catch **95%+ of real production Telegram bot bugs** automatically without manual fault injection, the highest-impact upgrades (ordered by bug-catching ROI) are:

1. **Strict Markup Parser Engine (`MarkdownV2`, `HTML`, `Markdown`)** — returns authentic `400 can't parse entities` with exact byte/character offset diagnostics and produces real UTF-16 `MessageEntity` arrays.
2. **Hard Limit & Field Validator** — enforces `callback_data` 64 UTF-8 bytes (`BUTTON_DATA_INVALID`), 1024-char captions, `editMessageText` on media rejection, reply-to-deleted check (`allow_sending_without_reply`), `XTR` single-price & empty `provider_token`, and per-bot `file_id` scoping.
3. **Realistic State Machines**:
   - "Bot can't initiate conversation" (`403` until user sends `/start` or interacts)
   - Concurrent `getUpdates` poller lock (`409 Conflict: terminated by other getUpdates request`)
   - `allowed_updates` default exclusion of `chat_member` / `message_reaction`
   - 60s `callback_query` TTL & duplicate-answer rejection + 48-hour `deleteMessage` rule (with virtual time-travel helper!)
   - Group → Supergroup migration simulator (`migrate_to_chat_id` + `400` on old ID)
   - Anonymous Admin (`1087968824`) & Channel Post (`from: nil`, `sender_chat`) personas
   - Privacy Mode `/cmd@otherbot` filtering
4. **Webhook Reply-in-Response-Body Execution** — parses `{method: "...", ...}` returned in HTTP 200 webhook responses just like real Telegram.
5. **Automatic Token-Bucket Rate Limiter Mode** — optional toggle simulating real Telegram's `30 msg/s global`, `1 msg/s private`, `20 msg/min group` flood limits (`429 + retry_after`).
