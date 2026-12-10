package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerAdvancedTools registers high-signal debugging, blocking wait-for-reply,
// atomic conversation turns, multi-language SDK snippet generation, bot settings,
// user access simulation, webhook replay, and inspector analytics tools.
func (s *Server) registerAdvancedTools() {
	type BotOptIn struct {
		BotID int64 `json:"bot_id,omitempty" jsonschema:"Target bot ID (defaults to active/first bot in project)"`
	}

	// 1. debug_diagnose_bot — Single high-signal diagnostic report for AI coding agents
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "debug_diagnose_bot",
		Description: "Run a comprehensive one-shot diagnostic on a bot: polling vs webhook state, unconsumed updates, recent Telegram API errors with exact root-cause fix hints, failed webhooks, active faults, privacy mode, and chat permissions.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BotOptIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/bots/%d/diagnose", botID), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// 2. bot_wait_for_reply — Deterministic event-bus blocking wait (no flaky sleeps!)
	type WaitReplyIn struct {
		BotID          int64  `json:"bot_id,omitempty" jsonschema:"Target bot ID (defaults to active/first bot)"`
		ChatID         int64  `json:"chat_id,omitempty" jsonschema:"Chat ID to watch (defaults to active user private chat)"`
		AfterMessageID int64  `json:"after_message_id,omitempty" jsonschema:"Only return bot messages strictly newer than this message_id"`
		ContainsText   string `json:"contains_text,omitempty" jsonschema:"Optional case-insensitive substring that must appear in a reply"`
		TimeoutMs      int    `json:"timeout_ms,omitempty" jsonschema:"Maximum wait duration in milliseconds (default 5000, max 30000)"`
		SettleMs       int    `json:"settle_ms,omitempty" jsonschema:"Brief settle delay in ms after first reply to collect multi-message bursts (default 150)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "bot_wait_for_reply",
		Description: "Block deterministically on the live event bus until the bot replies in a chat. Returns replies with extracted inline buttons, rich messages, checklists, invoices, and any API errors.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in WaitReplyIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		chatID := in.ChatID
		if chatID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				chatID = uid
			}
		}
		settle := in.SettleMs
		if settle == 0 {
			settle = 150
		}
		res, err := c.DoJSON(ctx, "POST", fmt.Sprintf("/api/v1/bots/%d/wait-reply", botID), map[string]any{
			"chat_id":          chatID,
			"after_message_id": in.AfterMessageID,
			"contains_text":    in.ContainsText,
			"timeout_ms":       in.TimeoutMs,
			"settle_ms":        settle,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// 3. bot_conversation_turn — Atomic send/click + wait-for-reply + API call/error diff in ONE call
	type ConversationTurnIn struct {
		BotID        int64  `json:"bot_id,omitempty" jsonschema:"Target bot ID (defaults to active/first bot)"`
		UserID       int64  `json:"user_id,omitempty" jsonschema:"Virtual user ID (defaults to active/first user)"`
		ChatID       int64  `json:"chat_id,omitempty" jsonschema:"Target chat ID (defaults to user private chat)"`
		Text         string `json:"text,omitempty" jsonschema:"Message or /command text to send (omit if clicking a button)"`
		ClickMessage int64  `json:"click_message_id,omitempty" jsonschema:"Optional message_id containing inline button to click (auto-detects latest if omitted)"`
		ButtonText   string `json:"button_text,omitempty" jsonschema:"Click an inline button matching this text"`
		CallbackData string `json:"callback_data,omitempty" jsonschema:"Click an inline button matching this callback_data"`
		TimeoutMs    int    `json:"timeout_ms,omitempty" jsonschema:"Wait timeout in ms (default 4000)"`
		SettleMs     int    `json:"settle_ms,omitempty" jsonschema:"Settle window in ms after first reply to collect burst messages (default 150)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "bot_conversation_turn",
		Description: "Perform an atomic conversation turn: send a user message or click an inline button, wait on the live event bus for the bot's reply(s), and return bot_replies, inline_buttons, api_calls, and api_errors in one response.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ConversationTurnIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		userID, err := s.resolveUserID(ctx, c, in.UserID)
		if err != nil {
			return errRes(err)
		}
		chatID := in.ChatID
		if chatID == 0 {
			chatID = userID
		}
		res, err := c.DoJSON(ctx, "POST", fmt.Sprintf("/api/v1/bots/%d/turn", botID), map[string]any{
			"user_id":          userID,
			"chat_id":          chatID,
			"text":             in.Text,
			"click_message_id": in.ClickMessage,
			"button_text":      in.ButtonText,
			"callback_data":    in.CallbackData,
			"timeout_ms":       in.TimeoutMs,
			"settle_ms":        in.SettleMs,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// 4. bot_get_sdk_snippet — Ready-to-run drop-in connection snippet for Rust, Python, JS/TS, Go, C#, Java, Kotlin, Ruby, PHP, curl
	type BotSnippetIn struct {
		BotID    int64  `json:"bot_id,omitempty" jsonschema:"Target bot ID (defaults to active/first bot)"`
		Language string `json:"language" jsonschema:"SDK identifier: rust-teloxide, rust-frankenstein, python-aiogram, python-ptb, python-telebot, js-grammy, js-telegraf, js-ntba, go-tgbotapi, go-telebot, csharp-telegrambot, java-telegrambots, kotlin-ktgbotapi, ruby-telegram, php, or curl"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "bot_get_sdk_snippet",
		Description: "Generate copy-pasteable connection code pre-filled with the sandbox Base URL and bot token for Rust (teloxide, frankenstein), Python, JS/TS, Go, C#, Java, Kotlin, Ruby, PHP, or curl.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BotSnippetIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/bots/%d/snippet", botID)+buildQuery(map[string]string{"lang": in.Language}), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// 5. bot_settings_get / bot_settings_update (Bot API 10.5 settings)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "bot_settings_get",
		Description: "Inspect Bot API 10.5 BotFullInfo and BotSettings (privacy_mode, inline_mode, guest_mode, callback_query_mode, topics).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BotOptIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/bots/%d/settings", botID), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type BotSettingsUpdateIn struct {
		BotID               int64   `json:"bot_id,omitempty" jsonschema:"Target bot ID (defaults to active/first bot)"`
		InlineModeEnabled   *bool   `json:"inline_mode_enabled,omitempty" jsonschema:"Enable/disable inline queries"`
		PrivacyModeEnabled  *bool   `json:"privacy_mode_enabled,omitempty" jsonschema:"Enable/disable Bot Privacy Mode in groups"`
		CanJoinGroups       *bool   `json:"can_join_groups,omitempty" jsonschema:"Allow bot to join groups"`
		HasTopicsEnabled    *bool   `json:"has_topics_enabled,omitempty" jsonschema:"Enable forum topics"`
		HasTopicSidebar     *bool   `json:"has_topic_sidebar,omitempty" jsonschema:"Enable Bot API 10.5 topic sidebar"`
		CallbackQueryMode   *string `json:"callback_query_mode,omitempty" jsonschema:"default or inline_message_id (Bot API 10.5)"`
		GuestModeEnabled    *bool   `json:"guest_mode_enabled,omitempty" jsonschema:"Enable Bot API 10.0 Guest Mode (@mention in groups without membership)"`
		CanConnectBusiness  *bool   `json:"can_connect_to_business,omitempty" jsonschema:"Allow connecting to Telegram Business accounts"`
		InlinePlaceholder   *string `json:"inline_query_placeholder,omitempty" jsonschema:"Inline query input placeholder"`
		NeedsInlineLocation *bool   `json:"needs_inline_query_location,omitempty" jsonschema:"Request location in inline queries"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "bot_settings_update",
		Description: "Update Bot API 10.5 settings on a simulated bot (privacy_mode_enabled, guest_mode_enabled, callback_query_mode, inline_mode_enabled, etc.).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BotSettingsUpdateIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "PUT", fmt.Sprintf("/api/v1/bots/%d/settings", botID), in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// 6. chat_send_command — Clean command helper (/cmd@bot args)
	type SendCommandIn struct {
		BotID            int64  `json:"bot_id,omitempty" jsonschema:"Target bot ID"`
		UserID           int64  `json:"user_id,omitempty" jsonschema:"Virtual user sending the command"`
		ChatID           int64  `json:"chat_id,omitempty" jsonschema:"Chat ID (defaults to user private chat)"`
		Command          string `json:"command" jsonschema:"Command name with or without leading slash (e.g. start, help, buy)"`
		Args             string `json:"args,omitempty" jsonschema:"Optional command arguments (e.g. deep-link start payload)"`
		IncludeBotSuffix bool   `json:"include_bot_suffix,omitempty" jsonschema:"If true, formats as /cmd@botusername for group command testing"`
		WaitForReplyMs   int    `json:"wait_for_reply_ms,omitempty" jsonschema:"If > 0, waits for the bot's reply and returns it atomically"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "chat_send_command",
		Description: "Send a Telegram slash command (e.g. /start payload or /cmd@botusername) and optionally wait for the bot's reply.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SendCommandIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		userID, err := s.resolveUserID(ctx, c, in.UserID)
		if err != nil {
			return errRes(err)
		}
		chatID := in.ChatID
		if chatID == 0 {
			chatID = userID
		}
		cmd := strings.TrimPrefix(strings.TrimSpace(in.Command), "/")
		if cmd == "" {
			return errRes(fmt.Errorf("command is required"))
		}
		text := "/" + cmd
		if in.IncludeBotSuffix {
			if bRes, berr := c.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/bots/%d", botID), nil); berr == nil {
				if bm, ok := bRes["bot"].(map[string]any); ok {
					if uname, ok := bm["username"].(string); ok && uname != "" {
						text += "@" + uname
					}
				}
			}
		}
		if strings.TrimSpace(in.Args) != "" {
			text += " " + strings.TrimSpace(in.Args)
		}
		if in.WaitForReplyMs > 0 {
			res, err := c.DoJSON(ctx, "POST", fmt.Sprintf("/api/v1/bots/%d/turn", botID), map[string]any{
				"user_id":    userID,
				"chat_id":    chatID,
				"text":       text,
				"timeout_ms": in.WaitForReplyMs,
				"settle_ms":  150,
			})
			if err != nil {
				return errRes(err)
			}
			return okRes(res)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/messages/send", map[string]any{
			"project_id": s.projectOrActive(""),
			"bot_id":     botID,
			"user_id":    userID,
			"chat_id":    chatID,
			"text":       text,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// 7. user_set_bot_access — Simulate user blocking bot (403), deactivated user (403), premium, or Star balance
	type UserBotAccessIn struct {
		UserID        int64 `json:"user_id,omitempty" jsonschema:"Virtual user ID (defaults to active user)"`
		BlockedBot    *bool `json:"blocked_bot,omitempty" jsonschema:"If true, bot gets 403 Forbidden: bot was blocked by the user"`
		IsDeactivated *bool `json:"is_deactivated,omitempty" jsonschema:"If true, bot gets 403 Forbidden: user is deactivated"`
		IsPremium     *bool `json:"is_premium,omitempty" jsonschema:"Toggle Telegram Premium status"`
		StarBalance   *int  `json:"star_balance,omitempty" jsonschema:"Set virtual Telegram Stars balance"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "user_set_bot_access",
		Description: "Simulate real Telegram user edge cases: user blocking the bot (403), deleted/deactivated account (403), Telegram Premium status, or virtual Star balance.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UserBotAccessIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		userID, err := s.resolveUserID(ctx, c, in.UserID)
		if err != nil {
			return errRes(err)
		}
		payload := map[string]any{}
		if in.BlockedBot != nil {
			payload["is_banned"] = *in.BlockedBot
		}
		if in.IsDeactivated != nil {
			payload["is_deactivated"] = *in.IsDeactivated
		}
		if in.IsPremium != nil {
			payload["is_premium"] = *in.IsPremium
		}
		if in.StarBalance != nil {
			payload["star_balance"] = *in.StarBalance
		}
		res, err := c.DoJSON(ctx, "PATCH", fmt.Sprintf("/api/v1/users/%d", userID), payload)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// 8. webhook_deliveries_list & 9. webhook_replay
	type WebhookListIn struct {
		BotID int64 `json:"bot_id,omitempty" jsonschema:"Optional bot ID filter"`
		Limit int   `json:"limit,omitempty" jsonschema:"Max deliveries to return (default 30)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "webhook_deliveries_list",
		Description: "Inspect recorded webhook HTTP delivery attempts (status codes, latencies, attempt counts, and error messages).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in WebhookListIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		q := map[string]string{"project_id": s.projectOrActive("")}
		if in.BotID > 0 {
			q["bot_id"] = strconv.FormatInt(in.BotID, 10)
		}
		if in.Limit > 0 {
			q["limit"] = strconv.Itoa(in.Limit)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/webhooks/deliveries"+buildQuery(q), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type WebhookReplayIn struct {
		BotID    int64 `json:"bot_id,omitempty" jsonschema:"Target bot ID (defaults to active/first bot)"`
		UpdateID int64 `json:"update_id,omitempty" jsonschema:"Specific update_id to replay (defaults to latest update)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "webhook_replay",
		Description: "Synchronously re-deliver a past update to the bot's configured webhook URL and return whether delivery succeeded.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in WebhookReplayIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/webhooks/replay", map[string]any{
			"bot_id":    botID,
			"update_id": in.UpdateID,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// 10. inspector_summary — Token-efficient Bot API metrics & error breakdown
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "inspector_summary",
		Description: "Get a compact aggregated summary of Bot API method call counts, latencies, error rates by HTTP code, and active fault rules.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BotOptIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		q := map[string]string{"project_id": s.projectOrActive("")}
		if in.BotID > 0 {
			q["bot_id"] = strconv.FormatInt(in.BotID, 10)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/inspector/summary"+buildQuery(q), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})
}

// registerResources exposes read-only MCP Resources so AI clients can inspect live
// sandbox state directly in context without invoking multiple tools.
func (s *Server) registerResources() {
	jsonResource := func(uri string, payload any) (*mcp.ReadResourceResult, error) {
		b, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{
				URI:      uri,
				MIMEType: "application/json",
				Text:     string(b),
			}},
		}, nil
	}

	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "nero://status",
		Name:        "Nero Sandbox Status",
		Description: "Live status, Base URL, active project, and counts of bots, users, chats, messages, and API errors.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return nil, err
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/status"+buildQuery(map[string]string{"project_id": s.projectOrActive("")}), nil)
		if err != nil {
			return nil, err
		}
		return jsonResource(req.Params.URI, res)
	})

	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "nero://bots",
		Name:        "Simulated Bots",
		Description: "All local simulated Telegram bots in the active project, including local tokens and Base URL.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return nil, err
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/bots"+buildQuery(map[string]string{"project_id": s.projectOrActive("")}), nil)
		if err != nil {
			return nil, err
		}
		res["base_url"] = c.BaseURL
		return jsonResource(req.Params.URI, res)
	})

	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "nero://errors/recent",
		Name:        "Recent API & Webhook Errors",
		Description: "Failed Telegram Bot API requests and failed webhook deliveries in the active project.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return nil, err
		}
		proj := s.projectOrActive("")
		res, err := c.DoJSON(ctx, "GET", "/api/v1/inspector/requests"+buildQuery(map[string]string{
			"project_id": proj,
			"errors":     "true",
			"limit":      "50",
		}), nil)
		if err != nil {
			return nil, err
		}
		return jsonResource(req.Params.URI, res)
	})

	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "nero://inspector/summary",
		Name:        "Bot API Inspector Summary",
		Description: "Aggregated API method call counts, latencies, error codes, and active fault injection rules.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return nil, err
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/inspector/summary"+buildQuery(map[string]string{"project_id": s.projectOrActive("")}), nil)
		if err != nil {
			return nil, err
		}
		return jsonResource(req.Params.URI, res)
	})

	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "nero://sdk-guide",
		Name:        "Multi-Language Bot SDK Connection Guide",
		Description: "Quick reference for pointing Rust (teloxide, frankenstein), Python, JS/TS, Go, C#, Java, Kotlin, Ruby, and PHP bots to Nero Sandbox.",
		MIMEType:    "text/markdown",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		baseURL := "http://127.0.0.1:8787"
		if c, err := s.ensureConnected(ctx); err == nil {
			baseURL = c.BaseURL
		}
		guide := fmt.Sprintf(`# Connecting Any Telegram Bot to Nero Sandbox (%s)

Use tool **bot_get_sdk_snippet** with a language ID for ready-to-paste code pre-filled with your bot token:
- **Rust**: `+"`rust-teloxide`"+` (`+"`Bot::new(token).set_api_url(Url::parse(BASE_URL)?)`"+`), `+"`rust-frankenstein`"+`
- **Python**: `+"`python-aiogram`"+`, `+"`python-ptb`"+`, `+"`python-telebot`"+`
- **JavaScript / TypeScript**: `+"`js-grammy`"+`, `+"`js-telegraf`"+`, `+"`js-ntba`"+`
- **Go**: `+"`go-tgbotapi`"+`, `+"`go-telebot`"+`
- **C# / .NET**: `+"`csharp-telegrambot`"+`
- **Java / Kotlin / Ruby / PHP / curl**: `+"`java-telegrambots`"+`, `+"`kotlin-ktgbotapi`"+`, `+"`ruby-telegram`"+`, `+"`php`"+`, `+"`curl`"+`

Bot API endpoint format: `+"`%s/bot<LOCAL_TOKEN>/<method>`"+` (and `+"`/bot<LOCAL_TOKEN>/test/<method>`"+`).
`, baseURL, baseURL)
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{
				URI:      req.Params.URI,
				MIMEType: "text/markdown",
				Text:     guide,
			}},
		}, nil
	})
}

// registerPrompts exposes reusable MCP Prompt workflows for AI coding agents.
func (s *Server) registerPrompts() {
	s.mcpServer.AddPrompt(&mcp.Prompt{
		Name:        "debug-telegram-bot",
		Title:       "Debug a Telegram Bot Autonomously",
		Description: "Step-by-step workflow to diagnose why a Telegram bot (in Rust, Python, JS/TS, Go, etc.) is failing or not replying in Nero Sandbox.",
		Arguments: []*mcp.PromptArgument{
			{Name: "language", Description: "Bot programming language/framework (e.g. rust-teloxide, python-aiogram, js-grammy, go-telebot)", Required: false},
			{Name: "symptom", Description: "Observed issue (e.g. no reply, 400 parse error, payment failure)", Required: false},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		lang := req.Params.Arguments["language"]
		if lang == "" {
			lang = "your bot's SDK"
		}
		symptom := req.Params.Arguments["symptom"]
		if symptom == "" {
			symptom = "general failure or unexpected response"
		}
		text := fmt.Sprintf(`Debug the Telegram bot (%s) running against Nero Sandbox for symptom: %s.

Follow this deterministic workflow:
1. Call **debug_diagnose_bot** first to inspect polling/webhook state, pending updates, recent API errors (with Telegram root-cause hints), active faults, and privacy mode.
2. If the bot is not connected yet, call **bot_get_sdk_snippet** (language="%s") and verify the bot uses the local Base URL and token.
3. Run an atomic turn with **bot_conversation_turn** (e.g. text="/start") so you receive the bot's replies, inline buttons, API calls, and API errors in one call.
4. For any failed API call, call **api_request_get** to inspect the exact JSON request/response payload.
5. Fix the root cause in bot code, re-run **bot_conversation_turn**, and finish with **assert_no_errors**.`, lang, symptom, lang)
		return &mcp.GetPromptResult{
			Description: "Autonomous Telegram bot debugging workflow in Nero Sandbox",
			Messages: []*mcp.PromptMessage{{
				Role:    mcp.Role("user"),
				Content: &mcp.TextContent{Text: text},
			}},
		}, nil
	})

	s.mcpServer.AddPrompt(&mcp.Prompt{
		Name:        "audit-telegram-production-edge-cases",
		Title:       "Audit Bot Against Strict Production Telegram Edge Cases",
		Description: "Enable Strict Telegram Fidelity Mode and systematically stress-test a bot against real Telegram production pitfalls before shipping.",
		Arguments: []*mcp.PromptArgument{
			{Name: "bot_id", Description: "Optional target bot ID", Required: false},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		botHint := req.Params.Arguments["bot_id"]
		if botHint == "" {
			botHint = "the active bot"
		}
		text := fmt.Sprintf(`Audit %s against real production Telegram edge cases in Nero Sandbox:

1. Call **fidelity_configure** with preset="strict" to enable strict HTML/MarkdownV2 validation, hard byte limits (64B callback_data, 4096-char text), 48h delete window, 60s callback TTL, initiate-DM rule, and token-bucket rate limits.
2. Exercise core flows via **bot_conversation_turn** (/start, inline buttons, rich messages, payments) and inspect any 400/403/429 errors via **debug_diagnose_bot**.
3. Test user blocking the bot: call **user_set_bot_access** (blocked_bot=true), trigger a bot notification, and confirm the bot handles HTTP 403 gracefully without crashing.
4. Test Telegram flood limits: call **fault_enable** (type="rate_limit", retry_after=2, max_count=1) and confirm the bot retries cleanly, then **fault_disable**.
5. Test Group -> Supergroup migration with **chat_migrate_supergroup** and verify the bot handles parameters.migrate_to_chat_id.
6. Report every bug discovered and verify fixes with **inspector_summary** and **assert_no_errors**.`, botHint)
		return &mcp.GetPromptResult{
			Description: "Strict production Telegram edge-case audit playbook",
			Messages: []*mcp.PromptMessage{{
				Role:    mcp.Role("user"),
				Content: &mcp.TextContent{Text: text},
			}},
		}, nil
	})

	s.mcpServer.AddPrompt(&mcp.Prompt{
		Name:        "test-stars-payment-flow",
		Title:       "Verify Virtual Telegram Stars Payment & Refund Flow",
		Description: "End-to-end test plan for Telegram Stars (XTR) invoices, PreCheckoutQuery, SuccessfulPayment, failures, and refunds.",
		Arguments: []*mcp.PromptArgument{
			{Name: "command", Description: "Bot command or button that triggers the invoice (default /buy)", Required: false},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		cmd := req.Params.Arguments["command"]
		if cmd == "" {
			cmd = "/buy"
		}
		text := fmt.Sprintf(`Verify the bot's Telegram Stars (XTR) payment lifecycle safely using Nero Sandbox virtual Stars:

1. Call **bot_conversation_turn** with text="%s" to trigger an invoice.
2. Call **assert_payment** (currency="XTR") to confirm the virtual invoice exists and check **debug_diagnose_bot** for any XTR validation errors (provider_token must be empty, single price item).
3. Test failure path: call **payment_simulate** (status="failed") and verify the bot does NOT grant premium access.
4. Test success path: trigger a fresh invoice, call **payment_simulate** (status="success"), and call **bot_wait_for_reply** to verify activation confirmation.
5. Verify Star balance & ledger via **sandbox_status** and **inspector_summary**, and test **refundStarPayment** if supported by the bot.`, cmd)
		return &mcp.GetPromptResult{
			Description: "Virtual Telegram Stars payment & refund test workflow",
			Messages: []*mcp.PromptMessage{{
				Role:    mcp.Role("user"),
				Content: &mcp.TextContent{Text: text},
			}},
		}, nil
	})
}
