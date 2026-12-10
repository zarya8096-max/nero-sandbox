// C# / .NET (Telegram.Bot v22+) connection example for Nero Sandbox
// dotnet add package Telegram.Bot

using Telegram.Bot;

var baseUrl = Environment.GetEnvironmentVariable("NERO_BASE_URL") ?? "http://127.0.0.1:8787";
var token = Environment.GetEnvironmentVariable("NERO_BOT_TOKEN")
    ?? throw new InvalidOperationException("Set NERO_BOT_TOKEN");

var options = new TelegramBotClientOptions(token, baseUrl: baseUrl);
var bot = new TelegramBotClient(options);

var me = await bot.GetMe();
Console.WriteLine($"Connected to Nero Sandbox as @{me.Username} (id={me.Id})");
