//go:build ignore

// Connect gopkg.in/telebot.v4 (Telebot) to local Nero Sandbox
package main

import (
	"log"
	"os"
	"time"

	tele "gopkg.in/telebot.v4"
)

func main() {
	base := os.Getenv("NERO_BASE_URL")
	if base == "" {
		base = "http://127.0.0.1:8787"
	}
	b, err := tele.NewBot(tele.Settings{
		URL:    base,
		Token:  os.Getenv("NERO_BOT_TOKEN"),
		Poller: &tele.LongPoller{Timeout: 10 * time.Second},
	})
	if err != nil {
		log.Fatal(err)
	}
	b.Handle("/start", func(c tele.Context) error {
		return c.Send("Hello from Telebot on Nero Sandbox!")
	})
	b.Start()
}
