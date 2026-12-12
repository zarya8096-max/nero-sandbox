package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/emulator"
	"github.com/zarya8096-max/nero-sandbox/internal/ratelimit"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

func TestReplicaAccuracy_ChannelsOriginsPollsAndProtectedContent(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// Create a Channel where bot is administrator with can_post_messages
	ch := &storage.ChatRecord{ProjectID: bot.ProjectID, Type: "channel", Title: "Nero News", Username: "nero_news"}
	if err := svc.Store.CreateChat(ctx, ch); err != nil {
		t.Fatalf("CreateChat channel: %v", err)
	}
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{
		ChatID: ch.ID, UserID: bot.ID, Status: "administrator",
		CanPostMessages: true, CanEditMessages: true, CanDeleteMessages: true,
	})
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{
		ChatID: ch.ID, UserID: user.ID, Status: "creator", CanPostMessages: true,
	})

	// 1. Bot sends a channel post with author_signature & protect_content=true
	code, res := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id":          ch.ID,
		"text":             "Protected channel announcement",
		"author_signature": "Editorial Desk",
		"protect_content":  true,
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("channel sendMessage failed: %d %+v", code, res)
	}
	msg := res["result"].(map[string]any)
	if _, hasFrom := msg["from"]; hasFrom {
		t.Fatalf("channel post must NOT have 'from' field: %+v", msg)
	}
	if msg["sender_chat"] == nil {
		t.Fatalf("channel post must have 'sender_chat': %+v", msg)
	}
	if msg["author_signature"] != "Editorial Desk" || msg["has_protected_content"] != true {
		t.Fatalf("expected author_signature & has_protected_content, got: %+v", msg)
	}
	protMsgID := int64(msg["message_id"].(float64))

	// Forwarding or copying a protect_content=true message MUST fail with 400
	for _, m := range []string{"forwardMessage", "copyMessage"} {
		fc, fRes := tgPost(t, ts.URL, bot.Token, m, map[string]any{
			"chat_id":      user.ID,
			"from_chat_id": ch.ID,
			"message_id":   protMsgID,
		})
		if fc != 400 || !strings.Contains(fRes["description"].(string), "can't be forwarded") {
			t.Fatalf("expected 400 can't be forwarded on %s, got %d %+v", m, fc, fRes)
		}
	}

	// 2. Bot sends a non-protected channel post -> forwardMessage emits MessageOriginChannel
	_, pubRes := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id":          ch.ID,
		"text":             "Public release notes",
		"author_signature": "Release Bot",
	})
	pubMsgID := int64(pubRes["result"].(map[string]any)["message_id"].(float64))

	code, fwdRes := tgPost(t, ts.URL, bot.Token, "forwardMessage", map[string]any{
		"chat_id":      user.ID,
		"from_chat_id": ch.ID,
		"message_id":   pubMsgID,
	})
	if code != 200 {
		t.Fatalf("forwardMessage from channel failed: %d %+v", code, fwdRes)
	}
	fwdOrigin := fwdRes["result"].(map[string]any)["forward_origin"].(map[string]any)
	if fwdOrigin["type"] != "channel" || fwdOrigin["author_signature"] != "Release Bot" {
		t.Fatalf("expected MessageOriginChannel, got: %+v", fwdOrigin)
	}

	// 3. copyMessage with HTML caption override & inline_keyboard
	code, mediaRes := tgPost(t, ts.URL, bot.Token, "sendPhoto", map[string]any{
		"chat_id": ch.ID,
		"photo":   "photo_1",
		"caption": "Old caption",
	})
	if code != 200 {
		t.Fatalf("sendPhoto failed: %d", code)
	}
	photoID := int64(mediaRes["result"].(map[string]any)["message_id"].(float64))
	code, copyRes := tgPost(t, ts.URL, bot.Token, "copyMessage", map[string]any{
		"chat_id":      user.ID,
		"from_chat_id": ch.ID,
		"message_id":   photoID,
		"caption":      "<b>Copied</b> caption",
		"parse_mode":   "HTML",
		"reply_markup": map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "Open", "callback_data": "open"}}}},
	})
	if code != 200 || copyRes["result"].(map[string]any)["message_id"] == nil {
		t.Fatalf("copyMessage failed: %d %+v", code, copyRes)
	}
	copiedMsg, err := svc.Store.GetMessage(ctx, user.ID, int64(copyRes["result"].(map[string]any)["message_id"].(float64)))
	if err != nil || copiedMsg.Caption != "Copied caption" {
		t.Fatalf("copied message caption mismatch: err=%v rec=%+v", err, copiedMsg)
	}

	// 4. Non-anonymous poll in a channel MUST fail with 400
	code, pollRes := tgPost(t, ts.URL, bot.Token, "sendPoll", map[string]any{
		"chat_id":      ch.ID,
		"question":     "Favorite language?",
		"options":      []string{"Rust", "Go"},
		"is_anonymous": false,
	})
	if code != 400 || !strings.Contains(pollRes["description"].(string), "non-anonymous") {
		t.Fatalf("expected 400 for non-anonymous channel poll, got %d %+v", code, pollRes)
	}

	// 5. User editing a channel message emits edited_channel_post update
	userPost, err := svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		ProjectID: bot.ProjectID, BotID: bot.ID, UserID: user.ID, ChatID: ch.ID, Text: "Initial channel post",
	})
	if err != nil {
		t.Fatalf("SendUserMessage channel: %v", err)
	}
	ec, _ := ctlPost(t, ts.URL, "/api/v1/messages/edit", map[string]any{
		"chat_id":    ch.ID,
		"message_id": userPost.MessageID,
		"bot_id":     bot.ID,
		"text":       "Edited channel post",
	})
	if ec != 200 {
		t.Fatalf("ctlEditUserMessage failed: %d", ec)
	}
	_, uRes := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0})
	foundEditedCh := false
	for _, u := range uRes["result"].([]any) {
		if ecp, ok := u.(map[string]any)["edited_channel_post"].(map[string]any); ok && ecp["text"] == "Edited channel post" {
			foundEditedCh = true
		}
	}
	if !foundEditedCh {
		t.Fatalf("expected edited_channel_post update after editing channel post")
	}
}

func TestReplicaAccuracy_EntitiesHTMLMarkdownV2AndInlineKeyboards(t *testing.T) {
	_, ts, bot, user := setupTestServer(t)

	// 1. Mid-sentence entity extraction: /help, /ping@my_bot, @alice_dev, #rust_lang, $BTC, email, URL
	sample := "🚀 Run /help or /ping@my_bot! Ask @alice_dev! Topic #rust_lang. Watch $BTC, mail dev@example.com, visit (https://nero.dev/docs)."
	ents := telegram.ExtractEntities(sample)
	wantTypes := map[string]bool{}
	for _, e := range ents {
		wantTypes[e.Type] = true
	}
	for _, required := range []string{"bot_command", "mention", "hashtag", "cashtag", "email", "url"} {
		if !wantTypes[required] {
			t.Fatalf("expected entity type %q in %+v", required, ents)
		}
	}

	// Verify trailing punctuation stripped from URL (ends at ".../docs", not ".../docs).")
	for _, e := range ents {
		if e.Type == "url" && e.Length != len("https://nero.dev/docs") {
			t.Fatalf("expected URL length %d (stripped ).), got %d", len("https://nero.dev/docs"), e.Length)
		}
	}

	// 2. HTML <pre><code class="language-rust">...</code></pre> collapses into single "pre" entity with language="rust"
	code, res := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id":    user.ID,
		"parse_mode": "HTML",
		"text":       `<pre><code class="language-rust">fn main() {}</code></pre> <tg-emoji emoji-id="5368324170671202286">👍</tg-emoji>`,
	})
	if code != 200 {
		t.Fatalf("HTML pre/code/tg-emoji failed: %d %+v", code, res)
	}
	htmlEnts := res["result"].(map[string]any)["entities"].([]any)
	if len(htmlEnts) != 2 {
		t.Fatalf("expected 2 entities (collapsed pre + custom_emoji), got %d: %+v", len(htmlEnts), htmlEnts)
	}
	if htmlEnts[0].(map[string]any)["type"] != "pre" || htmlEnts[0].(map[string]any)["language"] != "rust" {
		t.Fatalf("expected collapsed pre with language=rust, got: %+v", htmlEnts[0])
	}
	if htmlEnts[1].(map[string]any)["type"] != "custom_emoji" || htmlEnts[1].(map[string]any)["custom_emoji_id"] != "5368324170671202286" {
		t.Fatalf("expected custom_emoji with emoji_id, got: %+v", htmlEnts[1])
	}

	// HTML <tg-emoji> without emoji-id -> 400 can't parse entities
	code, _ = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID, "parse_mode": "HTML", "text": `<tg-emoji>🔥</tg-emoji>`,
	})
	if code != 400 {
		t.Fatalf("expected 400 for tg-emoji without emoji-id, got %d", code)
	}

	// 3. MarkdownV2 fenced pre language, custom emoji, and multi-line blockquote
	mdText := "```go\nfmt.Println(1)\n```\n![🔥](tg://emoji?id=999)\n>line one\n>line two"
	code, mdRes := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id":    user.ID,
		"parse_mode": "MarkdownV2",
		"text":       mdText,
	})
	if code != 200 {
		t.Fatalf("MarkdownV2 pre+emoji+blockquote failed: %d %+v", code, mdRes)
	}
	mdEnts := mdRes["result"].(map[string]any)["entities"].([]any)
	hasPreGo, hasCustomEmoji, hasQuote := false, false, false
	for _, raw := range mdEnts {
		em := raw.(map[string]any)
		if em["type"] == "pre" && em["language"] == "go" {
			hasPreGo = true
		}
		if em["type"] == "custom_emoji" && em["custom_emoji_id"] == "999" {
			hasCustomEmoji = true
		}
		if em["type"] == "blockquote" {
			hasQuote = true
		}
	}
	if !hasPreGo || !hasCustomEmoji || !hasQuote {
		t.Fatalf("missing MarkdownV2 entities (pre=%v emoji=%v quote=%v) in %+v", hasPreGo, hasCustomEmoji, hasQuote, mdEnts)
	}

	// 4. InlineKeyboardButton validation & switch_inline_query: ""
	for _, badMarkup := range []any{
		map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "No action"}}}},
		map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "Two actions", "url": "https://nero.dev", "callback_data": "x"}}}},
		"not-valid-json",
	} {
		c, _ := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
			"chat_id": user.ID, "text": "Bad keyboard", "reply_markup": badMarkup,
		})
		if c != 400 {
			t.Fatalf("expected 400 for invalid reply_markup %+v, got %d", badMarkup, c)
		}
	}
	// Empty string switch_inline_query is valid in Telegram!
	code, _ = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID,
		"text":    "Switch inline empty",
		"reply_markup": map[string]any{
			"inline_keyboard": [][]map[string]any{{{"text": "Share", "switch_inline_query": ""}}},
		},
	})
	if code != 200 {
		t.Fatalf("expected 200 for valid switch_inline_query=\"\", got %d", code)
	}
}

func TestReplicaAccuracy_PermissionsUnblockRateLimiterAndQueuePushdown(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// 1. Non-admin bot rejected on setChatTitle / createChatInviteLink / createForumTopic, and private chat rejects banChatMember
	code, _ := tgPost(t, ts.URL, bot.Token, "banChatMember", map[string]any{"chat_id": user.ID, "user_id": user.ID})
	if code != 400 {
		t.Fatalf("expected 400 when calling banChatMember on private chat, got %d", code)
	}

	sg := &storage.ChatRecord{ProjectID: bot.ProjectID, Type: "supergroup", Title: "Strict Group", IsForum: true}
	_ = svc.Store.CreateChat(ctx, sg)
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: sg.ID, UserID: user.ID, Status: "member", CanSendMessages: true})
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: sg.ID, UserID: bot.ID, Status: "member", CanSendMessages: true})

	for _, call := range []struct {
		method string
		body   map[string]any
	}{
		{"setChatTitle", map[string]any{"chat_id": sg.ID, "title": "Hacked"}},
		{"createChatInviteLink", map[string]any{"chat_id": sg.ID}},
		{"createForumTopic", map[string]any{"chat_id": sg.ID, "name": "Topic"}},
	} {
		c, _ := tgPost(t, ts.URL, bot.Token, call.method, call.body)
		if c == 200 {
			t.Fatalf("expected non-admin bot %s to fail", call.method)
		}
	}

	// Promote bot to admin with CanChangeInfo -> setChatPermissions({"can_send_messages": false}) blocks regular member user!
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{
		ChatID: sg.ID, UserID: bot.ID, Status: "administrator", CanChangeInfo: true, CanSendMessages: true,
	})
	code, _ = tgPost(t, ts.URL, bot.Token, "setChatPermissions", map[string]any{
		"chat_id":     sg.ID,
		"permissions": map[string]any{"can_send_messages": false},
	})
	if code != 200 {
		t.Fatalf("setChatPermissions failed: %d", code)
	}
	if _, err := svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		ProjectID: bot.ProjectID, BotID: bot.ID, UserID: user.ID, ChatID: sg.ID, Text: "Cannot talk now",
	}); err == nil {
		t.Fatal("expected regular member to be blocked when chat default can_send_messages=false")
	}

	// 2. Blocked user sending /start in private chat auto-unblocks and emits my_chat_member (kicked -> member)
	user.IsBanned = true
	_ = svc.Store.UpdateUser(ctx, user)
	if _, err := svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		ProjectID: bot.ProjectID, BotID: bot.ID, UserID: user.ID, ChatID: user.ID, Text: "/start",
	}); err != nil {
		t.Fatalf("blocked user restarting bot in DM failed: %v", err)
	}
	refreshedUser, _ := svc.Store.GetUserByID(ctx, user.ID)
	if refreshedUser.IsBanned {
		t.Fatal("expected user.IsBanned cleared when user restarts bot in private chat")
	}

	// 3. getUpdates SQL pushdown: 120 excluded chat_member updates + 1 message update -> returns message update immediately!
	for i := 0; i < 120; i++ {
		_, _ = svc.EnqueueUpdate(ctx, bot, telegram.Update{
			ChatMember: &telegram.ChatMemberUpdated{Chat: telegram.Chat{ID: sg.ID, Type: "supergroup"}},
		})
	}
	_, _ = svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		ProjectID: bot.ProjectID, BotID: bot.ID, UserID: user.ID, ChatID: user.ID, Text: "not-starved",
	})
	code, updRes := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0})
	if code != 200 {
		t.Fatalf("getUpdates failed: %d %+v", code, updRes)
	}
	foundUnstarved := false
	for _, raw := range updRes["result"].([]any) {
		if m, ok := raw.(map[string]any)["message"].(map[string]any); ok && m["text"] == "not-starved" {
			foundUnstarved = true
		}
	}
	if !foundUnstarved {
		t.Fatalf("expected non-starved message update behind 120 excluded chat_member updates: %+v", updRes)
	}

	// 4. RateLimiter: per-chat exhaustion on Chat A must NOT leak global tokens for Chat B
	rl := ratelimit.New(ratelimit.Config{
		Enabled: true, GlobalPerSec: 30, GlobalBurst: 4, PrivatePerSec: 1, PrivateBurst: 2, GroupPerMinute: 20, GroupBurst: 20,
	})
	for i := 0; i < 2; i++ {
		ok, _, _ := rl.Allow(1, 100, "private")
		if !ok {
			t.Fatalf("expected chat 100 call %d allowed", i+1)
		}
	}
	// Spam chat 100 10 more times -> all must reject on chat 100 without consuming remaining 2 global tokens
	for i := 0; i < 10; i++ {
		if ok, _, _ := rl.Allow(1, 100, "private"); ok {
			t.Fatal("expected chat 100 rejected after burst=2")
		}
	}
	// Chat 200 must still succeed using the untouched 2 global tokens!
	for i := 0; i < 2; i++ {
		if ok, _, _ := rl.Allow(1, 200, "private"); !ok {
			t.Fatalf("expected chat 200 call %d allowed (no global token leak), failed", i+1)
		}
	}

	// 5. Webhook: default allowed_updates excludes chat_member, and AcknowledgeUpdate only acknowledges delivered update_id
	var webhookHits int64
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&webhookHits, 1)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer whSrv.Close()

	_, _ = tgPost(t, ts.URL, bot.Token, "setWebhook", map[string]any{"url": whSrv.URL, "drop_pending_updates": true})
	freshBot, _ := svc.Store.GetBotByID(ctx, bot.ID)
	_, _ = svc.EnqueueUpdate(ctx, freshBot, telegram.Update{
		ChatMember: &telegram.ChatMemberUpdated{Chat: telegram.Chat{ID: sg.ID, Type: "supergroup"}},
	})
	time.Sleep(80 * time.Millisecond)
	if atomic.LoadInt64(&webhookHits) != 0 {
		t.Fatalf("expected default webhook allowed_updates to exclude chat_member, got %d hits", webhookHits)
	}

	_, _ = svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		ProjectID: bot.ProjectID, BotID: bot.ID, UserID: user.ID, ChatID: user.ID, Text: "webhook-msg",
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && atomic.LoadInt64(&webhookHits) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if atomic.LoadInt64(&webhookHits) != 1 {
		t.Fatalf("expected 1 webhook delivery for message update, got %d", webhookHits)
	}
	_ = json.Valid([]byte(`{}`))
}
