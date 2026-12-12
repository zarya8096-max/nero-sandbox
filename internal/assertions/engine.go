package assertions

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

// Spec defines a single assertion with a timeout.
type Spec struct {
	Type           string   `yaml:"type" json:"type"`
	Text           string   `yaml:"text,omitempty" json:"text,omitempty"`
	Pattern        string   `yaml:"pattern,omitempty" json:"pattern,omitempty"`
	ButtonText     string   `yaml:"button_text,omitempty" json:"button_text,omitempty"`
	CallbackData   string   `yaml:"callback_data,omitempty" json:"callback_data,omitempty"`
	MediaType      string   `yaml:"media_type,omitempty" json:"media_type,omitempty"`
	Currency       string   `yaml:"currency,omitempty" json:"currency,omitempty"`
	Status         string   `yaml:"status,omitempty" json:"status,omitempty"`
	Method         string   `yaml:"method,omitempty" json:"method,omitempty"`
	MinCount       int      `yaml:"min_count,omitempty" json:"min_count,omitempty"`
	MaxCount       int      `yaml:"max_count,omitempty" json:"max_count,omitempty"`
	MaxMs          int64    `yaml:"max_ms,omitempty" json:"max_ms,omitempty"`
	ExpectedOrder  []string `yaml:"expected_order,omitempty" json:"expected_order,omitempty"`
	UserID         int64    `yaml:"user_id,omitempty" json:"user_id,omitempty"`
	ChatID         int64    `yaml:"chat_id,omitempty" json:"chat_id,omitempty"`
	BotID          int64    `yaml:"bot_id,omitempty" json:"bot_id,omitempty"`
	FromBotOnly    bool     `yaml:"from_bot_only,omitempty" json:"from_bot_only,omitempty"`
	ExpectedStars  *int     `yaml:"expected_stars,omitempty" json:"expected_stars,omitempty"`
	ExpectedBanned *bool    `yaml:"expected_banned,omitempty" json:"expected_banned,omitempty"`
	ExpectedTitle  string   `yaml:"expected_title,omitempty" json:"expected_title,omitempty"`
	ExpectedPinned *int64   `yaml:"expected_pinned,omitempty" json:"expected_pinned,omitempty"`
	TimeoutMs      int      `yaml:"timeout_ms,omitempty" json:"timeout_ms,omitempty"`
}

// Result records the outcome of evaluating an assertion.
type Result struct {
	Passed     bool   `json:"passed"`
	Type       string `json:"type"`
	Message    string `json:"message"`
	DurationMs int64  `json:"duration_ms"`
}

// Engine evaluates timeout-aware assertions against SQLite state, waking immediately on live bus events when available.
type Engine struct {
	store *storage.Store
	bus   *events.Bus
}

// NewEngine creates an Assertion Engine.
func NewEngine(store *storage.Store) *Engine {
	return &Engine{store: store}
}

// NewEngineWithBus creates an Assertion Engine that wakes instantly on live Event Bus updates.
func NewEngineWithBus(store *storage.Store, bus *events.Bus) *Engine {
	return &Engine{store: store, bus: bus}
}

// SupportedTypes lists every supported assertion type for schema validation.
var SupportedTypes = map[string]bool{
	"message_exists":    true,
	"message_contains":  true,
	"message_regex":     true,
	"button_exists":     true,
	"button_contains":   true,
	"file_sent":         true,
	"message_deleted":   true,
	"message_edited":    true,
	"invoice_exists":    true,
	"payment_status":    true,
	"api_request_count": true,
	"no_errors":         true,
	"response_time_ms":  true,
	"event_order":       true,
	"user_state":        true,
	"chat_state":        true,
}

// Evaluate polls until the assertion passes or its timeout expires.
func (e *Engine) Evaluate(ctx context.Context, projectID string, spec Spec) Result {
	start := time.Now()
	if !SupportedTypes[spec.Type] {
		return Result{
			Passed:  false,
			Type:    spec.Type,
			Message: fmt.Sprintf("unsupported assertion type %q", spec.Type),
		}
	}
	timeoutMs := spec.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 3000
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)

	var evCh <-chan events.Event
	if e.bus != nil {
		ch, cancel := e.bus.Subscribe(32)
		defer cancel()
		evCh = ch
	}

	var lastMsg string
	for {
		ok, msg := e.evaluateOnce(ctx, projectID, spec)
		if ok {
			return Result{
				Passed:     true,
				Type:       spec.Type,
				Message:    msg,
				DurationMs: time.Since(start).Milliseconds(),
			}
		}
		lastMsg = msg
		if time.Now().After(deadline) {
			break
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Result{
				Passed:     false,
				Type:       spec.Type,
				Message:    "context cancelled: " + lastMsg,
				DurationMs: time.Since(start).Milliseconds(),
			}
		case _, open := <-evCh:
			timer.Stop()
			if !open {
				evCh = nil
			}
		case <-timer.C:
		}
	}

	return Result{
		Passed:     false,
		Type:       spec.Type,
		Message:    fmt.Sprintf("assertion %s failed after %dms: %s", spec.Type, timeoutMs, lastMsg),
		DurationMs: time.Since(start).Milliseconds(),
	}
}

func (e *Engine) evaluateOnce(ctx context.Context, projectID string, spec Spec) (bool, string) {
	switch spec.Type {
	case "message_exists":
		msgs, _, err := e.store.ListMessages(ctx, projectID, spec.ChatID, "", 500, 0)
		if err != nil {
			return false, err.Error()
		}
		for _, m := range msgs {
			if m.Deleted {
				continue
			}
			if spec.FromBotOnly && !m.IsFromBot {
				continue
			}
			if spec.BotID > 0 && m.BotID != spec.BotID {
				continue
			}
			return true, fmt.Sprintf("found message #%d", m.MessageID)
		}
		return false, "no matching active message found"

	case "message_contains":
		msgs, _, err := e.store.ListMessages(ctx, projectID, spec.ChatID, "", 500, 0)
		if err != nil {
			return false, err.Error()
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			m := msgs[i]
			if m.Deleted {
				continue
			}
			if spec.FromBotOnly && !m.IsFromBot {
				continue
			}
			if strings.Contains(m.Text, spec.Text) || strings.Contains(m.Caption, spec.Text) {
				return true, fmt.Sprintf("message #%d contains %q", m.MessageID, spec.Text)
			}
		}
		return false, fmt.Sprintf("no message containing %q found", spec.Text)

	case "message_regex":
		re, err := regexp.Compile(spec.Pattern)
		if err != nil {
			return false, fmt.Sprintf("invalid regex %q: %v", spec.Pattern, err)
		}
		msgs, _, err := e.store.ListMessages(ctx, projectID, spec.ChatID, "", 500, 0)
		if err != nil {
			return false, err.Error()
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			m := msgs[i]
			if m.Deleted {
				continue
			}
			if spec.FromBotOnly && !m.IsFromBot {
				continue
			}
			if re.MatchString(m.Text) || re.MatchString(m.Caption) {
				return true, fmt.Sprintf("message #%d matched regex %q", m.MessageID, spec.Pattern)
			}
		}
		return false, fmt.Sprintf("no message matched regex %q", spec.Pattern)

	case "button_exists", "button_contains":
		msgs, _, err := e.store.ListMessages(ctx, projectID, spec.ChatID, "", 500, 0)
		if err != nil {
			return false, err.Error()
		}
		needle := spec.ButtonText
		if needle == "" {
			needle = spec.Text
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			m := msgs[i]
			if m.Deleted || m.ReplyMarkupJSON == "" {
				continue
			}
			var ikm telegram.InlineKeyboardMarkup
			if json.Unmarshal([]byte(m.ReplyMarkupJSON), &ikm) == nil {
				for _, row := range ikm.InlineKeyboard {
					for _, btn := range row {
						if spec.CallbackData != "" && btn.CallbackData == spec.CallbackData {
							return true, fmt.Sprintf("found inline button with callback_data=%q", btn.CallbackData)
						}
						if needle != "" && strings.Contains(strings.ToLower(btn.Text), strings.ToLower(needle)) {
							return true, fmt.Sprintf("found inline button %q on message #%d", btn.Text, m.MessageID)
						}
						if needle == "" && spec.CallbackData == "" {
							return true, fmt.Sprintf("found inline button %q", btn.Text)
						}
					}
				}
			}
			var rkm telegram.ReplyKeyboardMarkup
			if json.Unmarshal([]byte(m.ReplyMarkupJSON), &rkm) == nil {
				for _, row := range rkm.Keyboard {
					for _, btn := range row {
						if needle == "" || strings.Contains(strings.ToLower(btn.Text), strings.ToLower(needle)) {
							return true, fmt.Sprintf("found reply keyboard button %q", btn.Text)
						}
					}
				}
			}
		}
		return false, fmt.Sprintf("no button matching text=%q callback_data=%q found", needle, spec.CallbackData)

	case "file_sent":
		msgs, _, err := e.store.ListMessages(ctx, projectID, spec.ChatID, "", 500, 0)
		if err != nil {
			return false, err.Error()
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			m := msgs[i]
			if m.Deleted || m.FileID == "" {
				continue
			}
			if spec.MediaType != "" && !strings.EqualFold(m.MediaType, spec.MediaType) {
				continue
			}
			return true, fmt.Sprintf("found %s file %s on message #%d", m.MediaType, m.FileID, m.MessageID)
		}
		return false, fmt.Sprintf("no file message (media_type=%q) found", spec.MediaType)

	case "message_deleted":
		msgs, _, err := e.store.ListMessages(ctx, projectID, spec.ChatID, "", 500, 0)
		if err != nil {
			return false, err.Error()
		}
		for _, m := range msgs {
			if m.Deleted {
				if spec.Text == "" || strings.Contains(m.Text, spec.Text) {
					return true, fmt.Sprintf("message #%d is deleted", m.MessageID)
				}
			}
		}
		return false, "no matching deleted message found"

	case "message_edited":
		msgs, _, err := e.store.ListMessages(ctx, projectID, spec.ChatID, "", 500, 0)
		if err != nil {
			return false, err.Error()
		}
		for _, m := range msgs {
			if m.Edited && !m.Deleted {
				if spec.Text == "" || strings.Contains(m.Text, spec.Text) || strings.Contains(m.Caption, spec.Text) {
					return true, fmt.Sprintf("message #%d was edited", m.MessageID)
				}
			}
		}
		return false, "no matching edited message found"

	case "invoice_exists":
		invs, err := e.store.ListInvoices(ctx, projectID, spec.BotID)
		if err != nil {
			return false, err.Error()
		}
		for _, inv := range invs {
			if spec.Currency != "" && !strings.EqualFold(inv.Currency, spec.Currency) {
				continue
			}
			if spec.Text != "" && !strings.Contains(inv.Title, spec.Text) && !strings.Contains(inv.Payload, spec.Text) {
				continue
			}
			return true, fmt.Sprintf("found invoice %s (%d %s)", inv.ID, inv.TotalAmount, inv.Currency)
		}
		return false, fmt.Sprintf("no invoice (currency=%q) found", spec.Currency)

	case "payment_status":
		invs, err := e.store.ListInvoices(ctx, projectID, spec.BotID)
		if err != nil {
			return false, err.Error()
		}
		for _, inv := range invs {
			if strings.EqualFold(inv.Status, spec.Status) {
				return true, fmt.Sprintf("invoice %s has status %s", inv.ID, inv.Status)
			}
		}
		return false, fmt.Sprintf("no invoice with status %q found", spec.Status)

	case "api_request_count":
		_, total, err := e.store.ListAPIRequestLogs(ctx, storage.APIRequestFilter{
			ProjectID: projectID,
			BotID:     spec.BotID,
			APIMethod: spec.Method,
			Limit:     1,
		})
		if err != nil {
			return false, err.Error()
		}
		if spec.MinCount > 0 && total < spec.MinCount {
			return false, fmt.Sprintf("api request count %d < min_count %d", total, spec.MinCount)
		}
		if spec.MaxCount > 0 && total > spec.MaxCount {
			return false, fmt.Sprintf("api request count %d > max_count %d", total, spec.MaxCount)
		}
		return true, fmt.Sprintf("api request count is %d", total)

	case "no_errors":
		logs, total, err := e.store.ListAPIRequestLogs(ctx, storage.APIRequestFilter{
			ProjectID:  projectID,
			BotID:      spec.BotID,
			OnlyErrors: true,
			Limit:      5,
		})
		if err != nil {
			return false, err.Error()
		}
		if total > 0 {
			return false, fmt.Sprintf("found %d API errors (latest: %s -> %d %s)", total, logs[0].APIMethod, logs[0].StatusCode, logs[0].ErrorMessage)
		}
		return true, "zero API errors recorded"

	case "response_time_ms":
		logs, _, err := e.store.ListAPIRequestLogs(ctx, storage.APIRequestFilter{
			ProjectID: projectID,
			BotID:     spec.BotID,
			APIMethod: spec.Method,
			Limit:     50,
		})
		if err != nil {
			return false, err.Error()
		}
		if len(logs) == 0 {
			return false, "no API requests recorded yet"
		}
		for _, l := range logs {
			if spec.MaxMs > 0 && l.DurationMs > spec.MaxMs {
				return false, fmt.Sprintf("method %s took %dms (limit %dms)", l.APIMethod, l.DurationMs, spec.MaxMs)
			}
		}
		return true, fmt.Sprintf("all %d checked requests within %dms", len(logs), spec.MaxMs)

	case "event_order":
		logs, _, err := e.store.ListAPIRequestLogs(ctx, storage.APIRequestFilter{
			ProjectID: projectID,
			BotID:     spec.BotID,
			Limit:     200,
		})
		if err != nil {
			return false, err.Error()
		}
		// logs are returned newest-first; scan oldest-first for expected subsequence
		idx := 0
		for i := len(logs) - 1; i >= 0 && idx < len(spec.ExpectedOrder); i-- {
			if strings.EqualFold(logs[i].APIMethod, spec.ExpectedOrder[idx]) {
				idx++
			}
		}
		if idx == len(spec.ExpectedOrder) {
			return true, fmt.Sprintf("observed expected method order %v", spec.ExpectedOrder)
		}
		return false, fmt.Sprintf("matched %d/%d expected events in order (%v)", idx, len(spec.ExpectedOrder), spec.ExpectedOrder)

	case "user_state":
		u, err := e.store.GetUserByID(ctx, spec.UserID)
		if err != nil {
			return false, fmt.Sprintf("user %d not found", spec.UserID)
		}
		if spec.ExpectedStars != nil && u.StarBalance != *spec.ExpectedStars {
			return false, fmt.Sprintf("user star_balance=%d, expected %d", u.StarBalance, *spec.ExpectedStars)
		}
		if spec.ExpectedBanned != nil && u.IsBanned != *spec.ExpectedBanned {
			return false, fmt.Sprintf("user is_banned=%v, expected %v", u.IsBanned, *spec.ExpectedBanned)
		}
		return true, fmt.Sprintf("user %d state matches", u.ID)

	case "chat_state":
		var c *storage.ChatRecord
		var err error
		if spec.ChatID != 0 {
			c, err = e.store.GetChatByID(ctx, spec.ChatID)
			if err != nil {
				return false, fmt.Sprintf("chat %d not found", spec.ChatID)
			}
		} else {
			chats, lerr := e.store.ListChats(ctx, projectID)
			if lerr != nil {
				return false, lerr.Error()
			}
			for i := range chats {
				if spec.ExpectedTitle == "" || chats[i].Title == spec.ExpectedTitle {
					c = &chats[i]
					break
				}
			}
			if c == nil {
				return false, fmt.Sprintf("no chat matching title %q found", spec.ExpectedTitle)
			}
		}
		if spec.ExpectedTitle != "" && c.Title != spec.ExpectedTitle {
			return false, fmt.Sprintf("chat title=%q, expected %q", c.Title, spec.ExpectedTitle)
		}
		if spec.ExpectedPinned != nil && c.PinnedMessageID != *spec.ExpectedPinned {
			return false, fmt.Sprintf("chat pinned_message_id=%d, expected %d", c.PinnedMessageID, *spec.ExpectedPinned)
		}
		return true, fmt.Sprintf("chat %d state matches", c.ID)
	}
	return false, "unhandled assertion"
}
