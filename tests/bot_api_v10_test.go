package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/zarya8096-max/nero-sandbox/internal/emulator"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

func ctlPost(t *testing.T, baseURL, path string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(baseURL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("ctlPost %s failed: %v", path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestBotAPI105_BotFullInfoSettingsAndGuestMode(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// 1. getMe returns BotFullInfo (Bot API 10.5)
	code, res := tgPost(t, ts.URL, bot.Token, "getMe", map[string]any{})
	if code != 200 || res["ok"] != true {
		t.Fatalf("getMe failed: %d %+v", code, res)
	}
	me := res["result"].(map[string]any)
	if me["is_bot"] != true {
		t.Fatalf("expected is_bot=true, got %+v", me)
	}
	if _, has := me["has_topic_sidebar"]; !has {
		t.Fatalf("expected BotFullInfo field has_topic_sidebar in getMe response: %+v", me)
	}

	// 2. setMySettings updates inline mode, topic sidebar, callback_query_mode, and guest_mode_enabled
	code, res = tgPost(t, ts.URL, bot.Token, "setMySettings", map[string]any{
		"inline_mode_enabled":      true,
		"has_topic_sidebar":        true,
		"inline_query_placeholder": "Search docs...",
		"callback_query_mode":      "inline_message_id",
		"guest_mode_enabled":       true,
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("setMySettings failed: %d %+v", code, res)
	}

	// Confirm getMe reflects updated BotFullInfo fields
	_, res = tgPost(t, ts.URL, bot.Token, "getMe", map[string]any{})
	me = res["result"].(map[string]any)
	if me["supports_inline_queries"] != true || me["has_topic_sidebar"] != true || me["inline_query_placeholder"] != "Search docs..." {
		t.Fatalf("getMe did not reflect setMySettings: %+v", me)
	}

	// 3. setMyName / getMyName, setChatMenuButton / getChatMenuButton, default admin rights
	code, _ = tgPost(t, ts.URL, bot.Token, "setMyName", map[string]any{"name": "Nero Bot v10.5"})
	if code != 200 {
		t.Fatalf("setMyName failed: %d", code)
	}
	_, nameRes := tgPost(t, ts.URL, bot.Token, "getMyName", map[string]any{})
	if nameRes["result"].(map[string]any)["name"] != "Nero Bot v10.5" {
		t.Fatalf("unexpected getMyName: %+v", nameRes)
	}

	code, _ = tgPost(t, ts.URL, bot.Token, "setChatMenuButton", map[string]any{
		"menu_button": map[string]any{"type": "commands"},
	})
	if code != 200 {
		t.Fatalf("setChatMenuButton failed: %d", code)
	}
	_, mbRes := tgPost(t, ts.URL, bot.Token, "getChatMenuButton", map[string]any{})
	if mbRes["result"].(map[string]any)["type"] != "commands" {
		t.Fatalf("unexpected getChatMenuButton: %+v", mbRes)
	}

	code, _ = tgPost(t, ts.URL, bot.Token, "setMyDefaultAdministratorRights", map[string]any{
		"rights": map[string]any{"can_manage_chat": true, "can_delete_messages": true},
	})
	if code != 200 {
		t.Fatalf("setMyDefaultAdministratorRights failed: %d", code)
	}
	_, darRes := tgPost(t, ts.URL, bot.Token, "getMyDefaultAdministratorRights", map[string]any{})
	if darRes["result"].(map[string]any)["can_delete_messages"] != true {
		t.Fatalf("unexpected getMyDefaultAdministratorRights: %+v", darRes)
	}

	// 4. Bot API 10.5 callback_query_mode == "inline_message_id"
	code, msgRes := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID,
		"text":    "Pick option",
		"reply_markup": map[string]any{
			"inline_keyboard": [][]map[string]any{
				{{"text": "Go", "callback_data": "go_1"}},
			},
		},
	})
	if code != 200 {
		t.Fatalf("sendMessage failed: %d %+v", code, msgRes)
	}
	msgID := int64(msgRes["result"].(map[string]any)["message_id"].(float64))
	if _, err := svc.ClickInlineButton(ctx, emulator.ClickButtonInput{
		ProjectID:    bot.ProjectID,
		BotID:        bot.ID,
		UserID:       user.ID,
		ChatID:       user.ID,
		MessageID:    msgID,
		CallbackData: "go_1",
	}); err != nil {
		t.Fatalf("ClickInlineButton failed: %v", err)
	}
	_, updRes := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0})
	updates := updRes["result"].([]any)
	foundInlineCB := false
	for _, u := range updates {
		um := u.(map[string]any)
		if cb, ok := um["callback_query"].(map[string]any); ok && cb["data"] == "go_1" {
			if cb["inline_message_id"] == nil || cb["inline_message_id"] == "" {
				t.Fatalf("expected inline_message_id when callback_query_mode=inline_message_id: %+v", cb)
			}
			if _, hasMsg := cb["message"]; hasMsg {
				t.Fatalf("expected message omitted in inline_message_id callback mode: %+v", cb)
			}
			foundInlineCB = true
		}
	}
	if !foundInlineCB {
		t.Fatalf("did not receive inline_message_id callback_query")
	}

	// 5. Bot API 10.0 Guest Mode: bot is NOT a member of the group, yet receives @botusername mention
	guestGroup := &storage.ChatRecord{
		ProjectID: bot.ProjectID,
		Type:      "supergroup",
		Title:     "Guest Mode Group",
	}
	if err := svc.Store.CreateChat(ctx, guestGroup); err != nil {
		t.Fatalf("CreateChat failed: %v", err)
	}
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{
		ChatID: guestGroup.ID, UserID: user.ID, Status: "creator", CanSendMessages: true,
	})
	// Note: bot is intentionally NOT added to guestGroup!
	if _, err := svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		UserID:    user.ID,
		ChatID:    guestGroup.ID,
		Text:      "hey @" + bot.Username + " summarize this",
	}); err != nil {
		t.Fatalf("SendUserMessage failed: %v", err)
	}
	_, updRes = tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0})
	foundGuest := false
	for _, u := range updRes["result"].([]any) {
		um := u.(map[string]any)
		if m, ok := um["message"].(map[string]any); ok && strings.Contains(m["text"].(string), "@"+bot.Username) {
			foundGuest = true
		}
	}
	if !foundGuest {
		t.Fatalf("expected bot with guest_mode_enabled to receive @mention in group without membership")
	}
}

func TestBotAPI104_RichMessagesAndWidgets(t *testing.T) {
	_, ts, bot, user := setupTestServer(t)

	md := strings.Join([]string{
		"# Quarterly Report",
		"",
		"| Metric | Value |",
		"| --- | --- |",
		"| Latency | 12ms |",
		"",
		"- [x] Build emulator",
		"- [ ] Ship v1.0",
		"",
		"```go",
		"fmt.Println(\"ok\")",
		"```",
		"",
		"$$E = mc^2$$",
		"",
		"> Local-first simulation",
	}, "\n")

	// Valid sendRichMessage (markdown + media attachment)
	code, res := tgPost(t, ts.URL, bot.Token, "sendRichMessage", map[string]any{
		"chat_id": user.ID,
		"rich_message": map[string]any{
			"markdown": md,
			"media": []map[string]any{
				{"id": "chart_01", "media": map[string]any{"type": "photo", "media": "file_abc"}},
			},
		},
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("sendRichMessage markdown failed: %d %+v", code, res)
	}
	msg := res["result"].(map[string]any)
	msgID := int64(msg["message_id"].(float64))
	rm := msg["rich_message"].(map[string]any)
	if rm["format"] != "markdown" {
		t.Fatalf("expected format=markdown, got %+v", rm)
	}
	blocks := rm["blocks"].([]any)
	if len(blocks) < 6 {
		t.Fatalf("expected >=6 parsed rich blocks (heading, table, checklist, code, math, quote), got %d: %+v", len(blocks), blocks)
	}

	// Reject mutual exclusivity violation (markdown AND html)
	code, _ = tgPost(t, ts.URL, bot.Token, "sendRichMessage", map[string]any{
		"chat_id": user.ID,
		"rich_message": map[string]any{
			"markdown": "# Hi",
			"html":     "<h1>Hi</h1>",
		},
	})
	if code != 400 {
		t.Fatalf("expected 400 for multiple rich_message input modes, got %d", code)
	}

	// Reject invalid media id
	code, _ = tgPost(t, ts.URL, bot.Token, "sendRichMessage", map[string]any{
		"chat_id": user.ID,
		"rich_message": map[string]any{
			"markdown": "Hello",
			"media": []map[string]any{
				{"id": "invalid id!", "media": map[string]any{"type": "photo"}},
			},
		},
	})
	if code != 400 {
		t.Fatalf("expected 400 for invalid media id, got %d", code)
	}

	// Reject >32,768 chars
	code, _ = tgPost(t, ts.URL, bot.Token, "sendRichMessage", map[string]any{
		"chat_id": user.ID,
		"rich_message": map[string]any{
			"markdown": strings.Repeat("a", telegram.MaxRichMessageChars+1),
		},
	})
	if code != 400 {
		t.Fatalf("expected 400 for oversized rich_message, got %d", code)
	}

	// sendRichMessageDraft
	code, draftRes := tgPost(t, ts.URL, bot.Token, "sendRichMessageDraft", map[string]any{
		"chat_id":      user.ID,
		"draft_id":     42,
		"rich_message": map[string]any{"markdown": "## Streaming draft..."},
	})
	if code != 200 || draftRes["result"] != true {
		t.Fatalf("sendRichMessageDraft failed: %d %+v", code, draftRes)
	}

	// editMessageRichMessage (blocks mode)
	code, editRes := tgPost(t, ts.URL, bot.Token, "editMessageRichMessage", map[string]any{
		"chat_id":    user.ID,
		"message_id": msgID,
		"rich_message": map[string]any{
			"blocks": []map[string]any{
				{"@type": "RichBlockSectionHeading", "level": 1, "text": "Updated Title"},
				{"@type": "RichBlockParagraph", "text": "Edited body"},
			},
		},
	})
	if code != 200 || editRes["ok"] != true {
		t.Fatalf("editMessageRichMessage failed: %d %+v", code, editRes)
	}
	editedMsg := editRes["result"].(map[string]any)
	if editedMsg["edit_date"] == nil {
		t.Fatalf("expected edit_date on edited rich message")
	}

	// sendWidget (Bot API 10.4)
	code, wRes := tgPost(t, ts.URL, bot.Token, "sendWidget", map[string]any{
		"chat_id": user.ID,
		"widget": map[string]any{
			"title":  "Status Card",
			"html":   "<div><strong>All systems operational</strong></div>",
			"height": 120,
		},
	})
	if code != 200 || wRes["ok"] != true {
		t.Fatalf("sendWidget failed: %d %+v", code, wRes)
	}
	wObj := wRes["result"].(map[string]any)["widget"].(map[string]any)
	if wObj["id"] == "" || !strings.Contains(wObj["html"].(string), "All systems operational") {
		t.Fatalf("unexpected widget response: %+v", wObj)
	}
}

func TestBotAPI105_EphemeralMessageLifecycle(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// Create group chat with user & bot
	grp := &storage.ChatRecord{ProjectID: bot.ProjectID, Type: "supergroup", Title: "Ephemeral Test Group"}
	_ = svc.Store.CreateChat(ctx, grp)
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: grp.ID, UserID: user.ID, Status: "member", CanSendMessages: true})
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: grp.ID, UserID: bot.ID, Status: "administrator", CanSendMessages: true, CanDeleteMessages: true})

	// Send ephemeral message targeted to receiver_user_id
	code, res := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id":          grp.ID,
		"receiver_user_id": user.ID,
		"text":             "Only visible to you!",
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("ephemeral sendMessage failed: %d %+v", code, res)
	}
	msg := res["result"].(map[string]any)
	if msg["is_ephemeral"] != true {
		t.Fatalf("expected is_ephemeral=true, got %+v", msg)
	}
	ephemID := int64(msg["ephemeral_message_id"].(float64))
	if ephemID <= 0 {
		t.Fatalf("expected positive ephemeral_message_id, got %+v", msg)
	}
	msgID := int64(msg["message_id"].(float64))

	// Standard editMessageText, editMessageCaption, editMessageReplyMarkup, deleteMessage MUST reject ephemeral messages
	for _, tc := range []struct {
		method string
		body   map[string]any
	}{
		{"editMessageText", map[string]any{"chat_id": grp.ID, "message_id": msgID, "text": "bad"}},
		{"editMessageCaption", map[string]any{"chat_id": grp.ID, "message_id": msgID, "caption": "bad"}},
		{"editMessageReplyMarkup", map[string]any{"chat_id": grp.ID, "message_id": msgID}},
		{"deleteMessage", map[string]any{"chat_id": grp.ID, "message_id": msgID}},
	} {
		c, _ := tgPost(t, ts.URL, bot.Token, tc.method, tc.body)
		if c != 400 {
			t.Fatalf("expected standard %s to reject ephemeral message with 400, got %d", tc.method, c)
		}
	}

	// Dedicated ephemeral edit & delete methods MUST succeed
	code, res = tgPost(t, ts.URL, bot.Token, "editEphemeralMessageText", map[string]any{
		"chat_id":              grp.ID,
		"ephemeral_message_id": ephemID,
		"receiver_user_id":     user.ID,
		"text":                 "Updated private tip",
	})
	if code != 200 || res["result"].(map[string]any)["text"] != "Updated private tip" {
		t.Fatalf("editEphemeralMessageText failed: %d %+v", code, res)
	}

	code, _ = tgPost(t, ts.URL, bot.Token, "editEphemeralMessageCaption", map[string]any{
		"chat_id":              grp.ID,
		"ephemeral_message_id": ephemID,
		"caption":              "Updated caption",
	})
	if code != 200 {
		t.Fatalf("editEphemeralMessageCaption failed: %d", code)
	}

	code, _ = tgPost(t, ts.URL, bot.Token, "editEphemeralMessageMedia", map[string]any{
		"chat_id":              grp.ID,
		"ephemeral_message_id": ephemID,
		"media":                map[string]any{"type": "photo", "media": "file_ephem", "caption": "Media cap"},
	})
	if code != 200 {
		t.Fatalf("editEphemeralMessageMedia failed: %d", code)
	}

	code, _ = tgPost(t, ts.URL, bot.Token, "editEphemeralMessageReplyMarkup", map[string]any{
		"chat_id":              grp.ID,
		"ephemeral_message_id": ephemID,
		"reply_markup":         map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "Dismiss", "callback_data": "bye"}}}},
	})
	if code != 200 {
		t.Fatalf("editEphemeralMessageReplyMarkup failed: %d", code)
	}

	code, delRes := tgPost(t, ts.URL, bot.Token, "deleteEphemeralMessage", map[string]any{
		"chat_id":              grp.ID,
		"ephemeral_message_id": ephemID,
	})
	if code != 200 || delRes["result"] != true {
		t.Fatalf("deleteEphemeralMessage failed: %d %+v", code, delRes)
	}
}

func TestBotAPI_ChecklistsPaidMediaAndGifts(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// 1. Checklists: sendChecklist -> toggle via Control API -> editMessageChecklist
	code, clRes := tgPost(t, ts.URL, bot.Token, "sendChecklist", map[string]any{
		"chat_id": user.ID,
		"checklist": map[string]any{
			"title": "Release Checklist",
			"tasks": []map[string]any{
				{"id": 1, "text": "Run tests"},
				{"id": 2, "text": "Tag release"},
			},
			"others_can_mark_tasks_as_done": true,
		},
	})
	if code != 200 || clRes["ok"] != true {
		t.Fatalf("sendChecklist failed: %d %+v", code, clRes)
	}
	clMsgID := int64(clRes["result"].(map[string]any)["message_id"].(float64))

	toggleStatus, toggleBody := ctlPost(t, ts.URL, "/api/v1/checklists/toggle", map[string]any{
		"chat_id":    user.ID,
		"message_id": clMsgID,
		"task_id":    1,
		"user_id":    user.ID,
	})
	if toggleStatus != 200 {
		t.Fatalf("checklist toggle failed: %d %+v", toggleStatus, toggleBody)
	}
	tasks := toggleBody["tasks"].([]any)
	if tasks[0].(map[string]any)["completion_date"] == nil {
		t.Fatalf("expected task 1 marked completed: %+v", tasks[0])
	}

	code, _ = tgPost(t, ts.URL, bot.Token, "editMessageChecklist", map[string]any{
		"chat_id":    user.ID,
		"message_id": clMsgID,
		"checklist": map[string]any{
			"title": "Updated Release Checklist",
			"tasks": []map[string]any{{"id": 1, "text": "Run all tests"}},
		},
	})
	if code != 200 {
		t.Fatalf("editMessageChecklist failed: %d", code)
	}

	// 2. Paid Media: sendPaidMedia -> purchase via Control API -> verify Stars + purchased_paid_media update
	code, pmRes := tgPost(t, ts.URL, bot.Token, "sendPaidMedia", map[string]any{
		"chat_id":    user.ID,
		"star_count": 50,
		"payload":    "premium_pack_01",
		"media": []map[string]any{
			{"type": "photo", "media": "photo_hd_1"},
		},
	})
	if code != 200 || pmRes["ok"] != true {
		t.Fatalf("sendPaidMedia failed: %d %+v", code, pmRes)
	}
	pmMsgID := int64(pmRes["result"].(map[string]any)["message_id"].(float64))

	buyCode, buyBody := ctlPost(t, ts.URL, "/api/v1/paid-media/purchase", map[string]any{
		"chat_id":    user.ID,
		"message_id": pmMsgID,
		"user_id":    user.ID,
	})
	if buyCode != 200 || buyBody["purchased"] != true {
		t.Fatalf("paid media purchase failed: %d %+v", buyCode, buyBody)
	}
	updatedBot, _ := svc.Store.GetBotByID(ctx, bot.ID)
	if updatedBot.StarBalance != 50 {
		t.Fatalf("expected bot star balance 50 after paid media purchase, got %d", updatedBot.StarBalance)
	}
	_, updRes := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0})
	foundPurchased := false
	for _, u := range updRes["result"].([]any) {
		if pp, ok := u.(map[string]any)["purchased_paid_media"].(map[string]any); ok && pp["paid_media_payload"] == "premium_pack_01" {
			foundPurchased = true
		}
	}
	if !foundPurchased {
		t.Fatalf("expected purchased_paid_media update after user unlock")
	}

	// 3. Gifts: getAvailableGifts -> sendGift (bot now has 50 Stars, gift_star_heart costs 15)
	code, gRes := tgPost(t, ts.URL, bot.Token, "getAvailableGifts", map[string]any{})
	if code != 200 || len(gRes["result"].(map[string]any)["gifts"].([]any)) < 3 {
		t.Fatalf("getAvailableGifts failed: %d %+v", code, gRes)
	}
	code, sgRes := tgPost(t, ts.URL, bot.Token, "sendGift", map[string]any{
		"user_id": user.ID,
		"gift_id": "gift_star_heart",
		"text":    "Thanks for supporting!",
	})
	if code != 200 || sgRes["result"] != true {
		t.Fatalf("sendGift failed: %d %+v", code, sgRes)
	}
	updatedBot, _ = svc.Store.GetBotByID(ctx, bot.ID)
	if updatedBot.StarBalance != 35 {
		t.Fatalf("expected bot star balance 35 after 15-star gift, got %d", updatedBot.StarBalance)
	}
	// Sending an expensive 100-star gift with only 35 stars should fail with 400
	code, _ = tgPost(t, ts.URL, bot.Token, "sendGift", map[string]any{
		"user_id": user.ID,
		"gift_id": "gift_star_diamond",
	})
	if code != 400 {
		t.Fatalf("expected 400 for insufficient stars on sendGift, got %d", code)
	}
}

func TestBotAPI_BusinessConnectionsCommunitiesAndExtendedMethods(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// 1. Business Connection lifecycle
	bcCode, bcBody := ctlPost(t, ts.URL, "/api/v1/business/connect", map[string]any{
		"project_id":   bot.ProjectID,
		"bot_id":       bot.ID,
		"user_id":      user.ID,
		"star_balance": 250,
	})
	if bcCode != 201 {
		t.Fatalf("business connect failed: %d %+v", bcCode, bcBody)
	}
	bcID := bcBody["id"].(string)

	code, res := tgPost(t, ts.URL, bot.Token, "getBusinessConnection", map[string]any{"business_connection_id": bcID})
	if code != 200 || res["result"].(map[string]any)["id"] != bcID {
		t.Fatalf("getBusinessConnection failed: %d %+v", code, res)
	}
	code, balRes := tgPost(t, ts.URL, bot.Token, "getBusinessAccountStarBalance", map[string]any{"business_connection_id": bcID})
	if code != 200 || int(balRes["result"].(map[string]any)["amount"].(float64)) != 250 {
		t.Fatalf("getBusinessAccountStarBalance failed: %d %+v", code, balRes)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "setBusinessAccountName", map[string]any{"business_connection_id": bcID, "first_name": "Acme Corp"})
	if code != 200 {
		t.Fatalf("setBusinessAccountName failed: %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "readBusinessMessage", map[string]any{"business_connection_id": bcID, "chat_id": user.ID, "message_id": 1})
	if code != 200 {
		t.Fatalf("readBusinessMessage failed: %d", code)
	}

	// 2. Communities (Bot API 10.5)
	sg := &storage.ChatRecord{ProjectID: bot.ProjectID, Type: "supergroup", Title: "Devs Hub", IsForum: true}
	_ = svc.Store.CreateChat(ctx, sg)
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{
		ChatID: sg.ID, UserID: bot.ID, Status: "administrator",
		CanManageChat: true, CanChangeInfo: true, CanInviteUsers: true,
		CanSendMessages: true, CanDeleteMessages: true, CanPinMessages: true, CanRestrictMembers: true, CanPromoteMembers: true,
	})

	comCode, _ := ctlPost(t, ts.URL, "/api/v1/communities", map[string]any{
		"project_id": bot.ProjectID,
		"title":      "Nero Community",
		"chat_id":    sg.ID,
	})
	if comCode != 201 {
		t.Fatalf("create community failed: %d", comCode)
	}
	_, chatRes := tgPost(t, ts.URL, bot.Token, "getChat", map[string]any{"chat_id": sg.ID})
	chatObj := chatRes["result"].(map[string]any)
	comObj, ok := chatObj["community"].(map[string]any)
	if !ok || comObj["title"] != "Nero Community" {
		t.Fatalf("expected community attached in getChat: %+v", chatObj)
	}

	// 3. Extended standard methods: dice, venue, videoNote, liveLocation, invite links, join request, chat edits, forum topics, prepared inline, webApp
	code, diceRes := tgPost(t, ts.URL, bot.Token, "sendDice", map[string]any{"chat_id": user.ID, "emoji": "🎯"})
	if code != 200 || diceRes["result"].(map[string]any)["dice"].(map[string]any)["emoji"] != "🎯" {
		t.Fatalf("sendDice failed: %d %+v", code, diceRes)
	}
	code, venueRes := tgPost(t, ts.URL, bot.Token, "sendVenue", map[string]any{
		"chat_id": user.ID, "latitude": 37.77, "longitude": -122.41, "title": "Nero HQ", "address": "127 Localhost",
	})
	if code != 200 || venueRes["result"].(map[string]any)["venue"].(map[string]any)["title"] != "Nero HQ" {
		t.Fatalf("sendVenue failed: %d %+v", code, venueRes)
	}
	code, vnRes := tgPost(t, ts.URL, bot.Token, "sendVideoNote", map[string]any{"chat_id": user.ID, "video_note": "vn_file_01", "length": 240, "duration": 10})
	if code != 200 || vnRes["result"].(map[string]any)["video_note"] == nil {
		t.Fatalf("sendVideoNote failed: %d %+v", code, vnRes)
	}

	// Live location edit + stop
	_, locRes := tgPost(t, ts.URL, bot.Token, "sendLocation", map[string]any{"chat_id": user.ID, "latitude": 1.0, "longitude": 2.0})
	locMsgID := int64(locRes["result"].(map[string]any)["message_id"].(float64))
	code, _ = tgPost(t, ts.URL, bot.Token, "editMessageLiveLocation", map[string]any{"chat_id": user.ID, "message_id": locMsgID, "latitude": 1.5, "longitude": 2.5})
	if code != 200 {
		t.Fatalf("editMessageLiveLocation failed: %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "stopMessageLiveLocation", map[string]any{"chat_id": user.ID, "message_id": locMsgID})
	if code != 200 {
		t.Fatalf("stopMessageLiveLocation failed: %d", code)
	}

	// Invite links + Join request approve
	code, invRes := tgPost(t, ts.URL, bot.Token, "createChatInviteLink", map[string]any{"chat_id": sg.ID, "name": "Beta", "creates_join_request": true})
	if code != 200 {
		t.Fatalf("createChatInviteLink failed: %d %+v", code, invRes)
	}
	inviteURL := invRes["result"].(map[string]any)["invite_link"].(string)

	jrCode, _ := ctlPost(t, ts.URL, "/api/v1/chats/join-request", map[string]any{
		"chat_id": sg.ID, "user_id": user.ID, "bot_id": bot.ID, "invite_link": inviteURL,
	})
	if jrCode != 201 {
		t.Fatalf("join request failed: %d", jrCode)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "approveChatJoinRequest", map[string]any{"chat_id": sg.ID, "user_id": user.ID})
	if code != 200 {
		t.Fatalf("approveChatJoinRequest failed: %d", code)
	}
	code, revRes := tgPost(t, ts.URL, bot.Token, "revokeChatInviteLink", map[string]any{"chat_id": sg.ID, "invite_link": inviteURL})
	if code != 200 || revRes["result"].(map[string]any)["is_revoked"] != true {
		t.Fatalf("revokeChatInviteLink failed: %d %+v", code, revRes)
	}

	// Chat management + Forum topics
	code, _ = tgPost(t, ts.URL, bot.Token, "setChatTitle", map[string]any{"chat_id": sg.ID, "title": "Devs Hub v2"})
	if code != 200 {
		t.Fatalf("setChatTitle failed: %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "setChatDescription", map[string]any{"chat_id": sg.ID, "description": "Updated desc"})
	if code != 200 {
		t.Fatalf("setChatDescription failed: %d", code)
	}
	code, topicRes := tgPost(t, ts.URL, bot.Token, "createForumTopic", map[string]any{"chat_id": sg.ID, "name": "Announcements"})
	if code != 200 {
		t.Fatalf("createForumTopic failed: %d %+v", code, topicRes)
	}
	threadID := int64(topicRes["result"].(map[string]any)["message_thread_id"].(float64))
	code, _ = tgPost(t, ts.URL, bot.Token, "editForumTopic", map[string]any{"chat_id": sg.ID, "message_thread_id": threadID, "name": "Releases"})
	if code != 200 {
		t.Fatalf("editForumTopic failed: %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "deleteForumTopic", map[string]any{"chat_id": sg.ID, "message_thread_id": threadID})
	if code != 200 {
		t.Fatalf("deleteForumTopic failed: %d", code)
	}

	// Prepared inline message & WebApp query
	code, prepRes := tgPost(t, ts.URL, bot.Token, "savePreparedInlineMessage", map[string]any{
		"user_id": user.ID,
		"result":  map[string]any{"type": "article", "id": "1", "title": "Share"},
	})
	if code != 200 || prepRes["result"].(map[string]any)["id"] == "" {
		t.Fatalf("savePreparedInlineMessage failed: %d %+v", code, prepRes)
	}
	code, waRes := tgPost(t, ts.URL, bot.Token, "answerWebAppQuery", map[string]any{
		"web_app_query_id": "wa_q_1",
		"result":           map[string]any{"type": "article", "id": "1", "title": "Done"},
	})
	if code != 200 || waRes["result"].(map[string]any)["inline_message_id"] == "" {
		t.Fatalf("answerWebAppQuery failed: %d %+v", code, waRes)
	}

	// leaveChat, logOut, close
	code, _ = tgPost(t, ts.URL, bot.Token, "leaveChat", map[string]any{"chat_id": sg.ID})
	if code != 200 {
		t.Fatalf("leaveChat failed: %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "logOut", map[string]any{})
	if code != 200 {
		t.Fatalf("logOut failed: %d", code)
	}
	code, _ = tgPost(t, ts.URL, bot.Token, "close", map[string]any{})
	if code != 200 {
		t.Fatalf("close failed: %d", code)
	}
}
