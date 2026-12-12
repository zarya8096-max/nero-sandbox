package emulator

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/faults"
	"github.com/zarya8096-max/nero-sandbox/internal/payments"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

// ScenarioRunnerHook allows the scenarios package to plug into Control API without import cycles.
type ScenarioRunnerHook interface {
	RunScenarioYAML(ctx context.Context, projectID, content string) (any, error)
}

var scenarioRunnerHook ScenarioRunnerHook

// RegisterScenarioRunner registers the scenario execution hook for Control API calls.
func RegisterScenarioRunner(h ScenarioRunnerHook) {
	scenarioRunnerHook = h
}

// Handler returns the top-level HTTP handler serving Telegram Bot API, Control API, WebSocket, and Web UI.
func (s *Service) Handler() http.Handler {
	controlMux := http.NewServeMux()
	s.registerControlRoutes(controlMux)
	guardedControl := security.LocalGuardMiddlewareWithConfig(s.Security, controlMux)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := "/" + strings.TrimLeft(r.URL.Path, "/")
		switch {
		case strings.HasPrefix(p, "/bot"):
			s.handleBotAPI(w, r)
		case strings.HasPrefix(p, "/file/bot"):
			s.handleBotFileDownload(w, r)
		case p == "/ws":
			s.handleWebSocket(w, r)
		case strings.HasPrefix(p, "/api/v1/"):
			guardedControl.ServeHTTP(w, r)
		default:
			if s.uiHandler != nil {
				security.LocalGuardMiddlewareWithConfig(s.Security, s.uiHandler).ServeHTTP(w, r)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"name":    "Nero Sandbox",
				"version": s.Version,
				"mode":    "headless",
				"health":  "ok",
			})
		}
	})
}

func (s *Service) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	if s.Security.AdminAuthToken != "" && !security.CheckAdminAuth(r, s.Security.AdminAuthToken) {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 4096,
		CheckOrigin: func(req *http.Request) bool {
			return security.IsAllowedOriginWithList(req.Header.Get("Origin"), s.Security.BindHost, s.Security.AllowedHosts)
		},
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	projectFilter := r.URL.Query().Get("project_id")
	ch, cancel := s.Bus.Subscribe(128)
	defer cancel()

	// Drain client frames / detect close
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	// Send initial hello event
	_ = conn.WriteJSON(events.Event{
		Type:      "connected",
		ProjectID: projectFilter,
		Data:      map[string]any{"version": s.Version},
		Timestamp: time.Now().UTC(),
	})

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if projectFilter != "" && ev.ProjectID != "" && ev.ProjectID != projectFilter {
				continue
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(ev); err != nil {
				return
			}
		}
	}
}

func (s *Service) registerControlRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/health", s.ctlHealth)
	mux.HandleFunc("/api/v1/status", s.ctlStatus)
	mux.HandleFunc("/api/v1/reset", s.ctlReset)
	mux.HandleFunc("/api/v1/fidelity", s.ctlFidelity)
	mux.HandleFunc("/api/v1/inline-queries/send", s.ctlSendInlineQuery)
	mux.HandleFunc("/api/v1/webapp/init-data", s.ctlSignWebAppInitData)
	mux.HandleFunc("/api/v1/messages/age", s.ctlAgeMessage)
	mux.HandleFunc("/api/v1/paid-media/purchase", s.ctlPurchasePaidMedia)
	mux.HandleFunc("/api/v1/checklists/toggle", s.ctlToggleChecklistTask)
	mux.HandleFunc("/api/v1/business/connect", s.ctlBusinessConnect)
	mux.HandleFunc("/api/v1/chats/join-request", s.ctlChatJoinRequest)
	mux.HandleFunc("/api/v1/communities", s.ctlCommunities)

	mux.HandleFunc("/api/v1/projects", s.ctlProjects)
	mux.HandleFunc("/api/v1/projects/", s.ctlProjectByID)

	mux.HandleFunc("/api/v1/bots", s.ctlBots)
	mux.HandleFunc("/api/v1/bots/", s.ctlBotByID)

	mux.HandleFunc("/api/v1/users", s.ctlUsers)
	mux.HandleFunc("/api/v1/users/", s.ctlUserByID)

	mux.HandleFunc("/api/v1/chats", s.ctlChats)
	mux.HandleFunc("/api/v1/chats/", s.ctlChatSubroutes)

	mux.HandleFunc("/api/v1/messages", s.ctlMessages)
	mux.HandleFunc("/api/v1/messages/send", s.ctlSendUserMessage)
	mux.HandleFunc("/api/v1/messages/edit", s.ctlEditUserMessage)
	mux.HandleFunc("/api/v1/messages/delete", s.ctlDeleteMessage)

	mux.HandleFunc("/api/v1/upload", s.ctlUploadFile)
	mux.HandleFunc("/api/v1/files/", s.ctlDownloadFile)

	mux.HandleFunc("/api/v1/buttons/click", s.ctlClickButton)
	mux.HandleFunc("/api/v1/polls/vote", s.ctlVotePoll)
	mux.HandleFunc("/api/v1/callbacks", s.ctlCallbacks)

	mux.HandleFunc("/api/v1/updates", s.ctlUpdates)
	mux.HandleFunc("/api/v1/updates/inject", s.ctlInjectUpdate)

	mux.HandleFunc("/api/v1/invoices", s.ctlInvoices)
	mux.HandleFunc("/api/v1/payments/simulate", s.ctlSimulatePayment)
	mux.HandleFunc("/api/v1/payments/refund", s.ctlRefundPayment)
	mux.HandleFunc("/api/v1/stars/transactions", s.ctlStarTransactions)

	mux.HandleFunc("/api/v1/webhooks/deliveries", s.ctlWebhookDeliveries)
	mux.HandleFunc("/api/v1/webhooks/replay", s.ctlWebhookReplay)

	mux.HandleFunc("/api/v1/faults", s.ctlFaults)
	mux.HandleFunc("/api/v1/faults/", s.ctlFaultByID)
	mux.HandleFunc("/api/v1/faults/seed", s.ctlFaultSeed)

	mux.HandleFunc("/api/v1/inspector/requests", s.ctlInspectorRequests)
	mux.HandleFunc("/api/v1/inspector/requests/", s.ctlInspectorRequestByID)
	mux.HandleFunc("/api/v1/inspector/export", s.ctlInspectorExport)
	mux.HandleFunc("/api/v1/inspector/summary", s.ctlInspectorSummary)

	mux.HandleFunc("/api/v1/snapshots", s.ctlSnapshots)
	mux.HandleFunc("/api/v1/snapshots/restore", s.ctlSnapshotRestore)

	mux.HandleFunc("/api/v1/scenarios", s.ctlScenarios)
	mux.HandleFunc("/api/v1/scenarios/run", s.ctlScenarioRun)
	mux.HandleFunc("/api/v1/test-runs", s.ctlTestRuns)
}

func (s *Service) ctlFidelity(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"fidelity": s.Fidelity()})
	case http.MethodPost, http.MethodPut:
		var body struct {
			Preset                        string `json:"preset"` // "strict" or "default"
			ParseModeStrict               *bool  `json:"parse_mode_strict"`
			EnforceLimits                 *bool  `json:"enforce_limits"`
			EnforceInitiateRule           *bool  `json:"enforce_initiate_rule"`
			Enforce48hDeleteWindow        *bool  `json:"enforce_48h_delete_window"`
			EnforceAllowedUpdatesDefaults *bool  `json:"enforce_allowed_updates_defaults"`
			EnforceConcurrentPollerLock   *bool  `json:"enforce_concurrent_poller_lock"`
			EnforceCallbackTTL            *bool  `json:"enforce_callback_ttl"`
			CallbackTTLSeconds            *int   `json:"callback_ttl_seconds"`
			EnforceReplyTargetExists      *bool  `json:"enforce_reply_target_exists"`
			EnforceEditOwnershipAndType   *bool  `json:"enforce_edit_ownership_and_type"`
			EnforcePerBotFileID           *bool  `json:"enforce_per_bot_file_id"`
			EnforceRateLimits             *bool  `json:"enforce_rate_limits"`
			Realistic64BitIDs             *bool  `json:"realistic_64bit_ids"`
			LocalBotAPIServerMode         *bool  `json:"local_bot_api_server_mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		cfg := s.Fidelity()
		switch strings.ToLower(body.Preset) {
		case "strict":
			cfg = StrictTelegramFidelityConfig()
		case "default":
			cfg = DefaultFidelityConfig()
		}
		if body.ParseModeStrict != nil {
			cfg.ParseModeStrict = *body.ParseModeStrict
		}
		if body.EnforceLimits != nil {
			cfg.EnforceLimits = *body.EnforceLimits
		}
		if body.EnforceInitiateRule != nil {
			cfg.EnforceInitiateRule = *body.EnforceInitiateRule
		}
		if body.Enforce48hDeleteWindow != nil {
			cfg.Enforce48hDeleteWindow = *body.Enforce48hDeleteWindow
		}
		if body.EnforceAllowedUpdatesDefaults != nil {
			cfg.EnforceAllowedUpdatesDefaults = *body.EnforceAllowedUpdatesDefaults
		}
		if body.EnforceConcurrentPollerLock != nil {
			cfg.EnforceConcurrentPollerLock = *body.EnforceConcurrentPollerLock
		}
		if body.EnforceCallbackTTL != nil {
			cfg.EnforceCallbackTTL = *body.EnforceCallbackTTL
		}
		if body.CallbackTTLSeconds != nil {
			cfg.CallbackTTLSeconds = *body.CallbackTTLSeconds
		}
		if body.EnforceReplyTargetExists != nil {
			cfg.EnforceReplyTargetExists = *body.EnforceReplyTargetExists
		}
		if body.EnforceEditOwnershipAndType != nil {
			cfg.EnforceEditOwnershipAndType = *body.EnforceEditOwnershipAndType
		}
		if body.EnforcePerBotFileID != nil {
			cfg.EnforcePerBotFileID = *body.EnforcePerBotFileID
		}
		if body.EnforceRateLimits != nil {
			cfg.EnforceRateLimits = *body.EnforceRateLimits
		}
		if body.Realistic64BitIDs != nil {
			cfg.Realistic64BitIDs = *body.Realistic64BitIDs
		}
		if body.LocalBotAPIServerMode != nil {
			cfg.LocalBotAPIServerMode = *body.LocalBotAPIServerMode
		}
		s.SetFidelity(cfg)
		writeJSON(w, http.StatusOK, map[string]any{"fidelity": s.Fidelity()})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlSendInlineQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		BotID    int64  `json:"bot_id"`
		UserID   int64  `json:"user_id"`
		Query    string `json:"query"`
		Offset   string `json:"offset"`
		ChatType string `json:"chat_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	rec, err := s.SendInlineQuery(r.Context(), req.BotID, req.UserID, req.Query, req.Offset, req.ChatType)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Service) ctlAgeMessage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ChatID    int64 `json:"chat_id"`
		MessageID int64 `json:"message_id"`
		HoursAgo  int   `json:"hours_ago"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ChatID == 0 || req.MessageID == 0 {
		writeErr(w, http.StatusBadRequest, "chat_id and message_id are required")
		return
	}
	if req.HoursAgo <= 0 {
		req.HoursAgo = 49
	}
	ts := time.Now().UTC().Add(-time.Duration(req.HoursAgo) * time.Hour)
	if err := s.Store.AgeMessage(r.Context(), req.ChatID, req.MessageID, ts); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"aged": true, "created_at": ts})
}

func (s *Service) ctlSignWebAppInitData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		BotID      int64  `json:"bot_id"`
		UserID     int64  `json:"user_id"`
		StartParam string `json:"start_param"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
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
	params := map[string]string{
		"auth_date": strconv.FormatInt(time.Now().Unix(), 10),
		"query_id":  fmt.Sprintf("AAH_%d", time.Now().UnixNano()%1000000),
		"user":      telegram.MustMarshalJSON(UserToTelegramUser(user)),
	}
	if req.StartParam != "" {
		params["start_param"] = req.StartParam
	}
	initData := telegram.SignWebAppInitData(bot.Token, params)
	writeJSON(w, http.StatusOK, map[string]any{"init_data": initData})
}

func (s *Service) ctlHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.Version,
		"uptime":  time.Since(s.StartedAt).Round(time.Millisecond).String(),
	})
}

func (s *Service) ctlStatus(w http.ResponseWriter, r *http.Request) {
	projID := queryOrDefault(r, "project_id", "default")
	projects, _ := s.Store.ListProjects(r.Context())
	bots, _ := s.Store.ListBots(r.Context(), projID)
	users, _ := s.Store.ListUsers(r.Context(), projID)
	chats, _ := s.Store.ListChats(r.Context(), projID)
	_, msgCount, _ := s.Store.ListMessages(r.Context(), projID, 0, "", 1, 0)
	_, reqCount, _ := s.Store.ListAPIRequestLogs(r.Context(), storage.APIRequestFilter{ProjectID: projID, Limit: 1})
	_, errCount, _ := s.Store.ListAPIRequestLogs(r.Context(), storage.APIRequestFilter{ProjectID: projID, OnlyErrors: true, Limit: 1})

	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "running",
		"version":        s.Version,
		"base_url":       s.BaseURL,
		"project_id":     projID,
		"started_at":     s.StartedAt,
		"uptime_seconds": int(time.Since(s.StartedAt).Seconds()),
		"counts": map[string]int{
			"projects":      len(projects),
			"bots":          len(bots),
			"users":         len(users),
			"chats":         len(chats),
			"messages":      msgCount,
			"api_requests":  reqCount,
			"api_errors":    errCount,
			"active_faults": len(s.Faults.ListRules()),
		},
	})
}

func (s *Service) ctlReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ProjectID    string `json:"project_id"`
		KeepEntities bool   `json:"keep_entities"`
		SeedDefaults bool   `json:"seed_defaults"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.ProjectID == "" {
		body.ProjectID = "default"
	}
	if err := s.Store.ResetProject(r.Context(), body.ProjectID, body.KeepEntities); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Faults.Clear()
	if body.SeedDefaults && !body.KeepEntities {
		_ = s.SeedDefaultWorkspace(r.Context(), body.ProjectID)
	}
	s.Bus.Publish(events.Event{Type: "state_reset", ProjectID: body.ProjectID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "project_id": body.ProjectID})
}

func (s *Service) ctlProjects(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := s.Store.ListProjects(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"projects": list})
	case http.MethodPost:
		var req struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
			writeErr(w, http.StatusBadRequest, "project name is required")
			return
		}
		p := &storage.Project{ID: req.ID, Name: strings.TrimSpace(req.Name), Description: req.Description}
		if err := s.Store.CreateProject(r.Context(), p); err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, p)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlProjectByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/projects/")
	if id == "" {
		writeErr(w, http.StatusBadRequest, "missing project id")
		return
	}
	switch r.Method {
	case http.MethodGet:
		p, err := s.Store.GetProjectByID(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusNotFound, "project not found")
			return
		}
		writeJSON(w, http.StatusOK, p)
	case http.MethodDelete:
		if id == "default" {
			writeErr(w, http.StatusBadRequest, "cannot delete default project; use /api/v1/reset instead")
			return
		}
		if err := s.Store.DeleteProject(r.Context(), id); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlBots(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		projID := queryOrDefault(r, "project_id", "default")
		list, err := s.Store.ListBots(r.Context(), projID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"bots": list, "base_url": s.BaseURL})
	case http.MethodPost:
		var req struct {
			ProjectID             string `json:"project_id"`
			Username              string `json:"username"`
			FirstName             string `json:"first_name"`
			Token                 string `json:"token"`
			Description           string `json:"description"`
			ShortDescription      string `json:"short_description"`
			PrivacyMode           *bool  `json:"privacy_mode"`
			CanJoinGroups         *bool  `json:"can_join_groups"`
			SupportsInlineQueries bool   `json:"supports_inline_queries"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if req.ProjectID == "" {
			req.ProjectID = "default"
		}
		if req.Username == "" {
			req.Username = "nero_test_bot"
		}
		if req.FirstName == "" {
			req.FirstName = req.Username
		}
		priv := true
		if req.PrivacyMode != nil {
			priv = *req.PrivacyMode
		}
		join := true
		if req.CanJoinGroups != nil {
			join = *req.CanJoinGroups
		}
		b := &storage.BotRecord{
			ProjectID:             req.ProjectID,
			Token:                 req.Token,
			Username:              strings.TrimPrefix(req.Username, "@"),
			FirstName:             req.FirstName,
			Description:           req.Description,
			ShortDescription:      req.ShortDescription,
			PrivacyMode:           priv,
			CanJoinGroups:         join,
			SupportsInlineQueries: req.SupportsInlineQueries,
		}
		if err := s.Store.CreateBot(r.Context(), b); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"bot":      b,
			"base_url": s.BaseURL,
			"api_url":  fmt.Sprintf("%s/bot%s", s.BaseURL, b.Token),
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlBotByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/bots/")
	parts := strings.SplitN(rest, "/", 2)
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid bot id")
		return
	}
	if len(parts) == 2 && parts[1] != "" {
		s.handleBotSubroute(w, r, id, strings.Trim(parts[1], "/"))
		return
	}
	switch r.Method {
	case http.MethodGet:
		b, err := s.Store.GetBotByID(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusNotFound, "bot not found")
			return
		}
		pending, _ := s.Store.CountPendingUpdates(r.Context(), id)
		writeJSON(w, http.StatusOK, map[string]any{
			"bot":             b,
			"base_url":        s.BaseURL,
			"api_url":         fmt.Sprintf("%s/bot%s", s.BaseURL, b.Token),
			"pending_updates": pending,
		})
	case http.MethodPatch, http.MethodPut:
		b, err := s.Store.GetBotByID(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusNotFound, "bot not found")
			return
		}
		var req struct {
			FirstName     *string `json:"first_name"`
			Username      *string `json:"username"`
			PrivacyMode   *bool   `json:"privacy_mode"`
			CanJoinGroups *bool   `json:"can_join_groups"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if req.FirstName != nil {
			b.FirstName = *req.FirstName
		}
		if req.Username != nil {
			b.Username = *req.Username
		}
		if req.PrivacyMode != nil {
			b.PrivacyMode = *req.PrivacyMode
		}
		if req.CanJoinGroups != nil {
			b.CanJoinGroups = *req.CanJoinGroups
		}
		if err := s.Store.UpdateBot(r.Context(), b); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, b)
	case http.MethodDelete:
		if err := s.Store.DeleteBot(r.Context(), id); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlUsers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		projID := queryOrDefault(r, "project_id", "default")
		list, err := s.Store.ListUsers(r.Context(), projID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"users": list})
	case http.MethodPost:
		var u storage.UserRecord
		if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if u.ProjectID == "" {
			u.ProjectID = "default"
		}
		if u.FirstName == "" {
			if u.Username != "" {
				u.FirstName = u.Username
			} else {
				u.FirstName = "Test User"
			}
		}
		if u.ID == 0 && s.Fidelity().Realistic64BitIDs {
			if id64, err := s.Store.NextRealistic64BitUserID(r.Context()); err == nil {
				u.ID = id64
			}
		}
		if err := s.Store.CreateUser(r.Context(), &u); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		_ = s.EnsurePrivateChat(r.Context(), u.ProjectID, &u)
		writeJSON(w, http.StatusCreated, u)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlUserByID(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.URL.Path, "/api/v1/users/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid user id")
		return
	}
	switch r.Method {
	case http.MethodGet:
		u, err := s.Store.GetUserByID(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		writeJSON(w, http.StatusOK, u)
	case http.MethodPatch, http.MethodPut:
		u, err := s.Store.GetUserByID(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		var req struct {
			Username      *string `json:"username"`
			FirstName     *string `json:"first_name"`
			LastName      *string `json:"last_name"`
			LanguageCode  *string `json:"language_code"`
			IsPremium     *bool   `json:"is_premium"`
			IsBanned      *bool   `json:"is_banned"`
			IsDeactivated *bool   `json:"is_deactivated"`
			StarBalance   *int    `json:"star_balance"`
			Tags          *string `json:"tags"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		wasBanned := u.IsBanned
		if req.Username != nil {
			u.Username = *req.Username
		}
		if req.FirstName != nil {
			u.FirstName = *req.FirstName
		}
		if req.LastName != nil {
			u.LastName = *req.LastName
		}
		if req.LanguageCode != nil {
			u.LanguageCode = *req.LanguageCode
		}
		if req.IsPremium != nil {
			u.IsPremium = *req.IsPremium
		}
		if req.IsBanned != nil {
			u.IsBanned = *req.IsBanned
		}
		if req.IsDeactivated != nil {
			u.IsDeactivated = *req.IsDeactivated
		}
		if req.StarBalance != nil {
			u.StarBalance = *req.StarBalance
		}
		if req.Tags != nil {
			u.Tags = *req.Tags
		}
		if err := s.Store.UpdateUser(r.Context(), u); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		// Real Telegram behavior: when a user blocks/unblocks the bot, emit my_chat_member!
		if req.IsBanned != nil && *req.IsBanned != wasBanned {
			if privChat, cerr := s.Store.GetChatByID(r.Context(), u.ID); cerr == nil {
				oldStatus, newStatus := "member", "kicked"
				if !*req.IsBanned {
					oldStatus, newStatus = "kicked", "member"
				}
				bots, _ := s.Store.ListBots(r.Context(), u.ProjectID)
				for i := range bots {
					b := &bots[i]
					s.EmitChatMemberEvent(r.Context(), u.ProjectID, privChat, u,
						&storage.ChatMemberRecord{ChatID: privChat.ID, UserID: b.ID, Status: oldStatus},
						&storage.ChatMemberRecord{ChatID: privChat.ID, UserID: b.ID, Status: newStatus},
					)
				}
			}
		}
		writeJSON(w, http.StatusOK, u)
	case http.MethodDelete:
		_ = s.Store.DeleteUser(r.Context(), id)
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlChats(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		projID := queryOrDefault(r, "project_id", "default")
		list, err := s.Store.ListChats(r.Context(), projID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"chats": list})
	case http.MethodPost:
		var req struct {
			ProjectID   string `json:"project_id"`
			ID          int64  `json:"id"`
			Type        string `json:"type"`
			Title       string `json:"title"`
			Username    string `json:"username"`
			Description string `json:"description"`
			IsForum     bool   `json:"is_forum"`
			OwnerUserID int64  `json:"owner_user_id"`
			BotID       int64  `json:"bot_id"`
			BotIsAdmin  bool   `json:"bot_is_admin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if req.ProjectID == "" {
			req.ProjectID = "default"
		}
		if req.Type == "" {
			req.Type = "supergroup"
		}
		c := &storage.ChatRecord{
			ID:              req.ID,
			ProjectID:       req.ProjectID,
			Type:            req.Type,
			Title:           req.Title,
			Username:        strings.TrimPrefix(req.Username, "@"),
			Description:     req.Description,
			IsForum:         req.IsForum,
			PermissionsJSON: telegram.MustMarshalJSON(telegram.DefaultChatPermissions()),
		}
		if err := s.Store.CreateChat(r.Context(), c); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.OwnerUserID != 0 {
			_ = s.Store.UpsertChatMember(r.Context(), &storage.ChatMemberRecord{
				ChatID: c.ID, UserID: req.OwnerUserID, Status: "creator",
				CanManageChat: true, CanDeleteMessages: true, CanRestrictMembers: true,
				CanPromoteMembers: true, CanChangeInfo: true, CanInviteUsers: true,
				CanPostMessages: true, CanEditMessages: true, CanPinMessages: true,
				CanSendMessages: true, CanSendPolls: true, CanSendOtherMsgs: true,
			})
		}
		if req.BotID != 0 {
			status := "member"
			if req.BotIsAdmin || req.Type == "channel" {
				status = "administrator"
			}
			_ = s.Store.UpsertChatMember(r.Context(), &storage.ChatMemberRecord{
				ChatID: c.ID, UserID: req.BotID, Status: status,
				CanManageChat: status == "administrator", CanDeleteMessages: status == "administrator",
				CanRestrictMembers: status == "administrator", CanPromoteMembers: status == "administrator",
				CanPinMessages: status == "administrator", CanPostMessages: status == "administrator",
				CanChangeInfo: status == "administrator", CanEditMessages: status == "administrator",
				CanInviteUsers: true, CanSendMessages: true, CanSendPolls: true, CanSendOtherMsgs: true,
			})
		}
		writeJSON(w, http.StatusCreated, c)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlChatSubroutes(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/chats/")
	parts := strings.Split(rest, "/")
	chatID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid chat id")
		return
	}
	chat, err := s.Store.GetChatByID(r.Context(), chatID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "chat not found")
		return
	}

	if len(parts) == 1 {
		members, _ := s.Store.ListChatMembers(r.Context(), chatID)
		topics, _ := s.Store.ListForumTopics(r.Context(), chatID)
		writeJSON(w, http.StatusOK, map[string]any{"chat": chat, "members": members, "topics": topics})
		return
	}

	if parts[1] == "migrate" && r.Method == http.MethodPost {
		newChat, err := s.MigrateGroupToSupergroup(r.Context(), chatID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"old_chat_id": chatID,
			"new_chat":    newChat,
		})
		return
	}

	if parts[1] == "members" {
		switch r.Method {
		case http.MethodGet:
			members, err := s.Store.ListChatMembers(r.Context(), chatID)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"members": members})
		case http.MethodPost, http.MethodPut:
			var m storage.ChatMemberRecord
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				writeErr(w, http.StatusBadRequest, "invalid JSON")
				return
			}
			m.ChatID = chatID
			if m.Status == "" {
				m.Status = "member"
			}
			if m.Status == "member" && !m.CanSendMessages {
				m.CanSendMessages = true
				m.CanSendPolls = true
				m.CanSendOtherMsgs = true
			}
			if m.Status == "creator" {
				m.CanManageChat = true
				m.CanDeleteMessages = true
				m.CanRestrictMembers = true
				m.CanPromoteMembers = true
				m.CanChangeInfo = true
				m.CanInviteUsers = true
				m.CanPostMessages = true
				m.CanEditMessages = true
				m.CanPinMessages = true
				m.CanSendMessages = true
				m.CanSendPolls = true
				m.CanSendOtherMsgs = true
			}
			oldM, _ := s.Store.GetChatMember(r.Context(), chatID, m.UserID)
			if err := s.Store.UpsertChatMember(r.Context(), &m); err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			s.EmitChatMemberEvent(r.Context(), chat.ProjectID, chat, nil, oldM, &m)
			writeJSON(w, http.StatusOK, m)
		case http.MethodDelete:
			userID, err := strconv.ParseInt(r.URL.Query().Get("user_id"), 10, 64)
			if err != nil {
				writeErr(w, http.StatusBadRequest, "user_id query parameter required")
				return
			}
			oldM, _ := s.Store.GetChatMember(r.Context(), chatID, userID)
			leftM := &storage.ChatMemberRecord{ChatID: chatID, UserID: userID, Status: "left"}
			_ = s.Store.UpsertChatMember(r.Context(), leftM)
			s.EmitChatMemberEvent(r.Context(), chat.ProjectID, chat, nil, oldM, leftM)
			writeJSON(w, http.StatusOK, map[string]any{"removed": true})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}
	writeErr(w, http.StatusNotFound, "unknown chat subroute")
}

func (s *Service) ctlMessages(w http.ResponseWriter, r *http.Request) {
	projID := queryOrDefault(r, "project_id", "default")
	chatID, _ := strconv.ParseInt(r.URL.Query().Get("chat_id"), 10, 64)
	search := r.URL.Query().Get("search")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	msgs, total, err := s.Store.ListMessages(r.Context(), projID, chatID, search, limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "total": total})
}

func (s *Service) ctlSendUserMessage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in SendUserMessageInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	msg, err := s.SendUserMessage(r.Context(), in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

func (s *Service) ctlEditUserMessage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ChatID    int64  `json:"chat_id"`
		MessageID int64  `json:"message_id"`
		BotID     int64  `json:"bot_id"`
		Text      string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	rec, err := s.Store.GetMessage(r.Context(), req.ChatID, req.MessageID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "message not found")
		return
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	tm.Text = req.Text
	tm.Entities = telegram.ExtractEntities(req.Text)
	tm.EditDate = time.Now().Unix()
	rec.Text = req.Text
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(r.Context(), rec)

	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: rec.ProjectID, BotID: rec.BotID, ChatID: rec.ChatID, Data: rec})

	// Emit edited_message or edited_channel_post update to bot(s)
	chat, _ := s.Store.GetChatByID(r.Context(), rec.ChatID)
	buildUpd := func() telegram.Update {
		tmCopy := tm
		if chat != nil && chat.Type == "channel" {
			return telegram.Update{EditedChannel: &tmCopy}
		}
		return telegram.Update{EditedMessage: &tmCopy}
	}
	botID := req.BotID
	if botID == 0 {
		botID = rec.BotID
	}
	if botID > 0 {
		if bot, berr := s.Store.GetBotByID(r.Context(), botID); berr == nil {
			_, _ = s.EnqueueUpdate(r.Context(), bot, buildUpd())
		}
	} else {
		bots, _ := s.Store.ListBots(r.Context(), rec.ProjectID)
		for i := range bots {
			b := &bots[i]
			if chat != nil && (chat.Type == "group" || chat.Type == "supergroup") {
				if !s.Permissions.ShouldBotReceiveGroupMessage(r.Context(), b, chat, req.Text, false) {
					continue
				}
			}
			_, _ = s.EnqueueUpdate(r.Context(), b, buildUpd())
		}
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Service) ctlDeleteMessage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ChatID    int64 `json:"chat_id"`
		MessageID int64 `json:"message_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	rec, err := s.Store.GetMessage(r.Context(), req.ChatID, req.MessageID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "message not found")
		return
	}
	rec.Deleted = true
	_ = s.Store.UpdateMessage(r.Context(), rec)
	s.Bus.Publish(events.Event{Type: "message_deleted", ProjectID: rec.ProjectID, BotID: rec.BotID, ChatID: rec.ChatID, Data: map[string]any{"chat_id": rec.ChatID, "message_id": rec.MessageID}})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Service) ctlUploadFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := r.ParseMultipartForm(s.Security.MaxUploadBytes); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	f, fh, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "missing multipart 'file' field")
		return
	}
	defer f.Close()

	projID := r.FormValue("project_id")
	if projID == "" {
		projID = "default"
	}
	rec, err := s.SaveUploadedFile(r.Context(), projID, 0, fh.Filename, fh.Header.Get("Content-Type"), f)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Service) ctlDownloadFile(w http.ResponseWriter, r *http.Request) {
	fileID := strings.TrimPrefix(r.URL.Path, "/api/v1/files/")
	rec, err := s.Store.GetFile(r.Context(), fileID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	fullPath, err := security.SafeJoin(s.FilesDir, rec.LocalPath)
	if err != nil {
		writeErr(w, http.StatusForbidden, "invalid path")
		return
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file missing")
		return
	}
	if rec.MimeType != "" {
		w.Header().Set("Content-Type", rec.MimeType)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", security.SanitizeFilename(rec.FileName)))
	_, _ = w.Write(data)
}

func (s *Service) ctlClickButton(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in ClickButtonInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	cb, err := s.ClickInlineButton(r.Context(), in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cb)
}

func (s *Service) ctlVotePoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		PollID    string `json:"poll_id"`
		UserID    int64  `json:"user_id"`
		OptionIDs []int  `json:"option_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	poll, err := s.VotePoll(r.Context(), req.PollID, req.UserID, req.OptionIDs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, poll)
}

func (s *Service) ctlCallbacks(w http.ResponseWriter, r *http.Request) {
	projID := queryOrDefault(r, "project_id", "default")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.Store.ListCallbackQueries(r.Context(), projID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"callbacks": list})
}

func (s *Service) ctlUpdates(w http.ResponseWriter, r *http.Request) {
	projID := queryOrDefault(r, "project_id", "default")
	botID, _ := strconv.ParseInt(r.URL.Query().Get("bot_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.Store.ListUpdates(r.Context(), projID, botID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updates": list})
}

func (s *Service) ctlInjectUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		BotID  int64           `json:"bot_id"`
		Update telegram.Update `json:"update"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	bot, err := s.Store.GetBotByID(r.Context(), req.BotID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bot not found")
		return
	}
	rec, err := s.EnqueueUpdate(r.Context(), bot, req.Update)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Service) ctlInvoices(w http.ResponseWriter, r *http.Request) {
	projID := queryOrDefault(r, "project_id", "default")
	botID, _ := strconv.ParseInt(r.URL.Query().Get("bot_id"), 10, 64)
	list, err := s.Store.ListInvoices(r.Context(), projID, botID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invoices": list})
}

func (s *Service) ctlSimulatePayment(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in payments.SimulatePaymentInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	inv, err := s.Payments.SimulatePayment(r.Context(), in, s)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *Service) ctlRefundPayment(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		BotID    int64  `json:"bot_id"`
		UserID   int64  `json:"user_id"`
		ChargeID string `json:"telegram_payment_charge_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	bot, err := s.Store.GetBotByID(r.Context(), req.BotID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bot not found")
		return
	}
	if err := s.Payments.RefundStarPayment(r.Context(), bot, req.UserID, req.ChargeID, s); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"refunded": true})
}

func (s *Service) ctlStarTransactions(w http.ResponseWriter, r *http.Request) {
	botID, _ := strconv.ParseInt(r.URL.Query().Get("bot_id"), 10, 64)
	txs, err := s.Store.ListStarTransactions(r.Context(), botID, 0, 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"transactions": txs})
}

func (s *Service) ctlWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	projID := queryOrDefault(r, "project_id", "default")
	botID, _ := strconv.ParseInt(r.URL.Query().Get("bot_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.Store.ListWebhookDeliveries(r.Context(), projID, botID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": list, "policy": s.Webhooks.Policy()})
}

func (s *Service) ctlFaults(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"rules": s.Faults.ListRules(), "seed": s.Faults.Seed()})
	case http.MethodPost:
		var rule faults.Rule
		if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		saved, err := s.Faults.AddRule(rule)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, saved)
	case http.MethodDelete:
		s.Faults.Clear()
		writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlFaultByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/faults/")
	if id == "seed" {
		s.ctlFaultSeed(w, r)
		return
	}
	if r.Method == http.MethodDelete {
		ok := s.Faults.DisableRule(id)
		writeJSON(w, http.StatusOK, map[string]any{"disabled": ok})
		return
	}
	writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
}

func (s *Service) ctlFaultSeed(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Seed int64 `json:"seed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	s.Faults.SetSeed(req.Seed)
	writeJSON(w, http.StatusOK, map[string]any{"seed": s.Faults.Seed()})
}

func (s *Service) ctlInspectorRequests(w http.ResponseWriter, r *http.Request) {
	f := storage.APIRequestFilter{
		ProjectID:  queryOrDefault(r, "project_id", "default"),
		APIMethod:  r.URL.Query().Get("method"),
		OnlyErrors: r.URL.Query().Get("errors") == "true",
	}
	f.BotID, _ = strconv.ParseInt(r.URL.Query().Get("bot_id"), 10, 64)
	f.Limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	f.Offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))

	logs, total, err := s.Store.ListAPIRequestLogs(r.Context(), f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": logs, "total": total})
}

func (s *Service) ctlInspectorRequestByID(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.URL.Path, "/api/v1/inspector/requests/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request id")
		return
	}
	rec, err := s.Store.GetAPIRequestLog(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "request not found")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Service) ctlInspectorExport(w http.ResponseWriter, r *http.Request) {
	projID := queryOrDefault(r, "project_id", "default")
	logs, total, err := s.Store.ListAPIRequestLogs(r.Context(), storage.APIRequestFilter{ProjectID: projID, Limit: 500})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="nero-inspector-report.json"`)
	writeJSON(w, http.StatusOK, map[string]any{
		"exported_at": time.Now().UTC(),
		"project_id":  projID,
		"total":       total,
		"requests":    logs,
	})
}

func (s *Service) ctlSnapshots(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		projID := queryOrDefault(r, "project_id", "default")
		list, err := s.Store.ListSnapshots(r.Context(), projID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"snapshots": list})
	case http.MethodPost:
		var req struct {
			ProjectID string `json:"project_id"`
			Name      string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ProjectID == "" {
			req.ProjectID = "default"
		}
		snap, err := s.Store.CreateSnapshot(r.Context(), req.ProjectID, req.Name)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		snap.DataJSON = ""
		writeJSON(w, http.StatusCreated, snap)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlSnapshotRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		SnapshotID string `json:"snapshot_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.SnapshotID == "" {
		writeErr(w, http.StatusBadRequest, "snapshot_id is required")
		return
	}
	snap, err := s.Store.RestoreSnapshot(r.Context(), req.SnapshotID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Bus.Publish(events.Event{Type: "state_reset", ProjectID: snap.ProjectID})
	writeJSON(w, http.StatusOK, map[string]any{"restored": true, "snapshot_id": snap.ID, "name": snap.Name})
}

func (s *Service) ctlScenarios(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		projID := queryOrDefault(r, "project_id", "default")
		list, err := s.Store.ListScenarios(r.Context(), projID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"scenarios": list})
	case http.MethodPost:
		var sc storage.ScenarioRecord
		if err := json.NewDecoder(r.Body).Decode(&sc); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if sc.ProjectID == "" {
			sc.ProjectID = "default"
		}
		if err := s.Store.SaveScenario(r.Context(), &sc); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, sc)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) ctlScenarioRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if scenarioRunnerHook == nil {
		writeErr(w, http.StatusServiceUnavailable, "scenario runner not registered")
		return
	}
	var req struct {
		ProjectID  string `json:"project_id"`
		ScenarioID string `json:"scenario_id"`
		Content    string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.ProjectID == "" {
		req.ProjectID = "default"
	}
	content := req.Content
	if content == "" && req.ScenarioID != "" {
		sc, err := s.Store.GetScenario(r.Context(), req.ScenarioID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "scenario not found")
			return
		}
		content = sc.Content
	}
	res, err := scenarioRunnerHook.RunScenarioYAML(r.Context(), req.ProjectID, content)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) ctlTestRuns(w http.ResponseWriter, r *http.Request) {
	projID := queryOrDefault(r, "project_id", "default")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.Store.ListTestRuns(r.Context(), projID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": list})
}

func queryOrDefault(r *http.Request, key, def string) string {
	v := strings.TrimSpace(r.URL.Query().Get(key))
	if v == "" {
		return def
	}
	return v
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
