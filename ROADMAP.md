# Nero Sandbox Roadmap

## v0.1.0 (Current Release)
- Local Telegram Bot API emulator (51+ core methods, JSON/form/multipart)
- Long polling & SSRF-protected local webhooks
- Embedded React + TypeScript Web UI with real-time WebSocket streaming
- Virtual user personas, groups/supergroups/channels, real permission & privacy mode enforcement
- Virtual Telegram Stars & invoice payment simulator
- Seeded Fault Injection Engine
- API Inspector with automatic token redaction
- Headless YAML/JSON automated testing framework (JSON & JUnit XML reports)
- Official MCP Go SDK stdio server with shared-instance coordination
- Multi-platform standalone binaries, Docker, and checksum-verified npm launcher

## v0.2.0 (Planned)
- Inline Queries (`inline_query`, `answerInlineQuery`, `chosen_inline_result`)
- Bot API 10.5 `setMySettings` and `sendMessageDraft` streaming replies
- Forum Topics (`createForumTopic`, `editForumTopic`, `closeForumTopic`)
- Message Reactions (`setMessageReaction`, `message_reaction` updates)
- Virtualized message viewport (`react-window` / windowing) for 50,000+ messages in a single chat
- Live integration test runner in CI for third-party Python/JS/Go bot SDKs

## v0.3.0 (Planned)
- Telegram Mini App (`WebApp`) local iframe simulator with `initData` HMAC signing
- Multi-bot group interaction testing (Bot API 10.x bot-to-bot flows)
- Record-and-replay session exporter (export manual Web UI chat sessions directly into YAML scenarios)
- Streamable HTTP MCP transport option alongside `stdio`
