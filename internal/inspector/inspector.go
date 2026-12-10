package inspector

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
)

// Recorder captures and redacts every Bot API call into SQLite and broadcasts it to the UI.
type Recorder struct {
	store        *storage.Store
	bus          *events.Bus
	redactTokens bool
}

// NewRecorder creates an API Inspector recorder.
func NewRecorder(store *storage.Store, bus *events.Bus, redactTokens bool) *Recorder {
	return &Recorder{
		store:        store,
		bus:          bus,
		redactTokens: redactTokens,
	}
}

// RecordEntry holds raw call metadata before redaction and storage.
type RecordEntry struct {
	ProjectID     string
	BotID         int64
	BotToken      string
	ChatID        int64
	UpdateID      int64
	HTTPMethod    string
	APIMethod     string
	Path          string
	Headers       http.Header
	RequestBody   string
	ResponseBody  string
	StatusCode    int
	OK            bool
	ErrorCode     int
	ErrorMessage  string
	Duration      time.Duration
	FaultInjected string
}

// Record saves an API request/response record and publishes an inspector event.
func (r *Recorder) Record(ctx context.Context, e RecordEntry) {
	hdrMap := make(map[string]string, len(e.Headers))
	for k, vals := range e.Headers {
		v := strings.Join(vals, ", ")
		lk := strings.ToLower(k)
		if r.redactTokens && (lk == "authorization" || lk == "x-telegram-bot-api-secret-token") {
			v = "<REDACTED>"
		}
		hdrMap[k] = v
	}
	hdrJSON, _ := json.Marshal(hdrMap)

	path := e.Path
	reqBody := truncateBody(e.RequestBody, 32768)
	respBody := truncateBody(e.ResponseBody, 32768)

	if r.redactTokens {
		path = security.RedactTokens(path, e.BotToken)
		reqBody = security.RedactTokens(reqBody, e.BotToken)
		respBody = security.RedactTokens(respBody, e.BotToken)
	}

	rec := &storage.APIRequestLog{
		ProjectID:      e.ProjectID,
		BotID:          e.BotID,
		ChatID:         e.ChatID,
		UpdateID:       e.UpdateID,
		HTTPMethod:     e.HTTPMethod,
		APIMethod:      e.APIMethod,
		Path:           path,
		RequestHeaders: string(hdrJSON),
		RequestBody:    reqBody,
		ResponseBody:   respBody,
		StatusCode:     e.StatusCode,
		OK:             e.OK,
		ErrorCode:      e.ErrorCode,
		ErrorMessage:   e.ErrorMessage,
		DurationMs:     e.Duration.Milliseconds(),
		FaultInjected:  e.FaultInjected,
		CreatedAt:      time.Now().UTC(),
	}
	_ = r.store.CreateAPIRequestLog(ctx, rec)

	if r.bus != nil {
		r.bus.Publish(events.Event{
			Type:      "api_request",
			ProjectID: e.ProjectID,
			BotID:     e.BotID,
			ChatID:    e.ChatID,
			Data:      rec,
		})
	}
}

func truncateBody(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "...[truncated]"
}
