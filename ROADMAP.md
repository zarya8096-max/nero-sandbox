# Nero Sandbox Roadmap

## v0.1.0 + Bot API 10.5 Parity (Current)
- Local Telegram Bot API emulator (**111 methods + 2 legacy aliases** up through Bot API 10.5: Rich Messages, HTML Widgets, Ephemeral Messages, `BotFullInfo` & `setMySettings`, Guest Mode, Checklists, Paid Media, Virtual Star Gifts, Business Connections, Communities, Forum Topics, Inline Queries, Prepared Inline Messages, Invite Links & Join Requests)
- Strict Telegram Fidelity Engine (HTML/MarkdownV2/Markdown UTF-16 parsers, hard Telegram limits, 48h delete window, 60s callback TTL, concurrent poller lock, Group→Supergroup migration, Token-Bucket Flood Control)
- Long polling & SSRF-protected local webhooks (with reply-in-HTTP-200-body execution)
- Embedded React + TypeScript Web UI with real-time WebSocket streaming (Rich Message blocks, interactive Checklists, Paid Media unlock cards, sandboxed HTML Widgets, Ephemeral badges)
- Virtual user personas, groups/supergroups/channels, real permission & privacy mode enforcement
- Virtual Telegram Stars & invoice payment simulator
- Seeded Fault Injection Engine
- API Inspector with automatic token redaction
- Headless YAML/JSON automated testing framework (JSON & JUnit XML reports)
- Official MCP Go SDK stdio server (50+ tools) with shared-instance coordination
- Multi-platform standalone binaries, Docker, and checksum-verified npm launcher

## v0.2.0 (Planned)
- Virtualized message viewport (`react-window` / windowing) for 50,000+ messages in a single chat
- Live integration test runner in CI for third-party Python/JS/Go bot SDKs
- Interactive Mini App (`WebApp`) local iframe simulator using the built-in HMAC-SHA256 `initData` signer

## v0.3.0 (Planned)
- Sticker set authoring (`createNewStickerSet`, `addStickerToSet`, `uploadStickerFile`)
- Record-and-replay session exporter (export manual Web UI chat sessions directly into YAML scenarios)
- Streamable HTTP MCP transport option alongside `stdio`
