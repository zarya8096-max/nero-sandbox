package emulator

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/permissions"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

// BotToFullInfo returns the Bot API 10.5 BotFullInfo object for getMe.
func BotToFullInfo(b *storage.BotRecord) telegram.BotFullInfo {
	var st telegram.BotSettings
	_ = json.Unmarshal([]byte(b.SettingsJSON), &st)
	var activeNames []string
	_ = json.Unmarshal([]byte(b.ActiveUsernamesJSON), &activeNames)
	if len(activeNames) == 0 && b.Username != "" {
		activeNames = []string{b.Username}
	}
	return telegram.BotFullInfo{
		ID:                         b.ID,
		IsBot:                      true,
		FirstName:                  b.FirstName,
		Username:                   b.Username,
		ActiveUsernames:            activeNames,
		CanJoinGroups:              b.CanJoinGroups,
		CanReadAllGroupMessages:    !b.PrivacyMode,
		SupportsInlineQueries:      b.SupportsInlineQueries,
		InlineQueryPlaceholder:     st.InlinePlaceholder,
		NeedsInlineQueryLocation:   st.NeedsInlineLocation,
		CanConnectToBusiness:       st.CanConnectBusiness,
		HasMainWebApp:              false,
		HasTopicsEnabled:           st.HasTopicsEnabled,
		AllowsUsersToCreateTopics:  st.HasTopicsEnabled,
		HasTopicSidebar:            st.HasTopicSidebar,
		CanManageBots:              false,
		SupportsJoinRequestQueries: true,
	}
}

func (s *Service) attachEphemeralTarget(ctx context.Context, chat *storage.ChatRecord, p *apiRequestParams, tm *telegram.Message) (bool, int64, int64, error) {
	recvID, hasRecv := p.getInt64("receiver_user_id")
	cbID := p.getString("callback_query_id")
	if !hasRecv && cbID == "" {
		return false, 0, 0, nil
	}
	if !hasRecv && cbID != "" {
		cb, err := s.Store.GetCallbackQuery(ctx, cbID)
		if err != nil {
			return false, 0, 0, fmt.Errorf("Bad Request: invalid callback_query_id for ephemeral message")
		}
		recvID = cb.FromUserID
	}
	u, err := s.Store.GetUserByID(ctx, recvID)
	if err != nil {
		return false, 0, 0, fmt.Errorf("Bad Request: receiver_user_id %d not found", recvID)
	}
	tu := UserToTelegramUser(u)
	ephemID := s.Store.NextEphemeralMessageID(ctx, chat.ID)
	tm.IsEphemeral = true
	tm.ReceiverUser = &tu
	tm.EphemeralMessageID = ephemID
	return true, recvID, ephemID, nil
}

// --- Bot API 10.5 Settings & Profile ---

func (s *Service) apiSetMySettings(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	var st telegram.BotSettings
	_ = json.Unmarshal([]byte(bot.SettingsJSON), &st)
	st.InlineModeEnabled = bot.SupportsInlineQueries
	st.PrivacyModeEnabled = bot.PrivacyMode
	st.CanJoinGroups = bot.CanJoinGroups

	if _, ok := p.values["inline_mode_enabled"]; ok {
		v := p.getBool("inline_mode_enabled")
		bot.SupportsInlineQueries = v
		st.InlineModeEnabled = v
	}
	if _, ok := p.values["privacy_mode_enabled"]; ok {
		v := p.getBool("privacy_mode_enabled")
		bot.PrivacyMode = v
		st.PrivacyModeEnabled = v
	}
	if _, ok := p.values["can_join_groups"]; ok {
		v := p.getBool("can_join_groups")
		bot.CanJoinGroups = v
		st.CanJoinGroups = v
	}
	if _, ok := p.values["has_topics_enabled"]; ok {
		st.HasTopicsEnabled = p.getBool("has_topics_enabled")
	}
	if _, ok := p.values["has_topic_sidebar"]; ok {
		st.HasTopicSidebar = p.getBool("has_topic_sidebar")
	}
	if _, ok := p.values["callback_query_mode"]; ok {
		mode := p.getString("callback_query_mode")
		if mode != "" && mode != "default" && mode != "inline_message_id" {
			return 400, telegram.Err(400, "Bad Request: invalid callback_query_mode")
		}
		st.CallbackQueryMode = mode
	}
	if _, ok := p.values["guest_mode_enabled"]; ok {
		st.GuestModeEnabled = p.getBool("guest_mode_enabled")
	}
	if _, ok := p.values["can_connect_to_business"]; ok {
		st.CanConnectBusiness = p.getBool("can_connect_to_business")
	}
	if _, ok := p.values["inline_query_placeholder"]; ok {
		st.InlinePlaceholder = p.getString("inline_query_placeholder")
	}
	if _, ok := p.values["needs_inline_query_location"]; ok {
		st.NeedsInlineLocation = p.getBool("needs_inline_query_location")
	}

	bot.SettingsJSON = telegram.MustMarshalJSON(st)
	if err := s.Store.UpdateBot(ctx, bot); err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiSetMyName(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	name := p.getString("name")
	if utf8.RuneCountInString(name) > 64 {
		return 400, telegram.Err(400, "Bad Request: bot name is too long (max 64 chars)")
	}
	if name != "" {
		bot.FirstName = name
	}
	_ = s.Store.UpdateBot(ctx, bot)
	return 200, telegram.OK(true)
}

func (s *Service) apiGetMyName(bot *storage.BotRecord) (int, telegram.APIResponse) {
	return 200, telegram.OK(telegram.BotName{Name: bot.FirstName})
}

func (s *Service) apiSetChatMenuButton(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	var mb telegram.MenuButton
	if err := p.decodeJSONField("menu_button", &mb); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid menu_button JSON")
	}
	if mb.Type == "" {
		mb.Type = "default"
	}
	bot.MenuButtonJSON = telegram.MustMarshalJSON(mb)
	_ = s.Store.UpdateBot(ctx, bot)
	return 200, telegram.OK(true)
}

func (s *Service) apiGetChatMenuButton(bot *storage.BotRecord) (int, telegram.APIResponse) {
	var mb telegram.MenuButton
	if json.Unmarshal([]byte(bot.MenuButtonJSON), &mb) != nil || mb.Type == "" {
		mb = telegram.MenuButton{Type: "default"}
	}
	return 200, telegram.OK(mb)
}

func (s *Service) apiSetMyDefaultAdministratorRights(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	var rights telegram.ChatAdministratorRights
	if err := p.decodeJSONField("rights", &rights); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid rights JSON")
	}
	bot.DefaultAdminRightsJSON = telegram.MustMarshalJSON(rights)
	_ = s.Store.UpdateBot(ctx, bot)
	return 200, telegram.OK(true)
}

func (s *Service) apiGetMyDefaultAdministratorRights(bot *storage.BotRecord) (int, telegram.APIResponse) {
	var rights telegram.ChatAdministratorRights
	_ = json.Unmarshal([]byte(bot.DefaultAdminRightsJSON), &rights)
	return 200, telegram.OK(rights)
}

// --- Bot API 10.1–10.4 Rich Messages & HTML Widgets ---

func (s *Service) apiSendRichMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}

	var inRich telegram.InputRichMessage
	if err := p.decodeJSONField("rich_message", &inRich); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid rich_message JSON")
	}
	richObj, err := telegram.ParseAndValidateRichMessage(inRich)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}

	ikm, rawMarkup := parseReplyMarkup(p)
	if s.Fidelity().EnforceLimits {
		if err := telegram.ValidateInlineKeyboard(ikm); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}

	threadID, _ := p.getInt64("message_thread_id")
	tm := telegram.Message{
		MessageThreadID:      threadID,
		IsTopicMessage:       threadID > 0,
		BusinessConnectionID: p.getString("business_connection_id"),
		Text:                 richSummaryText(richObj),
		RichMessage:          richObj,
		ReplyMarkup:          ikm,
		HasProtectedContent:  p.getBool("protect_content"),
	}
	if err := s.attachReplyTo(ctx, chat.ID, p, &tm); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if _, _, _, err := s.attachEphemeralTarget(ctx, chat, p, &tm); err != nil {
		return 400, telegram.Err(400, err.Error())
	}

	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "rich_message", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

func (s *Service) apiSendRichMessageDraft(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	var inRich telegram.InputRichMessage
	if err := p.decodeJSONField("rich_message", &inRich); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid rich_message JSON")
	}
	richObj, err := telegram.ParseAndValidateRichMessage(inRich)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	draftID, _ := p.getInt64("draft_id")
	s.Bus.Publish(events.Event{
		Type:      "rich_message_draft",
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		ChatID:    chat.ID,
		Data:      map[string]any{"chat_id": chat.ID, "draft_id": draftID, "rich_message": richObj},
	})
	return 200, telegram.OK(true)
}

func (s *Service) apiEditMessageRichMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	msgID, ok := p.getInt64("message_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: message_id is required")
	}
	rec, err := s.Store.GetMessage(ctx, chat.ID, msgID)
	if err != nil || rec.Deleted || rec.IsEphemeral {
		return 400, telegram.Err(400, "Bad Request: message to edit not found")
	}
	var inRich telegram.InputRichMessage
	if err := p.decodeJSONField("rich_message", &inRich); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid rich_message JSON")
	}
	richObj, err := telegram.ParseAndValidateRichMessage(inRich)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	tm.RichMessage = richObj
	tm.Text = richSummaryText(richObj)
	tm.EditDate = time.Now().Unix()
	if ikm, rawMarkup := parseReplyMarkup(p); rawMarkup != "" {
		tm.ReplyMarkup = ikm
		rec.ReplyMarkupJSON = rawMarkup
	}
	rec.Text = tm.Text
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	return 200, telegram.OK(tm)
}

func (s *Service) apiSendWidget(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	var widget telegram.Widget
	if err := p.decodeJSONField("widget", &widget); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid widget JSON")
	}
	if strings.TrimSpace(widget.HTML) == "" {
		widget.HTML = p.getString("html")
	}
	if strings.TrimSpace(widget.HTML) == "" {
		return 400, telegram.Err(400, "Bad Request: widget html is required")
	}
	if len(widget.HTML) > 65536 {
		return 400, telegram.Err(400, "Bad Request: widget html exceeds 64 KB limit")
	}
	if widget.ID == "" {
		widget.ID = "wdg_" + uuid.NewString()[:10]
	}
	if widget.Title == "" {
		widget.Title = p.getString("title")
	}
	ikm, rawMarkup := parseReplyMarkup(p)
	tm := telegram.Message{
		Text:        fallbackStr(widget.Title, "Interactive HTML Widget"),
		Widget:      &widget,
		ReplyMarkup: ikm,
	}
	if _, _, _, err := s.attachEphemeralTarget(ctx, chat, p, &tm); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "widget", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

func richSummaryText(r *telegram.RichMessage) string {
	if r == nil {
		return ""
	}
	if r.RawText != "" {
		if len(r.RawText) > 200 {
			return r.RawText[:200] + "..."
		}
		return r.RawText
	}
	var parts []string
	for _, b := range r.Blocks {
		if t, ok := b["text"].(string); ok && t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

// --- Bot API 10.2–10.5 Ephemeral Message Lifecycle ---

func (s *Service) apiEditEphemeralMessageText(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	ephemID, ok := p.getInt64("ephemeral_message_id")
	if !ok {
		ephemID, ok = p.getInt64("message_id")
	}
	if !ok {
		return 400, telegram.Err(400, "Bad Request: ephemeral_message_id is required")
	}
	rec, err := s.Store.GetEphemeralMessage(ctx, chat.ID, ephemID)
	if err != nil || rec.Deleted {
		return 400, telegram.Err(400, "Bad Request: ephemeral message not found")
	}
	if recvID, has := p.getInt64("receiver_user_id"); has && recvID != rec.ReceiverUserID {
		return 400, telegram.Err(400, "Bad Request: receiver_user_id does not match ephemeral message")
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)

	if _, hasRich := p.values["rich_message"]; hasRich {
		var inRich telegram.InputRichMessage
		if err := p.decodeJSONField("rich_message", &inRich); err != nil {
			return 400, telegram.Err(400, "Bad Request: invalid rich_message JSON")
		}
		richObj, err := telegram.ParseAndValidateRichMessage(inRich)
		if err != nil {
			return 400, telegram.Err(400, err.Error())
		}
		tm.RichMessage = richObj
		tm.Text = richSummaryText(richObj)
		rec.Text = tm.Text
	} else {
		rawText := p.getString("text")
		if rawText == "" {
			return 400, telegram.Err(400, "Bad Request: message text is empty")
		}
		text, ents, err := s.parseAndValidateText(rawText, p, "entities")
		if err != nil {
			return 400, telegram.Err(400, err.Error())
		}
		tm.Text = text
		tm.Entities = ents
		rec.Text = text
	}
	if ikm, rawMarkup := parseReplyMarkup(p); rawMarkup != "" {
		tm.ReplyMarkup = ikm
		rec.ReplyMarkupJSON = rawMarkup
	}
	tm.EditDate = time.Now().Unix()
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	return 200, telegram.OK(tm)
}

func (s *Service) apiEditEphemeralMessageCaption(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	ephemID, ok := p.getInt64("ephemeral_message_id")
	if !ok {
		ephemID, ok = p.getInt64("message_id")
	}
	if !ok {
		return 400, telegram.Err(400, "Bad Request: ephemeral_message_id is required")
	}
	rec, err := s.Store.GetEphemeralMessage(ctx, chat.ID, ephemID)
	if err != nil || rec.Deleted {
		return 400, telegram.Err(400, "Bad Request: ephemeral message not found")
	}
	caption, capEnts, err := s.parseAndValidateText(p.getString("caption"), p, "caption_entities")
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	tm.Caption = caption
	tm.CaptionEntities = capEnts
	tm.EditDate = time.Now().Unix()
	rec.Caption = caption
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	return 200, telegram.OK(tm)
}

func (s *Service) apiEditEphemeralMessageMedia(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	ephemID, ok := p.getInt64("ephemeral_message_id")
	if !ok {
		ephemID, ok = p.getInt64("message_id")
	}
	if !ok {
		return 400, telegram.Err(400, "Bad Request: ephemeral_message_id is required")
	}
	rec, err := s.Store.GetEphemeralMessage(ctx, chat.ID, ephemID)
	if err != nil || rec.Deleted {
		return 400, telegram.Err(400, "Bad Request: ephemeral message not found")
	}
	var media struct {
		Type    string `json:"type"`
		Media   string `json:"media"`
		Caption string `json:"caption"`
	}
	if err := p.decodeJSONField("media", &media); err != nil || media.Type == "" {
		return 400, telegram.Err(400, "Bad Request: media object with type is required")
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	tm.Caption = media.Caption
	tm.EditDate = time.Now().Unix()
	if ikm, rawMarkup := parseReplyMarkup(p); rawMarkup != "" {
		tm.ReplyMarkup = ikm
		rec.ReplyMarkupJSON = rawMarkup
	}
	rec.MediaType = media.Type
	rec.Caption = media.Caption
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	return 200, telegram.OK(tm)
}

func (s *Service) apiEditEphemeralMessageReplyMarkup(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	ephemID, ok := p.getInt64("ephemeral_message_id")
	if !ok {
		ephemID, ok = p.getInt64("message_id")
	}
	if !ok {
		return 400, telegram.Err(400, "Bad Request: ephemeral_message_id is required")
	}
	rec, err := s.Store.GetEphemeralMessage(ctx, chat.ID, ephemID)
	if err != nil || rec.Deleted {
		return 400, telegram.Err(400, "Bad Request: ephemeral message not found")
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	ikm, rawMarkup := parseReplyMarkup(p)
	tm.ReplyMarkup = ikm
	tm.EditDate = time.Now().Unix()
	rec.ReplyMarkupJSON = rawMarkup
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	return 200, telegram.OK(tm)
}

func (s *Service) apiDeleteEphemeralMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	ephemID, ok := p.getInt64("ephemeral_message_id")
	if !ok {
		ephemID, ok = p.getInt64("message_id")
	}
	if !ok {
		return 400, telegram.Err(400, "Bad Request: ephemeral_message_id is required")
	}
	rec, err := s.Store.GetEphemeralMessage(ctx, chat.ID, ephemID)
	if err != nil || rec.Deleted {
		return 400, telegram.Err(400, "Bad Request: ephemeral message not found")
	}
	rec.Deleted = true
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_deleted", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: map[string]any{"chat_id": chat.ID, "ephemeral_message_id": ephemID}})
	return 200, telegram.OK(true)
}

// --- Bot API 9.x / 10.2 Checklists ---

func validateChecklist(in *telegram.Checklist) error {
	if strings.TrimSpace(in.Title) == "" || utf8.RuneCountInString(in.Title) > 255 {
		return fmt.Errorf("Bad Request: checklist title must be 1-255 chars")
	}
	if len(in.Tasks) < 1 || len(in.Tasks) > 30 {
		return fmt.Errorf("Bad Request: checklist must have 1-30 tasks")
	}
	seen := map[int]bool{}
	for _, t := range in.Tasks {
		if t.ID <= 0 || seen[t.ID] {
			return fmt.Errorf("Bad Request: checklist task ids must be unique positive integers")
		}
		seen[t.ID] = true
		if strings.TrimSpace(t.Text) == "" || utf8.RuneCountInString(t.Text) > 100 {
			return fmt.Errorf("Bad Request: checklist task %d text must be 1-100 chars", t.ID)
		}
	}
	return nil
}

func (s *Service) apiSendChecklist(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	var cl telegram.Checklist
	if err := p.decodeJSONField("checklist", &cl); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid checklist JSON")
	}
	if err := validateChecklist(&cl); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	ikm, rawMarkup := parseReplyMarkup(p)
	tm := telegram.Message{
		BusinessConnectionID: p.getString("business_connection_id"),
		Text:                 cl.Title,
		Checklist:            &cl,
		ReplyMarkup:          ikm,
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "checklist", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

func (s *Service) apiEditMessageChecklist(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	msgID, ok := p.getInt64("message_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: message_id is required")
	}
	rec, err := s.Store.GetMessage(ctx, chat.ID, msgID)
	if err != nil || rec.Deleted {
		return 400, telegram.Err(400, "Bad Request: message to edit not found")
	}
	var cl telegram.Checklist
	if err := p.decodeJSONField("checklist", &cl); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid checklist JSON")
	}
	if err := validateChecklist(&cl); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	tm.Checklist = &cl
	tm.Text = cl.Title
	tm.EditDate = time.Now().Unix()
	rec.Text = cl.Title
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	return 200, telegram.OK(tm)
}

// --- Bot API 7.6+ Paid Media ---

func (s *Service) apiSendPaidMedia(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	starCount, ok := p.getInt("star_count")
	if !ok || starCount < 1 || starCount > 25000 {
		return 400, telegram.Err(400, "Bad Request: star_count must be between 1 and 25000")
	}
	var items []struct {
		Type  string `json:"type"`
		Media string `json:"media"`
	}
	if err := p.decodeJSONField("media", &items); err != nil || len(items) < 1 || len(items) > 10 {
		return 400, telegram.Err(400, "Bad Request: media must contain 1-10 InputPaidMedia items")
	}
	caption, capEnts, err := s.parseAndValidateText(p.getString("caption"), p, "caption_entities")
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if s.Fidelity().EnforceLimits {
		if err := telegram.ValidateCaption(caption); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}

	paidItems := make([]telegram.PaidMedia, 0, len(items))
	for _, it := range items {
		var fRec *storage.FileRecord
		var err error
		if strings.HasPrefix(it.Media, "attach://") {
			attName := strings.TrimPrefix(it.Media, "attach://")
			fRec, err = s.resolveOrStoreMediaFile(ctx, bot, p, attName)
		} else {
			subP := &apiRequestParams{values: map[string]any{it.Type: it.Media}, files: p.files}
			fRec, err = s.resolveOrStoreMediaFile(ctx, bot, subP, it.Type)
		}
		if err != nil {
			return 400, telegram.Err(400, "Bad Request: "+err.Error())
		}
		pm := telegram.PaidMedia{Type: it.Type, Width: 1024, Height: 768}
		if it.Type == "video" {
			pm.Video = &telegram.Video{FileID: fRec.FileID, FileUniqueID: fRec.FileUniqueID, Width: 1280, Height: 720, FileSize: fRec.FileSize}
		} else {
			pm.Type = "photo"
			pm.Photo = []telegram.PhotoSize{{FileID: fRec.FileID, FileUniqueID: fRec.FileUniqueID, Width: 1024, Height: 768, FileSize: fRec.FileSize}}
		}
		paidItems = append(paidItems, pm)
	}

	pmInfo := &telegram.PaidMediaInfo{StarCount: starCount, PaidMedia: paidItems}
	ikm, rawMarkup := parseReplyMarkup(p)
	tm := telegram.Message{
		Caption:             caption,
		CaptionEntities:     capEnts,
		PaidMedia:           pmInfo,
		ReplyMarkup:         ikm,
		HasProtectedContent: p.getBool("protect_content"),
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "paid_media", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	_ = s.Store.CreatePaidMedia(ctx, &storage.PaidMediaRecord{
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		ChatID:    chat.ID,
		MessageID: saved.MessageID,
		StarCount: starCount,
		Payload:   p.getString("payload"),
		MediaJSON: telegram.MustMarshalJSON(paidItems),
	})
	return 200, telegram.OK(saved)
}

// PurchasePaidMedia simulates a virtual user purchasing a PaidMedia post using virtual Stars.
func (s *Service) PurchasePaidMedia(ctx context.Context, chatID, messageID, userID int64) error {
	pm, err := s.Store.GetPaidMediaByMessage(ctx, chatID, messageID)
	if err != nil {
		return fmt.Errorf("paid media message not found: %w", err)
	}
	user, err := s.Store.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("user %d not found: %w", userID, err)
	}
	if user.StarBalance < pm.StarCount {
		return fmt.Errorf("insufficient virtual Stars balance (%d < %d)", user.StarBalance, pm.StarCount)
	}
	bot, err := s.Store.GetBotByID(ctx, pm.BotID)
	if err != nil {
		return err
	}
	user.StarBalance -= pm.StarCount
	_ = s.Store.UpdateUser(ctx, user)
	bot.StarBalance += pm.StarCount
	_ = s.Store.UpdateBot(ctx, bot)

	_ = s.Store.CreateStarTransaction(ctx, &storage.StarTransactionRecord{
		ProjectID:      pm.ProjectID,
		BotID:          bot.ID,
		UserID:         user.ID,
		Amount:         pm.StarCount,
		Direction:      "incoming",
		InvoicePayload: pm.Payload,
		ChargeID:       "pm_chg_" + uuid.NewString()[:10],
	})

	_, err = s.EnqueueUpdate(ctx, bot, telegram.Update{
		PurchasedPaidMedia: &telegram.PaidMediaPurchased{
			From:             UserToTelegramUser(user),
			PaidMediaPayload: pm.Payload,
		},
	})
	return err
}

// --- Bot API 8.x–10.x Virtual Telegram Star Gifts ---

var virtualGiftCatalog = []telegram.Gift{
	{ID: "gift_star_bear", Sticker: telegram.Sticker{FileID: "stk_bear", FileUniqueID: "u_bear", Type: "regular", Width: 512, Height: 512, Emoji: "🧸"}, StarCount: 15},
	{ID: "gift_star_heart", Sticker: telegram.Sticker{FileID: "stk_heart", FileUniqueID: "u_heart", Type: "regular", Width: 512, Height: 512, Emoji: "💝"}, StarCount: 15},
	{ID: "gift_star_cake", Sticker: telegram.Sticker{FileID: "stk_cake", FileUniqueID: "u_cake", Type: "regular", Width: 512, Height: 512, Emoji: "🎂"}, StarCount: 50, UpgradeStarCount: 25},
	{ID: "gift_star_diamond", Sticker: telegram.Sticker{FileID: "stk_gem", FileUniqueID: "u_gem", Type: "regular", Width: 512, Height: 512, Emoji: "💎"}, StarCount: 100, UpgradeStarCount: 50, TotalCount: 1000, RemainingCount: 420},
}

func (s *Service) apiGetAvailableGifts() (int, telegram.APIResponse) {
	return 200, telegram.OK(telegram.Gifts{Gifts: virtualGiftCatalog})
}

func (s *Service) apiSendGift(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	giftID := p.getString("gift_id")
	var selected *telegram.Gift
	for i := range virtualGiftCatalog {
		if virtualGiftCatalog[i].ID == giftID {
			selected = &virtualGiftCatalog[i]
			break
		}
	}
	if selected == nil {
		return 400, telegram.Err(400, "Bad Request: GIFT_ID_INVALID")
	}
	userID, hasUser := p.getInt64("user_id")
	chatID, hasChat := p.getInt64("chat_id")
	if !hasUser && !hasChat {
		return 400, telegram.Err(400, "Bad Request: user_id or chat_id is required")
	}
	cost := selected.StarCount
	if p.getBool("pay_for_upgrade") {
		cost += selected.UpgradeStarCount
	}
	if bot.StarBalance < cost {
		return 400, telegram.Err(400, fmt.Sprintf("Bad Request: BALANCE_TOO_LOW (bot has %d XTR, gift costs %d XTR)", bot.StarBalance, cost))
	}
	bot.StarBalance -= cost
	_ = s.Store.UpdateBot(ctx, bot)

	_ = s.Store.CreateSentGift(ctx, &storage.SentGiftRecord{
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		UserID:    userID,
		ChatID:    chatID,
		GiftID:    giftID,
		StarCount: cost,
		Text:      p.getString("text"),
	})
	return 200, telegram.OK(true)
}

// --- Bot API 7.2–10.x Business Connections ---

func (s *Service) apiGetBusinessConnection(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	id := p.getString("business_connection_id")
	if id == "" {
		return 400, telegram.Err(400, "Bad Request: business_connection_id is required")
	}
	bc, err := s.Store.GetBusinessConnection(ctx, id)
	if err != nil || bc.BotID != bot.ID {
		return 400, telegram.Err(400, "Bad Request: BUSINESS_CONNECTION_INVALID")
	}
	u, _ := s.Store.GetUserByID(ctx, bc.UserID)
	var tu telegram.User
	if u != nil {
		tu = UserToTelegramUser(u)
	}
	var rights telegram.BusinessBotRights
	_ = json.Unmarshal([]byte(bc.RightsJSON), &rights)
	return 200, telegram.OK(telegram.BusinessConnection{
		ID:         bc.ID,
		User:       tu,
		UserChatID: bc.UserChatID,
		Date:       bc.CreatedAt.Unix(),
		Rights:     &rights,
		CanReply:   bc.CanReply,
		IsEnabled:  bc.IsEnabled,
	})
}

func (s *Service) apiReadBusinessMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	id := p.getString("business_connection_id")
	bc, err := s.Store.GetBusinessConnection(ctx, id)
	if err != nil || bc.BotID != bot.ID || !bc.IsEnabled {
		return 400, telegram.Err(400, "Bad Request: BUSINESS_CONNECTION_INVALID")
	}
	chatID, okC := p.getInt64("chat_id")
	msgID, okM := p.getInt64("message_id")
	if !okC || !okM {
		return 400, telegram.Err(400, "Bad Request: chat_id and message_id are required")
	}
	s.Bus.Publish(events.Event{
		Type:      "business_message_read",
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		ChatID:    chatID,
		Data:      map[string]any{"business_connection_id": id, "message_id": msgID},
	})
	return 200, telegram.OK(true)
}

func (s *Service) apiDeleteBusinessMessages(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	id := p.getString("business_connection_id")
	bc, err := s.Store.GetBusinessConnection(ctx, id)
	if err != nil || bc.BotID != bot.ID || !bc.IsEnabled {
		return 400, telegram.Err(400, "Bad Request: BUSINESS_CONNECTION_INVALID")
	}
	var ids []int64
	if err := p.decodeJSONField("message_ids", &ids); err != nil || len(ids) == 0 {
		return 400, telegram.Err(400, "Bad Request: message_ids required")
	}
	targetChatID := bc.UserChatID
	if cid, ok := p.getInt64("chat_id"); ok && cid != 0 {
		targetChatID = cid
	}
	for _, mid := range ids {
		if rec, err := s.Store.GetMessage(ctx, targetChatID, mid); err == nil {
			rec.Deleted = true
			_ = s.Store.UpdateMessage(ctx, rec)
			s.Bus.Publish(events.Event{
				Type:      "message_deleted",
				ProjectID: bot.ProjectID,
				BotID:     bot.ID,
				ChatID:    targetChatID,
				Data:      map[string]any{"chat_id": targetChatID, "message_id": mid, "business_connection_id": id},
			})
		}
	}
	if chat, err := s.Store.GetChatByID(ctx, targetChatID); err == nil {
		_, _ = s.EnqueueUpdate(ctx, bot, telegram.Update{
			DeletedBusinessMessages: &telegram.BusinessMessagesDeleted{
				BusinessConnectionID: id,
				Chat:                 s.ChatRecordToTelegram(ctx, chat),
				MessageIDs:           ids,
			},
		})
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiSetBusinessAccountField(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams, field string) (int, telegram.APIResponse) {
	id := p.getString("business_connection_id")
	bc, err := s.Store.GetBusinessConnection(ctx, id)
	if err != nil || bc.BotID != bot.ID || !bc.IsEnabled {
		return 400, telegram.Err(400, "Bad Request: BUSINESS_CONNECTION_INVALID")
	}
	switch field {
	case "bio":
		bc.Bio = p.getString("bio")
		_ = s.Store.UpsertBusinessConnection(ctx, bc)
	case "name":
		if u, err := s.Store.GetUserByID(ctx, bc.UserID); err == nil {
			if fn := p.getString("first_name"); fn != "" {
				u.FirstName = fn
			}
			if ln := p.getString("last_name"); ln != "" {
				u.LastName = ln
			}
			_ = s.Store.UpdateUser(ctx, u)
		}
	case "username":
		if u, err := s.Store.GetUserByID(ctx, bc.UserID); err == nil {
			u.Username = strings.TrimPrefix(p.getString("username"), "@")
			_ = s.Store.UpdateUser(ctx, u)
		}
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiGetBusinessAccountStarBalance(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	id := p.getString("business_connection_id")
	bc, err := s.Store.GetBusinessConnection(ctx, id)
	if err != nil || bc.BotID != bot.ID || !bc.IsEnabled {
		return 400, telegram.Err(400, "Bad Request: BUSINESS_CONNECTION_INVALID")
	}
	return 200, telegram.OK(telegram.StarAmount{Amount: bc.StarBalance})
}

// --- Mini Apps & Prepared Inline Messages ---

func (s *Service) apiSavePreparedInlineMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	userID, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id is required")
	}
	var result map[string]any
	if err := p.decodeJSONField("result", &result); err != nil || len(result) == 0 {
		return 400, telegram.Err(400, "Bad Request: result is required")
	}
	id := "pim_" + uuid.NewString()[:12]
	exp := time.Now().Add(1 * time.Hour).Unix()
	_ = s.Store.SavePreparedInlineMessage(ctx, id, bot.ID, userID, telegram.MustMarshalJSON(result), exp)
	return 200, telegram.OK(telegram.PreparedInlineMessage{ID: id, ExpirationDate: exp})
}

func (s *Service) apiAnswerWebAppQuery(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	qid := p.getString("web_app_query_id")
	if qid == "" {
		return 400, telegram.Err(400, "Bad Request: web_app_query_id is required")
	}
	return 200, telegram.OK(telegram.SentWebAppMessage{InlineMessageID: "im_" + uuid.NewString()[:12]})
}

// --- Extended Standard Telegram Bot API Methods (Dice, Venue, VideoNote, LiveLocation, Chat Mgmt, Invites, Topics) ---

func (s *Service) apiSendDice(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	emoji := p.getString("emoji")
	if emoji == "" {
		emoji = "🎲"
	}
	maxVal := map[string]int{"🎲": 6, "🎯": 6, "🎳": 6, "🏀": 5, "⚽": 5, "🎰": 64}[emoji]
	if maxVal == 0 {
		return 400, telegram.Err(400, fmt.Sprintf("Bad Request: unsupported dice emoji %q", emoji))
	}
	rng := rand.New(rand.NewSource(s.Faults.Seed() + time.Now().UnixNano()%1000))
	val := rng.Intn(maxVal) + 1
	ikm, rawMarkup := parseReplyMarkup(p)
	tm := telegram.Message{
		Dice:        &telegram.Dice{Emoji: emoji, Value: val},
		ReplyMarkup: ikm,
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "dice", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

func (s *Service) apiSendVenue(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	lat, okLat := p.getFloat64("latitude")
	lon, okLon := p.getFloat64("longitude")
	title := p.getString("title")
	addr := p.getString("address")
	if !okLat || !okLon || title == "" || addr == "" {
		return 400, telegram.Err(400, "Bad Request: latitude, longitude, title, and address are required")
	}
	ikm, rawMarkup := parseReplyMarkup(p)
	tm := telegram.Message{
		Location: &telegram.Location{Latitude: lat, Longitude: lon},
		Venue: &telegram.Venue{
			Location:      telegram.Location{Latitude: lat, Longitude: lon},
			Title:         title,
			Address:       addr,
			FoursquareID:  p.getString("foursquare_id"),
			GooglePlaceID: p.getString("google_place_id"),
		},
		ReplyMarkup: ikm,
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "venue", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

func (s *Service) apiSendVideoNote(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	fileRec, err := s.resolveOrStoreMediaFile(ctx, bot, p, "video_note")
	if err != nil {
		return 400, telegram.Err(400, "Bad Request: "+err.Error())
	}
	dur, _ := p.getInt("duration")
	length, _ := p.getInt("length")
	if length == 0 {
		length = 240
	}
	ikm, rawMarkup := parseReplyMarkup(p)
	tm := telegram.Message{
		VideoNote: &telegram.VideoNote{
			FileID:       fileRec.FileID,
			FileUniqueID: fileRec.FileUniqueID,
			Length:       length,
			Duration:     dur,
			FileSize:     fileRec.FileSize,
		},
		ReplyMarkup: ikm,
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "video_note", fileRec.FileID, rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

func (s *Service) apiEditMessageMedia(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, msgID, isInline, code, errResp := s.resolveEditTarget(ctx, bot.ProjectID, p)
	if errResp != nil {
		return code, *errResp
	}
	rec, err := s.Store.GetMessage(ctx, chat.ID, msgID)
	if err != nil || rec.Deleted || rec.IsEphemeral {
		return 400, telegram.Err(400, "Bad Request: message to edit not found")
	}
	var media struct {
		Type            string                   `json:"type"`
		Media           string                   `json:"media"`
		Caption         string                   `json:"caption"`
		ParseMode       string                   `json:"parse_mode"`
		CaptionEntities []telegram.MessageEntity `json:"caption_entities"`
	}
	if err := p.decodeJSONField("media", &media); err != nil || media.Type == "" {
		return 400, telegram.Err(400, "Bad Request: valid media object required")
	}
	var fRec *storage.FileRecord
	if strings.HasPrefix(media.Media, "attach://") {
		attName := strings.TrimPrefix(media.Media, "attach://")
		fRec, err = s.resolveOrStoreMediaFile(ctx, bot, p, attName)
	} else {
		subP := &apiRequestParams{values: map[string]any{media.Type: media.Media}, files: p.files}
		fRec, err = s.resolveOrStoreMediaFile(ctx, bot, subP, media.Type)
	}
	if err != nil {
		return 400, telegram.Err(400, "Bad Request: "+err.Error())
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	tm.Photo = nil
	tm.Document = nil
	tm.Video = nil
	switch media.Type {
	case "photo":
		tm.Photo = []telegram.PhotoSize{{FileID: fRec.FileID, FileUniqueID: fRec.FileUniqueID, Width: 1024, Height: 768, FileSize: fRec.FileSize}}
	case "video":
		tm.Video = &telegram.Video{FileID: fRec.FileID, FileUniqueID: fRec.FileUniqueID, Width: 1280, Height: 720, FileSize: fRec.FileSize}
	default:
		tm.Document = &telegram.Document{FileID: fRec.FileID, FileUniqueID: fRec.FileUniqueID, FileName: fRec.FileName, FileSize: fRec.FileSize}
	}
	if media.Caption != "" {
		capText := media.Caption
		capEnts := media.CaptionEntities
		if len(capEnts) == 0 {
			if media.ParseMode != "" && s.Fidelity().ParseModeStrict {
				parsedText, parsedEnts, perr := telegram.ParseFormattedText(capText, media.ParseMode)
				if perr != nil {
					return 400, telegram.Err(400, perr.Error())
				}
				capText = parsedText
				capEnts = parsedEnts
			} else {
				capEnts = telegram.ExtractEntities(capText)
			}
		}
		if s.Fidelity().EnforceLimits {
			if err := telegram.ValidateCaption(capText); err != nil {
				return 400, telegram.Err(400, err.Error())
			}
		}
		tm.Caption = capText
		tm.CaptionEntities = capEnts
		rec.Caption = capText
	}
	tm.EditDate = time.Now().Unix()
	rec.FileID = fRec.FileID
	rec.MediaType = media.Type
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	if isInline {
		return 200, telegram.OK(true)
	}
	return 200, telegram.OK(tm)
}

func (s *Service) apiEditOrStopLiveLocation(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams, stop bool) (int, telegram.APIResponse) {
	chat, msgID, isInline, code, errResp := s.resolveEditTarget(ctx, bot.ProjectID, p)
	if errResp != nil {
		return code, *errResp
	}
	rec, err := s.Store.GetMessage(ctx, chat.ID, msgID)
	if err != nil || rec.Deleted {
		return 400, telegram.Err(400, "Bad Request: message not found")
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	if !stop {
		lat, okLat := p.getFloat64("latitude")
		lon, okLon := p.getFloat64("longitude")
		if !okLat || !okLon {
			return 400, telegram.Err(400, "Bad Request: latitude and longitude are required")
		}
		tm.Location = &telegram.Location{Latitude: lat, Longitude: lon}
	}
	tm.EditDate = time.Now().Unix()
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	if isInline {
		return 200, telegram.OK(true)
	}
	return 200, telegram.OK(tm)
}

func (s *Service) apiLeaveChat(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	oldM, _ := s.Store.GetChatMember(ctx, chat.ID, bot.ID)
	leftM := &storage.ChatMemberRecord{ChatID: chat.ID, UserID: bot.ID, Status: "left"}
	_ = s.Store.UpsertChatMember(ctx, leftM)
	s.EmitChatMemberEvent(ctx, bot.ProjectID, chat, nil, oldM, leftM)
	return 200, telegram.OK(true)
}

func (s *Service) apiSetChatField(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams, field string) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionChangeInfo); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	switch field {
	case "title":
		t := p.getString("title")
		if t == "" || utf8.RuneCountInString(t) > 128 {
			return 400, telegram.Err(400, "Bad Request: title must be 1-128 chars")
		}
		chat.Title = t
	case "description":
		d := p.getString("description")
		if utf8.RuneCountInString(d) > 255 {
			return 400, telegram.Err(400, "Bad Request: description max 255 chars")
		}
		chat.Description = d
	case "permissions":
		var perms telegram.ChatPermissions
		if err := p.decodeJSONField("permissions", &perms); err != nil {
			return 400, telegram.Err(400, "Bad Request: invalid permissions JSON")
		}
		chat.PermissionsJSON = telegram.MustMarshalJSON(perms)
	}
	_ = s.Store.UpdateChat(ctx, chat)
	return 200, telegram.OK(true)
}

func (s *Service) apiSetChatAdminCustomTitle(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionPromoteMember); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	uid, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id required")
	}
	title := p.getString("custom_title")
	if utf8.RuneCountInString(title) > 16 {
		return 400, telegram.Err(400, "Bad Request: custom_title max 16 chars")
	}
	m, err := s.Store.GetChatMember(ctx, chat.ID, uid)
	if err != nil || (m.Status != "administrator" && m.Status != "creator") {
		return 400, telegram.Err(400, "Bad Request: user is not an administrator")
	}
	m.CustomTitle = title
	_ = s.Store.UpsertChatMember(ctx, m)
	return 200, telegram.OK(true)
}

func (s *Service) apiCreateOrExportInviteLink(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams, primary bool) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionInviteUsers); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	link := fmt.Sprintf("https://t.me/+nero_%s", uuid.NewString()[:12])
	expireDate, _ := p.getInt64("expire_date")
	memberLimit, _ := p.getInt("member_limit")
	cjr := p.getBool("creates_join_request")
	if cjr && memberLimit > 0 {
		return 400, telegram.Err(400, "Bad Request: member_limit cannot be specified if creates_join_request is true")
	}
	rec := &storage.ChatInviteLinkRecord{
		InviteLink:         link,
		ChatID:             chat.ID,
		CreatorID:          bot.ID,
		Name:               p.getString("name"),
		ExpireDate:         expireDate,
		MemberLimit:        memberLimit,
		CreatesJoinRequest: cjr,
		IsPrimary:          primary,
	}
	_ = s.Store.CreateChatInviteLink(ctx, rec)
	if primary {
		return 200, telegram.OK(link)
	}
	return 200, telegram.OK(telegram.ChatInviteLink{
		InviteLink:         rec.InviteLink,
		Creator:            BotToTelegramUser(bot, false),
		CreatesJoinRequest: rec.CreatesJoinRequest,
		IsPrimary:          rec.IsPrimary,
		IsRevoked:          rec.IsRevoked,
		Name:               rec.Name,
		ExpireDate:         rec.ExpireDate,
		MemberLimit:        rec.MemberLimit,
	})
}

func (s *Service) apiRevokeInviteLink(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionInviteUsers); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	link := p.getString("invite_link")
	rec, err := s.Store.RevokeChatInviteLink(ctx, chat.ID, link)
	if err != nil {
		return 400, telegram.Err(400, "Bad Request: INVITE_HASH_INVALID")
	}
	return 200, telegram.OK(telegram.ChatInviteLink{
		InviteLink: rec.InviteLink,
		Creator:    BotToTelegramUser(bot, false),
		IsPrimary:  rec.IsPrimary,
		IsRevoked:  true,
		Name:       rec.Name,
	})
}

func (s *Service) apiHandleJoinRequest(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams, approve bool) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	uid, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id required")
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionBanMember); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	jr, err := s.Store.GetChatJoinRequest(ctx, chat.ID, uid)
	if err != nil || jr.Status != "pending" {
		return 400, telegram.Err(400, "Bad Request: HIDE_REQUESTER_MISSING")
	}
	if approve {
		jr.Status = "approved"
		_ = s.Store.UpsertChatMember(ctx, &storage.ChatMemberRecord{
			ChatID: chat.ID, UserID: uid, Status: "member",
			CanSendMessages: true, CanSendPolls: true, CanSendOtherMsgs: true,
		})
	} else {
		jr.Status = "declined"
	}
	_ = s.Store.UpsertChatJoinRequest(ctx, jr)
	return 200, telegram.OK(true)
}

func (s *Service) apiGetUserProfilePhotos(ctx context.Context, _ *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	uid, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id required")
	}
	u, err := s.Store.GetUserByID(ctx, uid)
	if err != nil {
		return 400, telegram.Err(400, "Bad Request: user not found")
	}
	if u.ProfilePhoto == "" {
		return 200, telegram.OK(telegram.UserProfilePhotos{TotalCount: 0, Photos: [][]telegram.PhotoSize{}})
	}
	return 200, telegram.OK(telegram.UserProfilePhotos{
		TotalCount: 1,
		Photos: [][]telegram.PhotoSize{{
			{FileID: u.ProfilePhoto, FileUniqueID: "pfp_" + fmt.Sprint(u.ID), Width: 640, Height: 640},
		}},
	})
}

func (s *Service) apiEditForumTopic(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionManageTopics); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	threadID, ok := p.getInt64("message_thread_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: message_thread_id required")
	}
	name := p.getString("name")
	if err := s.Store.UpdateForumTopicName(ctx, chat.ID, threadID, name); err != nil {
		return 400, telegram.Err(400, "Bad Request: topic not found")
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiDeleteForumTopic(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionManageTopics); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	threadID, ok := p.getInt64("message_thread_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: message_thread_id required")
	}
	if err := s.Store.DeleteForumTopic(ctx, chat.ID, threadID); err != nil {
		return 400, telegram.Err(400, "Bad Request: topic not found")
	}
	return 200, telegram.OK(true)
}

func fallbackStr(s, def string) string {
	if strings.TrimSpace(s) != "" {
		return s
	}
	return def
}
