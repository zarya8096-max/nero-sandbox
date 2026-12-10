package tests

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/emulator"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

func TestStrictParseModeHTMLAndMarkdownV2(t *testing.T) {
	_, ts, bot, user := setupTestServer(t)

	// Valid HTML with emoji UTF-16 offset check
	code, res := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id":    user.ID,
		"parse_mode": "HTML",
		"text":       `🚀 <b>Launch</b> <a href="https://nero.dev">docs</a> <span class="tg-spoiler">secret</span>`,
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("valid HTML failed: %d %+v", code, res)
	}
	msg := res["result"].(map[string]any)
	if msg["text"] != "🚀 Launch docs secret" {
		t.Fatalf("unexpected parsed HTML text: %q", msg["text"])
	}
	ents := msg["entities"].([]any)
	if len(ents) != 3 {
		t.Fatalf("expected 3 entities, got %d", len(ents))
	}
	// 🚀 is 2 UTF-16 code units + 1 space = offset 3 for "Launch"
	firstEnt := ents[0].(map[string]any)
	if int(firstEnt["offset"].(float64)) != 3 || int(firstEnt["length"].(float64)) != 6 {
		t.Fatalf("UTF-16 entity offset wrong: %+v", firstEnt)
	}

	// Invalid HTML cases
	for _, badHTML := range []string{
		"Hello<br>World",
		"<div>unsupported</div>",
		"<b><i>mismatched</b></i>",
		"<b>unclosed",
	} {
		c, r := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
			"chat_id": user.ID, "parse_mode": "HTML", "text": badHTML,
		})
		if c != 400 || !strings.Contains(r["description"].(string), "can't parse entities") {
			t.Fatalf("expected 400 can't parse entities for HTML %q, got %d %+v", badHTML, c, r)
		}
	}

	// Valid MarkdownV2
	code, res = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id":    user.ID,
		"parse_mode": "MarkdownV2",
		"text":       `*Welcome* to Nero\! Price\: \$10\.50`,
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("valid MarkdownV2 failed: %d %+v", code, res)
	}

	// Invalid MarkdownV2 (unescaped ! and .)
	code, res = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id":    user.ID,
		"parse_mode": "MarkdownV2",
		"text":       "Welcome to Nero! Version 1.0",
	})
	if code != 400 || !strings.Contains(res["description"].(string), "can't parse entities") {
		t.Fatalf("expected 400 can't parse entities for unescaped MarkdownV2, got %d %+v", code, res)
	}

	// Invalid Legacy Markdown (unclosed *)
	code, res = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID, "parse_mode": "Markdown", "text": "*unclosed bold",
	})
	if code != 400 {
		t.Fatalf("expected 400 for unclosed legacy Markdown, got %d %+v", code, res)
	}
}

func TestHardTelegramLimitsAndXTRRules(t *testing.T) {
	_, ts, bot, user := setupTestServer(t)

	// 1. callback_data > 64 UTF-8 bytes (Persian text = 2 bytes/char -> 35 Persian chars = 70 bytes!)
	persianCB := strings.Repeat("س", 35) // 70 UTF-8 bytes > 64
	code, res := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID,
		"text":    "Test 64-byte callback",
		"reply_markup": map[string]any{
			"inline_keyboard": [][]map[string]any{{{"text": "Too long", "callback_data": persianCB}}},
		},
	})
	if code != 400 || !strings.Contains(res["description"].(string), "BUTTON_DATA_INVALID") {
		t.Fatalf("expected 400 BUTTON_DATA_INVALID for 70-byte callback_data, got %d %+v", code, res)
	}

	// 2. Caption > 1024 chars
	code, res = tgPost(t, ts.URL, bot.Token, "sendPhoto", map[string]any{
		"chat_id": user.ID,
		"photo":   "sample_ref",
		"caption": strings.Repeat("a", 1025),
	})
	if code != 400 || !strings.Contains(res["description"].(string), "caption is too long") {
		t.Fatalf("expected 400 caption is too long, got %d %+v", code, res)
	}

	// 3. sendMediaGroup with reply_markup rejected
	code, _ = tgPost(t, ts.URL, bot.Token, "sendMediaGroup", map[string]any{
		"chat_id":      user.ID,
		"media":        []map[string]string{{"type": "photo", "media": "a"}, {"type": "photo", "media": "b"}},
		"reply_markup": map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "X", "callback_data": "x"}}}},
	})
	if code != 400 {
		t.Fatalf("expected 400 for reply_markup on sendMediaGroup, got %d", code)
	}

	// 4. setMyCommands invalid command format
	code, res = tgPost(t, ts.URL, bot.Token, "setMyCommands", map[string]any{
		"commands": []map[string]string{{"command": "InvalidCmd!", "description": "Bad"}},
	})
	if code != 400 || !strings.Contains(res["description"].(string), "BOT_COMMAND_INVALID") {
		t.Fatalf("expected 400 BOT_COMMAND_INVALID, got %d %+v", code, res)
	}

	// 5. XTR Stars strict rules: non-empty provider_token rejected, multiple prices rejected
	code, res = tgPost(t, ts.URL, bot.Token, "sendInvoice", map[string]any{
		"chat_id":        user.ID,
		"title":          "Stars",
		"description":    "Test",
		"payload":        "p1",
		"provider_token": "stripe_live_123",
		"currency":       "XTR",
		"prices":         []map[string]any{{"label": "Stars", "amount": 10}},
	})
	if code != 400 || !strings.Contains(res["description"].(string), "PAYMENT_PROVIDER_INVALID") {
		t.Fatalf("expected 400 PAYMENT_PROVIDER_INVALID for XTR with provider_token, got %d %+v", code, res)
	}

	code, res = tgPost(t, ts.URL, bot.Token, "sendInvoice", map[string]any{
		"chat_id":     user.ID,
		"title":       "Stars",
		"description": "Test",
		"payload":     "p2",
		"currency":    "XTR",
		"prices":      []map[string]any{{"label": "A", "amount": 5}, {"label": "B", "amount": 5}},
	})
	if code != 400 || !strings.Contains(res["description"].(string), "PRICES_INVALID") {
		t.Fatalf("expected 400 PRICES_INVALID for XTR with 2 prices, got %d %+v", code, res)
	}
}

func TestStrictStateMachinesInitiate48hDeleteCallbackTTLEditAndPerBotFileID(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// Enable initiate rule
	fid := svc.Fidelity()
	fid.EnforceInitiateRule = true
	svc.SetFidelity(fid)

	// 1. Bot CANNOT initiate DM before user starts conversation
	code, res := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{"chat_id": user.ID, "text": "Cold DM"})
	if code != 403 || !strings.Contains(res["description"].(string), "can't initiate conversation") {
		t.Fatalf("expected 403 can't initiate conversation, got %d %+v", code, res)
	}

	// User sends /start -> now bot CAN send DM!
	userMsg, err := svc.SendUserMessage(ctx, emulator.SendUserMessageInput{BotID: bot.ID, UserID: user.ID, Text: "/start"})
	if err != nil {
		t.Fatalf("SendUserMessage: %v", err)
	}
	code, sendRes := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID,
		"text":    "Welcome!",
		"reply_markup": map[string]any{
			"inline_keyboard": [][]map[string]any{{{"text": "Btn", "callback_data": "ok"}}},
		},
	})
	if code != 200 {
		t.Fatalf("expected 200 after user /start, got %d %+v", code, sendRes)
	}
	botMsgID := int64(sendRes["result"].(map[string]any)["message_id"].(float64))

	// 2. Bot cannot edit user's message
	code, _ = tgPost(t, ts.URL, bot.Token, "editMessageText", map[string]any{
		"chat_id": user.ID, "message_id": userMsg.MessageID, "text": "hijack",
	})
	if code != 400 {
		t.Fatalf("expected 400 editing user's message, got %d", code)
	}

	// 3. Bot cannot call editMessageText on photo message
	_, photoRes := tgPost(t, ts.URL, bot.Token, "sendPhoto", map[string]any{"chat_id": user.ID, "photo": "p1", "caption": "cap"})
	photoMsgID := int64(photoRes["result"].(map[string]any)["message_id"].(float64))
	photoFileID := photoRes["result"].(map[string]any)["photo"].([]any)[0].(map[string]any)["file_id"].(string)
	code, res = tgPost(t, ts.URL, bot.Token, "editMessageText", map[string]any{
		"chat_id": user.ID, "message_id": photoMsgID, "text": "wrong method",
	})
	if code != 400 || !strings.Contains(res["description"].(string), "no text in the message to edit") {
		t.Fatalf("expected 400 no text in message to edit, got %d %+v", code, res)
	}

	// 4. Per-bot file_id isolation: Bot B cannot access Bot A's file_id
	botB := &storage.BotRecord{ProjectID: "default", Username: "second_bot", FirstName: "BotB"}
	_ = svc.Store.CreateBot(ctx, botB)
	code, _ = tgPost(t, ts.URL, botB.Token, "getFile", map[string]any{"file_id": photoFileID})
	if code != 400 {
		t.Fatalf("expected 400 when Bot B uses Bot A's file_id, got %d", code)
	}
	// Bot A cannot DM Bot B (403 bots can't send messages to bots)
	code, res = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{"chat_id": botB.ID, "text": "hi bot"})
	if code != 403 || !strings.Contains(res["description"].(string), "bots can't send messages to bots") {
		t.Fatalf("expected 403 bot-to-bot error, got %d %+v", code, res)
	}

	// 5. Callback query duplicate answer & expiration (>60s)
	cb, _ := svc.ClickInlineButton(ctx, emulator.ClickButtonInput{
		BotID: bot.ID, UserID: user.ID, ChatID: user.ID, MessageID: botMsgID, CallbackData: "ok",
	})
	code, _ = tgPost(t, ts.URL, bot.Token, "answerCallbackQuery", map[string]any{"callback_query_id": cb.ID, "text": "first"})
	if code != 200 {
		t.Fatalf("first answerCallbackQuery failed: %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "answerCallbackQuery", map[string]any{"callback_query_id": cb.ID, "text": "duplicate"})
	if code != 400 {
		t.Fatalf("expected 400 on duplicate answerCallbackQuery, got %d", code)
	}
	cbOld, _ := svc.ClickInlineButton(ctx, emulator.ClickButtonInput{
		BotID: bot.ID, UserID: user.ID, ChatID: user.ID, MessageID: botMsgID, CallbackData: "ok",
	})
	_ = svc.Store.AgeCallbackQuery(ctx, cbOld.ID, time.Now().UTC().Add(-70*time.Second))
	code, _ = tgPost(t, ts.URL, bot.Token, "answerCallbackQuery", map[string]any{"callback_query_id": cbOld.ID})
	if code != 400 {
		t.Fatalf("expected 400 on expired callback_query (>60s), got %d", code)
	}

	// 6. 48-hour deleteMessage rule
	_ = svc.Store.AgeMessage(ctx, user.ID, botMsgID, time.Now().UTC().Add(-49*time.Hour))
	code, res = tgPost(t, ts.URL, bot.Token, "deleteMessage", map[string]any{"chat_id": user.ID, "message_id": botMsgID})
	if code != 400 || !strings.Contains(res["description"].(string), "48 hours") {
		t.Fatalf("expected 400 48-hour delete error, got %d %+v", code, res)
	}

	// 7. Reply to missing/deleted message fails unless allow_sending_without_reply=true
	code, _ = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID, "text": "reply fail", "reply_to_message_id": 999999,
	})
	if code != 400 {
		t.Fatalf("expected 400 replying to missing message, got %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID, "text": "reply ok", "reply_to_message_id": 999999, "allow_sending_without_reply": true,
	})
	if code != 200 {
		t.Fatalf("expected 200 with allow_sending_without_reply=true, got %d", code)
	}

	// 8. Deactivated user -> 403 user is deactivated
	user.IsDeactivated = true
	_ = svc.Store.UpdateUser(ctx, user)
	code, res = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{"chat_id": user.ID, "text": "to ghost"})
	if code != 403 || !strings.Contains(res["description"].(string), "user is deactivated") {
		t.Fatalf("expected 403 user is deactivated, got %d %+v", code, res)
	}
}

func TestConcurrentPollerLockAllowedUpdatesMigrationAnonAdminWebhookReplyAndRateLimit(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// 1. Concurrent getUpdates -> 409 Conflict
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 1})
	}()
	time.Sleep(60 * time.Millisecond)
	code, res := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0})
	if code != 409 || !strings.Contains(res["description"].(string), "terminated by other getUpdates") {
		t.Fatalf("expected 409 on concurrent getUpdates, got %d %+v", code, res)
	}
	wg.Wait()

	// 2. allowed_updates excludes chat_member by default, includes when opted-in
	grp := &storage.ChatRecord{ProjectID: "default", Type: "group", Title: "Migration Group"}
	_ = svc.Store.CreateChat(ctx, grp)
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: grp.ID, UserID: user.ID, Status: "creator", CanSendMessages: true})
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: grp.ID, UserID: bot.ID, Status: "member", CanSendMessages: true})

	// Emit chat_member event
	svc.EmitChatMemberEvent(ctx, "default", grp, user, nil, &storage.ChatMemberRecord{ChatID: grp.ID, UserID: user.ID, Status: "member"})
	_, updDefault := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0})
	if len(updDefault["result"].([]any)) != 0 {
		t.Fatalf("expected chat_member excluded by default, got %+v", updDefault)
	}
	_, updOptIn := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0, "allowed_updates": []string{"message", "chat_member"}})
	if len(updOptIn["result"].([]any)) != 1 {
		t.Fatalf("expected 1 chat_member update after opt-in, got %+v", updOptIn)
	}

	// 3. Privacy Mode /cmd@otherbot ignored, anonymous admin sender_chat populated
	_, _ = svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		BotID: bot.ID, UserID: user.ID, ChatID: grp.ID, Text: "/help@other_unrelated_bot",
	})
	_, _ = svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		BotID: bot.ID, UserID: user.ID, ChatID: grp.ID, Text: "/help@" + bot.Username, AsAnonymousAdmin: true,
	})
	_, grpUpds := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0, "allowed_updates": []string{"message"}})
	msgs := grpUpds["result"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("expected only /help@thisbot (1 update), got %d", len(msgs))
	}
	mObj := msgs[0].(map[string]any)["message"].(map[string]any)
	if int64(mObj["from"].(map[string]any)["id"].(float64)) != 1087968824 || mObj["sender_chat"] == nil {
		t.Fatalf("expected anonymous admin from.id=1087968824 and sender_chat, got %+v", mObj)
	}

	// 4. Group -> Supergroup migration returns 400 with migrate_to_chat_id on old chat_id
	newSuper, err := svc.MigrateGroupToSupergroup(ctx, grp.ID)
	if err != nil || newSuper.Type != "supergroup" {
		t.Fatalf("MigrateGroupToSupergroup failed: %v", err)
	}
	code, migRes := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{"chat_id": grp.ID, "text": "to old group"})
	if code != 400 {
		t.Fatalf("expected 400 on migrated group id, got %d %+v", code, migRes)
	}
	params := migRes["parameters"].(map[string]any)
	if int64(params["migrate_to_chat_id"].(float64)) != newSuper.ID {
		t.Fatalf("expected migrate_to_chat_id=%d, got %+v", newSuper.ID, params)
	}

	// 5. Webhook Reply-in-Response-Body executes sendMessage directly
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"method":  "sendMessage",
			"chat_id": user.ID,
			"text":    "Replied directly inside webhook HTTP 200 body!",
		})
	}))
	defer whSrv.Close()
	tgPost(t, ts.URL, bot.Token, "setWebhook", map[string]any{"url": whSrv.URL + "/hook"})
	_, _ = svc.SendUserMessage(ctx, emulator.SendUserMessageInput{BotID: bot.ID, UserID: user.ID, Text: "trigger webhook reply"})

	deadline := time.Now().Add(3 * time.Second)
	foundReply := false
	for time.Now().Before(deadline) {
		list, _, _ := svc.Store.ListMessages(ctx, "default", user.ID, "Replied directly", 10, 0)
		if len(list) > 0 {
			foundReply = true
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !foundReply {
		t.Fatal("webhook reply-in-body sendMessage was not executed")
	}
	tgPost(t, ts.URL, bot.Token, "deleteWebhook", map[string]any{})

	// 6. Automatic Token-Bucket Rate Limiter (429 + retry_after)
	fid := svc.Fidelity()
	fid.EnforceRateLimits = true
	svc.SetFidelity(fid)

	hit429 := false
	for i := range 6 {
		c, r := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
			"chat_id": user.ID, "text": fmt.Sprintf("flood %d", i),
		})
		if c == 429 {
			hit429 = true
			if r["parameters"] == nil {
				t.Fatalf("expected parameters.retry_after on 429, got %+v", r)
			}
			break
		}
	}
	if !hit429 {
		t.Fatal("expected automatic rate limiter to trigger 429 after rapid private chat burst")
	}
}

func TestInlineQueryForumTopicsReactionsDraftAndWebAppHMAC(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// 1. Inline Query + answerInlineQuery
	iq, err := svc.SendInlineQuery(ctx, bot.ID, user.ID, "nero", "", "private")
	if err != nil {
		t.Fatalf("SendInlineQuery: %v", err)
	}
	code, res := tgPost(t, ts.URL, bot.Token, "answerInlineQuery", map[string]any{
		"inline_query_id": iq.ID,
		"results":         []map[string]any{{"type": "article", "id": "1", "title": "Nero", "input_message_content": map[string]string{"message_text": "hi"}}},
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("answerInlineQuery failed: %d %+v", code, res)
	}

	// 2. Forum Topics
	forum := &storage.ChatRecord{ProjectID: "default", Type: "supergroup", Title: "Forum", IsForum: true}
	_ = svc.Store.CreateChat(ctx, forum)
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: forum.ID, UserID: bot.ID, Status: "administrator", CanSendMessages: true, CanManageChat: true})
	code, topRes := tgPost(t, ts.URL, bot.Token, "createForumTopic", map[string]any{"chat_id": forum.ID, "name": "Bug Reports"})
	if code != 200 || topRes["ok"] != true {
		t.Fatalf("createForumTopic failed: %d %+v", code, topRes)
	}
	threadID := int64(topRes["result"].(map[string]any)["message_thread_id"].(float64))
	code, msgRes := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": forum.ID, "message_thread_id": threadID, "text": "Topic hello",
	})
	if code != 200 || int64(msgRes["result"].(map[string]any)["message_thread_id"].(float64)) != threadID {
		t.Fatalf("sendMessage in forum topic failed: %d %+v", code, msgRes)
	}
	msgID := int64(msgRes["result"].(map[string]any)["message_id"].(float64))
	code, _ = tgPost(t, ts.URL, bot.Token, "setMessageReaction", map[string]any{
		"chat_id": forum.ID, "message_id": msgID, "reaction": []map[string]string{{"type": "emoji", "emoji": "🔥"}},
	})
	if code != 200 {
		t.Fatalf("setMessageReaction failed: %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "closeForumTopic", map[string]any{"chat_id": forum.ID, "message_thread_id": threadID})
	if code != 200 {
		t.Fatalf("closeForumTopic failed: %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "sendMessageDraft", map[string]any{"chat_id": user.ID, "draft_id": 1, "text": "Streaming partial..."})
	if code != 200 {
		t.Fatalf("sendMessageDraft failed: %d", code)
	}

	// 3. WebApp initData HMAC-SHA256 verification (matches real Telegram Mini App auth spec)
	initData := telegram.SignWebAppInitData(bot.Token, map[string]string{
		"auth_date": "1765370000",
		"query_id":  "AAH_test",
		"user":      `{"id":100001,"first_name":"Alice"}`,
	})
	vals, err := url.ParseQuery(initData)
	if err != nil {
		t.Fatalf("parse initData: %v", err)
	}
	gotHash := vals.Get("hash")
	vals.Del("hash")
	var keys []string
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+vals.Get(k))
	}
	secMac := hmac.New(sha256.New, []byte("WebAppData"))
	secMac.Write([]byte(bot.Token))
	checkMac := hmac.New(sha256.New, secMac.Sum(nil))
	checkMac.Write([]byte(strings.Join(parts, "\n")))
	expectedHash := hex.EncodeToString(checkMac.Sum(nil))
	if gotHash != expectedHash {
		t.Fatalf("WebApp initData HMAC mismatch: got %s expected %s", gotHash, expectedHash)
	}
}
