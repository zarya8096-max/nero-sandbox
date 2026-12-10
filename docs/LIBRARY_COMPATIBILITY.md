# Bot Library Compatibility Guide

Nero Sandbox speaks the standard Telegram Bot API HTTP contract at `http://127.0.0.1:8787/bot<TOKEN>/<method>`. You do **not** need to rewrite your bot to test it locally — just point the library's API base URL to Nero Sandbox.

## Compatibility Table

| Language | Library | Example File | Connection Setting | Status & Notes |
|----------|---------|--------------|--------------------|----------------|
| Python | Stdlib (`urllib`) | [examples/bots/python-shop-bot/bot.py](../examples/bots/python-shop-bot/bot.py) | `BASE_URL/bot<TOKEN>/<method>` | **Tested end-to-end in CI/local suite** (Long Polling + Inline Buttons + Stars Payments) |
| Python | `aiogram` v3.x | [examples/libraries/python-aiogram.py](../examples/libraries/python-aiogram.py) | `TelegramAPIServer.from_base(BASE_URL, is_local=True)` | Standard local API server path; uses JSON & multipart |
| Python | `python-telegram-bot` v21.x | [examples/libraries/python-ptb.py](../examples/libraries/python-ptb.py) | `.base_url(f"{BASE_URL}/bot").base_file_url(f"{BASE_URL}/file/bot").local_mode(True)` | Standard local Bot API path |
| Python | `pyTelegramBotAPI` v4.x | [examples/libraries/python-pytelegrambotapi.py](../examples/libraries/python-pytelegrambotapi.py) | `apihelper.API_URL = f"{BASE_URL}/bot{{0}}/{{1}}"` | Uses form/multipart/JSON |
| JS / TS | `Telegraf` v4.x | [examples/libraries/js-telegraf.mjs](../examples/libraries/js-telegraf.mjs) | `{ telegram: { apiRoot: BASE_URL } }` | Standard Bot API JSON |
| JS / TS | `grammY` v1.x | [examples/libraries/js-grammy.ts](../examples/libraries/js-grammy.ts) | `{ client: { apiRoot: BASE_URL } }` | Standard Bot API JSON & multipart |
| JS / TS | `node-telegram-bot-api` | [examples/libraries/js-node-telegram-bot-api.mjs](../examples/libraries/js-node-telegram-bot-api.mjs) | `{ baseApiUrl: BASE_URL }` | Standard Bot API form/multipart |
| Go | Stdlib (`net/http`) | [examples/bots/go-interactive-bot/main.go](../examples/bots/go-interactive-bot/main.go) | `BASE_URL/bot<TOKEN>/<method>` | **Compiled & tested** (Long Polling + Webhook modes) |
| Go | `go-telegram-bot-api/v5` | [examples/libraries/go-telegram-bot-api.go](../examples/libraries/go-telegram-bot-api.go) | `NewBotAPIWithAPIEndpoint(token, BASE_URL+"/bot%s/%s")` | Standard URL-encoded / multipart |
| Go | `gopkg.in/telebot.v4` | [examples/libraries/go-telebot.go](../examples/libraries/go-telebot.go) | `tele.Settings{URL: BASE_URL, Token: token}` | Standard Bot API JSON |
| PHP | `telegram-bot-sdk` / cURL | [examples/libraries/php-telegram-bot.php](../examples/libraries/php-telegram-bot.php) | `new Api($token, false, null, $baseUrl . '/bot')` | Standard Bot API HTTP |
| Shell | `curl` | [examples/libraries/curl-examples.sh](../examples/libraries/curl-examples.sh) | `curl http://127.0.0.1:8787/bot<TOKEN>/getMe` | **Tested directly** |

> **Honesty Note:** Third-party framework snippets (`aiogram`, `python-telegram-bot`, `pyTelegramBotAPI`, `Telegraf`, `grammY`, `node-telegram-bot-api`, `go-telegram-bot-api`, `Telebot`, PHP SDK) follow each library's documented local Bot API Server configuration, while our automated test suite verifies the exact HTTP JSON, `application/x-www-form-urlencoded`, and `multipart/form-data` contracts used by all of them alongside live runs of the Python Shop Bot and Go Interactive Bot.
