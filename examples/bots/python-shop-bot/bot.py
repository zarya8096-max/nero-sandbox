#!/usr/bin/env python3
"""
Nero Sandbox Example: Telegram Stars Shop Bot (Zero-Dependency Python 3)

Run against local Nero Sandbox:
  NERO_BASE_URL=http://127.0.0.1:8787 NERO_BOT_TOKEN=<TOKEN> python3 bot.py
"""

import json
import os
import sys
import time
import urllib.error
import urllib.request

BASE_URL = os.environ.get("NERO_BASE_URL", "http://127.0.0.1:8787").rstrip("/")
BOT_TOKEN = os.environ.get("NERO_BOT_TOKEN", "")

if not BOT_TOKEN:
    print("Error: set NERO_BOT_TOKEN environment variable (from Nero Sandbox).", file=sys.stderr)
    sys.exit(1)

API_ROOT = f"{BASE_URL}/bot{BOT_TOKEN}"


def tg_call(method: str, payload: dict | None = None, timeout: int = 35) -> dict:
    data = json.dumps(payload or {}).encode("utf-8")
    req = urllib.request.Request(
        f"{API_ROOT}/{method}",
        data=data,
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        body = e.read().decode("utf-8", errors="replace")
        print(f"[shop-bot] API error on {method}: HTTP {e.code} {body}", file=sys.stderr)
        return {"ok": False, "error_code": e.code, "description": body}


def handle_update(upd: dict) -> None:
    if "pre_checkout_query" in upd:
        pcq = upd["pre_checkout_query"]
        tg_call("answerPreCheckoutQuery", {
            "pre_checkout_query_id": pcq["id"],
            "ok": True,
        })
        return

    if "callback_query" in upd:
        cb = upd["callback_query"]
        data = cb.get("data", "")
        chat_id = cb["message"]["chat"]["id"]
        tg_call("answerCallbackQuery", {
            "callback_query_id": cb["id"],
            "text": "Opening checkout..." if data == "buy_sub" else "Done",
        })
        if data == "buy_sub":
            tg_call("sendInvoice", {
                "chat_id": chat_id,
                "title": "Nero Pro Subscription",
                "description": "30 days of simulated Pro access via virtual Telegram Stars",
                "payload": "sub_pro_30d",
                "currency": "XTR",
                "prices": [{"label": "Pro Plan (30d)", "amount": 50}],
            })
        elif data == "check_balance":
            bal = tg_call("getMyStarBalance")
            amt = bal.get("result", {}).get("amount", 0)
            tg_call("sendMessage", {
                "chat_id": chat_id,
                "text": f"Bot virtual Star balance: {amt} XTR",
            })
        return

    msg = upd.get("message")
    if not msg:
        return
    chat_id = msg["chat"]["id"]
    text = msg.get("text", "")

    if "successful_payment" in msg:
        sp = msg["successful_payment"]
        tg_call("sendMessage", {
            "chat_id": chat_id,
            "text": f"Subscription activated! Paid {sp['total_amount']} {sp['currency']} (charge: {sp['telegram_payment_charge_id']}).",
        })
        return

    if text.startswith("/start"):
        tg_call("sendMessage", {
            "chat_id": chat_id,
            "text": "Welcome to Nero Shop! Choose an option below:",
            "reply_markup": {
                "inline_keyboard": [
                    [{"text": "Buy Subscription", "callback_data": "buy_sub"}],
                    [{"text": "Check Bot Star Balance", "callback_data": "check_balance"}],
                ]
            },
        })
    elif text.startswith("/help"):
        tg_call("sendMessage", {
            "chat_id": chat_id,
            "text": "Commands: /start, /help, /poll",
        })
    elif text.startswith("/poll"):
        tg_call("sendPoll", {
            "chat_id": chat_id,
            "question": "Preferred bot transport?",
            "options": ["Long Polling", "Webhook"],
        })
    elif text:
        tg_call("sendMessage", {
            "chat_id": chat_id,
            "text": f"Echo: {text}",
            "reply_to_message_id": msg["message_id"],
        })


def main() -> None:
    me = tg_call("getMe")
    if not me.get("ok"):
        print(f"[shop-bot] getMe failed: {me}", file=sys.stderr)
        sys.exit(1)
    print(f"[shop-bot] Connected as @{me['result']['username']} via {BASE_URL}", flush=True)

    tg_call("setMyCommands", {
        "commands": [
            {"command": "start", "description": "Open shop menu"},
            {"command": "help", "description": "Show help"},
            {"command": "poll", "description": "Create a quick poll"},
        ]
    })

    offset = 0
    while True:
        res = tg_call("getUpdates", {"offset": offset, "timeout": 10}, timeout=20)
        if not res.get("ok"):
            time.sleep(0.5)
            continue
        for upd in res.get("result", []):
            offset = max(offset, upd["update_id"] + 1)
            handle_update(upd)


if __name__ == "__main__":
    main()
