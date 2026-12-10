package emulator

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

// handleBotSubroute dispatches /api/v1/bots/<id>/<action> subroutes cleanly.
func (s *Service) handleBotSubroute(w http.ResponseWriter, r *http.Request, botID int64, action string) {
	switch action {
	case "diagnose":
		s.ctlBotDiagnose(w, r, botID)
	case "wait-reply":
		s.ctlBotWaitReply(w, r, botID)
	case "turn":
		s.ctlBotConversationTurn(w, r, botID)
	case "snippet":
		s.ctlBotSnippet(w, r, botID)
	case "settings":
		s.ctlBotSettings(w, r, botID)
	default:
		writeErr(w, http.StatusNotFound, "unknown bot subroute: "+action)
	}
}

// ctlBotDiagnose produces a single high-signal diagnostic report for AI agents and developers
// explaining why a bot may be misbehaving, failing API calls, or missing updates.
func (s *Service) ctlBotDiagnose(w http.ResponseWriter, r *http.Request, botID int64) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ctx := r.Context()
	bot, err := s.Store.GetBotByID(ctx, botID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bot not found")
		return
	}

	pendingCount, _ := s.Store.CountPendingUpdates(ctx, bot.ID)
	recentUpdates, _ := s.Store.ListUpdates(ctx, bot.ProjectID, bot.ID, 20)
	errLogs, totalErrs, _ := s.Store.ListAPIRequestLogs(ctx, storage.APIRequestFilter{
		ProjectID:  bot.ProjectID,
		BotID:      bot.ID,
		OnlyErrors: true,
		Limit:      25,
	})
	allLogs, totalCalls, _ := s.Store.ListAPIRequestLogs(ctx, storage.APIRequestFilter{
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		Limit:     100,
	})
	whDeliveries, _ := s.Store.ListWebhookDeliveries(ctx, bot.ProjectID, bot.ID, 20)

	var failedWH []storage.WebhookDeliveryRecord
	for _, d := range whDeliveries {
		if !d.Success {
			failedWH = append(failedWH, d)
		}
	}

	// Check active poller state
	s.fidelity.mu.RLock()
	pollerActive := s.fidelity.activePoller[bot.ID]
	s.fidelity.mu.RUnlock()

	var botSt telegram.BotSettings
	_ = json.Unmarshal([]byte(bot.SettingsJSON), &botSt)

	// Build actionable diagnostic hints
	findings := make([]map[string]any, 0)
	if bot.WebhookURL == "" && !pollerActive && pendingCount > 0 {
		findings = append(findings, map[string]any{
			"severity": "warning",
			"code":     "UNCONSUMED_UPDATES_NO_POLLER",
			"message":  fmt.Sprintf("%d pending update(s) queued, no webhook is configured, and no active getUpdates poller is connected.", pendingCount),
			"hint":     fmt.Sprintf("Start your bot process pointing to %s/bot%s or call setWebhook.", s.BaseURL, "<TOKEN>"),
		})
	}
	if bot.WebhookURL != "" && len(failedWH) > 0 {
		findings = append(findings, map[string]any{
			"severity": "error",
			"code":     "WEBHOOK_DELIVERY_FAILURES",
			"message":  fmt.Sprintf("%d recent webhook delivery failure(s) to %s (last error: %s).", len(failedWH), bot.WebhookURL, bot.WebhookLastErrorMessage),
			"hint":     "Verify your local webhook HTTP server is listening, returns HTTP 2xx, and accepts X-Telegram-Bot-Api-Secret-Token if configured.",
		})
	}
	if bot.PrivacyMode {
		findings = append(findings, map[string]any{
			"severity": "info",
			"code":     "PRIVACY_MODE_ENABLED",
			"message":  "Bot Privacy Mode is enabled (Telegram default). Non-admin bots in groups only see /commands, replies to themselves, and @mentions.",
			"hint":     "Promote the bot to group administrator or disable privacy_mode via setMySettings / bot_settings_update to see all group messages.",
		})
	}

	activeFaults := s.Faults.ListRules()
	matchingFaults := make([]any, 0)
	for _, fr := range activeFaults {
		if fr.Enabled && (fr.BotID == 0 || fr.BotID == bot.ID) {
			matchingFaults = append(matchingFaults, fr)
		}
	}
	if len(matchingFaults) > 0 {
		findings = append(findings, map[string]any{
			"severity": "warning",
			"code":     "ACTIVE_FAULTS",
			"message":  fmt.Sprintf("%d fault injection rule(s) currently active on this bot.", len(matchingFaults)),
			"hint":     "Disable fault rules via fault_disable if failures are unexpected.",
		})
	}

	// Categorize recent API errors with Telegram-specific root-cause advice
	errorHints := make([]map[string]any, 0, len(errLogs))
	for _, el := range errLogs {
		errorHints = append(errorHints, map[string]any{
			"id":            el.ID,
			"method":        el.APIMethod,
			"status_code":   el.StatusCode,
			"error_code":    el.ErrorCode,
			"error_message": el.ErrorMessage,
			"hint":          diagnoseTelegramError(el.ErrorCode, el.ErrorMessage, el.APIMethod),
			"created_at":    el.CreatedAt,
		})
	}

	// Check chat memberships so agents can see permission issues immediately
	chats, _ := s.Store.ListChats(ctx, bot.ProjectID)
	memberships := make([]map[string]any, 0)
	for _, ch := range chats {
		if ch.Type == "private" {
			continue
		}
		if m, merr := s.Store.GetChatMember(ctx, ch.ID, bot.ID); merr == nil {
			memberships = append(memberships, map[string]any{
				"chat_id":              ch.ID,
				"title":                ch.Title,
				"type":                 ch.Type,
				"status":               m.Status,
				"can_delete_messages":  m.CanDeleteMessages,
				"can_pin_messages":     m.CanPinMessages,
				"can_restrict_members": m.CanRestrictMembers,
				"can_post_messages":    m.CanPostMessages,
			})
		}
	}

	// Compute last activity timestamp
	var lastAPICall string
	if len(allLogs) > 0 {
		lastAPICall = allLogs[0].CreatedAt.Format(time.RFC3339)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"bot": map[string]any{
			"id":                  bot.ID,
			"username":            bot.Username,
			"first_name":          bot.FirstName,
			"base_url":            s.BaseURL,
			"privacy_mode":        bot.PrivacyMode,
			"can_join_groups":     bot.CanJoinGroups,
			"star_balance":        bot.StarBalance,
			"webhook_url":         bot.WebhookURL,
			"polling_active":      pollerActive,
			"callback_query_mode": botSt.CallbackQueryMode,
			"guest_mode_enabled":  botSt.GuestModeEnabled,
		},
		"health": map[string]any{
			"total_api_calls":          totalCalls,
			"total_api_errors":         totalErrs,
			"pending_updates":          pendingCount,
			"recent_updates_count":     len(recentUpdates),
			"failed_webhook_count":     len(failedWH),
			"active_faults_count":      len(matchingFaults),
			"last_api_call_at":         lastAPICall,
			"strict_telegram_fidelity": s.Fidelity(),
		},
		"findings":                findings,
		"recent_errors":           errorHints,
		"failed_webhooks":         failedWH,
		"active_faults":           matchingFaults,
		"group_channel_relations": memberships,
	})
}

func diagnoseTelegramError(code int, msg, method string) string {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "can't parse entities"):
		return "Malformed HTML or unescaped MarkdownV2 characters (such as '.', '-', '!', '(', ')'). Escape special chars or pass explicit entities."
	case strings.Contains(lower, "button_data_invalid"):
		return "Inline button callback_data exceeds Telegram's 64 UTF-8 byte limit. Use short opaque IDs mapped server-side."
	case strings.Contains(lower, "can't initiate conversation"):
		return "Real Telegram blocks bots from DMing users who haven't sent /start first. Have the user message the bot first."
	case strings.Contains(lower, "bot was blocked by the user"):
		return "User blocked the bot. Catch HTTP 403 and stop scheduling broadcasts to this user."
	case strings.Contains(lower, "terminated by other getupdates"):
		return "Two concurrent getUpdates pollers are running on the same bot token. Stop the duplicate bot instance."
	case strings.Contains(lower, "while webhook is active"):
		return "Call deleteWebhook before switching this bot back to getUpdates long polling."
	case strings.Contains(lower, "message is not modified"):
		return "editMessageText received identical text, entities, and reply_markup. Guard against no-op edits or ignore this 400 error."
	case strings.Contains(lower, "older than 48 hours"):
		return "Telegram forbids bots from deleting messages older than 48 hours in standard chats."
	case strings.Contains(lower, "query is too old"):
		return "answerCallbackQuery was called twice for the same query or after the 60-second TTL expired."
	case strings.Contains(lower, "upgraded to a supergroup"):
		return "Group migrated to a supergroup. Read parameters.migrate_to_chat_id and update your stored chat_id."
	case strings.Contains(lower, "ephemeral"):
		return "Ephemeral messages must be modified via editEphemeralMessage* / deleteEphemeralMessage, not standard edit/delete methods."
	case code == 429:
		return "Hit Telegram flood control. Respect parameters.retry_after / Retry-After header with exponential backoff."
	case code == 404 && strings.Contains(lower, "not implemented"):
		return fmt.Sprintf("Method %q is not emulated in Nero Sandbox (see docs/API_COMPATIBILITY.md).", method)
	case code == 401:
		return "Invalid bot token in /bot<TOKEN>/ path. Fetch the local sandbox token via bot_get_connection_info."
	default:
		return "Inspect request_body and response_body via api_request_get for full details."
	}
}

// extractReplySummary converts stored bot MessageRecords into an LLM-friendly structure
// with extracted inline buttons, rich blocks, checklist, paid media, and invoice metadata.
func extractReplySummary(recs []storage.MessageRecord) ([]map[string]any, []map[string]any) {
	replies := make([]map[string]any, 0, len(recs))
	buttons := make([]map[string]any, 0)
	for _, m := range recs {
		var tm telegram.Message
		_ = json.Unmarshal([]byte(m.PayloadJSON), &tm)
		entry := map[string]any{
			"message_id":   m.MessageID,
			"chat_id":      m.ChatID,
			"text":         m.Text,
			"caption":      m.Caption,
			"media_type":   m.MediaType,
			"file_id":      m.FileID,
			"is_ephemeral": m.IsEphemeral,
			"edited":       m.Edited,
			"deleted":      m.Deleted,
		}
		if tm.RichMessage != nil {
			entry["rich_message"] = tm.RichMessage
		}
		if tm.Widget != nil {
			entry["widget"] = tm.Widget
		}
		if tm.Checklist != nil {
			entry["checklist"] = tm.Checklist
		}
		if tm.PaidMedia != nil {
			entry["paid_media"] = tm.PaidMedia
		}
		if tm.Invoice != nil {
			entry["invoice"] = tm.Invoice
		}
		if tm.Poll != nil {
			entry["poll"] = tm.Poll
		}
		if tm.ReplyMarkup != nil && len(tm.ReplyMarkup.InlineKeyboard) > 0 {
			rowSummary := make([][]map[string]any, 0, len(tm.ReplyMarkup.InlineKeyboard))
			for _, row := range tm.ReplyMarkup.InlineKeyboard {
				rOut := make([]map[string]any, 0, len(row))
				for _, btn := range row {
					bMap := map[string]any{
						"message_id":    m.MessageID,
						"text":          btn.Text,
						"callback_data": btn.CallbackData,
						"url":           btn.URL,
						"pay":           btn.Pay,
					}
					rOut = append(rOut, bMap)
					buttons = append(buttons, bMap)
				}
				rowSummary = append(rowSummary, rOut)
			}
			entry["inline_keyboard"] = rowSummary
		}
		replies = append(replies, entry)
	}
	return replies, buttons
}

// waitForBotReplies subscribes to the event bus and waits deterministically for bot messages
// in chatID with message_id > afterMsgID. If settleMs > 0, waits briefly after the first reply
// so multi-message bursts (e.g. text + invoice) are captured together cleanly.
func (s *Service) waitForBotReplies(ctx context.Context, projectID string, botID, chatID, afterMsgID int64, containsText string, timeoutMs, settleMs int) ([]storage.MessageRecord, bool) {
	if timeoutMs <= 0 {
		timeoutMs = 5000
	}
	if timeoutMs > 30000 {
		timeoutMs = 30000
	}
	if settleMs < 0 {
		settleMs = 0
	}
	if settleMs > 2000 {
		settleMs = 2000
	}

	collect := func() ([]storage.MessageRecord, bool) {
		msgs, _, err := s.Store.ListMessages(ctx, projectID, chatID, "", 200, 0)
		if err != nil {
			return nil, false
		}
		var out []storage.MessageRecord
		matchedText := containsText == ""
		for _, m := range msgs {
			if !m.IsFromBot || m.Deleted {
				continue
			}
			if botID > 0 && m.BotID != botID {
				continue
			}
			if m.MessageID <= afterMsgID {
				continue
			}
			out = append(out, m)
			if containsText != "" && (strings.Contains(strings.ToLower(m.Text), strings.ToLower(containsText)) ||
				strings.Contains(strings.ToLower(m.Caption), strings.ToLower(containsText))) {
				matchedText = true
			}
		}
		return out, len(out) > 0 && matchedText
	}

	evCh, cancel := s.Bus.Subscribe(64)
	defer cancel()

	// Check immediately after subscribing to prevent race condition
	if found, ok := collect(); ok {
		if settleMs > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(settleMs) * time.Millisecond):
			}
			found, _ = collect()
		}
		return found, true
	}

	deadline := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer deadline.Stop()

	for {
		select {
		case <-ctx.Done():
			found, ok := collect()
			return found, ok
		case <-deadline.C:
			found, ok := collect()
			return found, ok
		case ev, open := <-evCh:
			if !open {
				found, ok := collect()
				return found, ok
			}
			if ev.Type != "message_created" && ev.Type != "message_edited" {
				continue
			}
			if chatID != 0 && ev.ChatID != 0 && ev.ChatID != chatID {
				continue
			}
			if found, ok := collect(); ok {
				if settleMs > 0 {
					select {
					case <-ctx.Done():
					case <-time.After(time.Duration(settleMs) * time.Millisecond):
					}
					found, _ = collect()
				}
				return found, true
			}
		}
	}
}

func (s *Service) ctlBotWaitReply(w http.ResponseWriter, r *http.Request, botID int64) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	bot, err := s.Store.GetBotByID(r.Context(), botID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bot not found")
		return
	}
	var req struct {
		ChatID         int64  `json:"chat_id"`
		AfterMessageID int64  `json:"after_message_id"`
		ContainsText   string `json:"contains_text"`
		TimeoutMs      int    `json:"timeout_ms"`
		SettleMs       int    `json:"settle_ms"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	start := time.Now()
	recs, matched := s.waitForBotReplies(r.Context(), bot.ProjectID, bot.ID, req.ChatID, req.AfterMessageID, req.ContainsText, req.TimeoutMs, req.SettleMs)
	replies, buttons := extractReplySummary(recs)
	errLogs, _, _ := s.Store.ListAPIRequestLogs(r.Context(), storage.APIRequestFilter{
		ProjectID:  bot.ProjectID,
		BotID:      bot.ID,
		OnlyErrors: true,
		Limit:      10,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"matched":       matched,
		"reply_count":   len(replies),
		"replies":       replies,
		"buttons":       buttons,
		"recent_errors": errLogs,
		"duration_ms":   time.Since(start).Milliseconds(),
	})
}

func (s *Service) ctlBotConversationTurn(w http.ResponseWriter, r *http.Request, botID int64) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ctx := r.Context()
	bot, err := s.Store.GetBotByID(ctx, botID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bot not found")
		return
	}
	var req struct {
		UserID       int64  `json:"user_id"`
		ChatID       int64  `json:"chat_id"`
		Text         string `json:"text"`
		ClickMessage int64  `json:"click_message_id"`
		ButtonText   string `json:"button_text"`
		CallbackData string `json:"callback_data"`
		TimeoutMs    int    `json:"timeout_ms"`
		SettleMs     int    `json:"settle_ms"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.ChatID == 0 {
		req.ChatID = req.UserID
	}
	if req.TimeoutMs <= 0 {
		req.TimeoutMs = 4000
	}
	if req.SettleMs == 0 {
		req.SettleMs = 150
	}

	// Capture high-water mark before sending action
	var afterMsgID int64
	if existing, _, lerr := s.Store.ListMessages(ctx, bot.ProjectID, req.ChatID, "", 500, 0); lerr == nil {
		for _, m := range existing {
			if m.MessageID > afterMsgID {
				afterMsgID = m.MessageID
			}
		}
	}
	var lastReqID int64
	if prevLogs, _, _ := s.Store.ListAPIRequestLogs(ctx, storage.APIRequestFilter{ProjectID: bot.ProjectID, BotID: bot.ID, Limit: 1}); len(prevLogs) > 0 {
		lastReqID = prevLogs[0].ID
	}

	start := time.Now()
	var actionResult any
	if req.ButtonText != "" || req.CallbackData != "" {
		targetMsgID := req.ClickMessage
		if targetMsgID == 0 {
			// Auto-find the most recent bot message containing a matching button
			if msgs, _, lerr := s.Store.ListMessages(ctx, bot.ProjectID, req.ChatID, "", 100, 0); lerr == nil {
				for i := len(msgs) - 1; i >= 0; i-- {
					if msgs[i].IsFromBot && !msgs[i].Deleted && msgs[i].ReplyMarkupJSON != "" {
						targetMsgID = msgs[i].MessageID
						break
					}
				}
			}
		}
		cb, cerr := s.ClickInlineButton(ctx, ClickButtonInput{
			ProjectID:    bot.ProjectID,
			BotID:        bot.ID,
			UserID:       req.UserID,
			ChatID:       req.ChatID,
			MessageID:    targetMsgID,
			ButtonText:   req.ButtonText,
			CallbackData: req.CallbackData,
		})
		if cerr != nil {
			writeErr(w, http.StatusBadRequest, cerr.Error())
			return
		}
		actionResult = cb
	} else {
		sent, serr := s.SendUserMessage(ctx, SendUserMessageInput{
			ProjectID: bot.ProjectID,
			BotID:     bot.ID,
			UserID:    req.UserID,
			ChatID:    req.ChatID,
			Text:      req.Text,
		})
		if serr != nil {
			writeErr(w, http.StatusBadRequest, serr.Error())
			return
		}
		if sent.MessageID > afterMsgID {
			afterMsgID = sent.MessageID
		}
		actionResult = sent
	}

	recs, matched := s.waitForBotReplies(ctx, bot.ProjectID, bot.ID, req.ChatID, afterMsgID, "", req.TimeoutMs, req.SettleMs)
	replies, buttons := extractReplySummary(recs)

	// Collect API calls & errors recorded strictly during this turn
	recentLogs, _, _ := s.Store.ListAPIRequestLogs(ctx, storage.APIRequestFilter{ProjectID: bot.ProjectID, BotID: bot.ID, Limit: 50})
	turnCalls := make([]storage.APIRequestLog, 0)
	turnErrors := make([]storage.APIRequestLog, 0)
	for _, l := range recentLogs {
		if l.ID > lastReqID {
			turnCalls = append(turnCalls, l)
			if !l.OK {
				turnErrors = append(turnErrors, l)
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"replied":        matched,
		"action":         actionResult,
		"reply_count":    len(replies),
		"bot_replies":    replies,
		"inline_buttons": buttons,
		"api_calls":      turnCalls,
		"api_errors":     turnErrors,
		"duration_ms":    time.Since(start).Milliseconds(),
	})
}

func (s *Service) ctlBotSettings(w http.ResponseWriter, r *http.Request, botID int64) {
	ctx := r.Context()
	bot, err := s.Store.GetBotByID(ctx, botID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bot not found")
		return
	}
	var st telegram.BotSettings
	_ = json.Unmarshal([]byte(bot.SettingsJSON), &st)
	st.PrivacyModeEnabled = bot.PrivacyMode
	st.CanJoinGroups = bot.CanJoinGroups
	st.InlineModeEnabled = bot.SupportsInlineQueries

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"bot_id": bot.ID, "settings": st, "full_info": BotToFullInfo(bot)})
	case http.MethodPut, http.MethodPatch, http.MethodPost:
		var in struct {
			InlineModeEnabled   *bool   `json:"inline_mode_enabled"`
			PrivacyModeEnabled  *bool   `json:"privacy_mode_enabled"`
			CanJoinGroups       *bool   `json:"can_join_groups"`
			HasTopicsEnabled    *bool   `json:"has_topics_enabled"`
			HasTopicSidebar     *bool   `json:"has_topic_sidebar"`
			CallbackQueryMode   *string `json:"callback_query_mode"`
			GuestModeEnabled    *bool   `json:"guest_mode_enabled"`
			CanConnectBusiness  *bool   `json:"can_connect_to_business"`
			InlinePlaceholder   *string `json:"inline_query_placeholder"`
			NeedsInlineLocation *bool   `json:"needs_inline_query_location"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if in.InlineModeEnabled != nil {
			st.InlineModeEnabled = *in.InlineModeEnabled
			bot.SupportsInlineQueries = *in.InlineModeEnabled
		}
		if in.PrivacyModeEnabled != nil {
			st.PrivacyModeEnabled = *in.PrivacyModeEnabled
			bot.PrivacyMode = *in.PrivacyModeEnabled
		}
		if in.CanJoinGroups != nil {
			st.CanJoinGroups = *in.CanJoinGroups
			bot.CanJoinGroups = *in.CanJoinGroups
		}
		if in.HasTopicsEnabled != nil {
			st.HasTopicsEnabled = *in.HasTopicsEnabled
		}
		if in.HasTopicSidebar != nil {
			st.HasTopicSidebar = *in.HasTopicSidebar
		}
		if in.CallbackQueryMode != nil {
			st.CallbackQueryMode = *in.CallbackQueryMode
		}
		if in.GuestModeEnabled != nil {
			st.GuestModeEnabled = *in.GuestModeEnabled
		}
		if in.CanConnectBusiness != nil {
			st.CanConnectBusiness = *in.CanConnectBusiness
		}
		if in.InlinePlaceholder != nil {
			st.InlinePlaceholder = *in.InlinePlaceholder
		}
		if in.NeedsInlineLocation != nil {
			st.NeedsInlineLocation = *in.NeedsInlineLocation
		}
		bot.SettingsJSON = telegram.MustMarshalJSON(st)
		if err := s.Store.UpdateBot(ctx, bot); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"bot_id": bot.ID, "settings": st, "full_info": BotToFullInfo(bot)})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlWebhookReplay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ctx := r.Context()
	var req struct {
		BotID    int64 `json:"bot_id"`
		UpdateID int64 `json:"update_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.BotID == 0 {
		writeErr(w, http.StatusBadRequest, "bot_id is required")
		return
	}
	bot, err := s.Store.GetBotByID(ctx, req.BotID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bot not found")
		return
	}
	if bot.WebhookURL == "" {
		writeErr(w, http.StatusBadRequest, "bot has no webhook_url configured")
		return
	}
	updates, err := s.Store.ListUpdates(ctx, bot.ProjectID, bot.ID, 100)
	if err != nil || len(updates) == 0 {
		writeErr(w, http.StatusNotFound, "no updates found for bot")
		return
	}
	var target *storage.UpdateRecord
	if req.UpdateID > 0 {
		for i := range updates {
			if updates[i].UpdateID == req.UpdateID {
				target = &updates[i]
				break
			}
		}
	} else {
		target = &updates[0]
	}
	if target == nil {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("update %d not found", req.UpdateID))
		return
	}
	deliverErr := s.Webhooks.Deliver(ctx, bot, target)
	if deliverErr != nil {
		writeJSON(w, http.StatusOK, map[string]any{"replayed": true, "success": false, "update_id": target.UpdateID, "error": deliverErr.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"replayed": true, "success": true, "update_id": target.UpdateID})
}

func (s *Service) ctlInspectorSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	proj := r.URL.Query().Get("project_id")
	if proj == "" {
		proj = "default"
	}
	var botID int64
	if bStr := r.URL.Query().Get("bot_id"); bStr != "" {
		botID, _ = strconv.ParseInt(bStr, 10, 64)
	}
	logs, total, err := s.Store.ListAPIRequestLogs(r.Context(), storage.APIRequestFilter{
		ProjectID: proj,
		BotID:     botID,
		Limit:     500,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	type methodStat struct {
		Method  string `json:"method"`
		Calls   int    `json:"calls"`
		Errors  int    `json:"errors"`
		AvgMs   int64  `json:"avg_ms"`
		MaxMs   int64  `json:"max_ms"`
		totalMs int64
	}
	byMethod := map[string]*methodStat{}
	errByCode := map[string]int{}
	totalErrors := 0
	for _, l := range logs {
		ms, ok := byMethod[l.APIMethod]
		if !ok {
			ms = &methodStat{Method: l.APIMethod}
			byMethod[l.APIMethod] = ms
		}
		ms.Calls++
		ms.totalMs += l.DurationMs
		if l.DurationMs > ms.MaxMs {
			ms.MaxMs = l.DurationMs
		}
		if !l.OK {
			ms.Errors++
			totalErrors++
			key := strconv.Itoa(l.StatusCode)
			errByCode[key]++
		}
	}
	methods := make([]methodStat, 0, len(byMethod))
	for _, ms := range byMethod {
		if ms.Calls > 0 {
			ms.AvgMs = ms.totalMs / int64(ms.Calls)
		}
		methods = append(methods, *ms)
	}
	sort.Slice(methods, func(i, j int) bool { return methods[i].Calls > methods[j].Calls })

	writeJSON(w, http.StatusOK, map[string]any{
		"project_id":     proj,
		"total_recorded": total,
		"sampled":        len(logs),
		"total_errors":   totalErrors,
		"errors_by_code": errByCode,
		"by_method":      methods,
		"active_faults":  s.Faults.ListRules(),
	})
}

// ctlBotSnippet returns ready-to-run drop-in SDK connection code for Rust, Python, JS/TS, Go, C#, Java, Kotlin, PHP, Ruby, and curl.
func (s *Service) ctlBotSnippet(w http.ResponseWriter, r *http.Request, botID int64) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	bot, err := s.Store.GetBotByID(r.Context(), botID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bot not found")
		return
	}
	lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	if lang == "" {
		lang = "rust-teloxide"
	}
	snippet, canonical, supported := BuildBotSDKSnippet(lang, s.BaseURL, bot.Token)
	writeJSON(w, http.StatusOK, map[string]any{
		"language":            canonical,
		"bot_id":              bot.ID,
		"bot_username":        bot.Username,
		"base_url":            s.BaseURL,
		"token":               bot.Token,
		"snippet":             snippet,
		"supported_languages": supported,
	})
}

// BuildBotSDKSnippet generates drop-in connection code for major Telegram Bot API SDKs across languages.
func BuildBotSDKSnippet(lang, baseURL, token string) (string, string, []string) {
	supported := []string{
		"rust-teloxide", "rust-frankenstein",
		"python-aiogram", "python-ptb", "python-telebot",
		"js-grammy", "js-telegraf", "js-ntba",
		"go-tgbotapi", "go-telebot",
		"csharp-telegrambot", "java-telegrambots", "kotlin-ktgbotapi",
		"ruby-telegram", "php", "curl",
	}
	base := strings.TrimRight(baseURL, "/")
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "rust", "teloxide", "rust-teloxide":
		return fmt.Sprintf(`// Cargo.toml: teloxide = { version = "0.13", features = ["macros"] }, tokio = { version = "1", features = ["full"] }, url = "2"
use teloxide::prelude::*;
use url::Url;

#[tokio::main]
async fn main() {
    let api_url = Url::parse("%s").expect("valid Nero Sandbox URL");
    let bot = Bot::new("%s").set_api_url(api_url);
    teloxide::repl(bot, |bot: Bot, msg: Message| async move {
        if let Some(text) = msg.text() {
            bot.send_message(msg.chat.id, format!("Echo: {text}")).await?;
        }
        Ok(())
    }).await;
}`, base, token), "rust-teloxide", supported

	case "frankenstein", "rust-frankenstein":
		return fmt.Sprintf(`// Cargo.toml: frankenstein = { version = "0.37", features = ["async-http-client"] }
use frankenstein::client_reqwest::Bot;
use frankenstein::AsyncTelegramApi;

#[tokio::main]
async fn main() {
    let api_url = format!("%s/bot%s");
    let bot = Bot::new_url(&api_url);
    let me = bot.get_me().await.expect("getMe failed");
    println!("Connected to Nero Sandbox as: {:?}", me.result);
}`, base, token), "rust-frankenstein", supported

	case "python", "aiogram", "python-aiogram":
		return fmt.Sprintf(`from aiogram import Bot
from aiogram.client.session.aiohttp import AiohttpSession
from aiogram.client.telegram import TelegramAPIServer

session = AiohttpSession(api=TelegramAPIServer.from_base("%s", is_local=True))
bot = Bot(token="%s", session=session)`, base, token), "python-aiogram", supported

	case "ptb", "python-ptb", "python-telegram-bot":
		return fmt.Sprintf(`from telegram.ext import ApplicationBuilder

app = (
    ApplicationBuilder()
    .token("%s")
    .base_url("%s/bot")
    .base_file_url("%s/file/bot")
    .local_mode(True)
    .build()
)`, token, base, base), "python-ptb", supported

	case "telebot", "python-telebot", "pytelegrambotapi":
		return fmt.Sprintf(`import telebot
from telebot import apihelper

apihelper.API_URL = "%s/bot{0}/{1}"
apihelper.FILE_URL = "%s/file/bot{0}/{1}"
bot = telebot.TeleBot("%s")`, base, base, token), "python-telebot", supported

	case "js", "ts", "grammy", "js-grammy":
		return fmt.Sprintf(`import { Bot } from "grammy";

const bot = new Bot("%s", {
  client: { apiRoot: "%s" },
});`, token, base), "js-grammy", supported

	case "telegraf", "js-telegraf":
		return fmt.Sprintf(`import { Telegraf } from "telegraf";

const bot = new Telegraf("%s", {
  telegram: { apiRoot: "%s" },
});`, token, base), "js-telegraf", supported

	case "ntba", "js-ntba", "node-telegram-bot-api":
		return fmt.Sprintf(`const TelegramBot = require("node-telegram-bot-api");

const bot = new TelegramBot("%s", {
  polling: true,
  baseApiUrl: "%s",
});`, token, base), "js-ntba", supported

	case "go", "go-tgbotapi", "go-telegram-bot-api":
		return fmt.Sprintf(`bot, err := tgbotapi.NewBotAPIWithAPIEndpoint("%s", "%s/bot%%s/%%s")`, token, base), "go-tgbotapi", supported

	case "go-telebot", "telebot-go":
		return fmt.Sprintf(`bot, err := tele.NewBot(tele.Settings{
    URL:    "%s",
    Token:  "%s",
    Poller: &tele.LongPoller{Timeout: 10 * time.Second},
})`, base, token), "go-telebot", supported

	case "csharp", "c#", "dotnet", "csharp-telegrambot":
		return fmt.Sprintf(`using Telegram.Bot;

var options = new TelegramBotClientOptions("%s", baseUrl: "%s");
var bot = new TelegramBotClient(options);
var me = await bot.GetMe();`, token, base), "csharp-telegrambot", supported

	case "java", "java-telegrambots":
		return fmt.Sprintf(`import org.telegram.telegrambots.client.okhttp.OkHttpTelegramClient;
import org.telegram.telegrambots.meta.TelegramUrl;

TelegramUrl neroUrl = new TelegramUrl("http", "127.0.0.1", 8787, false);
var client = new OkHttpTelegramClient("%s", neroUrl);`, token), "java-telegrambots", supported

	case "kotlin", "kotlin-ktgbotapi":
		return fmt.Sprintf(`import dev.inmo.tgbotapi.bot.ktor.telegramBot
import dev.inmo.tgbotapi.utils.TelegramAPIUrlsKeeper

val bot = telegramBot(TelegramAPIUrlsKeeper("%s", hostUrl = "%s"))`, token, base), "kotlin-ktgbotapi", supported

	case "ruby", "ruby-telegram":
		return fmt.Sprintf(`require "telegram/bot"

Telegram::Bot::Client.run("%s", url: "%s") do |bot|
  bot.listen { |msg| bot.api.send_message(chat_id: msg.chat.id, text: "Echo: #{msg.text}") }
end`, token, base), "ruby-telegram", supported

	case "php":
		return fmt.Sprintf(`$base = "%s/bot%s";
$resp = file_get_contents("$base/getMe");`, base, token), "php", supported

	default:
		return fmt.Sprintf(`curl -sS "%s/bot%s/getMe" | jq`, base, token), "curl", supported
	}
}
