"""Connect aiogram v3.x to local Nero Sandbox."""
import asyncio
import os
from aiogram import Bot, Dispatcher
from aiogram.client.session.aiohttp import AiohttpSession
from aiogram.client.telegram import TelegramAPIServer
from aiogram.filters import CommandStart
from aiogram.types import Message

BASE_URL = os.environ.get("NERO_BASE_URL", "http://127.0.0.1:8787")
BOT_TOKEN = os.environ["NERO_BOT_TOKEN"]

session = AiohttpSession(api=TelegramAPIServer.from_base(BASE_URL, is_local=True))
bot = Bot(token=BOT_TOKEN, session=session)
dp = Dispatcher()


@dp.message(CommandStart())
async def on_start(message: Message) -> None:
    await message.answer("Hello from aiogram connected to Nero Sandbox!")


async def main() -> None:
    await dp.start_polling(bot)


if __name__ == "__main__":
    asyncio.run(main())
