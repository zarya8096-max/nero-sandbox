# Bot Library Compatibility Guide

Nero Sandbox speaks the exact Telegram Bot API HTTP contract at `http://127.0.0.1:8787/bot<TOKEN>/<method>` (including `/bot<TOKEN>/test/<method>` test-DC paths, JSON with 64-bit integer precision, `application/x-www-form-urlencoded`, `multipart/form-data` with `attach://`, and `/file/bot<TOKEN>/<file_path>` downloads).

Because Nero Sandbox emulates the HTTP API natively, **any programming language and any Telegram Bot SDK** that allows configuring a custom API base URL works without rewriting your bot logic.

> **Instant Code Generator:** Run `nero bot snippet --lang rust-teloxide` (or call MCP tool `bot_get_sdk_snippet`) to print copy-pasteable connection code pre-filled with your local bot token!

## Compatibility Table

| Language | Library | Example File | Connection Setting | Status & Notes |
|----------|---------|--------------|--------------------|----------------|
| **Rust** | `teloxide` v0.13+ | [examples/bots/rust-teloxide-bot/](../examples/bots/rust-teloxide-bot/src/main.rs) | `Bot::new(token).set_api_url(Url::parse(BASE_URL)?)` | Full Cargo project (Long Polling, Inline Keyboards, Stars Payments, Bot API 10.4 Rich Messages) |
| **Rust** | `frankenstein` v0.37+ | [examples/libraries/rust-frankenstein.rs](../examples/libraries/rust-frankenstein.rs) | `Bot::new_url(&format!("{BASE_URL}/bot{token}"))` | Uses standard JSON & multipart Bot API |
| **Python** | Stdlib (`urllib`) | [examples/bots/python-shop-bot/bot.py](../examples/bots/python-shop-bot/bot.py) | `BASE_URL/bot<TOKEN>/<method>` | **Tested end-to-end in CI/local suite** (Long Polling + Inline Buttons + Stars Payments) |
| **Python** | `aiogram` v3.x | [examples/libraries/python-aiogram.py](../examples/libraries/python-aiogram.py) | `TelegramAPIServer.from_base(BASE_URL, is_local=True)` | Standard local API server path; uses JSON & multipart |
| **Python** | `python-telegram-bot` v21.x | [examples/libraries/python-ptb.py](../examples/libraries/python-ptb.py) | `.base_url(f"{BASE_URL}/bot").base_file_url(f"{BASE_URL}/file/bot").local_mode(True)` | Standard local Bot API path |
| **Python** | `pyTelegramBotAPI` v4.x | [examples/libraries/python-pytelegrambotapi.py](../examples/libraries/python-pytelegrambotapi.py) | `apihelper.API_URL = f"{BASE_URL}/bot{{0}}/{{1}}"` | Uses form/multipart/JSON |
| **JS / TS** | `Telegraf` v4.x | [examples/libraries/js-telegraf.mjs](../examples/libraries/js-telegraf.mjs) | `{ telegram: { apiRoot: BASE_URL } }` | Standard Bot API JSON |
| **JS / TS** | `grammY` v1.x | [examples/libraries/js-grammy.ts](../examples/libraries/js-grammy.ts) | `{ client: { apiRoot: BASE_URL } }` | Standard Bot API JSON & multipart |
| **JS / TS** | `node-telegram-bot-api` | [examples/libraries/js-node-telegram-bot-api.mjs](../examples/libraries/js-node-telegram-bot-api.mjs) | `{ baseApiUrl: BASE_URL }` | Standard Bot API form/multipart |
| **Go** | Stdlib (`net/http`) | [examples/bots/go-interactive-bot/main.go](../examples/bots/go-interactive-bot/main.go) | `BASE_URL/bot<TOKEN>/<method>` | **Compiled & tested** (Long Polling + Webhook modes) |
| **Go** | `go-telegram-bot-api/v5` | [examples/libraries/go-telegram-bot-api.go](../examples/libraries/go-telegram-bot-api.go) | `NewBotAPIWithAPIEndpoint(token, BASE_URL+"/bot%s/%s")` | Standard URL-encoded / multipart |
| **Go** | `gopkg.in/telebot.v4` | [examples/libraries/go-telebot.go](../examples/libraries/go-telebot.go) | `tele.Settings{URL: BASE_URL, Token: token}` | Standard Bot API JSON |
| **C# / .NET** | `Telegram.Bot` v22+ | [examples/libraries/csharp-telegram-bot.cs](../examples/libraries/csharp-telegram-bot.cs) | `new TelegramBotClientOptions(token, baseUrl: BASE_URL)` | Standard Bot API JSON & multipart |
| **Java** | `TelegramBots` v7+ | [examples/libraries/java-telegrambots.java](../examples/libraries/java-telegrambots.java) | `new TelegramUrl("http", "127.0.0.1", 8787, false)` | Standard Bot API JSON & multipart |
| **Kotlin** | `ktgbotapi` | `nero bot snippet --lang kotlin-ktgbotapi` | `TelegramAPIUrlsKeeper(token, hostUrl = BASE_URL)` | Standard Bot API JSON |
| **Ruby** | `telegram-bot-ruby` | `nero bot snippet --lang ruby-telegram` | `Telegram::Bot::Client.run(token, url: BASE_URL)` | Standard Bot API form/JSON |
| **PHP** | `telegram-bot-sdk` / cURL | [examples/libraries/php-telegram-bot.php](../examples/libraries/php-telegram-bot.php) | `new Api($token, false, null, $baseUrl . '/bot')` | Standard Bot API HTTP |
| **Shell** | `curl` | [examples/libraries/curl-examples.sh](../examples/libraries/curl-examples.sh) | `curl http://127.0.0.1:8787/bot<TOKEN>/getMe` | **Tested directly** |

> **Honesty Note:** Live end-to-end execution in our CI runs the Python Shop Bot, Go Interactive Bot, and direct HTTP contract suites covering JSON (including 64-bit IDs), `application/x-www-form-urlencoded`, `multipart/form-data` (`attach://`), and `/bot<TOKEN>/test/<method>` URL shapes. Third-party framework snippets (`teloxide`, `frankenstein`, `aiogram`, `python-telegram-bot`, `pyTelegramBotAPI`, `Telegraf`, `grammY`, `node-telegram-bot-api`, `go-telegram-bot-api`, `Telebot`, `Telegram.Bot`, `TelegramBots`, `ktgbotapi`, `telegram-bot-ruby`, PHP SDK) follow each library's documented custom Bot API Server configuration.
