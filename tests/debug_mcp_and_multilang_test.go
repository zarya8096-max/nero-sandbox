package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zarya8096-max/nero-sandbox/internal/emulator"
	mcpserver "github.com/zarya8096-max/nero-sandbox/internal/mcp"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
)

func TestBugFixes_TestDCPathsDoubleSlashNegativeOffsetInlineEditAndPrivacyMention(t *testing.T) {
	svc, ts, bot, user := setupTestServer(t)
	ctx := context.Background()

	// 1. Telegram Test DC path (/bot<TOKEN>/test/getMe) & double-slash (//bot<TOKEN>/getMe)
	for _, path := range []string{
		fmt.Sprintf("/bot%s/test/getMe", bot.Token),
		fmt.Sprintf("//bot%s/getMe", bot.Token),
	} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s failed: %v", path, err)
		}
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if resp.StatusCode != 200 || body["ok"] != true {
			t.Fatalf("expected 200 ok=true for %s, got %d %+v", path, resp.StatusCode, body)
		}
	}

	// 2. Formatting-only editMessageText ("Hello" -> "<b>Hello</b>" with HTML) must NOT fail with "message is not modified"
	code, mRes := tgPost(t, ts.URL, bot.Token, "sendMessage", map[string]any{
		"chat_id": user.ID,
		"text":    "Hello",
	})
	if code != 200 {
		t.Fatalf("sendMessage failed: %d", code)
	}
	msgID := int64(mRes["result"].(map[string]any)["message_id"].(float64))

	code, editRes := tgPost(t, ts.URL, bot.Token, "editMessageText", map[string]any{
		"chat_id":    user.ID,
		"message_id": msgID,
		"parse_mode": "HTML",
		"text":       "<b>Hello</b>",
	})
	if code != 200 || editRes["ok"] != true {
		t.Fatalf("formatting-only editMessageText failed: %d %+v", code, editRes)
	}

	// 3. inline_message_id edit returns result=true per Bot API spec
	inlineID := fmt.Sprintf("im_%d_%d", user.ID, msgID)
	code, inlRes := tgPost(t, ts.URL, bot.Token, "editMessageText", map[string]any{
		"inline_message_id": inlineID,
		"text":              "Edited via inline_message_id",
	})
	if code != 200 || inlRes["result"] != true {
		t.Fatalf("editMessageText via inline_message_id failed: %d %+v", code, inlRes)
	}

	// 4. Negative offset in getUpdates keeps only the last -offset updates and forgets older ones
	for i := 1; i <= 3; i++ {
		if _, err := svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
			ProjectID: bot.ProjectID,
			BotID:     bot.ID,
			UserID:    user.ID,
			ChatID:    user.ID,
			Text:      fmt.Sprintf("msg-%d", i),
		}); err != nil {
			t.Fatalf("SendUserMessage %d failed: %v", i, err)
		}
	}
	code, uRes := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"offset": -1, "timeout": 0})
	if code != 200 {
		t.Fatalf("getUpdates(offset=-1) failed: %d %+v", code, uRes)
	}
	upds := uRes["result"].([]any)
	if len(upds) != 1 {
		t.Fatalf("expected exactly 1 update for offset=-1, got %d: %+v", len(upds), upds)
	}
	lastMsg := upds[0].(map[string]any)["message"].(map[string]any)["text"].(string)
	if lastMsg != "msg-3" {
		t.Fatalf("expected last message 'msg-3', got %q", lastMsg)
	}
	// Acknowledge it cleanly
	lastID := int64(upds[0].(map[string]any)["update_id"].(float64))
	_, _ = tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"offset": lastID + 1, "timeout": 0})

	// 5. Privacy Mode @botusername mention IS delivered to a non-admin group member bot
	grp := &storage.ChatRecord{ProjectID: bot.ProjectID, Type: "supergroup", Title: "Privacy Mention Group"}
	_ = svc.Store.CreateChat(ctx, grp)
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: grp.ID, UserID: user.ID, Status: "member", CanSendMessages: true})
	_ = svc.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{ChatID: grp.ID, UserID: bot.ID, Status: "member", CanSendMessages: true})

	// Plain chat without mention must NOT be delivered (privacy_mode=true)
	_, _ = svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		ProjectID: bot.ProjectID, BotID: bot.ID, UserID: user.ID, ChatID: grp.ID, Text: "normal chatter",
	})
	// Mentioning @botusername MUST be delivered
	_, _ = svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
		ProjectID: bot.ProjectID, BotID: bot.ID, UserID: user.ID, ChatID: grp.ID, Text: "hey @" + bot.Username + " status?",
	})
	_, gUpd := tgPost(t, ts.URL, bot.Token, "getUpdates", map[string]any{"timeout": 0})
	gList := gUpd["result"].([]any)
	if len(gList) != 1 {
		t.Fatalf("expected only @mention update in privacy mode, got %d: %+v", len(gList), gList)
	}
}

func TestLinuxServerSecurity_AllowedHostsAndAdminAuthToken(t *testing.T) {
	cfg := security.DefaultConfig()
	cfg.BindHost = "127.0.0.1"
	cfg.AllowedHosts = []string{"sandbox.internal.example.com"}
	cfg.AdminAuthToken = "super-secret-server-token"

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	handler := security.LocalGuardMiddlewareWithConfig(cfg, inner)

	// 1. Disallowed Host header -> 403 DNS rebinding block
	req := httptest.NewRequest(http.MethodGet, "http://evil.attacker.com/api/v1/bots", nil)
	req.Host = "evil.attacker.com"
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed host, got %d", rr.Code)
	}

	// 2. Allowed reverse-proxy Host without auth token -> 401 on /api/v1/bots
	req = httptest.NewRequest(http.MethodGet, "http://sandbox.internal.example.com/api/v1/bots", nil)
	req.Host = "sandbox.internal.example.com"
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when auth token missing, got %d", rr.Code)
	}

	// 3. Health probe works even without token
	req = httptest.NewRequest(http.MethodGet, "http://sandbox.internal.example.com/api/v1/health", nil)
	req.Host = "sandbox.internal.example.com"
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on health check, got %d", rr.Code)
	}

	// 4. Valid Bearer token -> 200 OK
	req = httptest.NewRequest(http.MethodGet, "http://sandbox.internal.example.com/api/v1/bots", nil)
	req.Host = "sandbox.internal.example.com"
	req.Header.Set("Authorization", "Bearer super-secret-server-token")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid Bearer token, got %d", rr.Code)
	}
}

func TestMCPAdvanced_DiagnoseTurnSnippetsResourcesAndPrompts(t *testing.T) {
	dir := t.TempDir()
	srv := mcpserver.NewServer(mcpserver.Options{
		DataDir:   dir,
		Host:      "127.0.0.1",
		Port:      0,
		AutoStart: false,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := srv.MCPServer().Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-ai-agent", Version: "1.0"}, nil)
	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer clientSession.Close()

	callTool := func(name string, args map[string]any) map[string]any {
		t.Helper()
		res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("CallTool %s error: %v", name, err)
		}
		if res.IsError {
			t.Fatalf("CallTool %s returned tool error: %+v", name, res.Content)
		}
		if len(res.Content) == 0 {
			return map[string]any{}
		}
		tc, ok := res.Content[0].(*mcp.TextContent)
		if !ok {
			return map[string]any{}
		}
		var out map[string]any
		_ = json.Unmarshal([]byte(tc.Text), &out)
		return out
	}

	// 1. Start sandbox & inspect Rust teloxide SDK snippet
	startRes := callTool("sandbox_start", map[string]any{})
	baseURL := startRes["base_url"].(string)
	defer callTool("sandbox_stop", map[string]any{})

	snipRes := callTool("bot_get_sdk_snippet", map[string]any{"language": "rust-teloxide"})
	if snipRes["language"] != "rust-teloxide" || !strings.Contains(snipRes["snippet"].(string), "set_api_url") {
		t.Fatalf("unexpected rust-teloxide snippet: %+v", snipRes)
	}
	token := snipRes["token"].(string)

	// 2. Launch a simulated bot goroutine (mimics a Rust/Python/Go bot polling getUpdates)
	botCtx, stopBot := context.WithCancel(ctx)
	defer stopBot()
	go func() {
		var offset int64
		hc := &http.Client{Timeout: 5 * time.Second}
		for {
			select {
			case <-botCtx.Done():
				return
			default:
			}
			body, _ := json.Marshal(map[string]any{"offset": offset, "timeout": 1})
			req, _ := http.NewRequestWithContext(botCtx, "POST", fmt.Sprintf("%s/bot%s/getUpdates", baseURL, token), bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			resp, err := hc.Do(req)
			if err != nil {
				return
			}
			var uResp struct {
				Result []struct {
					UpdateID int64 `json:"update_id"`
					Message  *struct {
						Chat struct {
							ID int64 `json:"id"`
						} `json:"chat"`
						Text string `json:"text"`
					} `json:"message"`
				} `json:"result"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&uResp)
			resp.Body.Close()
			for _, u := range uResp.Result {
				offset = u.UpdateID + 1
				if u.Message != nil {
					if u.Message.Text == "/badhtml" {
						// Intentionally trigger 400 can't parse entities for diagnostic test
						p, _ := json.Marshal(map[string]any{"chat_id": u.Message.Chat.ID, "parse_mode": "HTML", "text": "<b>broken"})
						r, _ := http.Post(fmt.Sprintf("%s/bot%s/sendMessage", baseURL, token), "application/json", bytes.NewReader(p))
						if r != nil {
							r.Body.Close()
						}
						continue
					}
					p, _ := json.Marshal(map[string]any{
						"chat_id": u.Message.Chat.ID,
						"text":    "Bot heard: " + u.Message.Text,
						"reply_markup": map[string]any{
							"inline_keyboard": [][]map[string]any{{{"text": "Confirm", "callback_data": "ok_1"}}},
						},
					})
					r, _ := http.Post(fmt.Sprintf("%s/bot%s/sendMessage", baseURL, token), "application/json", bytes.NewReader(p))
					if r != nil {
						r.Body.Close()
					}
				}
			}
		}
	}()

	// 3. Test atomic bot_conversation_turn
	turn := callTool("bot_conversation_turn", map[string]any{
		"text":       "/start",
		"timeout_ms": 4000,
	})
	if turn["replied"] != true {
		t.Fatalf("expected bot_conversation_turn replied=true, got %+v", turn)
	}
	replies := turn["bot_replies"].([]any)
	if len(replies) == 0 || !strings.Contains(replies[0].(map[string]any)["text"].(string), "Bot heard: /start") {
		t.Fatalf("unexpected bot_replies: %+v", replies)
	}
	btns := turn["inline_buttons"].([]any)
	if len(btns) != 1 || btns[0].(map[string]any)["callback_data"] != "ok_1" {
		t.Fatalf("expected extracted inline button ok_1, got %+v", btns)
	}

	// 4. Trigger HTML error & verify debug_diagnose_bot returns Telegram root-cause hint
	_ = callTool("chat_send_command", map[string]any{"command": "badhtml"})
	time.Sleep(350 * time.Millisecond)

	diag := callTool("debug_diagnose_bot", map[string]any{})
	recentErrs := diag["recent_errors"].([]any)
	if len(recentErrs) == 0 {
		t.Fatalf("expected debug_diagnose_bot to surface HTML parse error, got %+v", diag)
	}
	firstHint := recentErrs[0].(map[string]any)["hint"].(string)
	if !strings.Contains(firstHint, "HTML") {
		t.Fatalf("expected HTML diagnostic hint, got %q", firstHint)
	}

	// 5. Verify bot_settings_update + bot_settings_get + inspector_summary + user_set_bot_access
	_ = callTool("bot_settings_update", map[string]any{"guest_mode_enabled": true, "callback_query_mode": "inline_message_id"})
	stRes := callTool("bot_settings_get", map[string]any{})
	if stRes["settings"].(map[string]any)["guest_mode_enabled"] != true {
		t.Fatalf("expected guest_mode_enabled=true, got %+v", stRes)
	}

	sumRes := callTool("inspector_summary", map[string]any{})
	if int(sumRes["total_recorded"].(float64)) == 0 {
		t.Fatalf("expected non-zero inspector_summary calls, got %+v", sumRes)
	}

	_ = callTool("user_set_bot_access", map[string]any{"blocked_bot": true})

	// 6. Verify MCP Resources (nero://status, nero://sdk-guide)
	resList, err := clientSession.ListResources(ctx, nil)
	if err != nil || len(resList.Resources) < 4 {
		t.Fatalf("expected >=4 MCP resources, err=%v count=%d", err, len(resList.Resources))
	}
	sdkRes, err := clientSession.ReadResource(ctx, &mcp.ReadResourceParams{URI: "nero://sdk-guide"})
	if err != nil || len(sdkRes.Contents) == 0 || !strings.Contains(sdkRes.Contents[0].Text, "rust-teloxide") {
		t.Fatalf("failed reading nero://sdk-guide resource: err=%v contents=%+v", err, sdkRes)
	}

	// 7. Verify MCP Prompts (debug-telegram-bot, audit-telegram-production-edge-cases, test-stars-payment-flow)
	prList, err := clientSession.ListPrompts(ctx, nil)
	if err != nil || len(prList.Prompts) < 3 {
		t.Fatalf("expected >=3 MCP prompts, err=%v count=%d", err, len(prList.Prompts))
	}
	prRes, err := clientSession.GetPrompt(ctx, &mcp.GetPromptParams{
		Name:      "debug-telegram-bot",
		Arguments: map[string]string{"language": "rust-teloxide", "symptom": "400 parse error"},
	})
	if err != nil || len(prRes.Messages) == 0 {
		t.Fatalf("GetPrompt failed: err=%v", err)
	}
}

func TestCLI_ServeRefusesRemoteWithoutOptIn(t *testing.T) {
	cmd := exec.Command("go", "run", "../cmd/nero", "serve", "--host", "0.0.0.0", "--port", "0")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected non-zero exit when binding 0.0.0.0 without --allow-remote, got success: %s", string(out))
	}
	if !strings.Contains(string(out), "--allow-remote") {
		t.Fatalf("expected helpful --allow-remote message, got: %s", string(out))
	}
}
