// Connect node-telegram-bot-api v0.66+ to local Nero Sandbox
import TelegramBot from 'node-telegram-bot-api';

const baseUrl = process.env.NERO_BASE_URL || 'http://127.0.0.1:8787';
const token = process.env.NERO_BOT_TOKEN;
if (!token) throw new Error('Set NERO_BOT_TOKEN');

const bot = new TelegramBot(token, {
  polling: true,
  baseApiUrl: baseUrl
});

bot.onText(/\/start/, (msg) => {
  bot.sendMessage(msg.chat.id, 'Hello from node-telegram-bot-api on Nero Sandbox!');
});
