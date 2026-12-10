"""Connect pyTelegramBotAPI (telebot) v4.x to local Nero Sandbox."""
import os
import telebot
from telebot import apihelper

BASE_URL = os.environ.get("NERO_BASE_URL", "http://127.0.0.1:8787").rstrip("/")
BOT_TOKEN = os.environ["NERO_BOT_TOKEN"]

apihelper.API_URL = f"{BASE_URL}/bot{{0}}/{{1}}"
apihelper.FILE_URL = f"{BASE_URL}/file/bot{{0}}/{{1}}"

bot = telebot.TeleBot(BOT_TOKEN)


@bot.message_handler(commands=["start"])
def handle_start(message):
    bot.reply_to(message, "Hello from pyTelegramBotAPI on Nero Sandbox!")


if __name__ == "__main__":
    bot.infinity_polling()
