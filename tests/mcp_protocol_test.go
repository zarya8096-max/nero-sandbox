package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	mcpserver "github.com/zarya8096-max/nero-sandbox/internal/mcp"
)

func TestMCPProtocolFullAgentWorkflow(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	srv := mcpserver.NewServer(mcpserver.Options{
		DataDir:   t.TempDir(),
		Host:      "127.0.0.1",
		Port:      0, // ephemeral local port
		AutoStart: false,
	})

	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.MCPServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect mcp server: %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-ai-agent", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect mcp client: %v", err)
	}
	defer session.Close()

	// 1. Verify tools list & JSON schemas
	toolsRes, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(toolsRes.Tools) < 35 {
		t.Fatalf("expected at least 35 MCP tools, got %d", len(toolsRes.Tools))
	}

	callTool := func(name string, args map[string]any) map[string]any {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("CallTool(%s) protocol error: %v", name, err)
		}
		if res.IsError {
			t.Fatalf("CallTool(%s) returned tool error: %+v", name, res.Content)
		}
		if len(res.Content) == 0 {
			return map[string]any{}
		}
		txt := res.Content[0].(*mcp.TextContent).Text
		var out map[string]any
		if err := json.Unmarshal([]byte(txt), &out); err != nil {
			t.Fatalf("CallTool(%s) invalid JSON: %v (%s)", name, err, txt)
		}
		return out
	}

	// 2. Agent starts sandbox & creates bot + user
	startRes := callTool("sandbox_start", map[string]any{})
	baseURL := startRes["base_url"].(string)

	botRes := callTool("bot_create", map[string]any{"username": "agent_shop_bot", "first_name": "AgentShop"})
	botMap := botRes["bot"].(map[string]any)
	botToken := botMap["token"].(string)
	botID := int64(botMap["id"].(float64))

	userRes := callTool("user_create", map[string]any{"username": "mcp_buyer", "first_name": "Buyer", "star_balance": 300})
	userID := int64(userRes["id"].(float64))

	// 3. Spin up a real in-process bot reacting to /start, button click, and Stars payment
	botStop := make(chan struct{})
	defer close(botStop)
	go func() {
		var offset int64
		api := fmt.Sprintf("%s/bot%s", baseURL, botToken)
		post := func(method string, payload any) map[string]any {
			b, _ := json.Marshal(payload)
			r, err := http.Post(api+"/"+method, "application/json", bytes.NewReader(b))
			if err != nil {
				return nil
			}
			defer r.Body.Close()
			var m map[string]any
			_ = json.NewDecoder(r.Body).Decode(&m)
			return m
		}
		for {
			select {
			case <-botStop:
				return
			default:
			}
			res := post("getUpdates", map[string]any{"offset": offset, "timeout": 1})
			if res == nil || res["ok"] != true {
				continue
			}
			for _, raw := range res["result"].([]any) {
				u := raw.(map[string]any)
				uid := int64(u["update_id"].(float64))
				if uid >= offset {
					offset = uid + 1
				}
				if pcq, ok := u["pre_checkout_query"].(map[string]any); ok {
					post("answerPreCheckoutQuery", map[string]any{"pre_checkout_query_id": pcq["id"], "ok": true})
				} else if cb, ok := u["callback_query"].(map[string]any); ok {
					post("answerCallbackQuery", map[string]any{"callback_query_id": cb["id"], "text": "Sending invoice"})
					cid := cb["message"].(map[string]any)["chat"].(map[string]any)["id"]
					post("sendInvoice", map[string]any{
						"chat_id": cid, "title": "Pro Plan", "description": "Monthly", "payload": "pro_1",
						"currency": "XTR", "prices": []map[string]any{{"label": "Pro", "amount": 50}},
					})
				} else if msg, ok := u["message"].(map[string]any); ok {
					cid := msg["chat"].(map[string]any)["id"]
					if _, paid := msg["successful_payment"]; paid {
						post("sendMessage", map[string]any{"chat_id": cid, "text": "Subscription activated!"})
					} else if msg["text"] == "/start" {
						post("sendMessage", map[string]any{
							"chat_id": cid,
							"text":    "Welcome to Agent Shop!",
							"reply_markup": map[string]any{
								"inline_keyboard": [][]map[string]any{{{"text": "Buy Subscription", "callback_data": "buy"}}},
							},
						})
					}
				}
			}
		}
	}()

	// 4. Agent drives the entire bot test via MCP tools
	callTool("message_send", map[string]any{"bot_id": botID, "user_id": userID, "text": "/start"})

	assertMsg := callTool("assert_message", map[string]any{"chat_id": userID, "text": "Welcome", "from_bot_only": true, "timeout_ms": 4000})
	if assertMsg["passed"] != true {
		t.Fatalf("assert_message Welcome failed: %+v", assertMsg)
	}

	btns := callTool("button_list", map[string]any{"chat_id": userID})
	btnList := btns["buttons"].([]any)
	if len(btnList) == 0 {
		t.Fatalf("expected inline buttons, got %+v", btns)
	}
	firstBtn := btnList[0].(map[string]any)
	callTool("button_click", map[string]any{
		"bot_id":      botID,
		"user_id":     userID,
		"chat_id":     userID,
		"message_id":  int64(firstBtn["message_id"].(float64)),
		"button_text": "Buy Subscription",
	})

	assertInv := callTool("assert_payment", map[string]any{"currency": "XTR", "timeout_ms": 4000})
	if assertInv["passed"] != true {
		t.Fatalf("assert_payment invoice_exists failed: %+v", assertInv)
	}

	callTool("payment_simulate", map[string]any{"user_id": userID, "status": "success"})

	assertAct := callTool("assert_message", map[string]any{"chat_id": userID, "text": "Subscription activated", "from_bot_only": true, "timeout_ms": 4000})
	if assertAct["passed"] != true {
		t.Fatalf("assert_message Subscription activated failed: %+v", assertAct)
	}

	assertNoErr := callTool("assert_no_errors", map[string]any{"bot_id": botID})
	if assertNoErr["passed"] != true {
		t.Fatalf("expected zero API errors, got %+v", assertNoErr)
	}

	// 5. Verify destructive reset guard requires confirm=true
	badReset, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "sandbox_reset", Arguments: map[string]any{"confirm": false}})
	if err != nil || !badReset.IsError {
		t.Fatalf("expected sandbox_reset without confirm=true to return IsError=true")
	}

	callTool("sandbox_stop", map[string]any{})
}
