// Connect grammY v1.x to local Nero Sandbox
import { Bot } from 'grammy';

const baseUrl = process.env.NERO_BASE_URL || 'http://127.0.0.1:8787';
const token = process.env.NERO_BOT_TOKEN;
if (!token) throw new Error('Set NERO_BOT_TOKEN');

const bot = new Bot(token, {
  client: {
    apiRoot: baseUrl
  }
});

bot.command('start', (ctx) => ctx.reply('Hello from grammY on Nero Sandbox!'));
bot.start();
