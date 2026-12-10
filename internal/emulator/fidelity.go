package emulator

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/inspector"
	"github.com/zarya8096-max/nero-sandbox/internal/ratelimit"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

// FidelityConfig controls strict real-Telegram behavioral rules so bots hit the exact same bugs
// inside Nero Sandbox that they would encounter on api.telegram.org.
type FidelityConfig struct {
	ParseModeStrict               bool `json:"parse_mode_strict"`                // Strict HTML / MarkdownV2 / Markdown validation
	EnforceLimits                 bool `json:"enforce_limits"`                   // 64B callback_data, 1024 caption, XTR single-price/empty provider_token, etc.
	EnforceInitiateRule           bool `json:"enforce_initiate_rule"`            // 403 if bot messages user who never started the bot
	Enforce48hDeleteWindow        bool `json:"enforce_48h_delete_window"`        // 400 deleteMessage on messages older than 48h
	EnforceAllowedUpdatesDefaults bool `json:"enforce_allowed_updates_defaults"` // Exclude chat_member/message_reaction unless explicitly opted-in
	EnforceConcurrentPollerLock   bool `json:"enforce_concurrent_poller_lock"`   // 409 Conflict on simultaneous getUpdates for same bot
	EnforceCallbackTTL            bool `json:"enforce_callback_ttl"`             // 400 on expired (>60s) or already-answered callback_query
	CallbackTTLSeconds            int  `json:"callback_ttl_seconds"`             // Default 60s
	EnforceReplyTargetExists      bool `json:"enforce_reply_target_exists"`      // 400 if reply_to_message_id missing/deleted unless allow_sending_without_reply
	EnforceEditOwnershipAndType   bool `json:"enforce_edit_ownership_and_type"`  // Only edit own messages; editMessageText fails on media-only messages
	EnforcePerBotFileID           bool `json:"enforce_per_bot_file_id"`          // Bot B cannot use Bot A's file_id
	EnforceRateLimits             bool `json:"enforce_rate_limits"`              // Realistic 30/s global, 1/s private, 20/min group FloodWait (429)
	Realistic64BitIDs             bool `json:"realistic_64bit_ids"`              // Generate >2^31-1 user IDs (5,000,000,001+) to catch int32 overflows
	LocalBotAPIServerMode         bool `json:"local_bot_api_server_mode"`        // false = Cloud limits (10/50/20MB), true = Local Bot API limits (2000MB)
}

// DefaultFidelityConfig returns strict-by-default rules that catch real Telegram bugs while keeping
// rate-limiting and initiate-rule opt-in so basic smoke tests & benchmarks run smoothly until enabled.
func DefaultFidelityConfig() FidelityConfig {
	return FidelityConfig{
		ParseModeStrict:               true,
		EnforceLimits:                 true,
		EnforceInitiateRule:           false,
		Enforce48hDeleteWindow:        true,
		EnforceAllowedUpdatesDefaults: true,
		EnforceConcurrentPollerLock:   true,
		EnforceCallbackTTL:            true,
		CallbackTTLSeconds:            60,
		EnforceReplyTargetExists:      true,
		EnforceEditOwnershipAndType:   true,
		EnforcePerBotFileID:           true,
		EnforceRateLimits:             false,
		Realistic64BitIDs:             false,
		LocalBotAPIServerMode:         false,
	}
}

// StrictTelegramFidelityConfig enables EVERY real-Telegram constraint including rate limits,
// conversation initiation lock, and 64-bit user IDs.
func StrictTelegramFidelityConfig() FidelityConfig {
	cfg := DefaultFidelityConfig()
	cfg.EnforceInitiateRule = true
	cfg.EnforceRateLimits = true
	cfg.Realistic64BitIDs = true
	return cfg
}

// DefaultExcludedUpdates lists updates that real Telegram does NOT send unless explicitly requested in allowed_updates.
var DefaultExcludedUpdates = map[string]bool{
	"chat_member":            true,
	"message_reaction":       true,
	"message_reaction_count": true,
}

type fidelityState struct {
	mu           sync.RWMutex
	cfg          FidelityConfig
	activePoller map[int64]bool
}

func newFidelityState(cfg FidelityConfig) *fidelityState {
	if cfg.CallbackTTLSeconds <= 0 {
		cfg.CallbackTTLSeconds = 60
	}
	return &fidelityState{
		cfg:          cfg,
		activePoller: make(map[int64]bool),
	}
}

func (s *Service) Fidelity() FidelityConfig {
	s.fidelity.mu.RLock()
	defer s.fidelity.mu.RUnlock()
	return s.fidelity.cfg
}

func (s *Service) SetFidelity(cfg FidelityConfig) {
	if cfg.CallbackTTLSeconds <= 0 {
		cfg.CallbackTTLSeconds = 60
	}
	s.fidelity.mu.Lock()
	s.fidelity.cfg = cfg
	s.fidelity.mu.Unlock()

	rlCfg := s.RateLimiter.Config()
	rlCfg.Enabled = cfg.EnforceRateLimits
	s.RateLimiter.SetConfig(rlCfg)
}

func (s *Service) tryAcquirePoller(botID int64) (bool, func()) {
	s.fidelity.mu.Lock()
	if !s.fidelity.cfg.EnforceConcurrentPollerLock {
		s.fidelity.mu.Unlock()
		return true, func() {}
	}
	if s.fidelity.activePoller[botID] {
		s.fidelity.mu.Unlock()
		return false, func() {}
	}
	s.fidelity.activePoller[botID] = true
	s.fidelity.mu.Unlock()

	return true, func() {
		s.fidelity.mu.Lock()
		delete(s.fidelity.activePoller, botID)
		s.fidelity.mu.Unlock()
	}
}

// ExecuteWebhookReply runs a Bot API method returned in a webhook's HTTP 200 JSON body.
func (s *Service) ExecuteWebhookReply(ctx context.Context, bot *storage.BotRecord, method string, params map[string]any) {
	start := time.Now()
	realParams := &apiRequestParams{
		values: params,
		raw:    telegram.MustMarshalJSON(params),
	}
	status, resp := s.dispatchBotMethod(ctx, bot, method, realParams)
	respBytes, _ := json.Marshal(resp)
	chatID, _ := realParams.getInt64("chat_id")
	s.Inspector.Record(ctx, inspector.RecordEntry{
		ProjectID:    bot.ProjectID,
		BotID:        bot.ID,
		BotToken:     bot.Token,
		ChatID:       chatID,
		HTTPMethod:   "WEBHOOK_REPLY",
		APIMethod:    method,
		Path:         "/webhook-reply/" + method,
		RequestBody:  realParams.raw,
		ResponseBody: string(respBytes),
		StatusCode:   status,
		OK:           resp.OK,
		ErrorCode:    resp.ErrorCode,
		ErrorMessage: resp.Description,
		Duration:     time.Since(start),
	})
}

// MigrateGroupToSupergroup upgrades a basic group (-XXXXX) into a supergroup (-100XXXXXXXXXX),
// storing migrated_to_chat_id on the old group, migrating members, and emitting real Telegram
// migrate_to_chat_id / migrate_from_chat_id service messages.
func (s *Service) MigrateGroupToSupergroup(ctx context.Context, oldChatID int64) (*storage.ChatRecord, error) {
	oldChat, err := s.Store.GetChatByID(ctx, oldChatID)
	if err != nil {
		return nil, fmt.Errorf("chat %d not found: %w", oldChatID, err)
	}
	if oldChat.Type != "group" {
		return nil, fmt.Errorf("only basic 'group' chats can be migrated to supergroup (got %q)", oldChat.Type)
	}
	if oldChat.MigratedToChatID != 0 {
		return s.Store.GetChatByID(ctx, oldChat.MigratedToChatID)
	}

	newChat := &storage.ChatRecord{
		ProjectID:       oldChat.ProjectID,
		Type:            "supergroup",
		Title:           oldChat.Title,
		Username:        oldChat.Username,
		Description:     oldChat.Description,
		PermissionsJSON: oldChat.PermissionsJSON,
		IsForum:         oldChat.IsForum,
	}
	if err := s.Store.CreateChat(ctx, newChat); err != nil {
		return nil, err
	}

	// Copy all members to the new supergroup
	members, _ := s.Store.ListChatMembers(ctx, oldChat.ID)
	for _, m := range members {
		cp := m
		cp.ChatID = newChat.ID
		_ = s.Store.UpsertChatMember(ctx, &cp)
	}

	// Mark old group as migrated so future API calls to oldChatID fail with migrate_to_chat_id
	oldChat.MigratedToChatID = newChat.ID
	if err := s.Store.UpdateChat(ctx, oldChat); err != nil {
		return nil, err
	}

	// Emit real Telegram migration service messages to all project bots
	now := time.Now().Unix()
	msgTo := telegram.Message{
		Date:            now,
		Chat:            s.ChatRecordToTelegram(ctx, oldChat),
		MigrateToChatID: newChat.ID,
	}
	recTo := &storage.MessageRecord{
		ProjectID:   oldChat.ProjectID,
		ChatID:      oldChat.ID,
		MediaType:   "migrate_to_chat_id",
		Text:        fmt.Sprintf("Group upgraded to supergroup %d", newChat.ID),
		PayloadJSON: "{}",
	}
	_ = s.Store.CreateMessage(ctx, recTo)
	msgTo.MessageID = recTo.MessageID
	recTo.PayloadJSON = telegram.MustMarshalJSON(msgTo)
	_ = s.Store.UpdateMessage(ctx, recTo)

	msgFrom := telegram.Message{
		Date:              now,
		Chat:              s.ChatRecordToTelegram(ctx, newChat),
		MigrateFromChatID: oldChat.ID,
	}
	recFrom := &storage.MessageRecord{
		ProjectID:   newChat.ProjectID,
		ChatID:      newChat.ID,
		MediaType:   "migrate_from_chat_id",
		Text:        fmt.Sprintf("Migrated from group %d", oldChat.ID),
		PayloadJSON: "{}",
	}
	_ = s.Store.CreateMessage(ctx, recFrom)
	msgFrom.MessageID = recFrom.MessageID
	recFrom.PayloadJSON = telegram.MustMarshalJSON(msgFrom)
	_ = s.Store.UpdateMessage(ctx, recFrom)

	bots, _ := s.Store.ListBots(ctx, oldChat.ProjectID)
	for i := range bots {
		b := &bots[i]
		m1, m2 := msgTo, msgFrom
		_, _ = s.EnqueueUpdate(ctx, b, telegram.Update{Message: &m1})
		_, _ = s.EnqueueUpdate(ctx, b, telegram.Update{Message: &m2})
	}

	s.Bus.Publish(events.Event{
		Type:      "chat_migrated",
		ProjectID: oldChat.ProjectID,
		ChatID:    newChat.ID,
		Data:      map[string]any{"old_chat_id": oldChat.ID, "new_chat_id": newChat.ID},
	})
	return newChat, nil
}

// SendInlineQuery simulates a user typing @bot <query> inline.
func (s *Service) SendInlineQuery(ctx context.Context, botID, userID int64, query, offset, chatType string) (*storage.InlineQueryRecord, error) {
	bot, err := s.Store.GetBotByID(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("bot %d not found: %w", botID, err)
	}
	user, err := s.Store.GetUserByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("user %d not found: %w", userID, err)
	}
	rec := &storage.InlineQueryRecord{
		ID:         "inq_" + uuid.NewString()[:12],
		ProjectID:  bot.ProjectID,
		BotID:      bot.ID,
		FromUserID: user.ID,
		Query:      query,
		Offset:     offset,
	}
	if err := s.Store.CreateInlineQuery(ctx, rec); err != nil {
		return nil, err
	}
	iq := telegram.InlineQuery{
		ID:       rec.ID,
		From:     UserToTelegramUser(user),
		Query:    query,
		Offset:   offset,
		ChatType: chatType,
	}
	if _, err := s.EnqueueUpdate(ctx, bot, telegram.Update{InlineQuery: &iq}); err != nil {
		return nil, err
	}
	return rec, nil
}

// AnonymousAdminUser is the real Telegram system user emitted when an anonymous group admin posts.
func AnonymousAdminUser() telegram.User {
	return telegram.User{
		ID:        1087968824,
		IsBot:     true,
		FirstName: "Group",
		Username:  "GroupAnonymousBot",
	}
}

// LinkedChannelForwardUser is the real Telegram system user emitted for linked-channel auto-forwards.
func LinkedChannelForwardUser() telegram.User {
	return telegram.User{
		ID:        777000,
		IsBot:     false,
		FirstName: "Telegram",
	}
}

// Ensure ratelimit package import is tied directly to Service.
func defaultRateLimiter(cfg FidelityConfig) *ratelimit.Limiter {
	rl := ratelimit.DefaultConfig()
	rl.Enabled = cfg.EnforceRateLimits
	return ratelimit.New(rl)
}
