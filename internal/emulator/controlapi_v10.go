package emulator

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

func (s *Service) ctlPurchasePaidMedia(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ChatID    int64 `json:"chat_id"`
		MessageID int64 `json:"message_id"`
		UserID    int64 `json:"user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.PurchasePaidMedia(r.Context(), req.ChatID, req.MessageID, req.UserID); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"purchased": true})
}

func (s *Service) ctlToggleChecklistTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ChatID    int64 `json:"chat_id"`
		MessageID int64 `json:"message_id"`
		TaskID    int   `json:"task_id"`
		UserID    int64 `json:"user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	rec, err := s.Store.GetMessage(r.Context(), req.ChatID, req.MessageID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "checklist message not found")
		return
	}
	var tm telegram.Message
	if err := json.Unmarshal([]byte(rec.PayloadJSON), &tm); err != nil || tm.Checklist == nil {
		writeErr(w, http.StatusBadRequest, "message does not contain a checklist")
		return
	}
	var actor *telegram.User
	if u, err := s.Store.GetUserByID(r.Context(), req.UserID); err == nil {
		tu := UserToTelegramUser(u)
		actor = &tu
	}
	found := false
	for i := range tm.Checklist.Tasks {
		if tm.Checklist.Tasks[i].ID == req.TaskID {
			found = true
			if tm.Checklist.Tasks[i].CompletionDate > 0 {
				tm.Checklist.Tasks[i].CompletionDate = 0
				tm.Checklist.Tasks[i].CompletedByUser = nil
			} else {
				tm.Checklist.Tasks[i].CompletionDate = time.Now().Unix()
				tm.Checklist.Tasks[i].CompletedByUser = actor
			}
			break
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("task id %d not found", req.TaskID))
		return
	}
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(r.Context(), rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: rec.ProjectID, BotID: rec.BotID, ChatID: rec.ChatID, Data: rec})
	writeJSON(w, http.StatusOK, tm.Checklist)
}

func (s *Service) ctlBusinessConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ProjectID   string `json:"project_id"`
		BotID       int64  `json:"bot_id"`
		UserID      int64  `json:"user_id"`
		CanReply    *bool  `json:"can_reply"`
		StarBalance int    `json:"star_balance"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.ProjectID == "" {
		req.ProjectID = "default"
	}
	bot, err := s.Store.GetBotByID(r.Context(), req.BotID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bot not found")
		return
	}
	user, err := s.Store.GetUserByID(r.Context(), req.UserID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	canReply := true
	if req.CanReply != nil {
		canReply = *req.CanReply
	}
	bal := req.StarBalance
	if bal == 0 {
		bal = 500
	}
	bc := &storage.BusinessConnectionRecord{
		ProjectID:   req.ProjectID,
		BotID:       bot.ID,
		UserID:      user.ID,
		UserChatID:  user.ID,
		CanReply:    canReply,
		IsEnabled:   true,
		StarBalance: bal,
	}
	if err := s.Store.UpsertBusinessConnection(r.Context(), bc); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var rights telegram.BusinessBotRights
	_ = json.Unmarshal([]byte(bc.RightsJSON), &rights)
	_, _ = s.EnqueueUpdate(r.Context(), bot, telegram.Update{
		BusinessConnection: &telegram.BusinessConnection{
			ID:         bc.ID,
			User:       UserToTelegramUser(user),
			UserChatID: bc.UserChatID,
			Date:       time.Now().Unix(),
			Rights:     &rights,
			CanReply:   bc.CanReply,
			IsEnabled:  bc.IsEnabled,
		},
	})
	writeJSON(w, http.StatusCreated, bc)
}

func (s *Service) ctlChatJoinRequest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ChatID     int64  `json:"chat_id"`
		UserID     int64  `json:"user_id"`
		BotID      int64  `json:"bot_id"`
		Bio        string `json:"bio"`
		InviteLink string `json:"invite_link"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	chat, err := s.Store.GetChatByID(r.Context(), req.ChatID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "chat not found")
		return
	}
	user, err := s.Store.GetUserByID(r.Context(), req.UserID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	jr := &storage.ChatJoinRequestRecord{
		ChatID:     chat.ID,
		UserID:     user.ID,
		UserChatID: user.ID,
		Bio:        req.Bio,
		InviteLink: req.InviteLink,
		Status:     "pending",
	}
	_ = s.Store.UpsertChatJoinRequest(r.Context(), jr)

	tgJR := telegram.ChatJoinRequest{
		Chat:       s.ChatRecordToTelegram(r.Context(), chat),
		From:       UserToTelegramUser(user),
		UserChatID: user.ID,
		Date:       time.Now().Unix(),
		Bio:        req.Bio,
	}
	if req.BotID > 0 {
		if b, err := s.Store.GetBotByID(r.Context(), req.BotID); err == nil {
			_, _ = s.EnqueueUpdate(r.Context(), b, telegram.Update{ChatJoinRequest: &tgJR})
		}
	} else {
		bots, _ := s.Store.ListBots(r.Context(), chat.ProjectID)
		for i := range bots {
			jrCopy := tgJR
			_, _ = s.EnqueueUpdate(r.Context(), &bots[i], telegram.Update{ChatJoinRequest: &jrCopy})
		}
	}
	writeJSON(w, http.StatusCreated, jr)
}

func (s *Service) ctlCommunities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ProjectID   string `json:"project_id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		ChatID      int64  `json:"chat_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Title == "" {
		writeErr(w, http.StatusBadRequest, "title is required")
		return
	}
	if req.ProjectID == "" {
		req.ProjectID = "default"
	}
	com := &storage.CommunityRecord{ProjectID: req.ProjectID, Title: req.Title, Description: req.Description}
	if err := s.Store.CreateCommunity(r.Context(), com); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.ChatID != 0 {
		if chat, err := s.Store.GetChatByID(r.Context(), req.ChatID); err == nil {
			chat.CommunityID = com.ID
			_ = s.Store.UpdateChat(r.Context(), chat)
			tgChat := s.ChatRecordToTelegram(r.Context(), chat)
			tgCom := telegram.Community{ID: com.ID, Title: com.Title, Description: com.Description}
			svcMsg := telegram.Message{
				Date:               time.Now().Unix(),
				Chat:               tgChat,
				CommunityChatAdded: &telegram.CommunityChatAdded{Community: tgCom, Chat: tgChat},
			}
			bots, _ := s.Store.ListBots(r.Context(), req.ProjectID)
			for i := range bots {
				m := svcMsg
				_, _ = s.EnqueueUpdate(r.Context(), &bots[i], telegram.Update{Message: &m})
			}
		}
	}
	writeJSON(w, http.StatusCreated, com)
}
