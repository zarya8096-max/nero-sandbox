package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// Interactive Go example bot supporting both Long Polling and Webhook modes against Nero Sandbox.
// Usage:
//   NERO_BASE_URL=http://127.0.0.1:8787 NERO_BOT_TOKEN=<TOKEN> go run .
//   WEBHOOK_ADDR=127.0.0.1:9090 NERO_BOT_TOKEN=<TOKEN> go run .

type apiResp struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
}

type update struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		MessageID int64 `json:"message_id"`
		Chat      struct {
			ID int64 `json:"id"`
		} `json:"chat"`
		Text string `json:"text"`
	} `json:"message"`
	CallbackQuery *struct {
		ID      string `json:"id"`
		Data    string `json:"data"`
		Message *struct {
			MessageID int64 `json:"message_id"`
			Chat      struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
}

var apiBase string

func callAPI(method string, payload any) (*apiResp, error) {
	b, _ := json.Marshal(payload)
	resp, err := http.Post(apiBase+"/"+method, "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out apiResp
	_ = json.Unmarshal(raw, &out)
	return &out, nil
}

func handleUpdate(u update) {
	if u.CallbackQuery != nil {
		_, _ = callAPI("answerCallbackQuery", map[string]any{
			"callback_query_id": u.CallbackQuery.ID,
			"text":              "Clicked: " + u.CallbackQuery.Data,
		})
		if u.CallbackQuery.Message != nil && u.CallbackQuery.Data == "edit_me" {
			_, _ = callAPI("editMessageText", map[string]any{
				"chat_id":    u.CallbackQuery.Message.Chat.ID,
				"message_id": u.CallbackQuery.Message.MessageID,
				"text":       "Message updated interactively!",
			})
		}
		return
	}

	if u.Message == nil {
		return
	}
	chatID := u.Message.Chat.ID
	txt := strings.TrimSpace(u.Message.Text)
	switch {
	case strings.HasPrefix(txt, "/start"):
		_, _ = callAPI("sendChatAction", map[string]any{"chat_id": chatID, "action": "typing"})
		_, _ = callAPI("sendMessage", map[string]any{
			"chat_id": chatID,
			"text":    "Interactive Go Bot ready. Try clicking the button below:",
			"reply_markup": map[string]any{
				"inline_keyboard": [][]map[string]any{
					{{"text": "Edit This Message", "callback_data": "edit_me"}},
				},
			},
		})
	case strings.HasPrefix(txt, "/ping"):
		_, _ = callAPI("sendMessage", map[string]any{"chat_id": chatID, "text": "pong"})
	}
}

func main() {
	base := strings.TrimRight(os.Getenv("NERO_BASE_URL"), "/")
	if base == "" {
		base = "http://127.0.0.1:8787"
	}
	token := os.Getenv("NERO_BOT_TOKEN")
	if token == "" {
		log.Fatal("NERO_BOT_TOKEN is required")
	}
	apiBase = fmt.Sprintf("%s/bot%s", base, token)

	me, err := callAPI("getMe", map[string]any{})
	if err != nil || !me.OK {
		log.Fatalf("getMe failed: %v %+v", err, me)
	}
	log.Printf("Interactive Go Bot connected via %s", base)

	if whAddr := os.Getenv("WEBHOOK_ADDR"); whAddr != "" {
		secret := "nero-local-secret"
		whURL := fmt.Sprintf("http://%s/webhook", whAddr)
		res, err := callAPI("setWebhook", map[string]any{"url": whURL, "secret_token": secret})
		if err != nil || !res.OK {
			log.Fatalf("setWebhook failed: %v %+v", err, res)
		}
		http.HandleFunc("/webhook", func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Telegram-Bot-Api-Secret-Token") != secret {
				http.Error(w, "invalid secret", http.StatusUnauthorized)
				return
			}
			var u update
			if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			handleUpdate(u)
			w.WriteHeader(http.StatusOK)
		})
		log.Printf("Listening for webhooks on %s", whURL)
		log.Fatal(http.ListenAndServe(whAddr, nil))
	}

	var offset int64
	for {
		res, err := callAPI("getUpdates", map[string]any{"offset": offset, "timeout": 10})
		if err != nil || !res.OK {
			time.Sleep(500 * time.Millisecond)
			continue
		}
		var list []update
		if json.Unmarshal(res.Result, &list) == nil {
			for _, u := range list {
				if u.UpdateID >= offset {
					offset = u.UpdateID + 1
				}
				handleUpdate(u)
			}
		}
	}
}
