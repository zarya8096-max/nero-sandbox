package emulator

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/inspector"
	"github.com/zarya8096-max/nero-sandbox/internal/payments"
	"github.com/zarya8096-max/nero-sandbox/internal/permissions"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

type apiRequestParams struct {
	values map[string]any
	files  map[string]*multipart.FileHeader
	raw    string
}

func (p *apiRequestParams) getString(key string) string {
	v, ok := p.values[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(t, 10)
	case int:
		return strconv.Itoa(t)
	case bool:
		return strconv.FormatBool(t)
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

func (p *apiRequestParams) getInt64(key string) (int64, bool) {
	v, ok := p.values[key]
	if !ok || v == nil {
		return 0, false
	}
	switch t := v.(type) {
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n, true
		}
		if f, err := t.Float64(); err == nil {
			return int64(f), true
		}
		return 0, false
	case float64:
		return int64(t), true
	case int64:
		return t, true
	case int:
		return int64(t), true
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return 0, false
		}
		n, err := strconv.ParseInt(s, 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func (p *apiRequestParams) getInt(key string) (int, bool) {
	n, ok := p.getInt64(key)
	return int(n), ok
}

func (p *apiRequestParams) getFloat64(key string) (float64, bool) {
	v, ok := p.values[key]
	if !ok || v == nil {
		return 0, false
	}
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func (p *apiRequestParams) getBool(key string) bool {
	v, ok := p.values[key]
	if !ok || v == nil {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		b, _ := strconv.ParseBool(strings.TrimSpace(t))
		return b
	case json.Number:
		f, err := t.Float64()
		return err == nil && f != 0
	case float64:
		return t != 0
	default:
		return false
	}
}

func (p *apiRequestParams) decodeJSONField(key string, dst any) error {
	v, ok := p.values[key]
	if !ok || v == nil {
		return nil
	}
	switch t := v.(type) {
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		return json.Unmarshal([]byte(t), dst)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, dst)
	}
}

func parseAPIRequest(r *http.Request, maxUploadBytes int64) (*apiRequestParams, error) {
	params := &apiRequestParams{
		values: make(map[string]any),
		files:  make(map[string]*multipart.FileHeader),
	}

	// Query parameters first (lower precedence than body)
	for k, vals := range r.URL.Query() {
		if len(vals) > 0 {
			params.values[k] = vals[0]
		}
	}

	if r.Body == nil || r.Method == http.MethodGet {
		if len(params.values) > 0 {
			b, _ := json.Marshal(params.values)
			params.raw = string(b)
		}
		return params, nil
	}

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	switch {
	case strings.HasPrefix(ct, "multipart/form-data"):
		if maxUploadBytes <= 0 {
			maxUploadBytes = 20 * 1024 * 1024
		}
		// Cap total request body safely (64 MiB default or maxUploadBytes + 8 MiB) to prevent OOM DoS
		bodyCap := maxUploadBytes + 8*1024*1024
		if bodyCap < 64*1024*1024 {
			bodyCap = 64 * 1024 * 1024
		}
		r.Body = io.NopCloser(io.LimitReader(r.Body, bodyCap))
		memLimit := maxUploadBytes
		if memLimit > 32*1024*1024 {
			memLimit = 32 * 1024 * 1024
		}
		if err := r.ParseMultipartForm(memLimit); err != nil {
			return nil, fmt.Errorf("parse multipart form: %w", err)
		}
		if r.MultipartForm != nil {
			for k, vals := range r.MultipartForm.Value {
				if len(vals) > 0 {
					params.values[k] = vals[0]
				}
			}
			for k, fhs := range r.MultipartForm.File {
				if len(fhs) > 0 {
					params.files[k] = fhs[0]
				}
			}
		}
		summary := map[string]any{"fields": params.values}
		if len(params.files) > 0 {
			fnames := make(map[string]string, len(params.files))
			for k, fh := range params.files {
				fnames[k] = fmt.Sprintf("%s (%d bytes)", fh.Filename, fh.Size)
			}
			summary["files"] = fnames
		}
		b, _ := json.Marshal(summary)
		params.raw = string(b)

	case strings.HasPrefix(ct, "application/x-www-form-urlencoded"):
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
		if err != nil {
			return nil, err
		}
		params.raw = string(bodyBytes)
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		for k, vals := range r.PostForm {
			if len(vals) > 0 {
				params.values[k] = vals[0]
			}
		}

	default:
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
		if err != nil {
			return nil, err
		}
		trimmed := bytes.TrimSpace(bodyBytes)
		params.raw = string(trimmed)
		if len(trimmed) > 0 {
			var obj map[string]any
			dec := json.NewDecoder(bytes.NewReader(trimmed))
			dec.UseNumber()
			if err := dec.Decode(&obj); err != nil {
				return nil, fmt.Errorf("invalid JSON body: %w", err)
			}
			for k, v := range obj {
				params.values[k] = v
			}
		}
	}
	return params, nil
}

// handleBotFileDownload serves /file/bot<TOKEN>/<file_path> (and /file/bot<TOKEN>/test/<file_path>) securely from FilesDir.
func (s *Service) handleBotFileDownload(w http.ResponseWriter, r *http.Request) {
	normPath := "/" + strings.TrimLeft(r.URL.Path, "/")
	rest := strings.TrimPrefix(normPath, "/file/bot")
	idx := strings.Index(rest, "/")
	if idx <= 0 {
		writeTGJSON(w, http.StatusNotFound, telegram.Err(404, "Not Found"))
		return
	}
	token := rest[:idx]
	filePath := strings.TrimPrefix(rest[idx+1:], "test/")

	bot, err := s.Store.GetBotByToken(r.Context(), token)
	if err != nil {
		writeTGJSON(w, http.StatusUnauthorized, telegram.Err(401, "Unauthorized"))
		return
	}

	fullPath, err := security.SafeJoin(s.FilesDir, filePath)
	if err != nil {
		writeTGJSON(w, http.StatusForbidden, telegram.Err(403, "Forbidden: invalid file path"))
		return
	}
	rec, err := s.Store.GetFileByPath(r.Context(), filePath)
	if err != nil || rec.ProjectID != bot.ProjectID {
		writeTGJSON(w, http.StatusNotFound, telegram.Err(404, "Not Found: file does not exist"))
		return
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		writeTGJSON(w, http.StatusNotFound, telegram.Err(404, "Not Found: file missing on disk"))
		return
	}
	if rec.MimeType != "" {
		w.Header().Set("Content-Type", rec.MimeType)
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", security.SanitizeFilename(rec.FileName)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleBotAPI handles all /bot<TOKEN>/<METHOD> (and /bot<TOKEN>/test/<METHOD>) Telegram Bot API calls.
func (s *Service) handleBotAPI(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	normPath := "/" + strings.TrimLeft(r.URL.Path, "/")
	rest := strings.TrimPrefix(normPath, "/bot")
	idx := strings.Index(rest, "/")
	if idx <= 0 || idx == len(rest)-1 {
		writeTGJSON(w, http.StatusNotFound, telegram.Err(404, "Not Found: expected /bot<TOKEN>/<method>"))
		return
	}
	token := rest[:idx]
	method := strings.Trim(rest[idx+1:], "/")
	if strings.HasPrefix(strings.ToLower(method), "test/") {
		method = strings.Trim(method[5:], "/")
	}

	bot, err := s.Store.GetBotByToken(r.Context(), token)
	if err != nil {
		resp := telegram.Err(401, "Unauthorized")
		b := writeTGJSON(w, http.StatusUnauthorized, resp)
		s.Inspector.Record(r.Context(), inspector.RecordEntry{
			ProjectID:    "default",
			BotToken:     token,
			HTTPMethod:   r.Method,
			APIMethod:    method,
			Path:         r.URL.Path,
			Headers:      r.Header,
			ResponseBody: string(b),
			StatusCode:   http.StatusUnauthorized,
			OK:           false,
			ErrorCode:    401,
			ErrorMessage: resp.Description,
			Duration:     time.Since(start),
		})
		return
	}

	params, err := parseAPIRequest(r, s.Security.MaxUploadBytes)
	if err != nil {
		resp := telegram.Err(400, "Bad Request: "+err.Error())
		b := writeTGJSON(w, http.StatusBadRequest, resp)
		s.Inspector.Record(r.Context(), inspector.RecordEntry{
			ProjectID:    bot.ProjectID,
			BotID:        bot.ID,
			BotToken:     bot.Token,
			HTTPMethod:   r.Method,
			APIMethod:    method,
			Path:         r.URL.Path,
			Headers:      r.Header,
			ResponseBody: string(b),
			StatusCode:   http.StatusBadRequest,
			OK:           false,
			ErrorCode:    400,
			ErrorMessage: resp.Description,
			Duration:     time.Since(start),
		})
		return
	}

	chatID, _ := params.getInt64("chat_id")

	// Evaluate Fault Injection Engine before executing method
	faultDec := s.Faults.EvaluateAPI(bot.ID, method)
	if faultDec.Matched {
		s.Bus.Publish(events.Event{
			Type:      "fault_triggered",
			ProjectID: bot.ProjectID,
			BotID:     bot.ID,
			ChatID:    chatID,
			Data:      map[string]any{"rule_id": faultDec.RuleID, "type": faultDec.RuleType, "method": method},
		})
		if faultDec.Delay > 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(faultDec.Delay):
			}
		}
		if faultDec.ConnectionReset {
			s.Inspector.Record(r.Context(), inspector.RecordEntry{
				ProjectID:     bot.ProjectID,
				BotID:         bot.ID,
				BotToken:      bot.Token,
				ChatID:        chatID,
				HTTPMethod:    r.Method,
				APIMethod:     method,
				Path:          r.URL.Path,
				Headers:       r.Header,
				RequestBody:   params.raw,
				StatusCode:    0,
				OK:            false,
				ErrorMessage:  "connection reset by injected fault",
				Duration:      time.Since(start),
				FaultInjected: string(faultDec.RuleType),
			})
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, herr := hj.Hijack(); herr == nil {
					_ = conn.Close()
					return
				}
			}
			// Fallback when running under httptest.ResponseRecorder (no hijacker)
			w.Header().Set("Connection", "close")
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if faultDec.InvalidBody {
			invalidPayload := "{invalid-json-from-nero-fault-injector"
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(invalidPayload))
			s.Inspector.Record(r.Context(), inspector.RecordEntry{
				ProjectID:     bot.ProjectID,
				BotID:         bot.ID,
				BotToken:      bot.Token,
				ChatID:        chatID,
				HTTPMethod:    r.Method,
				APIMethod:     method,
				Path:          r.URL.Path,
				Headers:       r.Header,
				RequestBody:   params.raw,
				ResponseBody:  invalidPayload,
				StatusCode:    http.StatusOK,
				OK:            false,
				ErrorMessage:  "invalid API response injected",
				Duration:      time.Since(start),
				FaultInjected: string(faultDec.RuleType),
			})
			return
		}
		if faultDec.HTTPStatus > 0 {
			var resp telegram.APIResponse
			if faultDec.RetryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(faultDec.RetryAfter))
				resp = telegram.ErrWithRetry(faultDec.HTTPStatus, faultDec.ErrorMessage, faultDec.RetryAfter)
			} else {
				resp = telegram.Err(faultDec.HTTPStatus, faultDec.ErrorMessage)
			}
			b := writeTGJSON(w, faultDec.HTTPStatus, resp)
			s.Inspector.Record(r.Context(), inspector.RecordEntry{
				ProjectID:     bot.ProjectID,
				BotID:         bot.ID,
				BotToken:      bot.Token,
				ChatID:        chatID,
				HTTPMethod:    r.Method,
				APIMethod:     method,
				Path:          r.URL.Path,
				Headers:       r.Header,
				RequestBody:   params.raw,
				ResponseBody:  string(b),
				StatusCode:    faultDec.HTTPStatus,
				OK:            false,
				ErrorCode:     faultDec.HTTPStatus,
				ErrorMessage:  faultDec.ErrorMessage,
				Duration:      time.Since(start),
				FaultInjected: string(faultDec.RuleType),
			})
			return
		}
	}

	status, resp := s.dispatchBotMethod(r.Context(), bot, method, params)
	if status == http.StatusTooManyRequests && resp.Parameters != nil && resp.Parameters.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(resp.Parameters.RetryAfter))
	}
	b := writeTGJSON(w, status, resp)

	s.Inspector.Record(r.Context(), inspector.RecordEntry{
		ProjectID:    bot.ProjectID,
		BotID:        bot.ID,
		BotToken:     bot.Token,
		ChatID:       chatID,
		HTTPMethod:   r.Method,
		APIMethod:    method,
		Path:         r.URL.Path,
		Headers:      r.Header,
		RequestBody:  params.raw,
		ResponseBody: string(b),
		StatusCode:   status,
		OK:           resp.OK,
		ErrorCode:    resp.ErrorCode,
		ErrorMessage: resp.Description,
		Duration:     time.Since(start),
	})
}

func (s *Service) dispatchBotMethod(ctx context.Context, bot *storage.BotRecord, method string, p *apiRequestParams) (int, telegram.APIResponse) {
	switch strings.ToLower(method) {
	case "getme":
		return 200, telegram.OK(BotToFullInfo(bot))
	case "logout", "close":
		return 200, telegram.OK(true)

	case "getupdates":
		return s.apiGetUpdates(ctx, bot, p)

	case "sendmessage":
		return s.apiSendMessage(ctx, bot, p)

	case "editmessagetext":
		return s.apiEditMessageText(ctx, bot, p)

	case "editmessagecaption":
		return s.apiEditMessageCaption(ctx, bot, p)

	case "editmessagereplymarkup":
		return s.apiEditMessageReplyMarkup(ctx, bot, p)

	case "deletemessage":
		return s.apiDeleteMessage(ctx, bot, p)

	case "deletemessages":
		return s.apiDeleteMessages(ctx, bot, p)

	case "forwardmessage":
		return s.apiForwardOrCopyMessage(ctx, bot, p, true)

	case "copymessage":
		return s.apiForwardOrCopyMessage(ctx, bot, p, false)

	case "answercallbackquery":
		return s.apiAnswerCallbackQuery(ctx, bot, p)

	case "sendphoto":
		return s.apiSendMedia(ctx, bot, p, "photo")
	case "sendvideo":
		return s.apiSendMedia(ctx, bot, p, "video")
	case "sendaudio":
		return s.apiSendMedia(ctx, bot, p, "audio")
	case "sendvoice":
		return s.apiSendMedia(ctx, bot, p, "voice")
	case "senddocument":
		return s.apiSendMedia(ctx, bot, p, "document")
	case "sendanimation":
		return s.apiSendMedia(ctx, bot, p, "animation")
	case "sendsticker":
		return s.apiSendMedia(ctx, bot, p, "sticker")

	case "sendmediagroup":
		return s.apiSendMediaGroup(ctx, bot, p)

	case "sendlocation":
		return s.apiSendLocation(ctx, bot, p)

	case "sendcontact":
		return s.apiSendContact(ctx, bot, p)

	case "getfile":
		return s.apiGetFile(ctx, bot, p)

	case "sendchataction":
		return s.apiSendChatAction(ctx, bot, p)

	case "setwebhook":
		return s.apiSetWebhook(ctx, bot, p)
	case "deletewebhook":
		return s.apiDeleteWebhook(ctx, bot, p)
	case "getwebhookinfo":
		return s.apiGetWebhookInfo(ctx, bot)

	case "getchat":
		return s.apiGetChat(ctx, bot, p)
	case "getchatmember":
		return s.apiGetChatMember(ctx, bot, p)
	case "getchatmembercount", "getchatmemberscount":
		return s.apiGetChatMemberCount(ctx, bot, p)
	case "getchatadministrators":
		return s.apiGetChatAdministrators(ctx, bot, p)

	case "setmycommands":
		return s.apiSetMyCommands(ctx, bot, p)
	case "getmycommands":
		return s.apiGetMyCommands(bot)
	case "deletemycommands":
		bot.CommandsJSON = "[]"
		_ = s.Store.UpdateBot(ctx, bot)
		return 200, telegram.OK(true)

	case "setmydescription":
		bot.Description = p.getString("description")
		_ = s.Store.UpdateBot(ctx, bot)
		return 200, telegram.OK(true)
	case "getmydescription":
		return 200, telegram.OK(telegram.BotDescription{Description: bot.Description})

	case "setmyshortdescription":
		bot.ShortDescription = p.getString("short_description")
		_ = s.Store.UpdateBot(ctx, bot)
		return 200, telegram.OK(true)
	case "getmyshortdescription":
		return 200, telegram.OK(telegram.BotShortDescription{ShortDescription: bot.ShortDescription})

	case "pinchatmessage":
		return s.apiPinChatMessage(ctx, bot, p)
	case "unpinchatmessage":
		return s.apiUnpinChatMessage(ctx, bot, p)

	case "banchatmember", "kickchatmember":
		return s.apiBanChatMember(ctx, bot, p)
	case "unbanchatmember":
		return s.apiUnbanChatMember(ctx, bot, p)
	case "restrictchatmember":
		return s.apiRestrictChatMember(ctx, bot, p)
	case "promotechatmember":
		return s.apiPromoteChatMember(ctx, bot, p)

	case "sendpoll":
		return s.apiSendPoll(ctx, bot, p)
	case "stoppoll":
		return s.apiStopPoll(ctx, bot, p)

	case "sendinvoice":
		return s.apiSendInvoice(ctx, bot, p)
	case "createinvoicelink":
		return s.apiCreateInvoiceLink(ctx, bot, p)
	case "answerprecheckoutquery":
		return s.apiAnswerPreCheckoutQuery(ctx, bot, p)
	case "refundstarpayment":
		return s.apiRefundStarPayment(ctx, bot, p)
	case "getstartransactions":
		return s.apiGetStarTransactions(ctx, bot, p)
	case "getmystarbalance":
		return 200, telegram.OK(telegram.StarAmount{Amount: bot.StarBalance})

	case "answerinlinequery":
		return s.apiAnswerInlineQuery(ctx, bot, p)
	case "setmessagereaction":
		return s.apiSetMessageReaction(ctx, bot, p)
	case "createforumtopic":
		return s.apiCreateForumTopic(ctx, bot, p)
	case "closeforumtopic":
		return s.apiSetForumTopicClosed(ctx, bot, p, true)
	case "reopenforumtopic":
		return s.apiSetForumTopicClosed(ctx, bot, p, false)
	case "sendmessagedraft":
		return s.apiSendMessageDraft(ctx, bot, p)

	// Bot API 10.1–10.5 Rich Messages, Widgets, Ephemeral Messages & Settings
	case "setmysettings":
		return s.apiSetMySettings(ctx, bot, p)
	case "setmyname":
		return s.apiSetMyName(ctx, bot, p)
	case "getmyname":
		return s.apiGetMyName(bot)
	case "setchatmenubutton":
		return s.apiSetChatMenuButton(ctx, bot, p)
	case "getchatmenubutton":
		return s.apiGetChatMenuButton(bot)
	case "setmydefaultadministratorrights":
		return s.apiSetMyDefaultAdministratorRights(ctx, bot, p)
	case "getmydefaultadministratorrights":
		return s.apiGetMyDefaultAdministratorRights(bot)
	case "sendrichmessage":
		return s.apiSendRichMessage(ctx, bot, p)
	case "sendrichmessagedraft":
		return s.apiSendRichMessageDraft(ctx, bot, p)
	case "editmessagerichmessage":
		return s.apiEditMessageRichMessage(ctx, bot, p)
	case "sendwidget":
		return s.apiSendWidget(ctx, bot, p)
	case "editephemeralmessagetext":
		return s.apiEditEphemeralMessageText(ctx, bot, p)
	case "editephemeralmessagecaption":
		return s.apiEditEphemeralMessageCaption(ctx, bot, p)
	case "editephemeralmessagemedia":
		return s.apiEditEphemeralMessageMedia(ctx, bot, p)
	case "editephemeralmessagereplymarkup":
		return s.apiEditEphemeralMessageReplyMarkup(ctx, bot, p)
	case "deleteephemeralmessage":
		return s.apiDeleteEphemeralMessage(ctx, bot, p)

	// Bot API 7.x–10.2 Checklists, Paid Media, Gifts, Business, Prepared Inline, WebApp
	case "sendchecklist":
		return s.apiSendChecklist(ctx, bot, p)
	case "editmessagechecklist":
		return s.apiEditMessageChecklist(ctx, bot, p)
	case "sendpaidmedia":
		return s.apiSendPaidMedia(ctx, bot, p)
	case "getavailablegifts":
		return s.apiGetAvailableGifts()
	case "sendgift":
		return s.apiSendGift(ctx, bot, p)
	case "getbusinessconnection":
		return s.apiGetBusinessConnection(ctx, bot, p)
	case "readbusinessmessage":
		return s.apiReadBusinessMessage(ctx, bot, p)
	case "deletebusinessmessages":
		return s.apiDeleteBusinessMessages(ctx, bot, p)
	case "setbusinessaccountname":
		return s.apiSetBusinessAccountField(ctx, bot, p, "name")
	case "setbusinessaccountbio":
		return s.apiSetBusinessAccountField(ctx, bot, p, "bio")
	case "setbusinessaccountusername":
		return s.apiSetBusinessAccountField(ctx, bot, p, "username")
	case "getbusinessaccountstarbalance":
		return s.apiGetBusinessAccountStarBalance(ctx, bot, p)
	case "savepreparedinlinemessage":
		return s.apiSavePreparedInlineMessage(ctx, bot, p)
	case "answerwebappquery":
		return s.apiAnswerWebAppQuery(ctx, bot, p)

	// Extended standard Bot API methods
	case "senddice":
		return s.apiSendDice(ctx, bot, p)
	case "sendvenue":
		return s.apiSendVenue(ctx, bot, p)
	case "sendvideonote":
		return s.apiSendVideoNote(ctx, bot, p)
	case "editmessagemedia":
		return s.apiEditMessageMedia(ctx, bot, p)
	case "editmessagelivelocation":
		return s.apiEditOrStopLiveLocation(ctx, bot, p, false)
	case "stopmessagelivelocation":
		return s.apiEditOrStopLiveLocation(ctx, bot, p, true)
	case "unpinallchatmessages":
		return s.apiUnpinAllChatMessages(ctx, bot, p)
	case "leavechat":
		return s.apiLeaveChat(ctx, bot, p)
	case "setchattitle":
		return s.apiSetChatField(ctx, bot, p, "title")
	case "setchatdescription":
		return s.apiSetChatField(ctx, bot, p, "description")
	case "setchatpermissions":
		return s.apiSetChatField(ctx, bot, p, "permissions")
	case "setchatadministratorcustomtitle":
		return s.apiSetChatAdminCustomTitle(ctx, bot, p)
	case "exportchatinvitelink":
		return s.apiCreateOrExportInviteLink(ctx, bot, p, true)
	case "createchatinvitelink":
		return s.apiCreateOrExportInviteLink(ctx, bot, p, false)
	case "revokechatinvitelink":
		return s.apiRevokeInviteLink(ctx, bot, p)
	case "approvechatjoinrequest":
		return s.apiHandleJoinRequest(ctx, bot, p, true)
	case "declinechatjoinrequest":
		return s.apiHandleJoinRequest(ctx, bot, p, false)
	case "getuserprofilephotos":
		return s.apiGetUserProfilePhotos(ctx, bot, p)
	case "getuserchatboosts":
		return 200, telegram.OK(telegram.UserChatBoosts{Boosts: []map[string]any{}})
	case "editforumtopic":
		return s.apiEditForumTopic(ctx, bot, p)
	case "deleteforumtopic":
		return s.apiDeleteForumTopic(ctx, bot, p)
	case "unpinallforumtopicmessages":
		return 200, telegram.OK(true)

	default:
		return 404, telegram.Err(404, fmt.Sprintf("Not Found: method %q is not implemented in Nero Sandbox (see docs/API_COMPATIBILITY.md)", method))
	}
}

func (s *Service) resolveChat(ctx context.Context, projectID string, p *apiRequestParams, key string) (*storage.ChatRecord, int, *telegram.APIResponse) {
	checkMigrated := func(c *storage.ChatRecord) (*storage.ChatRecord, int, *telegram.APIResponse) {
		if c.MigratedToChatID != 0 {
			resp := telegram.ErrWithMigrate("Bad Request: group chat was upgraded to a supergroup chat", c.MigratedToChatID)
			return nil, 400, &resp
		}
		return c, 0, nil
	}
	if id, ok := p.getInt64(key); ok && id != 0 {
		chat, err := s.Store.GetChatByID(ctx, id)
		if err == nil {
			return checkMigrated(chat)
		}
		// Auto-provision private chat if a known user ID is targeted
		if id > 0 {
			if u, uerr := s.Store.GetUserByID(ctx, id); uerr == nil {
				_ = s.EnsurePrivateChat(ctx, projectID, u)
				if chat, cerr := s.Store.GetChatByID(ctx, id); cerr == nil {
					return checkMigrated(chat)
				}
			}
			// Check if target is another bot -> authentic 403 bots can't send messages to bots
			if _, berr := s.Store.GetBotByID(ctx, id); berr == nil {
				resp := telegram.Err(403, "Forbidden: bots can't send messages to bots")
				return nil, 403, &resp
			}
		}
		resp := telegram.Err(400, "Bad Request: chat not found")
		return nil, 400, &resp
	}
	if uname := p.getString(key); uname != "" {
		chat, err := s.Store.GetChatByUsername(ctx, projectID, uname)
		if err == nil {
			return checkMigrated(chat)
		}
		resp := telegram.Err(400, "Bad Request: chat not found")
		return nil, 400, &resp
	}
	resp := telegram.Err(400, fmt.Sprintf("Bad Request: %s is required", key))
	return nil, 400, &resp
}

// checkBotSendGuards enforces permissions, initiate-conversation rule, and real Telegram rate limits.
func (s *Service) checkBotSendGuards(ctx context.Context, bot *storage.BotRecord, chat *storage.ChatRecord) (int, *telegram.APIResponse) {
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionSendMessage); err != nil {
		code := permissionStatus(err)
		r := telegram.Err(code, err.Error())
		return code, &r
	}
	fid := s.Fidelity()
	if fid.EnforceInitiateRule && chat.Type == "private" {
		started, err := s.Store.HasBotUserStarted(ctx, bot.ID, chat.ID)
		if err == nil && !started {
			r := telegram.Err(403, "Forbidden: bot can't initiate conversation with a user")
			return 403, &r
		}
	}
	if ok, retry, reason := s.RateLimiter.Allow(bot.ID, chat.ID, chat.Type); !ok {
		r := telegram.ErrWithRetry(429, reason, retry)
		return 429, &r
	}
	return 0, nil
}

func (s *Service) apiGetUpdates(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	if bot.WebhookURL != "" {
		return 409, telegram.Err(409, "Conflict: can't use getUpdates method while webhook is active; use deleteWebhook to delete the webhook first")
	}

	acquired, releasePoller := s.tryAcquirePoller(bot.ID)
	if !acquired {
		return 409, telegram.Err(409, "Conflict: terminated by other getUpdates request; make sure that only one bot instance is running")
	}
	defer releasePoller()

	offset, hasOffset := p.getInt64("offset")
	limit, hasLimit := p.getInt("limit")
	if !hasLimit || limit <= 0 || limit > 100 {
		limit = 100
	}
	timeoutSec, _ := p.getInt("timeout")
	if timeoutSec < 0 {
		timeoutSec = 0
	}
	if timeoutSec > 60 {
		timeoutSec = 60
	}

	// Real Telegram allowed_updates semantics:
	// - If provided: persists for subsequent getUpdates calls ([] resets to defaults).
	// - If omitted: retains previously set allowed_updates.
	// - By default (when empty), chat_member / message_reaction / message_reaction_count are EXCLUDED!
	var allowed []string
	if _, explicitlyProvided := p.values["allowed_updates"]; explicitlyProvided {
		_ = p.decodeJSONField("allowed_updates", &allowed)
		if len(allowed) == 0 {
			bot.PollingAllowedJSON = ""
		} else {
			bot.PollingAllowedJSON = telegram.MustMarshalJSON(allowed)
		}
		_ = s.Store.UpdateBot(ctx, bot)
	} else if bot.PollingAllowedJSON != "" {
		_ = json.Unmarshal([]byte(bot.PollingAllowedJSON), &allowed)
	}
	enforceDefaults := s.Fidelity().EnforceAllowedUpdatesDefaults

	if hasOffset && offset > 0 {
		_ = s.Store.AcknowledgeUpdatesBefore(ctx, bot.ID, offset)
	} else if hasOffset && offset < 0 {
		// Real Telegram Bot API spec: negative offset returns the last -offset updates
		// and forgets all previous updates in the queue.
		if allPending, perr := s.Store.ListPendingUpdates(ctx, bot.ID, 0, 1000, nil); perr == nil && len(allPending) > 0 {
			keep := int(-offset)
			if keep < len(allPending) {
				cutoffID := allPending[len(allPending)-keep].UpdateID
				_ = s.Store.AcknowledgeUpdatesBefore(ctx, bot.ID, cutoffID)
				offset = cutoffID
			} else {
				offset = 0
			}
		} else {
			offset = 0
		}
	}

	fetch := func() ([]telegram.Update, error) {
		var excludes []string
		if len(allowed) == 0 && enforceDefaults {
			excludes = []string{"chat_member", "message_reaction", "message_reaction_count"}
		}
		recs, err := s.Store.ListPendingUpdates(ctx, bot.ID, offset, limit, allowed, excludes...)
		if err != nil {
			return nil, err
		}
		out := make([]telegram.Update, 0, len(recs))
		for _, rec := range recs {
			var u telegram.Update
			if err := json.Unmarshal([]byte(rec.PayloadJSON), &u); err == nil {
				out = append(out, u)
			}
		}
		return out, nil
	}

	updates, err := fetch()
	if err != nil {
		return 500, telegram.Err(500, "Internal Server Error: "+err.Error())
	}
	if len(updates) > 0 || timeoutSec == 0 {
		return 200, telegram.OK(updates)
	}

	// Blocking long-polling until an update arrives or timeout expires
	waitCh, cancel := s.Bus.WaitForBot(bot.ID)
	defer cancel()

	// Re-check immediately after subscribing to avoid race between fetch and subscribe
	if updates, err = fetch(); err == nil && len(updates) > 0 {
		return 200, telegram.OK(updates)
	}

	timer := time.NewTimer(time.Duration(timeoutSec) * time.Second)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return 200, telegram.OK([]telegram.Update{})
		case <-timer.C:
			return 200, telegram.OK([]telegram.Update{})
		case <-waitCh:
			updates, err = fetch()
			if err != nil {
				return 500, telegram.Err(500, err.Error())
			}
			if len(updates) > 0 {
				return 200, telegram.OK(updates)
			}
		}
	}
}

func (s *Service) persistBotMessage(ctx context.Context, bot *storage.BotRecord, chat *storage.ChatRecord, tm telegram.Message, mediaType, fileID, replyMarkupRaw string) (*telegram.Message, error) {
	chatTG := s.ChatRecordToTelegram(ctx, chat)
	tm.Date = time.Now().Unix()
	tm.Chat = chatTG
	if chat.Type == "channel" {
		// Real Telegram channel posts omit `from` and populate `sender_chat`.
		chatCopy := chatTG
		tm.From = nil
		tm.SenderChat = &chatCopy
	} else {
		botUser := BotToTelegramUser(bot, false)
		tm.From = &botUser
	}

	rec := &storage.MessageRecord{
		ProjectID:          bot.ProjectID,
		BotID:              bot.ID,
		ChatID:             chat.ID,
		FromUserID:         bot.ID,
		IsFromBot:          true,
		Text:               tm.Text,
		Caption:            tm.Caption,
		MediaType:          mediaType,
		FileID:             fileID,
		ReplyMarkupJSON:    replyMarkupRaw,
		IsEphemeral:        tm.IsEphemeral,
		EphemeralMessageID: tm.EphemeralMessageID,
	}
	if tm.ReceiverUser != nil {
		rec.ReceiverUserID = tm.ReceiverUser.ID
	}
	if tm.ReplyToMessage != nil {
		rec.ReplyToMsgID = tm.ReplyToMessage.MessageID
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
	return &tm, nil
}

func parseReplyMarkupStrict(p *apiRequestParams, enforce bool) (*telegram.InlineKeyboardMarkup, string, error) {
	rawVal, ok := p.values["reply_markup"]
	if !ok || rawVal == nil {
		return nil, "", nil
	}
	var rawStr string
	if s, ok := rawVal.(string); ok {
		rawStr = strings.TrimSpace(s)
		if rawStr == "" {
			return nil, "", nil
		}
	} else {
		b, err := json.Marshal(rawVal)
		if err != nil {
			if enforce {
				return nil, "", fmt.Errorf("Bad Request: can't parse reply keyboard markup JSON object")
			}
			return nil, "", nil
		}
		rawStr = string(b)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(rawStr), &obj); err != nil || obj == nil {
		if enforce {
			return nil, "", fmt.Errorf("Bad Request: can't parse reply keyboard markup JSON object")
		}
		return nil, rawStr, nil
	}
	_, hasIKB := obj["inline_keyboard"]
	_, hasRKB := obj["keyboard"]
	_, hasRM := obj["remove_keyboard"]
	_, hasFR := obj["force_reply"]
	if !hasIKB && !hasRKB && !hasRM && !hasFR {
		if enforce {
			return nil, "", fmt.Errorf("Bad Request: can't parse reply keyboard markup JSON object")
		}
	}
	var ikm telegram.InlineKeyboardMarkup
	if hasIKB {
		if err := json.Unmarshal([]byte(rawStr), &ikm); err != nil {
			if enforce {
				return nil, "", fmt.Errorf("Bad Request: can't parse inline keyboard markup JSON object")
			}
		} else if len(ikm.InlineKeyboard) > 0 {
			return &ikm, rawStr, nil
		}
	}
	return nil, rawStr, nil
}

func parseReplyMarkup(p *apiRequestParams) (*telegram.InlineKeyboardMarkup, string) {
	ikm, raw, _ := parseReplyMarkupStrict(p, false)
	return ikm, raw
}

func (s *Service) attachReplyTo(ctx context.Context, chatID int64, p *apiRequestParams, tm *telegram.Message) error {
	replyID, ok := p.getInt64("reply_to_message_id")
	allowWithoutReply := p.getBool("allow_sending_without_reply")
	if !ok {
		var rp struct {
			MessageID                int64 `json:"message_id"`
			AllowSendingWithoutReply bool  `json:"allow_sending_without_reply"`
		}
		if p.decodeJSONField("reply_parameters", &rp) == nil && rp.MessageID > 0 {
			replyID = rp.MessageID
			allowWithoutReply = rp.AllowSendingWithoutReply
			ok = true
		}
	}
	if ok && replyID > 0 {
		ref, err := s.Store.GetMessage(ctx, chatID, replyID)
		if err != nil || ref.Deleted {
			if s.Fidelity().EnforceReplyTargetExists && !allowWithoutReply {
				return fmt.Errorf("Bad Request: message to be replied not found")
			}
			return nil
		}
		var refTM telegram.Message
		if json.Unmarshal([]byte(ref.PayloadJSON), &refTM) == nil {
			tm.ReplyToMessage = &refTM
		}
	}
	return nil
}

func (s *Service) parseAndValidateText(raw string, p *apiRequestParams, entitiesField string) (string, []telegram.MessageEntity, error) {
	var manualEnts []telegram.MessageEntity
	if _, hasManual := p.values[entitiesField]; hasManual {
		if err := p.decodeJSONField(entitiesField, &manualEnts); err != nil {
			return "", nil, fmt.Errorf("Bad Request: can't parse %s JSON", entitiesField)
		}
		return raw, manualEnts, nil
	}
	parseMode := p.getString("parse_mode")
	if parseMode != "" && s.Fidelity().ParseModeStrict {
		return telegram.ParseFormattedText(raw, parseMode)
	}
	return raw, telegram.ExtractEntities(raw), nil
}

func (s *Service) apiSendMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	rawText := p.getString("text")
	if rawText == "" {
		return 400, telegram.Err(400, "Bad Request: message text is empty")
	}
	text, ents, err := s.parseAndValidateText(rawText, p, "entities")
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if utf8.RuneCountInString(text) > telegram.MaxMessageChars {
		return 400, telegram.Err(400, "Bad Request: message is too long")
	}

	ikm, rawMarkup, err := parseReplyMarkupStrict(p, s.Fidelity().EnforceLimits)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if s.Fidelity().EnforceLimits {
		if err := telegram.ValidateInlineKeyboard(ikm); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}

	threadID, _ := p.getInt64("message_thread_id")
	tm := telegram.Message{
		MessageThreadID:     threadID,
		IsTopicMessage:      threadID > 0,
		Text:                text,
		Entities:            ents,
		ReplyMarkup:         ikm,
		HasProtectedContent: p.getBool("protect_content"),
	}
	if chat.Type == "channel" {
		tm.AuthorSignature = p.getString("author_signature")
	}
	if err := s.attachReplyTo(ctx, chat.ID, p, &tm); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if _, _, _, err := s.attachEphemeralTarget(ctx, chat, p, &tm); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	tm.BusinessConnectionID = p.getString("business_connection_id")

	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

// resolveEditTarget resolves either (chat_id, message_id) or inline_message_id (format: im_<chatID>_<msgID>).
func (s *Service) resolveEditTarget(ctx context.Context, projectID string, p *apiRequestParams) (*storage.ChatRecord, int64, bool, int, *telegram.APIResponse) {
	if inlineID := strings.TrimSpace(p.getString("inline_message_id")); inlineID != "" {
		if strings.HasPrefix(inlineID, "im_") {
			parts := strings.Split(strings.TrimPrefix(inlineID, "im_"), "_")
			if len(parts) == 2 {
				cid, err1 := strconv.ParseInt(parts[0], 10, 64)
				mid, err2 := strconv.ParseInt(parts[1], 10, 64)
				if err1 == nil && err2 == nil {
					if chat, cerr := s.Store.GetChatByID(ctx, cid); cerr == nil {
						return chat, mid, true, 0, nil
					}
				}
			}
		}
		resp := telegram.Err(400, "Bad Request: MESSAGE_ID_INVALID")
		return nil, 0, true, 400, &resp
	}
	chat, code, errResp := s.resolveChat(ctx, projectID, p, "chat_id")
	if errResp != nil {
		return nil, 0, false, code, errResp
	}
	msgID, ok := p.getInt64("message_id")
	if !ok {
		resp := telegram.Err(400, "Bad Request: message_id is required")
		return nil, 0, false, 400, &resp
	}
	return chat, msgID, false, 0, nil
}

func (s *Service) apiEditMessageText(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, msgID, isInline, code, errResp := s.resolveEditTarget(ctx, bot.ProjectID, p)
	if errResp != nil {
		return code, *errResp
	}
	if ok, retry, reason := s.RateLimiter.Allow(bot.ID, chat.ID, chat.Type); !ok {
		return 429, telegram.ErrWithRetry(429, reason, retry)
	}
	rawText := p.getString("text")
	if rawText == "" {
		return 400, telegram.Err(400, "Bad Request: message text is empty")
	}
	text, ents, err := s.parseAndValidateText(rawText, p, "entities")
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if utf8.RuneCountInString(text) > telegram.MaxMessageChars {
		return 400, telegram.Err(400, "Bad Request: message is too long")
	}
	rec, err := s.Store.GetMessage(ctx, chat.ID, msgID)
	if err != nil || rec.Deleted || rec.IsEphemeral {
		return 400, telegram.Err(400, "Bad Request: message to edit not found")
	}
	if s.Fidelity().EnforceEditOwnershipAndType {
		if !rec.IsFromBot || rec.BotID != bot.ID {
			return 400, telegram.Err(400, "Bad Request: message can't be edited")
		}
		if rec.MediaType != "" && rec.Text == "" {
			return 400, telegram.Err(400, "Bad Request: there is no text in the message to edit")
		}
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	ikm, rawMarkup, err := parseReplyMarkupStrict(p, s.Fidelity().EnforceLimits)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if s.Fidelity().EnforceLimits {
		if err := telegram.ValidateInlineKeyboard(ikm); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}

	entitiesSame := telegram.MustMarshalJSON(tm.Entities) == telegram.MustMarshalJSON(ents)
	if tm.Text == text && entitiesSame && (rawMarkup == "" || rawMarkup == rec.ReplyMarkupJSON) {
		return 400, telegram.Err(400, "Bad Request: message is not modified: specified new message content and reply markup are exactly the same as a current content and reply markup of the message")
	}
	tm.Text = text
	tm.Entities = ents
	tm.EditDate = time.Now().Unix()
	if rawMarkup != "" {
		tm.ReplyMarkup = ikm
		rec.ReplyMarkupJSON = rawMarkup
	}
	rec.Text = text
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	if err := s.Store.UpdateMessage(ctx, rec); err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	if isInline {
		return 200, telegram.OK(true)
	}
	return 200, telegram.OK(tm)
}

func (s *Service) apiEditMessageCaption(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, msgID, isInline, code, errResp := s.resolveEditTarget(ctx, bot.ProjectID, p)
	if errResp != nil {
		return code, *errResp
	}
	rec, err := s.Store.GetMessage(ctx, chat.ID, msgID)
	if err != nil || rec.Deleted || rec.IsEphemeral {
		return 400, telegram.Err(400, "Bad Request: message to edit not found")
	}
	if s.Fidelity().EnforceEditOwnershipAndType && (!rec.IsFromBot || rec.BotID != bot.ID) {
		return 400, telegram.Err(400, "Bad Request: message can't be edited")
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	caption, capEnts, err := s.parseAndValidateText(p.getString("caption"), p, "caption_entities")
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if s.Fidelity().EnforceLimits {
		if err := telegram.ValidateCaption(caption); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}
	ikm, rawMarkup, err := parseReplyMarkupStrict(p, s.Fidelity().EnforceLimits)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if s.Fidelity().EnforceLimits {
		if err := telegram.ValidateInlineKeyboard(ikm); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}

	tm.Caption = caption
	tm.CaptionEntities = capEnts
	tm.EditDate = time.Now().Unix()
	if rawMarkup != "" {
		tm.ReplyMarkup = ikm
		rec.ReplyMarkupJSON = rawMarkup
	}
	rec.Caption = caption
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	if isInline {
		return 200, telegram.OK(true)
	}
	return 200, telegram.OK(tm)
}

func (s *Service) apiEditMessageReplyMarkup(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, msgID, isInline, code, errResp := s.resolveEditTarget(ctx, bot.ProjectID, p)
	if errResp != nil {
		return code, *errResp
	}
	rec, err := s.Store.GetMessage(ctx, chat.ID, msgID)
	if err != nil || rec.Deleted || rec.IsEphemeral {
		return 400, telegram.Err(400, "Bad Request: message to edit not found")
	}
	var tm telegram.Message
	_ = json.Unmarshal([]byte(rec.PayloadJSON), &tm)
	ikm, rawMarkup, err := parseReplyMarkupStrict(p, s.Fidelity().EnforceLimits)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if s.Fidelity().EnforceLimits {
		if err := telegram.ValidateInlineKeyboard(ikm); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}
	tm.ReplyMarkup = ikm
	tm.EditDate = time.Now().Unix()
	rec.ReplyMarkupJSON = rawMarkup
	rec.Edited = true
	rec.PayloadJSON = telegram.MustMarshalJSON(tm)
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_edited", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: rec})
	if isInline {
		return 200, telegram.OK(true)
	}
	return 200, telegram.OK(tm)
}

func (s *Service) apiDeleteMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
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
		return 400, telegram.Err(400, "Bad Request: message to delete not found")
	}
	// Real Telegram 48-hour deletion window check
	if s.Fidelity().Enforce48hDeleteWindow && time.Since(rec.CreatedAt) > 48*time.Hour {
		return 400, telegram.Err(400, "Bad Request: message can't be deleted for everyone (older than 48 hours)")
	}
	// Bots can always delete their own messages; deleting other users' messages in groups requires permission
	if !rec.IsFromBot && chat.Type != "private" {
		if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionDeleteMessage); err != nil {
			return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
		}
	}
	rec.Deleted = true
	_ = s.Store.UpdateMessage(ctx, rec)
	s.Bus.Publish(events.Event{Type: "message_deleted", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: map[string]any{"chat_id": chat.ID, "message_id": msgID}})
	return 200, telegram.OK(true)
}

func (s *Service) apiDeleteMessages(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	var ids []int64
	if err := p.decodeJSONField("message_ids", &ids); err != nil || len(ids) == 0 {
		return 400, telegram.Err(400, "Bad Request: message_ids must be a non-empty array")
	}
	if len(ids) > 100 {
		return 400, telegram.Err(400, "Bad Request: too many message_ids (max 100)")
	}
	for _, id := range ids {
		rec, err := s.Store.GetMessage(ctx, chat.ID, id)
		if err != nil || rec.Deleted || rec.IsEphemeral {
			continue
		}
		if s.Fidelity().Enforce48hDeleteWindow && time.Since(rec.CreatedAt) > 48*time.Hour {
			return 400, telegram.Err(400, "Bad Request: message can't be deleted for everyone (older than 48 hours)")
		}
		if !rec.IsFromBot && chat.Type != "private" {
			if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionDeleteMessage); err != nil {
				return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
			}
		}
		rec.Deleted = true
		_ = s.Store.UpdateMessage(ctx, rec)
		s.Bus.Publish(events.Event{Type: "message_deleted", ProjectID: bot.ProjectID, BotID: bot.ID, ChatID: chat.ID, Data: map[string]any{"chat_id": chat.ID, "message_id": id}})
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiForwardOrCopyMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams, isForward bool) (int, telegram.APIResponse) {
	dstChat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	srcChat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "from_chat_id")
	if errResp != nil {
		return code, *errResp
	}
	msgID, ok := p.getInt64("message_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: message_id is required")
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, dstChat); errResp != nil {
		return code, *errResp
	}
	origRec, err := s.Store.GetMessage(ctx, srcChat.ID, msgID)
	if err != nil || origRec.Deleted || origRec.IsEphemeral {
		return 400, telegram.Err(400, "Bad Request: message to forward/copy not found")
	}
	var origTM telegram.Message
	_ = json.Unmarshal([]byte(origRec.PayloadJSON), &origTM)
	if origTM.HasProtectedContent {
		return 400, telegram.Err(400, "Bad Request: the message can't be forwarded")
	}

	newTM := origTM
	newTM.MessageID = 0
	newTM.SenderChat = nil
	newTM.AuthorSignature = ""
	newTM.ReplyToMessage = nil
	newTM.HasProtectedContent = p.getBool("protect_content")
	rawMarkup := ""
	if isForward {
		switch {
		case srcChat.Type == "channel":
			origChatCopy := origTM.Chat
			newTM.ForwardOrigin = &telegram.MessageOrigin{
				Type:            "channel",
				Date:            origTM.Date,
				Chat:            &origChatCopy,
				MessageID:       origTM.MessageID,
				AuthorSignature: origTM.AuthorSignature,
			}
		case origTM.SenderChat != nil:
			newTM.ForwardOrigin = &telegram.MessageOrigin{
				Type:       "chat",
				Date:       origTM.Date,
				SenderChat: origTM.SenderChat,
			}
		default:
			newTM.ForwardOrigin = &telegram.MessageOrigin{
				Type:       "user",
				Date:       origTM.Date,
				SenderUser: origTM.From,
			}
		}
		newTM.ReplyMarkup = nil
	} else {
		newTM.ForwardOrigin = nil
		if _, hasCap := p.values["caption"]; hasCap {
			capText, capEnts, err := s.parseAndValidateText(p.getString("caption"), p, "caption_entities")
			if err != nil {
				return 400, telegram.Err(400, err.Error())
			}
			if s.Fidelity().EnforceLimits {
				if err := telegram.ValidateCaption(capText); err != nil {
					return 400, telegram.Err(400, err.Error())
				}
			}
			newTM.Caption = capText
			newTM.CaptionEntities = capEnts
		}
		if _, hasRM := p.values["reply_markup"]; hasRM {
			ikm, rmRaw, err := parseReplyMarkupStrict(p, s.Fidelity().EnforceLimits)
			if err != nil {
				return 400, telegram.Err(400, err.Error())
			}
			if s.Fidelity().EnforceLimits {
				if err := telegram.ValidateInlineKeyboard(ikm); err != nil {
					return 400, telegram.Err(400, err.Error())
				}
			}
			newTM.ReplyMarkup = ikm
			rawMarkup = rmRaw
		} else {
			newTM.ReplyMarkup = nil
		}
		if err := s.attachReplyTo(ctx, dstChat.ID, p, &newTM); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}

	saved, err := s.persistBotMessage(ctx, bot, dstChat, newTM, origRec.MediaType, origRec.FileID, rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	if isForward {
		return 200, telegram.OK(saved)
	}
	return 200, telegram.OK(telegram.MessageID{MessageID: saved.MessageID})
}

func (s *Service) apiAnswerCallbackQuery(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	cbID := p.getString("callback_query_id")
	if cbID == "" {
		return 400, telegram.Err(400, "Bad Request: callback_query_id is required")
	}
	text := p.getString("text")
	if s.Fidelity().EnforceLimits && utf8.RuneCountInString(text) > telegram.MaxCallbackAnswerChar {
		return 400, telegram.Err(400, "Bad Request: MESSAGE_TOO_LONG (callback answer text max 200 chars)")
	}
	showAlert := p.getBool("show_alert")
	urlStr := p.getString("url")

	cbRec, err := s.Store.GetCallbackQuery(ctx, cbID)
	if err != nil {
		return 400, telegram.Err(400, "Bad Request: query is too old and response timeout expired or query ID is invalid")
	}
	fid := s.Fidelity()
	if fid.EnforceCallbackTTL {
		if cbRec.Answered || time.Since(cbRec.CreatedAt) > time.Duration(fid.CallbackTTLSeconds)*time.Second {
			return 400, telegram.Err(400, "Bad Request: query is too old and response timeout expired or query ID is invalid")
		}
	}

	if err := s.Store.AnswerCallbackQuery(ctx, cbID, text, showAlert, urlStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 400, telegram.Err(400, "Bad Request: query is too old and response timeout expired or query ID is invalid")
		}
		return 500, telegram.Err(500, err.Error())
	}
	s.Bus.Publish(events.Event{
		Type:      "callback_answered",
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		Data:      map[string]any{"callback_query_id": cbID, "text": text, "show_alert": showAlert, "url": urlStr},
	})
	return 200, telegram.OK(true)
}

func (s *Service) resolveOrStoreMediaFile(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams, field string) (*storage.FileRecord, error) {
	fid := s.Fidelity()
	if fh, ok := p.files[field]; ok {
		if fid.EnforceLimits && !fid.LocalBotAPIServerMode {
			if field == "photo" && fh.Size > telegram.MaxPhotoUploadBytes {
				return nil, security.ErrFileTooLarge
			}
			if fh.Size > telegram.MaxFileUploadBytes {
				return nil, security.ErrFileTooLarge
			}
		}
		f, err := fh.Open()
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return s.SaveUploadedFile(ctx, bot.ProjectID, bot.ID, fh.Filename, fh.Header.Get("Content-Type"), f)
	}
	val := strings.TrimSpace(p.getString(field))
	if val == "" {
		return nil, fmt.Errorf("missing %s parameter", field)
	}
	// Reference to an existing uploaded file_id (enforce per-bot file_id isolation!)
	if existing, err := s.Store.GetFile(ctx, val); err == nil {
		if fid.EnforcePerBotFileID && existing.BotID != 0 && existing.BotID != bot.ID {
			return nil, fmt.Errorf("wrong file identifier/HTTP URL specified (file_id belongs to a different bot)")
		}
		return existing, nil
	}
	// Synthetic local file record for string file_id/URL references (never fetches remote URLs to avoid SSRF!)
	payload := fmt.Sprintf("simulated media reference for %s: %s", field, val)
	return s.SaveUploadedFile(ctx, bot.ProjectID, bot.ID, field+".dat", "application/octet-stream", strings.NewReader(payload))
}

func (s *Service) apiSendMedia(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams, mediaType string) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}

	fileRec, err := s.resolveOrStoreMediaFile(ctx, bot, p, mediaType)
	if err != nil {
		if errors.Is(err, security.ErrFileTooLarge) {
			return 413, telegram.Err(413, "Request Entity Too Large: file exceeds maximum allowed size")
		}
		return 400, telegram.Err(400, "Bad Request: "+err.Error())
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
	ikm, rawMarkup, err := parseReplyMarkupStrict(p, s.Fidelity().EnforceLimits)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if s.Fidelity().EnforceLimits {
		if err := telegram.ValidateInlineKeyboard(ikm); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}
	threadID, _ := p.getInt64("message_thread_id")
	tm := telegram.Message{
		MessageThreadID:     threadID,
		IsTopicMessage:      threadID > 0,
		Caption:             caption,
		CaptionEntities:     capEnts,
		ReplyMarkup:         ikm,
		HasProtectedContent: p.getBool("protect_content"),
	}
	if chat.Type == "channel" {
		tm.AuthorSignature = p.getString("author_signature")
	}
	if err := s.attachReplyTo(ctx, chat.ID, p, &tm); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	if _, _, _, err := s.attachEphemeralTarget(ctx, chat, p, &tm); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	tm.BusinessConnectionID = p.getString("business_connection_id")

	switch mediaType {
	case "photo":
		tm.Photo = []telegram.PhotoSize{{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, Width: 1024, Height: 768, FileSize: fileRec.FileSize}}
	case "video":
		dur, _ := p.getInt("duration")
		tm.Video = &telegram.Video{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, Width: 1280, Height: 720, Duration: dur, FileName: fileRec.FileName, MimeType: fileRec.MimeType, FileSize: fileRec.FileSize}
	case "audio":
		dur, _ := p.getInt("duration")
		tm.Audio = &telegram.Audio{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, Duration: dur, Performer: p.getString("performer"), Title: p.getString("title"), FileName: fileRec.FileName, MimeType: fileRec.MimeType, FileSize: fileRec.FileSize}
	case "voice":
		dur, _ := p.getInt("duration")
		tm.Voice = &telegram.Voice{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, Duration: dur, MimeType: fileRec.MimeType, FileSize: fileRec.FileSize}
	case "document":
		tm.Document = &telegram.Document{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, FileName: fileRec.FileName, MimeType: fileRec.MimeType, FileSize: fileRec.FileSize}
	case "animation":
		dur, _ := p.getInt("duration")
		tm.Animation = &telegram.Animation{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, Width: 640, Height: 480, Duration: dur, FileName: fileRec.FileName, MimeType: fileRec.MimeType, FileSize: fileRec.FileSize}
	case "sticker":
		tm.Sticker = &telegram.Sticker{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, Type: "regular", Width: 512, Height: 512, Emoji: p.getString("emoji"), FileSize: fileRec.FileSize}
	}

	saved, err := s.persistBotMessage(ctx, bot, chat, tm, mediaType, fileRec.FileID, rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

func (s *Service) apiSendMediaGroup(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	if s.Fidelity().EnforceLimits {
		if _, hasRM := p.values["reply_markup"]; hasRM {
			return 400, telegram.Err(400, "Bad Request: reply_markup is not supported for sendMediaGroup")
		}
	}
	var items []struct {
		Type            string                   `json:"type"`
		Media           string                   `json:"media"`
		Caption         string                   `json:"caption"`
		ParseMode       string                   `json:"parse_mode"`
		CaptionEntities []telegram.MessageEntity `json:"caption_entities"`
	}
	if err := p.decodeJSONField("media", &items); err != nil || len(items) < 2 || len(items) > 10 {
		return 400, telegram.Err(400, "Bad Request: media must be a JSON array of 2-10 InputMedia objects")
	}

	groupID := "mg_" + uuid.NewString()[:10]
	msgs := make([]telegram.Message, 0, len(items))
	protectContent := p.getBool("protect_content")
	for _, it := range items {
		var fileRec *storage.FileRecord
		var err error
		if strings.HasPrefix(it.Media, "attach://") {
			attName := strings.TrimPrefix(it.Media, "attach://")
			fileRec, err = s.resolveOrStoreMediaFile(ctx, bot, p, attName)
		} else {
			subP := &apiRequestParams{values: map[string]any{it.Type: it.Media}, files: p.files}
			fileRec, err = s.resolveOrStoreMediaFile(ctx, bot, subP, it.Type)
		}
		if err != nil {
			return 400, telegram.Err(400, "Bad Request: "+err.Error())
		}
		capText := it.Caption
		capEnts := it.CaptionEntities
		if len(capEnts) == 0 && capText != "" {
			if it.ParseMode != "" && s.Fidelity().ParseModeStrict {
				parsedText, parsedEnts, perr := telegram.ParseFormattedText(capText, it.ParseMode)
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
		tm := telegram.Message{
			Caption:             capText,
			CaptionEntities:     capEnts,
			MediaGroupID:        groupID,
			HasProtectedContent: protectContent,
		}
		switch it.Type {
		case "photo":
			tm.Photo = []telegram.PhotoSize{{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, Width: 1024, Height: 768, FileSize: fileRec.FileSize}}
		case "video":
			tm.Video = &telegram.Video{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, Width: 1280, Height: 720, FileName: fileRec.FileName, FileSize: fileRec.FileSize}
		case "audio":
			tm.Audio = &telegram.Audio{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, FileName: fileRec.FileName, FileSize: fileRec.FileSize}
		default:
			tm.Document = &telegram.Document{FileID: fileRec.FileID, FileUniqueID: fileRec.FileUniqueID, FileName: fileRec.FileName, FileSize: fileRec.FileSize}
		}
		saved, err := s.persistBotMessage(ctx, bot, chat, tm, it.Type, fileRec.FileID, "")
		if err != nil {
			return 500, telegram.Err(500, err.Error())
		}
		msgs = append(msgs, *saved)
	}
	return 200, telegram.OK(msgs)
}

func (s *Service) apiSendLocation(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	lat, okLat := p.getFloat64("latitude")
	lon, okLon := p.getFloat64("longitude")
	if !okLat || !okLon {
		return 400, telegram.Err(400, "Bad Request: latitude and longitude are required")
	}
	ikm, rawMarkup, err := parseReplyMarkupStrict(p, s.Fidelity().EnforceLimits)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	tm := telegram.Message{
		Location:            &telegram.Location{Latitude: lat, Longitude: lon},
		ReplyMarkup:         ikm,
		HasProtectedContent: p.getBool("protect_content"),
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "location", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

func (s *Service) apiSendContact(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	phone := p.getString("phone_number")
	first := p.getString("first_name")
	if phone == "" || first == "" {
		return 400, telegram.Err(400, "Bad Request: phone_number and first_name are required")
	}
	ikm, rawMarkup, err := parseReplyMarkupStrict(p, s.Fidelity().EnforceLimits)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	tm := telegram.Message{
		Contact: &telegram.Contact{
			PhoneNumber: phone,
			FirstName:   first,
			LastName:    p.getString("last_name"),
			VCard:       p.getString("vcard"),
		},
		ReplyMarkup:         ikm,
		HasProtectedContent: p.getBool("protect_content"),
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "contact", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(saved)
}

func (s *Service) apiGetFile(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	fileID := p.getString("file_id")
	if fileID == "" {
		return 400, telegram.Err(400, "Bad Request: file_id is required")
	}
	rec, err := s.Store.GetFile(ctx, fileID)
	if err != nil || rec.ProjectID != bot.ProjectID {
		return 400, telegram.Err(400, "Bad Request: invalid file_id")
	}
	fid := s.Fidelity()
	if fid.EnforcePerBotFileID && rec.BotID != 0 && rec.BotID != bot.ID {
		return 400, telegram.Err(400, "Bad Request: wrong file_id (belongs to another bot)")
	}
	if fid.EnforceLimits && !fid.LocalBotAPIServerMode && rec.FileSize > telegram.MaxFileDownloadBytes {
		return 400, telegram.Err(400, "Bad Request: file is too big (exceeds 20 MB Cloud Bot API download limit)")
	}
	return 200, telegram.OK(telegram.File{
		FileID:       rec.FileID,
		FileUniqueID: rec.FileUniqueID,
		FileSize:     rec.FileSize,
		FilePath:     rec.LocalPath,
	})
}

func (s *Service) apiSendChatAction(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	action := p.getString("action")
	if action == "" {
		return 400, telegram.Err(400, "Bad Request: action is required")
	}
	s.Bus.Publish(events.Event{
		Type:      "chat_action",
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		ChatID:    chat.ID,
		Data:      map[string]any{"chat_id": chat.ID, "action": action},
	})
	return 200, telegram.OK(true)
}

func (s *Service) apiSetWebhook(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	urlStr := strings.TrimSpace(p.getString("url"))
	if urlStr == "" {
		// Telegram treats setWebhook(url="") as deleteWebhook
		return s.apiDeleteWebhook(ctx, bot, p)
	}
	if err := s.Webhooks.ValidateURL(urlStr); err != nil {
		return 400, telegram.Err(400, "Bad Request: "+err.Error())
	}
	bot.WebhookURL = urlStr
	bot.WebhookSecret = p.getString("secret_token")
	if maxConn, ok := p.getInt("max_connections"); ok && maxConn > 0 {
		bot.WebhookMaxConnections = maxConn
	}
	var allowed []string
	if p.decodeJSONField("allowed_updates", &allowed) == nil && allowed != nil {
		bot.WebhookAllowedJSON = telegram.MustMarshalJSON(allowed)
	}
	bot.WebhookLastErrorDate = 0
	bot.WebhookLastErrorMessage = ""
	if p.getBool("drop_pending_updates") {
		_ = s.Store.AcknowledgeAllUpdates(ctx, bot.ID)
	}
	if err := s.Store.UpdateBot(ctx, bot); err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiDeleteWebhook(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	bot.WebhookURL = ""
	bot.WebhookSecret = ""
	bot.WebhookAllowedJSON = "[]"
	bot.WebhookLastErrorDate = 0
	bot.WebhookLastErrorMessage = ""
	if p.getBool("drop_pending_updates") {
		_ = s.Store.AcknowledgeAllUpdates(ctx, bot.ID)
	}
	if err := s.Store.UpdateBot(ctx, bot); err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiGetWebhookInfo(ctx context.Context, bot *storage.BotRecord) (int, telegram.APIResponse) {
	pending, _ := s.Store.CountPendingUpdates(ctx, bot.ID)
	var allowed []string
	_ = json.Unmarshal([]byte(bot.WebhookAllowedJSON), &allowed)
	info := telegram.WebhookInfo{
		URL:                  bot.WebhookURL,
		HasCustomCertificate: false,
		PendingUpdateCount:   pending,
		LastErrorDate:        bot.WebhookLastErrorDate,
		LastErrorMessage:     bot.WebhookLastErrorMessage,
		MaxConnections:       bot.WebhookMaxConnections,
		AllowedUpdates:       allowed,
	}
	return 200, telegram.OK(info)
}

func (s *Service) apiGetChat(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	return 200, telegram.OK(s.ChatRecordToTelegram(ctx, chat))
}

func (s *Service) buildTelegramChatMember(ctx context.Context, m *storage.ChatMemberRecord) telegram.ChatMember {
	var u telegram.User
	if ur, err := s.Store.GetUserByID(ctx, m.UserID); err == nil {
		u = UserToTelegramUser(ur)
	} else if br, err := s.Store.GetBotByID(ctx, m.UserID); err == nil {
		u = BotToTelegramUser(br, false)
	} else {
		u = telegram.User{ID: m.UserID, FirstName: fmt.Sprintf("User %d", m.UserID)}
	}
	return telegram.ChatMember{
		Status:             m.Status,
		User:               u,
		CustomTitle:        m.CustomTitle,
		IsAnonymous:        m.IsAnonymous,
		CanManageChat:      m.CanManageChat,
		CanDeleteMessages:  m.CanDeleteMessages,
		CanRestrictMembers: m.CanRestrictMembers,
		CanPromoteMembers:  m.CanPromoteMembers,
		CanChangeInfo:      m.CanChangeInfo,
		CanInviteUsers:     m.CanInviteUsers,
		CanPostMessages:    m.CanPostMessages,
		CanEditMessages:    m.CanEditMessages,
		CanPinMessages:     m.CanPinMessages,
		CanSendMessages:    m.CanSendMessages,
		CanSendPolls:       m.CanSendPolls,
		CanSendOtherMsgs:   m.CanSendOtherMsgs,
		UntilDate:          m.UntilDate,
	}
}

func (s *Service) apiGetChatMember(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	userID, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id is required")
	}
	if chat.Type == "private" && (userID == chat.ID || userID == bot.ID) {
		m := &storage.ChatMemberRecord{ChatID: chat.ID, UserID: userID, Status: "member", CanSendMessages: true}
		return 200, telegram.OK(s.buildTelegramChatMember(ctx, m))
	}
	m, err := s.Store.GetChatMember(ctx, chat.ID, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			m = &storage.ChatMemberRecord{ChatID: chat.ID, UserID: userID, Status: "left"}
			return 200, telegram.OK(s.buildTelegramChatMember(ctx, m))
		}
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(s.buildTelegramChatMember(ctx, m))
}

func (s *Service) apiGetChatMemberCount(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if chat.Type == "private" {
		return 200, telegram.OK(2)
	}
	members, err := s.Store.ListChatMembers(ctx, chat.ID)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	active := 0
	for _, m := range members {
		if m.Status != "left" && m.Status != "kicked" {
			active++
		}
	}
	return 200, telegram.OK(active)
}

func (s *Service) apiGetChatAdministrators(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	members, err := s.Store.ListChatMembers(ctx, chat.ID)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	admins := make([]telegram.ChatMember, 0)
	for i := range members {
		if members[i].Status == "creator" || members[i].Status == "administrator" {
			admins = append(admins, s.buildTelegramChatMember(ctx, &members[i]))
		}
	}
	return 200, telegram.OK(admins)
}

func (s *Service) apiSetMyCommands(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	var cmds []telegram.BotCommand
	if err := p.decodeJSONField("commands", &cmds); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid commands JSON")
	}
	if s.Fidelity().EnforceLimits {
		if err := telegram.ValidateCommands(cmds); err != nil {
			return 400, telegram.Err(400, err.Error())
		}
	}
	bot.CommandsJSON = telegram.MustMarshalJSON(cmds)
	if err := s.Store.UpdateBot(ctx, bot); err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiGetMyCommands(bot *storage.BotRecord) (int, telegram.APIResponse) {
	var cmds []telegram.BotCommand
	if err := json.Unmarshal([]byte(bot.CommandsJSON), &cmds); err != nil || cmds == nil {
		cmds = []telegram.BotCommand{}
	}
	return 200, telegram.OK(cmds)
}

func (s *Service) apiPinChatMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionPinMessage); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	msgID, ok := p.getInt64("message_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: message_id is required")
	}
	targetRec, err := s.Store.GetMessage(ctx, chat.ID, msgID)
	if err != nil || targetRec.Deleted {
		return 400, telegram.Err(400, "Bad Request: message to pin not found")
	}
	chat.PinnedMessageID = msgID
	_ = s.Store.UpdateChat(ctx, chat)
	var pinnedTM telegram.Message
	if json.Unmarshal([]byte(targetRec.PayloadJSON), &pinnedTM) == nil {
		svcTM := telegram.Message{PinnedMessage: &pinnedTM}
		_, _ = s.persistBotMessage(ctx, bot, chat, svcTM, "pinned_message", "", "")
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiUnpinChatMessage(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionPinMessage); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	if msgID, ok := p.getInt64("message_id"); ok {
		if rec, err := s.Store.GetMessage(ctx, chat.ID, msgID); err != nil || rec.Deleted {
			return 400, telegram.Err(400, "Bad Request: message to unpin not found")
		}
		if chat.PinnedMessageID == msgID {
			chat.PinnedMessageID = 0
		}
	} else {
		chat.PinnedMessageID = 0
	}
	_ = s.Store.UpdateChat(ctx, chat)
	return 200, telegram.OK(true)
}

func (s *Service) apiUnpinAllChatMessages(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionPinMessage); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	chat.PinnedMessageID = 0
	_ = s.Store.UpdateChat(ctx, chat)
	return 200, telegram.OK(true)
}

func (s *Service) apiBanChatMember(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionBanMember); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	userID, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id is required")
	}
	oldM, _ := s.Store.GetChatMember(ctx, chat.ID, userID)
	if oldM != nil && oldM.Status == "creator" {
		return 400, telegram.Err(400, "Bad Request: can't remove chat owner")
	}
	untilDate, _ := p.getInt64("until_date")
	newM := &storage.ChatMemberRecord{ChatID: chat.ID, UserID: userID, Status: "kicked", UntilDate: untilDate}
	_ = s.Store.UpsertChatMember(ctx, newM)
	s.EmitChatMemberEvent(ctx, bot.ProjectID, chat, nil, oldM, newM)
	return 200, telegram.OK(true)
}

func (s *Service) apiUnbanChatMember(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionBanMember); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	userID, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id is required")
	}
	oldM, _ := s.Store.GetChatMember(ctx, chat.ID, userID)
	if p.getBool("only_if_banned") && (oldM == nil || oldM.Status != "kicked") {
		return 200, telegram.OK(true)
	}
	newM := &storage.ChatMemberRecord{ChatID: chat.ID, UserID: userID, Status: "left"}
	_ = s.Store.UpsertChatMember(ctx, newM)
	s.EmitChatMemberEvent(ctx, bot.ProjectID, chat, nil, oldM, newM)
	return 200, telegram.OK(true)
}

func (s *Service) apiRestrictChatMember(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionRestrictMember); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	userID, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id is required")
	}
	var perms telegram.ChatPermissions
	_ = p.decodeJSONField("permissions", &perms)
	untilDate, _ := p.getInt64("until_date")
	oldM, _ := s.Store.GetChatMember(ctx, chat.ID, userID)
	newM := &storage.ChatMemberRecord{
		ChatID:           chat.ID,
		UserID:           userID,
		Status:           "restricted",
		CanSendMessages:  perms.CanSendMessages,
		CanSendPolls:     perms.CanSendPolls,
		CanSendOtherMsgs: perms.CanSendOtherMessages,
		CanInviteUsers:   perms.CanInviteUsers,
		CanPinMessages:   perms.CanPinMessages,
		CanChangeInfo:    perms.CanChangeInfo,
		UntilDate:        untilDate,
	}
	_ = s.Store.UpsertChatMember(ctx, newM)
	s.EmitChatMemberEvent(ctx, bot.ProjectID, chat, nil, oldM, newM)
	return 200, telegram.OK(true)
}

func (s *Service) apiPromoteChatMember(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionPromoteMember); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	userID, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id is required")
	}
	oldM, _ := s.Store.GetChatMember(ctx, chat.ID, userID)
	newM := &storage.ChatMemberRecord{
		ChatID:             chat.ID,
		UserID:             userID,
		Status:             "administrator",
		IsAnonymous:        p.getBool("is_anonymous"),
		CanManageChat:      p.getBool("can_manage_chat"),
		CanDeleteMessages:  p.getBool("can_delete_messages"),
		CanRestrictMembers: p.getBool("can_restrict_members"),
		CanPromoteMembers:  p.getBool("can_promote_members"),
		CanChangeInfo:      p.getBool("can_change_info"),
		CanInviteUsers:     p.getBool("can_invite_users"),
		CanPostMessages:    p.getBool("can_post_messages"),
		CanEditMessages:    p.getBool("can_edit_messages"),
		CanPinMessages:     p.getBool("can_pin_messages"),
		CanSendMessages:    true,
		CanSendPolls:       true,
		CanSendOtherMsgs:   true,
	}
	// If all admin flags are false, demote back to normal member
	if !newM.CanManageChat && !newM.CanDeleteMessages && !newM.CanRestrictMembers && !newM.CanPromoteMembers &&
		!newM.CanChangeInfo && !newM.CanInviteUsers && !newM.CanPostMessages && !newM.CanEditMessages && !newM.CanPinMessages {
		newM.Status = "member"
	}
	_ = s.Store.UpsertChatMember(ctx, newM)
	s.EmitChatMemberEvent(ctx, bot.ProjectID, chat, nil, oldM, newM)
	return 200, telegram.OK(true)
}

func (s *Service) apiSendPoll(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	question := p.getString("question")
	if question == "" {
		return 400, telegram.Err(400, "Bad Request: poll question is required")
	}
	if s.Fidelity().EnforceLimits && utf8.RuneCountInString(question) > telegram.MaxPollQuestionChars {
		return 400, telegram.Err(400, "Bad Request: poll question is too long (max 300 chars)")
	}
	// Telegram Bot API accepts options as []string or []InputPollOption{text}
	var rawOpts []any
	if err := p.decodeJSONField("options", &rawOpts); err != nil || len(rawOpts) < 2 || len(rawOpts) > 10 {
		return 400, telegram.Err(400, "Bad Request: poll must have 2-10 options")
	}
	opts := make([]telegram.PollOption, 0, len(rawOpts))
	for _, o := range rawOpts {
		switch v := o.(type) {
		case string:
			if s.Fidelity().EnforceLimits && (utf8.RuneCountInString(v) < 1 || utf8.RuneCountInString(v) > telegram.MaxPollOptionChars) {
				return 400, telegram.Err(400, "Bad Request: poll option must be 1-100 chars")
			}
			opts = append(opts, telegram.PollOption{Text: v})
		case map[string]any:
			if t, ok := v["text"].(string); ok {
				if s.Fidelity().EnforceLimits && (utf8.RuneCountInString(t) < 1 || utf8.RuneCountInString(t) > telegram.MaxPollOptionChars) {
					return 400, telegram.Err(400, "Bad Request: poll option must be 1-100 chars")
				}
				opts = append(opts, telegram.PollOption{Text: t})
			}
		}
	}
	pollType := p.getString("type")
	if pollType == "" {
		pollType = "regular"
	}
	isAnon := true
	if _, exists := p.values["is_anonymous"]; exists {
		isAnon = p.getBool("is_anonymous")
	}
	if chat.Type == "channel" && !isAnon {
		return 400, telegram.Err(400, "Bad Request: polls in channels can't be non-anonymous")
	}
	var correctOpt *int
	if cid, ok := p.getInt("correct_option_id"); ok {
		correctOpt = &cid
	}
	if s.Fidelity().EnforceLimits && pollType == "quiz" {
		if correctOpt == nil || *correctOpt < 0 || *correctOpt >= len(opts) {
			return 400, telegram.Err(400, "Bad Request: quiz poll requires valid correct_option_id")
		}
		if utf8.RuneCountInString(p.getString("explanation")) > telegram.MaxPollExplainChars {
			return 400, telegram.Err(400, "Bad Request: poll explanation is too long (max 200 chars)")
		}
	}
	poll := telegram.Poll{
		ID:                    "poll_" + uuid.NewString()[:12],
		Question:              question,
		Options:               opts,
		IsAnonymous:           isAnon,
		Type:                  pollType,
		AllowsMultipleAnswers: p.getBool("allows_multiple_answers"),
		CorrectOptionID:       correctOpt,
		Explanation:           p.getString("explanation"),
	}
	ikm, rawMarkup := parseReplyMarkup(p)
	tm := telegram.Message{
		Poll:        &poll,
		ReplyMarkup: ikm,
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "poll", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	_ = s.Store.CreatePoll(ctx, &storage.PollRecord{
		ID:          poll.ID,
		ProjectID:   bot.ProjectID,
		BotID:       bot.ID,
		ChatID:      chat.ID,
		MessageID:   saved.MessageID,
		PayloadJSON: telegram.MustMarshalJSON(poll),
	})
	return 200, telegram.OK(saved)
}

func (s *Service) apiStopPoll(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	msgID, ok := p.getInt64("message_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: message_id is required")
	}
	pollRec, err := s.Store.GetPollByMessage(ctx, chat.ID, msgID)
	if err != nil {
		return 400, telegram.Err(400, "Bad Request: message with poll not found")
	}
	var poll telegram.Poll
	_ = json.Unmarshal([]byte(pollRec.PayloadJSON), &poll)
	poll.IsClosed = true
	pollRec.IsClosed = true
	pollRec.PayloadJSON = telegram.MustMarshalJSON(poll)
	_ = s.Store.UpdatePoll(ctx, pollRec)

	if msgRec, merr := s.Store.GetMessage(ctx, chat.ID, msgID); merr == nil {
		var tm telegram.Message
		if json.Unmarshal([]byte(msgRec.PayloadJSON), &tm) == nil {
			tm.Poll = &poll
			msgRec.PayloadJSON = telegram.MustMarshalJSON(tm)
			_ = s.Store.UpdateMessage(ctx, msgRec)
		}
	}
	return 200, telegram.OK(poll)
}

func (s *Service) validateInvoiceStrict(currency, providerToken, payload string, prices []telegram.LabeledPrice) error {
	if !s.Fidelity().EnforceLimits {
		return nil
	}
	if len([]byte(payload)) < 1 || len([]byte(payload)) > telegram.MaxInvoicePayloadByte {
		return fmt.Errorf("Bad Request: INVOICE_PAYLOAD_INVALID (must be 1-128 bytes)")
	}
	if strings.EqualFold(currency, "XTR") {
		if strings.TrimSpace(providerToken) != "" {
			return fmt.Errorf("Bad Request: PAYMENT_PROVIDER_INVALID (provider_token must be empty for Telegram Stars XTR invoices)")
		}
		if len(prices) != 1 {
			return fmt.Errorf("Bad Request: PRICES_INVALID (Telegram Stars XTR invoices must contain exactly one price item)")
		}
	}
	return nil
}

func (s *Service) apiSendInvoice(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	var prices []telegram.LabeledPrice
	if err := p.decodeJSONField("prices", &prices); err != nil || len(prices) == 0 {
		return 400, telegram.Err(400, "Bad Request: prices must be a non-empty JSON array of LabeledPrice")
	}
	title := p.getString("title")
	desc := p.getString("description")
	payload := p.getString("payload")
	currency := p.getString("currency")
	if currency == "" {
		currency = "XTR"
	}
	if err := s.validateInvoiceStrict(currency, p.getString("provider_token"), payload, prices); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	total := 0
	for _, pr := range prices {
		total += pr.Amount
	}

	ikm, rawMarkup, err := parseReplyMarkupStrict(p, s.Fidelity().EnforceLimits)
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	tm := telegram.Message{
		Invoice: &telegram.Invoice{
			Title:          title,
			Description:    desc,
			StartParameter: p.getString("start_parameter"),
			Currency:       currency,
			TotalAmount:    total,
		},
		ReplyMarkup:         ikm,
		HasProtectedContent: p.getBool("protect_content"),
	}
	saved, err := s.persistBotMessage(ctx, bot, chat, tm, "invoice", "", rawMarkup)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}

	_, err = s.Payments.CreateInvoice(ctx, payments.CreateInvoiceInput{
		ProjectID:   bot.ProjectID,
		BotID:       bot.ID,
		ChatID:      chat.ID,
		MessageID:   saved.MessageID,
		Title:       title,
		Description: desc,
		Payload:     payload,
		Currency:    currency,
		Prices:      prices,
		BaseURL:     s.BaseURL,
	})
	if err != nil {
		return 400, telegram.Err(400, "Bad Request: "+err.Error())
	}
	return 200, telegram.OK(saved)
}

func (s *Service) apiCreateInvoiceLink(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	var prices []telegram.LabeledPrice
	if err := p.decodeJSONField("prices", &prices); err != nil || len(prices) == 0 {
		return 400, telegram.Err(400, "Bad Request: prices must be a non-empty JSON array of LabeledPrice")
	}
	currency := p.getString("currency")
	if currency == "" {
		currency = "XTR"
	}
	payload := p.getString("payload")
	if err := s.validateInvoiceStrict(currency, p.getString("provider_token"), payload, prices); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	inv, err := s.Payments.CreateInvoice(ctx, payments.CreateInvoiceInput{
		ProjectID:   bot.ProjectID,
		BotID:       bot.ID,
		Title:       p.getString("title"),
		Description: p.getString("description"),
		Payload:     payload,
		Currency:    currency,
		Prices:      prices,
		BaseURL:     s.BaseURL,
	})
	if err != nil {
		return 400, telegram.Err(400, "Bad Request: "+err.Error())
	}
	return 200, telegram.OK(inv.InvoiceLink)
}

func (s *Service) apiAnswerInlineQuery(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	qid := p.getString("inline_query_id")
	if qid == "" {
		return 400, telegram.Err(400, "Bad Request: inline_query_id is required")
	}
	nextOffset := p.getString("next_offset")
	if s.Fidelity().EnforceLimits && len([]byte(nextOffset)) > 64 {
		return 400, telegram.Err(400, "Bad Request: NEXT_OFFSET_INVALID (max 64 bytes)")
	}
	var results []any
	if err := p.decodeJSONField("results", &results); err != nil {
		return 400, telegram.Err(400, "Bad Request: invalid inline query results JSON")
	}
	if s.Fidelity().EnforceLimits && len(results) > 50 {
		return 400, telegram.Err(400, "Bad Request: RESULTS_TOO_MUCH (max 50 inline results)")
	}
	rec, err := s.Store.GetInlineQuery(ctx, qid)
	if err != nil || rec.BotID != bot.ID {
		return 400, telegram.Err(400, "Bad Request: query is too old and response timeout expired or query ID is invalid")
	}
	if s.Fidelity().EnforceCallbackTTL && (rec.Answered || time.Since(rec.CreatedAt) > 30*time.Second) {
		return 400, telegram.Err(400, "Bad Request: query is too old and response timeout expired or query ID is invalid")
	}
	if err := s.Store.AnswerInlineQuery(ctx, qid, telegram.MustMarshalJSON(results)); err != nil {
		return 400, telegram.Err(400, "Bad Request: query is too old and response timeout expired or query ID is invalid")
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiSetMessageReaction(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	msgID, ok := p.getInt64("message_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: message_id is required")
	}
	if _, err := s.Store.GetMessage(ctx, chat.ID, msgID); err != nil {
		return 400, telegram.Err(400, "Bad Request: message to react not found")
	}
	var rx []telegram.ReactionType
	_ = p.decodeJSONField("reaction", &rx)
	s.Bus.Publish(events.Event{
		Type:      "message_reaction",
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		ChatID:    chat.ID,
		Data:      map[string]any{"chat_id": chat.ID, "message_id": msgID, "reaction": rx},
	})
	return 200, telegram.OK(true)
}

func (s *Service) apiCreateForumTopic(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionManageTopics); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	if !chat.IsForum {
		return 400, telegram.Err(400, "Bad Request: the chat is not a forum")
	}
	name := p.getString("name")
	if utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 128 {
		return 400, telegram.Err(400, "Bad Request: topic name must be 1-128 chars")
	}
	iconColor, _ := p.getInt("icon_color")
	rec := &storage.ForumTopicRecord{ChatID: chat.ID, Name: name, IconColor: iconColor}
	if err := s.Store.CreateForumTopic(ctx, rec); err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	return 200, telegram.OK(telegram.ForumTopic{
		MessageThreadID: rec.ThreadID,
		Name:            rec.Name,
		IconColor:       rec.IconColor,
	})
}

func (s *Service) apiSetForumTopicClosed(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams, closed bool) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if err := s.Permissions.CheckBotAction(ctx, bot, chat, permissions.ActionManageTopics); err != nil {
		return permissionStatus(err), telegram.Err(permissionStatus(err), err.Error())
	}
	if !chat.IsForum {
		return 400, telegram.Err(400, "Bad Request: the chat is not a forum")
	}
	threadID, ok := p.getInt64("message_thread_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: message_thread_id is required")
	}
	if err := s.Store.SetForumTopicClosed(ctx, chat.ID, threadID, closed); err != nil {
		return 400, telegram.Err(400, "Bad Request: topic not found")
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiSendMessageDraft(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	chat, code, errResp := s.resolveChat(ctx, bot.ProjectID, p, "chat_id")
	if errResp != nil {
		return code, *errResp
	}
	if code, errResp := s.checkBotSendGuards(ctx, bot, chat); errResp != nil {
		return code, *errResp
	}
	rawText := p.getString("text")
	if rawText == "" {
		return 400, telegram.Err(400, "Bad Request: draft text is empty")
	}
	text, _, err := s.parseAndValidateText(rawText, p, "entities")
	if err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	draftID, _ := p.getInt64("draft_id")
	s.Bus.Publish(events.Event{
		Type:      "message_draft",
		ProjectID: bot.ProjectID,
		BotID:     bot.ID,
		ChatID:    chat.ID,
		Data:      map[string]any{"chat_id": chat.ID, "draft_id": draftID, "text": text},
	})
	return 200, telegram.OK(true)
}

func (s *Service) apiAnswerPreCheckoutQuery(ctx context.Context, _ *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	pcqID := p.getString("pre_checkout_query_id")
	if pcqID == "" {
		return 400, telegram.Err(400, "Bad Request: pre_checkout_query_id is required")
	}
	okVal := p.getBool("ok")
	errMsg := p.getString("error_message")
	if err := s.Payments.AnswerPreCheckoutQuery(ctx, pcqID, okVal, errMsg); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiRefundStarPayment(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	userID, ok := p.getInt64("user_id")
	if !ok {
		return 400, telegram.Err(400, "Bad Request: user_id is required")
	}
	chargeID := p.getString("telegram_payment_charge_id")
	if chargeID == "" {
		return 400, telegram.Err(400, "Bad Request: telegram_payment_charge_id is required")
	}
	if err := s.Payments.RefundStarPayment(ctx, bot, userID, chargeID, s); err != nil {
		return 400, telegram.Err(400, err.Error())
	}
	return 200, telegram.OK(true)
}

func (s *Service) apiGetStarTransactions(ctx context.Context, bot *storage.BotRecord, p *apiRequestParams) (int, telegram.APIResponse) {
	offset, _ := p.getInt("offset")
	limit, hasLimit := p.getInt("limit")
	if !hasLimit || limit <= 0 || limit > 100 {
		limit = 100
	}
	recs, err := s.Store.ListStarTransactions(ctx, bot.ID, offset, limit)
	if err != nil {
		return 500, telegram.Err(500, err.Error())
	}
	txs := make([]telegram.StarTransaction, 0, len(recs))
	for _, r := range recs {
		var uPtr *telegram.User
		if u, uerr := s.Store.GetUserByID(ctx, r.UserID); uerr == nil {
			tu := UserToTelegramUser(u)
			uPtr = &tu
		}
		partner := &telegram.TransactionPartner{
			Type:           "user",
			User:           uPtr,
			InvoicePayload: r.InvoicePayload,
		}
		st := telegram.StarTransaction{
			ID:     r.ID,
			Amount: r.Amount,
			Date:   r.CreatedAt.Unix(),
		}
		if r.Direction == "refund" {
			st.Receiver = partner
		} else {
			st.Source = partner
		}
		txs = append(txs, st)
	}
	return 200, telegram.OK(telegram.StarTransactions{Transactions: txs})
}

func permissionStatus(err error) int {
	if strings.HasPrefix(err.Error(), "Forbidden:") {
		return 403
	}
	return 400
}

func writeTGJSON(w http.ResponseWriter, status int, resp telegram.APIResponse) []byte {
	b, _ := json.Marshal(resp)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
	return b
}
