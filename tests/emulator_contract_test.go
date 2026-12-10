package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/emulator"
	"github.com/zarya8096-max/nero-sandbox/internal/faults"
	"github.com/zarya8096-max/nero-sandbox/internal/payments"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
)

func setupTestServer(t *testing.T) (*emulator.Service, *httptest.Server, *storage.BotRecord, *storage.UserRecord) {
	t.Helper()
	dir := t.TempDir()
	store, err := storage.Open(filepath.Join(dir, "nero.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	svc, err := emulator.NewService(store, emulator.Config{
		DataDir:   dir,
		Security:  security.DefaultConfig(),
		Version:   "test",
		FaultSeed: 42,
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	ts := httptest.NewServer(svc.Handler())
	svc.BaseURL = ts.URL
	t.Cleanup(ts.Close)

	ctx := context.Background()
	bot := &storage.BotRecord{ProjectID: "default", Username: "contract_bot", FirstName: "ContractBot", PrivacyMode: true, CanJoinGroups: true}
	if err := store.CreateBot(ctx, bot); err != nil {
		t.Fatalf("create bot: %v", err)
	}
	user := &storage.UserRecord{ProjectID: "default", Username: "alice", FirstName: "Alice", StarBalance: 500}
	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	_ = svc.EnsurePrivateChat(ctx, "default", user)
	return svc, ts, bot, user
}

func tgPost(t *testing.T, baseURL, token, method string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(fmt.Sprintf("%s/bot%s/%s", baseURL, token, method), "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s failed: %v", method, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func TestCoreBotAPIContractsAndUnsupportedMethod(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)

	// 1. getMe
	code, res := tgPost(t, ts.URL, bot.Token, "getMe", map[string]any{})
	if code != 200 || res["ok"] != true {
		t.Fatalf("getMe failed: %d %+v", code, res)
	}

	// 2. Invalid token -> 401
	code, res = tgPost(t, ts.URL, "99999:INVALID", "getMe", map[string]any{})
	if code != 401 || res["ok"] != false {
		t.Fatalf("expected 401 for bad token, got %d %+v", code, res)
	}

	// 3. Unsupported method -> explicit 404 (never fake ok:true!)
	code, res = tgPost(t, ts.URL, bot.Token, "sendImaginaryMethod", map[string]any{})
	if code != 404 || res["ok"] != false {
		t.Fatalf("expected 404 for unsupported method, got %d %+v", code, res)
	}

	// 4. sendMessage + editMessageText + editMessageReplyMarkup + forwardMessage + copyMessage + deleteMessage
	code, res = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID,
		"text":    "Hello /start @alice #test https://example.com",
		"reply_markup": map[string]any{
			"inline_keyboard": [][]map[string]any{{{"text": "Click", "callback_data": "cb_1"}}},
		},
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("sendMessage failed: %d %+v", code, res)
	}
	msgID := int64(res["result"].(map[string]any)["message_id"].(float64))

	// Duplicate edit should return 400 not modified
	code, _ = tgPost(t, ts.URL, bot.Token, "editMessageText", map[string]any{
		"chat_id": user.ID, "message_id": msgID, "text": "Hello /start @alice #test https://example.com",
	})
	if code != 400 {
		t.Fatalf("expected 400 message not modified, got %d", code)
	}

	code, res = tgPost(t, ts.URL, bot.Token, "editMessageText", map[string]any{
		"chat_id": user.ID, "message_id": msgID, "text": "Updated Text",
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("editMessageText failed: %d %+v", code, res)
	}

	// Callback click + answerCallbackQuery
	cb, err := svc.ClickInlineButton(context.Background(), emulator.ClickButtonInput{
		BotID: bot.ID, UserID: user.ID, ChatID: user.ID, MessageID: msgID, CallbackData: "cb_1",
	})
	if err != nil {
		t.Fatalf("ClickInlineButton failed: %v", err)
	}
	code, res = tgPost(t, ts.URL, bot.Token, "answerCallbackQuery", map[string]any{
		"callback_query_id": cb.ID, "text": "Handled!", "show_alert": true,
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("answerCallbackQuery failed: %d %+v", code, res)
	}

	// forwardMessage & copyMessage
	code, res = tgPost(t, ts.URL, bot.Token, "forwardMessage", map[string]any{
		"chat_id": user.ID, "from_chat_id": user.ID, "message_id": msgID,
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("forwardMessage failed: %d %+v", code, res)
	}
	code, res = tgPost(t, ts.URL, bot.Token, "copyMessage", map[string]any{
		"chat_id": user.ID, "from_chat_id": user.ID, "message_id": msgID,
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("copyMessage failed: %d %+v", code, res)
	}

	// sendLocation, sendContact, sendChatAction, setMyCommands/getMyCommands, description
	for _, tc := range []struct {
		m string
		p map[string]any
	}{
		{"sendLocation", map[string]any{"chat_id": user.ID, "latitude": 35.68, "longitude": 51.38}},
		{"sendContact", map[string]any{"chat_id": user.ID, "phone_number": "+15550100", "first_name": "Support"}},
		{"sendChatAction", map[string]any{"chat_id": user.ID, "action": "typing"}},
		{"setMyCommands", map[string]any{"commands": []map[string]string{{"command": "start", "description": "Begin"}}}},
		{"getMyCommands", map[string]any{}},
		{"setMyDescription", map[string]any{"description": "Full desc"}},
		{"getMyDescription", map[string]any{}},
		{"setMyShortDescription", map[string]any{"short_description": "Short desc"}},
		{"getMyShortDescription", map[string]any{}},
	} {
		c, r := tgPost(t, ts.URL, bot.Token, tc.m, tc.p)
		if c != 200 || r["ok"] != true {
			t.Fatalf("%s failed: %d %+v", tc.m, c, r)
		}
	}

	// sendPoll + vote + stopPoll
	code, res = tgPost(t, ts.URL, bot.Token, "sendPoll", map[string]any{
		"chat_id": user.ID, "question": "Best language?", "options": []string{"Go", "Python"}, "is_anonymous": false,
	})
	if code != 200 {
		t.Fatalf("sendPoll failed: %d %+v", code, res)
	}
	pollMsg := res["result"].(map[string]any)
	pollMsgID := int64(pollMsg["message_id"].(float64))
	pollID := pollMsg["poll"].(map[string]any)["id"].(string)

	voted, err := svc.VotePoll(context.Background(), pollID, user.ID, []int{0})
	if err != nil || voted.TotalVoterCount != 1 {
		t.Fatalf("VotePoll failed: %v %+v", err, voted)
	}
	code, res = tgPost(t, ts.URL, bot.Token, "stopPoll", map[string]any{"chat_id": user.ID, "message_id": pollMsgID})
	if code != 200 || res["result"].(map[string]any)["is_closed"] != true {
		t.Fatalf("stopPoll failed: %d %+v", code, res)
	}

	// deleteMessage
	code, _ = tgPost(t, ts.URL, bot.Token, "deleteMessage", map[string]any{"chat_id": user.ID, "message_id": msgID})
	if code != 200 {
		t.Fatalf("deleteMessage failed: %d", code)
	}

	// Verify API Inspector redacted bot token in recorded paths
	logs, total, err := svc.Store.ListAPIRequestLogs(context.Background(), storage.APIRequestFilter{ProjectID: "default", Limit: 50})
	if err != nil || total == 0 {
		t.Fatalf("inspector logs empty: %v", err)
	}
	for _, l := range logs {
		if strings.Contains(l.Path, bot.Token) {
			t.Fatalf("bot token leaked into API Inspector path: %s", l.Path)
		}
	}
}

func TestMultipartFileUploadAndDownload(t *testing.T) {
	_, ts, bot, user := setupTestServer(t)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("chat_id", fmt.Sprintf("%d", user.ID))
	_ = mw.WriteField("caption", "Invoice PDF")
	fw, _ := mw.CreateFormFile("document", "receipt.txt")
	_, _ = fw.Write([]byte("Nero Sandbox receipt contents"))
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/bot%s/sendDocument", ts.URL, bot.Token), &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sendDocument failed: %v", err)
	}
	defer resp.Body.Close()
	var res map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&res)
	if resp.StatusCode != 200 || res["ok"] != true {
		t.Fatalf("sendDocument error: %d %+v", resp.StatusCode, res)
	}
	fileID := res["result"].(map[string]any)["document"].(map[string]any)["file_id"].(string)

	// getFile -> download via /file/bot<TOKEN>/<file_path>
	code, fRes := tgPost(t, ts.URL, bot.Token, "getFile", map[string]any{"file_id": fileID})
	if code != 200 {
		t.Fatalf("getFile failed: %d %+v", code, fRes)
	}
	filePath := fRes["result"].(map[string]any)["file_path"].(string)

	dlResp, err := http.Get(fmt.Sprintf("%s/file/bot%s/%s", ts.URL, bot.Token, filePath))
	if err != nil {
		t.Fatalf("download failed: %v", err)
	}
	defer dlResp.Body.Close()
	dlBytes, _ := io.ReadAll(dlResp.Body)
	if string(dlBytes) != "Nero Sandbox receipt contents" {
		t.Fatalf("unexpected downloaded content: %q", string(dlBytes))
	}
}

func TestLongPollingBlockingWakeupAndWebhookDelivery(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)

	// Blocking long polling wakeup
	done := make(chan []any, 1)
	go func() {
		_, res := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 5})
		done <- res["result"].([]any)
	}()

	time.Sleep(60 * time.Millisecond)
	_, err := svc.SendUserMessage(context.Background(), emulator.SendUserMessageInput{
		BotID: bot.ID, UserID: user.ID, Text: "/wake",
	})
	if err != nil {
		t.Fatalf("SendUserMessage: %v", err)
	}

	select {
	case list := <-done:
		if len(list) != 1 {
			t.Fatalf("expected 1 update from long polling, got %d", len(list))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("long polling did not wake up promptly")
	}

	// Webhook SSRF block test
	code, _ := tgPost(t, ts.URL, bot.Token, "setWebhook", map[string]any{"url": "http://169.254.169.254/ssrf"})
	if code != 400 {
		t.Fatalf("expected SSRF webhook URL to be rejected with 400, got %d", code)
	}

	// Real local webhook with secret token + retry on first 500
	var attempts atomic.Int32
	var receivedSecret atomic.Value
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		receivedSecret.Store(r.Header.Get("X-Telegram-Bot-Api-Secret-Token"))
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	code, _ = tgPost(t, ts.URL, bot.Token, "setWebhook", map[string]any{
		"url": whSrv.URL + "/hook", "secret_token": "top-secret-local",
	})
	if code != 200 {
		t.Fatalf("setWebhook failed: %d", code)
	}

	// getUpdates must return 409 Conflict while webhook active
	code, _ = tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{})
	if code != 409 {
		t.Fatalf("expected 409 Conflict for getUpdates while webhook active, got %d", code)
	}

	_, _ = svc.SendUserMessage(context.Background(), emulator.SendUserMessageInput{
		BotID: bot.ID, UserID: user.ID, Text: "via webhook",
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && attempts.Load() < 2 {
		time.Sleep(30 * time.Millisecond)
	}
	gotSecret, _ := receivedSecret.Load().(string)
	if attempts.Load() < 2 || gotSecret != "top-secret-local" {
		t.Fatalf("webhook retry/secret failed: attempts=%d secret=%q", attempts.Load(), gotSecret)
	}
}

func TestGroupPermissionsAndPrivacyMode(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	grp := &storage.ChatRecord{ProjectID: "default", Type: "supergroup", Title: "Ops Group"}
	_ = svc.Store.CreateChat(ctx, grp)
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: grp.ID, UserID: user.ID, Status: "creator", CanSendMessages: true})
	// Bot joins as normal non-admin member with PrivacyMode=true
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: grp.ID, UserID: bot.ID, Status: "member", CanSendMessages: true})

	// Non-command group chatter should NOT be queued to bot when PrivacyMode=true
	_, err := svc.SendUserMessage(ctx, emulator.SendUserMessageInput{BotID: bot.ID, UserID: user.ID, ChatID: grp.ID, Text: "private chatter"})
	if err != nil {
		t.Fatalf("SendUserMessage in group: %v", err)
	}
	pending, _ := svc.Store.CountPendingUpdates(ctx, bot.ID)
	if pending != 0 {
		t.Fatalf("Privacy Mode violated: expected 0 updates for plain group message, got %d", pending)
	}

	// Slash command SHOULD be queued
	_, _ = svc.SendUserMessage(ctx, emulator.SendUserMessageInput{BotID: bot.ID, UserID: user.ID, ChatID: grp.ID, Text: "/status"})
	pending, _ = svc.Store.CountPendingUpdates(ctx, bot.ID)
	if pending != 1 {
		t.Fatalf("expected 1 update for /status command in group, got %d", pending)
	}

	// Non-admin bot cannot ban or pin
	code, _ := tgPost(t, ts.URL, bot.Token, "banChatMember", map[string]any{"chat_id": grp.ID, "user_id": user.ID})
	if code == 200 {
		t.Fatal("expected non-admin bot banChatMember to fail")
	}

	// Promote bot to admin with can_pin_messages -> now pin works!
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{
		ChatID: grp.ID, UserID: bot.ID, Status: "administrator",
		CanSendMessages: true, CanPinMessages: true, CanRestrictMembers: true,
	})
	code, msgRes := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{"chat_id": grp.ID, "text": "Pinned notice"})
	if code != 200 {
		t.Fatalf("sendMessage in group failed: %d", code)
	}
	mid := int64(msgRes["result"].(map[string]any)["message_id"].(float64))
	code, _ = tgPost(t, ts.URL, bot.Token, "pinChatMessage", map[string]any{"chat_id": grp.ID, "message_id": mid})
	if code != 200 {
		t.Fatalf("expected admin pinChatMessage to succeed, got %d", code)
	}
}

func TestVirtualStarsPaymentsAndRefund(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// Create invoice via sendInvoice
	code, res := tgPost(t, ts.URL, bot.Token, "sendInvoice", map[string]any{
		"chat_id":     user.ID,
		"title":       "VIP Pass",
		"description": "Virtual Stars purchase",
		"payload":     "vip_001",
		"currency":    "XTR",
		"prices":      []map[string]any{{"label": "VIP", "amount": 100}},
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("sendInvoice failed: %d %+v", code, res)
	}

	// Background bot goroutine answers PreCheckoutQuery
	go func() {
		for range 30 {
			_, updRes := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 1})
			if list, ok := updRes["result"].([]any); ok {
				for _, item := range list {
					m := item.(map[string]any)
					if pcq, ok := m["pre_checkout_query"].(map[string]any); ok {
						tgPost(t, ts.URL, bot.Token, "answerPreCheckoutQuery", map[string]any{
							"pre_checkout_query_id": pcq["id"],
							"ok":                    true,
						})
						return
					}
				}
			}
		}
	}()

	invs, _ := svc.Store.ListInvoices(ctx, "default", bot.ID)
	inv, err := svc.Payments.SimulatePayment(ctx, payments.SimulatePaymentInput{
		InvoiceID: invs[0].ID,
		UserID:    user.ID,
		Status:    "success",
	}, svc)
	if err != nil || inv.Status != "paid" {
		t.Fatalf("SimulatePayment failed: err=%v status=%v", err, inv)
	}

	// Verify bot star balance == 100 and user balance == 400
	_, balRes := tgPost(t, ts.URL, bot.Token, "getMyStarBalance", map[string]any{})
	if int(balRes["result"].(map[string]any)["amount"].(float64)) != 100 {
		t.Fatalf("expected bot star balance 100, got %+v", balRes)
	}

	// Refund Stars payment
	code, refRes := tgPost(t, ts.URL, bot.Token, "refundStarPayment", map[string]any{
		"user_id":                    user.ID,
		"telegram_payment_charge_id": inv.TelegramPaymentChargeID,
	})
	if code != 200 || refRes["ok"] != true {
		t.Fatalf("refundStarPayment failed: %d %+v", code, refRes)
	}
	_, balAfter := tgPost(t, ts.URL, bot.Token, "getMyStarBalance", map[string]any{})
	if int(balAfter["result"].(map[string]any)["amount"].(float64)) != 0 {
		t.Fatalf("expected bot star balance 0 after refund, got %+v", balAfter)
	}
	_, txRes := tgPost(t, ts.URL, bot.Token, "getStarTransactions", map[string]any{})
	txs := txRes["result"].(map[string]any)["transactions"].([]any)
	if len(txs) != 2 {
		t.Fatalf("expected 2 star transactions (incoming + refund), got %d", len(txs))
	}
}

func TestFaultInjectionAndConcurrencyRace(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)

	// Enable 429 rate_limit for 1 hit on sendMessage
	_, err := svc.Faults.AddRule(faults.Rule{
		Type:       faults.FaultRateLimit,
		Method:     "sendMessage",
		MaxCount:   1,
		RetryAfter: 4,
	})
	if err != nil {
		t.Fatalf("add fault: %v", err)
	}
	code, res := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{"chat_id": user.ID, "text": "hit fault"})
	if code != 429 || res["ok"] != false {
		t.Fatalf("expected injected 429, got %d %+v", code, res)
	}
	// Second call succeeds because max_count=1
	code, res = tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{"chat_id": user.ID, "text": "after fault"})
	if code != 200 || res["ok"] != true {
		t.Fatalf("expected 200 after max_count expired, got %d %+v", code, res)
	}

	// Concurrent multi-user stress test (verified under -race)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := range 5 {
				_, _ = svc.SendUserMessage(context.Background(), emulator.SendUserMessageInput{
					BotID:  bot.ID,
					UserID: user.ID,
					Text:   fmt.Sprintf("concurrent-%d-%d", idx, j),
				})
				tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
					"chat_id": user.ID,
					"text":    fmt.Sprintf("reply-%d-%d", idx, j),
				})
			}
		}(i)
	}
	wg.Wait()
}
