# Rust (`teloxide`) Bot Example for Nero Sandbox

This example demonstrates running an idiomatic Rust Telegram bot built with [`teloxide`](https://github.com/teloxide/teloxide) locally against **Nero Sandbox** without a real BotFather token or internet access.

## Features Demonstrated
- Connecting `teloxide::Bot` to Nero Sandbox via `.set_api_url(Url::parse(&base_url)?)`
- Long Polling (`getUpdates`)
- Inline Keyboards & `answerCallbackQuery`
- Virtual Telegram Stars (`XTR`) `sendInvoice`, `PreCheckoutQuery`, and `SuccessfulPayment`
- Bot API 10.4 `sendRichMessage` with Markdown tables & checklists

## Quick Start

1. Start Nero Sandbox:
   ```bash
   nero serve
   ```
2. Copy the local bot token from `nero bot list` (or the Web UI) and run:
   ```bash
   cd examples/bots/rust-teloxide-bot
   NERO_BASE_URL=http://127.0.0.1:8787 \
   NERO_BOT_TOKEN=<LOCAL_TOKEN> \
   cargo run
   ```
3. Open `http://127.0.0.1:8787` (or use MCP / `nero test run`) and send `/start`, `/buy`, or `/rich`.
