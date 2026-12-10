//go:build ignore

// Connect go-telegram-bot-api/v5 to local Nero Sandbox
package main

import (
	"log"
	"os"
	"strings"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func main() {
	base := strings.TrimRight(os.Getenv("NERO_BASE_URL"), "/")
	if base == "" {
		base = "http://127.0.0.1:8787"
	}
	token := os.Getenv("NERO_BOT_TOKEN")

	endpoint := base + "/bot%s/%s"
	bot, err := tgbotapi.NewBotAPIWithAPIEndpoint(token, endpoint)
	if err != nil {
		log.Fatal(err)
	}

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 10
	for update := range bot.GetUpdatesChan(u) {
		if update.Message != nil && update.Message.Text == "/start" {
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, "Hello from go-telegram-bot-api on Nero Sandbox!")
			_, _ = bot.Send(msg)
		}
	}
}
