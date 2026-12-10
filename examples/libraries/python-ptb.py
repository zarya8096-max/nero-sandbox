"""Connect python-telegram-bot v21.x to local Nero Sandbox."""
import os
from telegram import Update
from telegram.ext import ApplicationBuilder, CommandHandler, ContextTypes

BASE_URL = os.environ.get("NERO_BASE_URL", "http://127.0.0.1:8787").rstrip("/")
BOT_TOKEN = os.environ["NERO_BOT_TOKEN"]


async def start(update: Update, context: ContextTypes.DEFAULT_TYPE) -> None:
    if update.message:
        await update.message.reply_text("Hello from python-telegram-bot on Nero Sandbox!")


def main() -> None:
    app = (
        ApplicationBuilder()
        .token(BOT_TOKEN)
        .base_url(f"{BASE_URL}/bot")
        .base_file_url(f"{BASE_URL}/file/bot")
        .local_mode(True)
        .build()
    )
    app.add_handler(CommandHandler("start", start))
    app.run_polling()


if __name__ == "__main__":
    main()
