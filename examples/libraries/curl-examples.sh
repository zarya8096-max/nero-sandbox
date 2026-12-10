#!/usr/bin/env bash
# Raw HTTP / cURL examples against Nero Sandbox
set -euo pipefail

BASE_URL="${NERO_BASE_URL:-http://127.0.0.1:8787}"
TOKEN="${NERO_BOT_TOKEN:?Set NERO_BOT_TOKEN}"
CHAT_ID="${NERO_CHAT_ID:-100001}"

echo "==> getMe"
curl -sS "${BASE_URL}/bot${TOKEN}/getMe" | python3 -m json.tool

echo "==> sendMessage with inline keyboard"
curl -sS -X POST "${BASE_URL}/bot${TOKEN}/sendMessage" \
  -H "Content-Type: application/json" \
  -d "{
    \"chat_id\": ${CHAT_ID},
    \"text\": \"Hello from curl!\",
    \"reply_markup\": {
      \"inline_keyboard\": [[{\"text\": \"Confirm\", \"callback_data\": \"confirm_ok\"}]]
    }
  }" | python3 -m json.tool

echo "==> getUpdates"
curl -sS "${BASE_URL}/bot${TOKEN}/getUpdates?limit=10" | python3 -m json.tool
