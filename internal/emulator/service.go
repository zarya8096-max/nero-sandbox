package emulator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/faults"
	"github.com/zarya8096-max/nero-sandbox/internal/inspector"
	"github.com/zarya8096-max/nero-sandbox/internal/payments"
	"github.com/zarya8096-max/nero-sandbox/internal/permissions"
	"github.com/zarya8096-max/nero-sandbox/internal/ratelimit"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
	"github.com/zarya8096-max/nero-sandbox/internal/webhook"
)

// Config configures the Emulator Service.
type Config struct {
	DataDir   string
	BaseURL   string
	Security  security.Config
	Version   string
	FaultSeed int64
	Fidelity  *FidelityConfig
}

// Service coordinates all Telegram Bot API emulation, virtual users, chats, payments, webhooks, and faults.
type Service struct {
	Store       *storage.Store
	Bus         *events.Bus
	Permissions *permissions.Engine
	Payments    *payments.Engine
	Faults      *faults.Engine
	Inspector   *inspector.Recorder
	Webhooks    *webhook.Dispatcher
	RateLimiter *ratelimit.Limiter
	Security    security.Config
	DataDir     string
	FilesDir    string
	BaseURL     string
	Version     string
	StartedAt   time.Time

	fidelity     *fidelityState
	outOfOrderMu sync.Mutex
	heldUpdate   map[int64]*telegram.Update // for out_of_order_update fault simulation
	uiHandler    http.Handler
}

// NewService constructs and initializes a Nero Sandbox emulator service.
func NewService(store *storage.Store, cfg Config) (*Service, error) {
	if cfg.Security.BindHost == "" {
		cfg.Security = security.DefaultConfig()
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://127.0.0.1:8787"
	}
	filesDir := filepath.Join(cfg.DataDir, "files")
	if cfg.DataDir != "" {
		if err := os.MkdirAll(filesDir, 0o750); err != nil {
			return nil, fmt.Errorf("create files dir: %w", err)
		}
	}

	bus := events.NewBus()
	faultEngine := faults.NewEngine(cfg.FaultSeed)
	permEngine := permissions.NewEngine(store)
	payEngine := payments.NewEngine(store, bus)
	insp := inspector.NewRecorder(store, bus, cfg.Security.RedactTokensDefault)
	wh := webhook.NewDispatcher(store, bus, faultEngine, cfg.Security.AllowWebhookHosts)

	fidCfg := DefaultFidelityConfig()
	if cfg.Fidelity != nil {
		fidCfg = *cfg.Fidelity
	}

	svc := &Service{
		Store:       store,
		Bus:         bus,
		Permissions: permEngine,
		Payments:    payEngine,
		Faults:      faultEngine,
		Inspector:   insp,
		Webhooks:    wh,
		RateLimiter: defaultRateLimiter(fidCfg),
		Security:    cfg.Security,
		DataDir:     cfg.DataDir,
		FilesDir:    filesDir,
		BaseURL:     strings.TrimRight(cfg.BaseURL, "/"),
		Version:     cfg.Version,
		StartedAt:   time.Now().UTC(),
		fidelity:    newFidelityState(fidCfg),
		heldUpdate:  make(map[int64]*telegram.Update),
	}
	wh.SetReplyExecutor(svc.ExecuteWebhookReply)
	wh.SetEnforceAllowedDefaults(func() bool { return svc.Fidelity().EnforceAllowedUpdatesDefaults })

	// Ensure default project exists
	ctx := context.Background()
	if _, err := store.EnsureDefaultProject(ctx); err != nil {
		return nil, err
	}
	return svc, nil
}

// SetUIHandler attaches the embedded frontend HTTP handler.
func (s *Service) SetUIHandler(h http.Handler) {
	s.uiHandler = h
}

// SeedDefaultWorkspace ensures at least one default test user and bot exist when bootstrapping a fresh workspace.
func (s *Service) SeedDefaultWorkspace(ctx context.Context, projectID string) error {
	if projectID == "" {
		projectID = "default"
	}
	bots, err := s.Store.ListBots(ctx, projectID)
	if err != nil {
		return err
	}
	if len(bots) == 0 {
		bot := &storage.BotRecord{
			ProjectID:             projectID,
			Username:              "nero_demo_bot",
			FirstName:             "Nero Demo Bot",
			Description:           "Local sandbox test bot",
			ShortDescription:      "Local test bot",
			PrivacyMode:           true,
			CanJoinGroups:         true,
			SupportsInlineQueries: false,
		}
		if err := s.Store.CreateBot(ctx, bot); err != nil {
			return err
		}
	}
	users, err := s.Store.ListUsers(ctx, projectID)
	if err != nil {
		return err
	}
	if len(users) == 0 {
		defaults := []storage.UserRecord{
			{ProjectID: projectID, Username: "alice_dev", FirstName: "Alice", LastName: "Developer", LanguageCode: "en", IsPremium: true, StarBalance: 2500, Tags: "default,premium"},
			{ProjectID: projectID, Username: "bob_tester", FirstName: "Bob", LastName: "Tester", LanguageCode: "en", IsPremium: false, StarBalance: 500, Tags: "customer"},
		}
		for i := range defaults {
			if err := s.Store.CreateUser(ctx, &defaults[i]); err != nil {
				return err
			}
			// Ensure private chat exists for default users
			_ = s.EnsurePrivateChat(ctx, projectID, &defaults[i])
		}
	}
	return nil
}

// EnsurePrivateChat creates a private chat matching user's ID if it does not yet exist.
func (s *Service) EnsurePrivateChat(ctx context.Context, projectID string, u *storage.UserRecord) error {
	if _, err := s.Store.GetChatByID(ctx, u.ID); err == nil {
		return nil
	}
	title := strings.TrimSpace(u.FirstName + " " + u.LastName)
	return s.Store.CreateChat(ctx, &storage.ChatRecord{
		ID:              u.ID,
		ProjectID:       projectID,
		Type:            "private",
		Title:           title,
		Username:        u.Username,
		PermissionsJSON: telegram.MustMarshalJSON(telegram.DefaultChatPermissions()),
	})
}

// BotToTelegramUser converts a BotRecord into a Telegram User object (for getMe & message.from).
func BotToTelegramUser(b *storage.BotRecord, includeBotFields bool) telegram.User {
	u := telegram.User{
		ID:        b.ID,
		IsBot:     true,
		FirstName: b.FirstName,
		Username:  b.Username,
	}
	if includeBotFields {
		join := b.CanJoinGroups
		readAll := !b.PrivacyMode
		inline := b.SupportsInlineQueries
		biz := false
		webapp := false
		u.CanJoinGroups = &join
		u.CanReadAllGroupMessages = &readAll
		u.SupportsInlineQueries = &inline
		u.CanConnectToBusiness = &biz
		u.HasMainWebApp = &webapp
	}
	return u
}

// UserToTelegramUser converts a UserRecord into a Telegram User object.
func UserToTelegramUser(u *storage.UserRecord) telegram.User {
	return telegram.User{
		ID:           u.ID,
		IsBot:        u.IsBot,
		FirstName:    u.FirstName,
		LastName:     u.LastName,
		Username:     u.Username,
		LanguageCode: u.LanguageCode,
		IsPremium:    u.IsPremium,
	}
}

// ChatRecordToTelegram converts a ChatRecord to telegram.Chat.
func (s *Service) ChatRecordToTelegram(ctx context.Context, c *storage.ChatRecord) telegram.Chat {
	tc := telegram.Chat{
		ID:          c.ID,
		Type:        c.Type,
		Title:       c.Title,
		Username:    c.Username,
		IsForum:     c.IsForum,
		Description: c.Description,
	}
	if c.Type == "private" {
		if u, err := s.Store.GetUserByID(ctx, c.ID); err == nil {
			tc.FirstName = u.FirstName
			tc.LastName = u.LastName
			tc.Username = u.Username
			tc.Title = ""
		}
	}
	if c.PermissionsJSON != "" && c.PermissionsJSON != "{}" {
		var p telegram.ChatPermissions
		if err := json.Unmarshal([]byte(c.PermissionsJSON), &p); err == nil {
			tc.Permissions = &p
		}
	}
	if c.PinnedMessageID > 0 {
		if pm, err := s.Store.GetMessage(ctx, c.ID, c.PinnedMessageID); err == nil && !pm.Deleted {
			var tm telegram.Message
			if json.Unmarshal([]byte(pm.PayloadJSON), &tm) == nil {
				tc.PinnedMsg = &tm
			}
		}
	}
	if c.CommunityID != "" {
		if com, err := s.Store.GetCommunity(ctx, c.CommunityID); err == nil {
			tc.Community = &telegram.Community{ID: com.ID, Title: com.Title, Description: com.Description}
		}
	}
	return tc
}

// EnqueueUpdate persists a Telegram Update for botID, applies update-level fault injection
// (dropped, duplicate, out-of-order), wakes long-polling waiters, and dispatches webhooks.
func (s *Service) EnqueueUpdate(ctx context.Context, bot *storage.BotRecord, upd telegram.Update) (*storage.UpdateRecord, error) {
	faultDec := s.Faults.EvaluateUpdate(bot.ID)
	if faultDec.Drop {
		s.Bus.Publish(events.Event{
			Type:      "fault_triggered",
			ProjectID: bot.ProjectID,
			BotID:     bot.ID,
			Data:      map[string]any{"fault": "dropped_update", "rule_id": faultDec.RuleID, "update_type": upd.UpdateType()},
		})
		return nil, nil
	}

	if faultDec.OutOfOrder {
		s.outOfOrderMu.Lock()
		prev := s.heldUpdate[bot.ID]
		updCopy := upd
		s.heldUpdate[bot.ID] = &updCopy
		s.outOfOrderMu.Unlock()
		if prev == nil {
			// Hold first update so the next update arrives ahead of it
			return nil, nil
		}
		// Persist current update first, then emit held previous update right after!
		rec, err := s.persistAndDispatchUpdate(ctx, bot, upd)
		if err != nil {
			return nil, err
		}
		_, _ = s.persistAndDispatchUpdate(ctx, bot, *prev)
		return rec, nil
	}

	// Flush any held out-of-order update after normal update
	rec, err := s.persistAndDispatchUpdate(ctx, bot, upd)
	if err != nil {
		return nil, err
	}

	s.outOfOrderMu.Lock()
	held := s.heldUpdate[bot.ID]
	delete(s.heldUpdate, bot.ID)
	s.outOfOrderMu.Unlock()
	if held != nil {
		_, _ = s.persistAndDispatchUpdate(ctx, bot, *held)
	}

	if faultDec.Duplicate {
		s.Bus.Publish(events.Event{
			Type:      "fault_triggered",
			ProjectID: bot.ProjectID,
			BotID:     bot.ID,
			Data:      map[string]any{"fault": "duplicate_update", "rule_id": faultDec.RuleID},
		})
		_, _ = s.persistAndDispatchUpdate(ctx, bot, upd)
	}
	return rec, nil
}

func (s *Service) persistAndDispatchUpdate(ctx context.Context, bot *storage.BotRecord, upd telegram.Update) (*storage.UpdateRecord, error) {
	rec := &storage.UpdateRecord{
		ProjectID:  bot.ProjectID,
		BotID:      bot.ID,
		UpdateType: upd.UpdateType(),
	}
	if err := s.Store.CreateUpdateWithPayload(ctx, rec, func(updateID int64) string {
		upd.UpdateID = updateID
		return telegram.MustMarshalJSON(upd)
	}); err != nil {
		return nil, err
	}

	s.Bus.Publish(events.Event{
		Type:      "update_queued",
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		Data:      rec,
	})

	if bot.WebhookURL != "" {
		s.Webhooks.DispatchAsync(bot, rec)
	} else {
		s.Bus.NotifyBot(bot.ID)
	}
	return rec, nil
}

// SendUserMessageInput represents a simulated user sending text or media into a chat.
type SendUserMessageInput struct {
	ProjectID        string `json:"project_id"`
	BotID            int64  `json:"bot_id"`
	UserID           int64  `json:"user_id"`
	ChatID           int64  `json:"chat_id"` // optional: defaults to private chat (user_id)
	MessageThreadID  int64  `json:"message_thread_id,omitempty"`
	Text             string `json:"text"`
	Caption          string `json:"caption,omitempty"`
	ReplyToMsgID     int64  `json:"reply_to_message_id,omitempty"`
	MediaType        string `json:"media_type,omitempty"`
	FileID           string `json:"file_id,omitempty"`
	AsAnonymousAdmin bool   `json:"as_anonymous_admin,omitempty"`
}

// SendUserMessage simulates a virtual user sending a message, persists it, checks permissions & privacy mode,
// and delivers the resulting Update to the target bot(s).
func (s *Service) SendUserMessage(ctx context.Context, in SendUserMessageInput) (*storage.MessageRecord, error) {
	user, err := s.Store.GetUserByID(ctx, in.UserID)
	if err != nil {
		return nil, fmt.Errorf("user %d not found: %w", in.UserID, err)
	}
	projectID := in.ProjectID
	if projectID == "" {
		projectID = user.ProjectID
	}

	chatID := in.ChatID
	if chatID == 0 {
		chatID = user.ID
	}
	chat, err := s.Store.GetChatByID(ctx, chatID)
	if err != nil {
		if chatID == user.ID && errors.Is(err, sql.ErrNoRows) {
			if cerr := s.EnsurePrivateChat(ctx, projectID, user); cerr != nil {
				return nil, cerr
			}
			chat, err = s.Store.GetChatByID(ctx, chatID)
		}
		if err != nil {
			return nil, fmt.Errorf("chat %d not found: %w", chatID, err)
		}
	}

	if err := s.Permissions.CheckUserCanSend(ctx, user, chat); err != nil {
		return nil, err
	}

	// Real Telegram behavior: if a user previously blocked the bot and now sends a message / /start in DM,
	// Telegram unblocks the bot and delivers a my_chat_member (kicked -> member) update first!
	if chat.Type == "private" && user.IsBanned {
		user.IsBanned = false
		_ = s.Store.UpdateUser(ctx, user)
		var unblockBots []storage.BotRecord
		if in.BotID > 0 {
			if b, berr := s.Store.GetBotByID(ctx, in.BotID); berr == nil {
				unblockBots = append(unblockBots, *b)
			}
		} else {
			unblockBots, _ = s.Store.ListBots(ctx, projectID)
		}
		for i := range unblockBots {
			s.EmitChatMemberEvent(ctx, projectID, chat, user,
				&storage.ChatMemberRecord{ChatID: chat.ID, UserID: unblockBots[i].ID, Status: "kicked"},
				&storage.ChatMemberRecord{ChatID: chat.ID, UserID: unblockBots[i].ID, Status: "member"},
			)
		}
	}

	tgUser := UserToTelegramUser(user)
	tgChat := s.ChatRecordToTelegram(ctx, chat)

	tgMsg := telegram.Message{
		Date:            time.Now().Unix(),
		Chat:            tgChat,
		MessageThreadID: in.MessageThreadID,
		IsTopicMessage:  in.MessageThreadID > 0,
		Text:            in.Text,
		Entities:        telegram.ExtractEntities(in.Text),
		Caption:         in.Caption,
	}
	switch {
	case chat.Type == "channel":
		// Real Telegram channel_post omits `from` and populates `sender_chat`!
		chatCopy := tgChat
		tgMsg.SenderChat = &chatCopy
	case in.AsAnonymousAdmin && (chat.Type == "group" || chat.Type == "supergroup"):
		// Real Telegram anonymous group admin uses GroupAnonymousBot (1087968824) + sender_chat!
		anon := AnonymousAdminUser()
		chatCopy := tgChat
		tgMsg.From = &anon
		tgMsg.SenderChat = &chatCopy
	default:
		tgMsg.From = &tgUser
	}

	var replyToBotID int64
	if in.ReplyToMsgID > 0 {
		if ref, rerr := s.Store.GetMessage(ctx, chat.ID, in.ReplyToMsgID); rerr == nil {
			var refTM telegram.Message
			if json.Unmarshal([]byte(ref.PayloadJSON), &refTM) == nil {
				tgMsg.ReplyToMessage = &refTM
			}
			if ref.IsFromBot {
				replyToBotID = ref.BotID
			}
		}
	}

	if in.FileID != "" {
		if f, ferr := s.Store.GetFile(ctx, in.FileID); ferr == nil {
			switch in.MediaType {
			case "photo":
				tgMsg.Photo = []telegram.PhotoSize{{FileID: f.FileID, FileUniqueID: f.FileUniqueID, Width: 800, Height: 600, FileSize: f.FileSize}}
			default:
				tgMsg.Document = &telegram.Document{FileID: f.FileID, FileUniqueID: f.FileUniqueID, FileName: f.FileName, MimeType: f.MimeType, FileSize: f.FileSize}
			}
		}
	}

	rec := &storage.MessageRecord{
		ProjectID:    projectID,
		BotID:        in.BotID,
		ChatID:       chat.ID,
		FromUserID:   user.ID,
		IsFromBot:    false,
		Text:         in.Text,
		Caption:      in.Caption,
		MediaType:    in.MediaType,
		FileID:       in.FileID,
		ReplyToMsgID: in.ReplyToMsgID,
	}
	if err := s.Store.CreateMessageWithPayload(ctx, rec, func(msgID int64) string {
		tgMsg.MessageID = msgID
		return telegram.MustMarshalJSON(tgMsg)
	}); err != nil {
		return nil, err
	}

	s.Bus.Publish(events.Event{
		Type:      "message_created",
		ProjectID: projectID,
		BotID:     in.BotID,
		ChatID:    chat.ID,
		Data:      rec,
	})

	// Deliver Update to target bot(s)
	var targetBots []storage.BotRecord
	if in.BotID > 0 {
		if b, berr := s.Store.GetBotByID(ctx, in.BotID); berr == nil {
			targetBots = append(targetBots, *b)
		}
	} else {
		bots, _ := s.Store.ListBots(ctx, projectID)
		targetBots = bots
	}

	for i := range targetBots {
		b := &targetBots[i]
		// Record conversation initiation for private chats (enables strict 'bot cannot initiate conversation' check)
		if chat.Type == "private" {
			_ = s.Store.MarkBotUserStarted(ctx, b.ID, user.ID)
		}
		isReplyToThisBot := replyToBotID == b.ID
		deliver := s.Permissions.ShouldBotReceiveGroupMessage(ctx, b, chat, in.Text, isReplyToThisBot)
		// Bot API 10.0 Guest Mode: allow @botusername mentions in groups even if bot is not a member!
		if !deliver && (chat.Type == "group" || chat.Type == "supergroup") && b.Username != "" {
			var st telegram.BotSettings
			if json.Unmarshal([]byte(b.SettingsJSON), &st) == nil && st.GuestModeEnabled {
				if strings.Contains(strings.ToLower(in.Text), "@"+strings.ToLower(b.Username)) {
					deliver = true
				}
			}
		}
		if !deliver {
			continue
		}
		var upd telegram.Update
		msgCopy := tgMsg
		if chat.Type == "channel" {
			upd.ChannelPost = &msgCopy
		} else {
			upd.Message = &msgCopy
		}
		_, _ = s.EnqueueUpdate(ctx, b, upd)
	}
	return rec, nil
}

// ClickButtonInput simulates a user clicking an inline keyboard button on a message.
type ClickButtonInput struct {
	ProjectID    string `json:"project_id"`
	BotID        int64  `json:"bot_id"`
	UserID       int64  `json:"user_id"`
	ChatID       int64  `json:"chat_id"`
	MessageID    int64  `json:"message_id"`
	CallbackData string `json:"callback_data,omitempty"`
	ButtonText   string `json:"button_text,omitempty"`
}

// ClickInlineButton locates a button by callback_data or text, records a CallbackQuery, and queues it for the bot.
func (s *Service) ClickInlineButton(ctx context.Context, in ClickButtonInput) (*storage.CallbackQueryRecord, error) {
	user, err := s.Store.GetUserByID(ctx, in.UserID)
	if err != nil {
		return nil, fmt.Errorf("user %d not found: %w", in.UserID, err)
	}
	msgRec, err := s.Store.GetMessage(ctx, in.ChatID, in.MessageID)
	if err != nil {
		return nil, fmt.Errorf("message %d in chat %d not found: %w", in.MessageID, in.ChatID, err)
	}
	if msgRec.Deleted {
		return nil, errors.New("cannot click button on deleted message")
	}

	var tgMsg telegram.Message
	if err := json.Unmarshal([]byte(msgRec.PayloadJSON), &tgMsg); err != nil {
		return nil, fmt.Errorf("decode message payload: %w", err)
	}

	data := in.CallbackData
	if tgMsg.ReplyMarkup != nil {
		found := false
		for _, row := range tgMsg.ReplyMarkup.InlineKeyboard {
			for _, btn := range row {
				if (in.CallbackData != "" && btn.CallbackData == in.CallbackData) ||
					(in.ButtonText != "" && strings.EqualFold(btn.Text, in.ButtonText)) {
					if btn.CallbackData == "" && btn.URL != "" {
						return nil, fmt.Errorf("URL inline button %q opens %q in client and does not emit callback_query", btn.Text, btn.URL)
					}
					data = btn.CallbackData
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found && in.ButtonText != "" && in.CallbackData == "" {
			return nil, fmt.Errorf("inline button %q not found on message %d", in.ButtonText, in.MessageID)
		}
	}

	botID := in.BotID
	if botID == 0 {
		botID = msgRec.BotID
	}
	bot, err := s.Store.GetBotByID(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("bot %d not found: %w", botID, err)
	}

	cbID := "cbq_" + uuid.NewString()[:12]
	cbRec := &storage.CallbackQueryRecord{
		ID:         cbID,
		ProjectID:  bot.ProjectID,
		BotID:      bot.ID,
		ChatID:     in.ChatID,
		MessageID:  in.MessageID,
		FromUserID: user.ID,
		Data:       data,
	}
	if err := s.Store.CreateCallbackQuery(ctx, cbRec); err != nil {
		return nil, err
	}

	cb := telegram.CallbackQuery{
		ID:           cbID,
		From:         UserToTelegramUser(user),
		Message:      &tgMsg,
		ChatInstance: computeChatInstance(bot.ID, in.ChatID),
		Data:         data,
	}
	// Bot API 10.5 callback_query_mode == "inline_message_id" omits Message and sets InlineMessageID!
	var botSt telegram.BotSettings
	if json.Unmarshal([]byte(bot.SettingsJSON), &botSt) == nil && botSt.CallbackQueryMode == "inline_message_id" {
		cb.Message = nil
		cb.InlineMessageID = fmt.Sprintf("im_%d_%d", in.ChatID, in.MessageID)
	}
	if _, err := s.EnqueueUpdate(ctx, bot, telegram.Update{CallbackQuery: &cb}); err != nil {
		return nil, err
	}
	return cbRec, nil
}

// VotePoll records a simulated user vote on an open poll and emits poll/poll_answer updates.
func (s *Service) VotePoll(ctx context.Context, pollID string, userID int64, optionIDs []int) (*telegram.Poll, error) {
	pollRec, err := s.Store.GetPollByID(ctx, pollID)
	if err != nil {
		return nil, err
	}
	if pollRec.IsClosed {
		return nil, errors.New("poll is already closed")
	}
	var poll telegram.Poll
	if err := json.Unmarshal([]byte(pollRec.PayloadJSON), &poll); err != nil {
		return nil, err
	}
	for _, idx := range optionIDs {
		if idx < 0 || idx >= len(poll.Options) {
			return nil, fmt.Errorf("invalid poll option index %d", idx)
		}
		poll.Options[idx].VoterCount++
	}
	poll.TotalVoterCount++
	pollRec.PayloadJSON = telegram.MustMarshalJSON(poll)
	if err := s.Store.UpdatePoll(ctx, pollRec); err != nil {
		return nil, err
	}

	// Update parent message payload
	if msg, err := s.Store.GetMessage(ctx, pollRec.ChatID, pollRec.MessageID); err == nil {
		var tm telegram.Message
		if json.Unmarshal([]byte(msg.PayloadJSON), &tm) == nil {
			tm.Poll = &poll
			msg.PayloadJSON = telegram.MustMarshalJSON(tm)
			_ = s.Store.UpdateMessage(ctx, msg)
		}
	}

	if bot, err := s.Store.GetBotByID(ctx, pollRec.BotID); err == nil {
		pCopy := poll
		_, _ = s.EnqueueUpdate(ctx, bot, telegram.Update{Poll: &pCopy})
		if !poll.IsAnonymous {
			if u, uerr := s.Store.GetUserByID(ctx, userID); uerr == nil {
				tu := UserToTelegramUser(u)
				_, _ = s.EnqueueUpdate(ctx, bot, telegram.Update{
					PollAnswer: &telegram.PollAnswer{PollID: poll.ID, User: &tu, OptionIDs: optionIDs},
				})
			}
		}
	}
	return &poll, nil
}

// SaveUploadedFile stores uploaded bytes safely inside FilesDir and returns a FileRecord.
func (s *Service) SaveUploadedFile(ctx context.Context, projectID string, botID int64, origName, mimeType string, r io.Reader) (*storage.FileRecord, error) {
	maxBytes := s.Security.MaxUploadBytes
	if maxBytes <= 0 {
		maxBytes = 20 * 1024 * 1024
	}
	limited := io.LimitReader(r, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, security.ErrFileTooLarge
	}

	safeName := security.SanitizeFilename(origName)
	fileID := "nero_file_" + uuid.NewString()[:16]
	uniqueID := "uniq_" + uuid.NewString()[:10]
	relPath := filepath.ToSlash(filepath.Join(projectID, fileID+"_"+safeName))

	if s.FilesDir != "" {
		fullPath, err := security.SafeJoin(s.FilesDir, relPath)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o750); err != nil {
			return nil, err
		}
		if err := os.WriteFile(fullPath, data, 0o640); err != nil {
			return nil, err
		}
	}

	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(safeName))
		if mimeType == "" {
			mimeType = http.DetectContentType(data)
		}
	}

	rec := &storage.FileRecord{
		FileID:       fileID,
		FileUniqueID: uniqueID,
		ProjectID:    projectID,
		BotID:        botID,
		FileName:     safeName,
		MimeType:     mimeType,
		FileSize:     int64(len(data)),
		LocalPath:    relPath,
	}
	if err := s.Store.CreateFile(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// --- payments.UpdateEmitter implementation ---

func (s *Service) EmitPreCheckoutQuery(ctx context.Context, bot *storage.BotRecord, pcq telegram.PreCheckoutQuery) error {
	_, err := s.EnqueueUpdate(ctx, bot, telegram.Update{PreCheckoutQuery: &pcq})
	return err
}

func (s *Service) EmitSuccessfulPaymentMessage(ctx context.Context, bot *storage.BotRecord, chatID int64, user *storage.UserRecord, sp telegram.SuccessfulPayment) (*telegram.Message, error) {
	chat, err := s.Store.GetChatByID(ctx, chatID)
	if err != nil {
		_ = s.EnsurePrivateChat(ctx, bot.ProjectID, user)
		chat, err = s.Store.GetChatByID(ctx, user.ID)
		if err != nil {
			return nil, err
		}
	}
	tu := UserToTelegramUser(user)
	tm := telegram.Message{
		From:              &tu,
		Date:              time.Now().Unix(),
		Chat:              s.ChatRecordToTelegram(ctx, chat),
		SuccessfulPayment: &sp,
	}
	rec := &storage.MessageRecord{
		ProjectID:  bot.ProjectID,
		BotID:      bot.ID,
		ChatID:     chat.ID,
		FromUserID: user.ID,
		IsFromBot:  false,
		MediaType:  "successful_payment",
		Text:       fmt.Sprintf("Payment completed: %d %s (%s)", sp.TotalAmount, sp.Currency, sp.InvoicePayload),
	}
	if err := s.Store.CreateMessageWithPayload(ctx, rec, func(msgID int64) string {
		tm.MessageID = msgID
		return telegram.MustMarshalJSON(tm)
	}); err != nil {
		return nil, err
	}

	s.Bus.Publish(events.Event{
		Type:      "message_created",
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		ChatID:    chat.ID,
		Data:      rec,
	})
	_, err = s.EnqueueUpdate(ctx, bot, telegram.Update{Message: &tm})
	return &tm, err
}

func (s *Service) EmitRefundedPaymentMessage(ctx context.Context, bot *storage.BotRecord, chatID int64, user *storage.UserRecord, rp telegram.RefundedPayment) (*telegram.Message, error) {
	chat, err := s.Store.GetChatByID(ctx, chatID)
	if err != nil {
		return nil, err
	}
	tu := UserToTelegramUser(user)
	tm := telegram.Message{
		From:            &tu,
		Date:            time.Now().Unix(),
		Chat:            s.ChatRecordToTelegram(ctx, chat),
		RefundedPayment: &rp,
	}
	rec := &storage.MessageRecord{
		ProjectID:  bot.ProjectID,
		BotID:      bot.ID,
		ChatID:     chat.ID,
		FromUserID: user.ID,
		IsFromBot:  false,
		MediaType:  "refunded_payment",
		Text:       fmt.Sprintf("Payment refunded: %d %s (%s)", rp.TotalAmount, rp.Currency, rp.TelegramPaymentChargeID),
	}
	if err := s.Store.CreateMessageWithPayload(ctx, rec, func(msgID int64) string {
		tm.MessageID = msgID
		return telegram.MustMarshalJSON(tm)
	}); err != nil {
		return nil, err
	}

	s.Bus.Publish(events.Event{
		Type:      "message_created",
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		ChatID:    chat.ID,
		Data:      rec,
	})
	_, err = s.EnqueueUpdate(ctx, bot, telegram.Update{Message: &tm})
	return &tm, err
}

// EmitChatMemberEvent notifies bots when a user joins/leaves/changes status in a group or channel.
func (s *Service) EmitChatMemberEvent(ctx context.Context, projectID string, chat *storage.ChatRecord, actor *storage.UserRecord, oldM, newM *storage.ChatMemberRecord) {
	targetUser, err := s.Store.GetUserByID(ctx, newM.UserID)
	var targetTG telegram.User
	isTargetBot := false
	if err == nil {
		targetTG = UserToTelegramUser(targetUser)
	} else if b, berr := s.Store.GetBotByID(ctx, newM.UserID); berr == nil {
		targetTG = BotToTelegramUser(b, false)
		isTargetBot = true
	} else {
		return
	}

	var fromTG telegram.User
	if actor != nil {
		fromTG = UserToTelegramUser(actor)
	} else {
		fromTG = targetTG
	}

	tgChat := s.ChatRecordToTelegram(ctx, chat)
	oldStatus := "left"
	if oldM != nil {
		oldStatus = oldM.Status
	}
	cmu := telegram.ChatMemberUpdated{
		Chat: tgChat,
		From: fromTG,
		Date: time.Now().Unix(),
		OldChatMember: telegram.ChatMember{
			Status: oldStatus,
			User:   targetTG,
		},
		NewChatMember: telegram.ChatMember{
			Status:             newM.Status,
			User:               targetTG,
			CustomTitle:        newM.CustomTitle,
			CanManageChat:      newM.CanManageChat,
			CanDeleteMessages:  newM.CanDeleteMessages,
			CanRestrictMembers: newM.CanRestrictMembers,
			CanPromoteMembers:  newM.CanPromoteMembers,
			CanChangeInfo:      newM.CanChangeInfo,
			CanInviteUsers:     newM.CanInviteUsers,
			CanPostMessages:    newM.CanPostMessages,
			CanEditMessages:    newM.CanEditMessages,
			CanPinMessages:     newM.CanPinMessages,
			CanSendMessages:    newM.CanSendMessages,
			CanSendPolls:       newM.CanSendPolls,
			CanSendOtherMsgs:   newM.CanSendOtherMsgs,
			UntilDate:          newM.UntilDate,
		},
	}

	bots, _ := s.Store.ListBots(ctx, projectID)
	for i := range bots {
		b := &bots[i]
		cmuCopy := cmu
		if isTargetBot && b.ID == newM.UserID {
			_, _ = s.EnqueueUpdate(ctx, b, telegram.Update{MyChatMember: &cmuCopy})
		} else {
			_, _ = s.EnqueueUpdate(ctx, b, telegram.Update{ChatMember: &cmuCopy})
		}
	}
}

func computeChatInstance(botID, chatID int64) string {
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%d:%d", botID, chatID)
	val := int64(h.Sum64() & 0x7FFFFFFFFFFFFFFF)
	return strconv.FormatInt(val, 10)
}
