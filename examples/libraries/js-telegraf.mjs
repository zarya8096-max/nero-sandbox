// Connect Telegraf v4.x to local Nero Sandbox
import { Telegraf } from 'telegraf';

const baseUrl = process.env.NERO_BASE_URL || 'http://127.0.0.1:8787';
const token = process.env.NERO_BOT_TOKEN;
if (!token) throw new Error('Set NERO_BOT_TOKEN');

const bot = new Telegraf(token, {
  telegram: {
    apiRoot: baseUrl,
    apiMode: 'bot'
  }
});

bot.start((ctx) => ctx.reply('Hello from Telegraf on Nero Sandbox!'));
bot.launch();
