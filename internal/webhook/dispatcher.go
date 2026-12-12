package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/faults"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
)

// RetryPolicy controls webhook delivery retries.
type RetryPolicy struct {
	MaxAttempts int           `json:"max_attempts"`
	BaseBackoff time.Duration `json:"base_backoff"`
	Timeout     time.Duration `json:"timeout"`
}

// DefaultRetryPolicy returns a fast local-friendly retry policy.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts: 3,
		BaseBackoff: 150 * time.Millisecond,
		Timeout:     5 * time.Second,
	}
}

// ReplyExecutor executes a Telegram Bot API method returned directly in a webhook's HTTP 200 JSON body.
type ReplyExecutor func(ctx context.Context, bot *storage.BotRecord, method string, params map[string]any)

// Dispatcher delivers Telegram Updates to registered local bot webhooks safely.
type Dispatcher struct {
	store                 *storage.Store
	bus                   *events.Bus
	faults                *faults.Engine
	allowWebhookHosts     []string
	policy                RetryPolicy
	client                *http.Client
	replyExec             ReplyExecutor
	enforceAllowedDefault func() bool
	mu                    sync.RWMutex
}

// NewDispatcher creates a new Webhook Dispatcher.
func NewDispatcher(store *storage.Store, bus *events.Bus, faultEngine *faults.Engine, allowHosts []string) *Dispatcher {
	p := DefaultRetryPolicy()
	return &Dispatcher{
		store:             store,
		bus:               bus,
		faults:            faultEngine,
		allowWebhookHosts: allowHosts,
		policy:            p,
		client: &http.Client{
			Timeout: p.Timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				// Re-validate redirects against SSRF policy!
				if err := security.ValidateWebhookURL(req.URL.String(), allowHosts); err != nil {
					return err
				}
				if len(via) >= 3 {
					return fmt.Errorf("stopped after 3 redirects")
				}
				return nil
			},
		},
	}
}

// SetReplyExecutor attaches the emulator callback used for Telegram webhook reply-in-body calls.
func (d *Dispatcher) SetReplyExecutor(fn ReplyExecutor) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.replyExec = fn
}

// SetEnforceAllowedDefaults configures whether default-excluded updates (chat_member, message_reaction,
// message_reaction_count) are omitted when webhook allowed_updates is empty.
func (d *Dispatcher) SetEnforceAllowedDefaults(fn func() bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.enforceAllowedDefault = fn
}

// SetPolicy updates retry settings at runtime.
func (d *Dispatcher) SetPolicy(p RetryPolicy) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = 1
	}
	if p.BaseBackoff <= 0 {
		p.BaseBackoff = 100 * time.Millisecond
	}
	if p.Timeout <= 0 {
		p.Timeout = 5 * time.Second
	}
	d.policy = p
	d.client.Timeout = p.Timeout
}

// Policy returns the active retry policy.
func (d *Dispatcher) Policy() RetryPolicy {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.policy
}

// ValidateURL checks whether a webhook URL is allowed under the SSRF policy.
func (d *Dispatcher) ValidateURL(rawURL string) error {
	return security.ValidateWebhookURL(rawURL, d.allowWebhookHosts)
}

// DispatchAsync sends an update to the bot's configured webhook asynchronously if one is set
// and allowed_updates permits this update type.
func (d *Dispatcher) DispatchAsync(bot *storage.BotRecord, upd *storage.UpdateRecord) {
	if bot.WebhookURL == "" {
		return
	}
	d.mu.RLock()
	defFn := d.enforceAllowedDefault
	d.mu.RUnlock()
	enforceDefaults := defFn != nil && defFn()
	if !isAllowedUpdate(bot.WebhookAllowedJSON, upd.UpdateType, enforceDefaults) {
		return
	}
	botCopy := *bot
	updCopy := *upd
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = d.Deliver(ctx, &botCopy, &updCopy)
	}()
}

// Deliver synchronously attempts webhook delivery with retries and logs each attempt.
func (d *Dispatcher) Deliver(ctx context.Context, bot *storage.BotRecord, upd *storage.UpdateRecord) error {
	if err := d.ValidateURL(bot.WebhookURL); err != nil {
		d.recordError(ctx, bot, upd, 1, 0, "", err.Error(), 0)
		return err
	}

	policy := d.Policy()
	var lastErr error

	for attempt := 1; attempt <= policy.MaxAttempts; attempt++ {
		start := time.Now()

		// Check injected webhook failure fault
		if d.faults != nil {
			if fail, ruleID := d.faults.EvaluateWebhookFailure(bot.ID); fail {
				errMsg := fmt.Sprintf("simulated webhook failure (fault rule %s)", ruleID)
				d.recordError(ctx, bot, upd, attempt, 502, "", errMsg, time.Since(start).Milliseconds())
				lastErr = fmt.Errorf("%s", errMsg)
				if attempt < policy.MaxAttempts {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(policy.BaseBackoff * time.Duration(attempt)):
					}
					continue
				}
				return lastErr
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, bot.WebhookURL, bytes.NewBufferString(upd.PayloadJSON))
		if err != nil {
			d.recordError(ctx, bot, upd, attempt, 0, "", err.Error(), time.Since(start).Milliseconds())
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "NeroSandbox-Webhook/1.0")
		if bot.WebhookSecret != "" {
			req.Header.Set("X-Telegram-Bot-Api-Secret-Token", bot.WebhookSecret)
		}

		resp, err := d.client.Do(req)
		durMs := time.Since(start).Milliseconds()
		if err != nil {
			d.recordError(ctx, bot, upd, attempt, 0, "", err.Error(), durMs)
			lastErr = err
		} else {
			bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
			_ = resp.Body.Close()
			respBody := string(bodyBytes)

			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				rec := &storage.WebhookDeliveryRecord{
					ProjectID:    bot.ProjectID,
					BotID:        bot.ID,
					UpdateID:     upd.UpdateID,
					URL:          bot.WebhookURL,
					StatusCode:   resp.StatusCode,
					Attempt:      attempt,
					Success:      true,
					DurationMs:   durMs,
					RequestBody:  upd.PayloadJSON,
					ResponseBody: respBody,
				}
				_ = d.store.CreateWebhookDelivery(ctx, rec)
				_ = d.store.AcknowledgeUpdate(ctx, bot.ID, upd.UpdateID)
				if d.bus != nil {
					d.bus.Publish(events.Event{
						Type:      "webhook_delivery",
						ProjectID: bot.ProjectID,
						BotID:     bot.ID,
						Data:      rec,
					})
				}

				// Real Telegram feature: webhook HTTP 200 response body may contain {"method": "sendMessage", ...}
				d.mu.RLock()
				execFn := d.replyExec
				d.mu.RUnlock()
				if execFn != nil && strings.TrimSpace(respBody) != "" {
					var bodyMap map[string]any
					if json.Unmarshal([]byte(respBody), &bodyMap) == nil {
						if m, ok := bodyMap["method"].(string); ok && strings.TrimSpace(m) != "" {
							delete(bodyMap, "method")
							execFn(ctx, bot, m, bodyMap)
						}
					}
				}
				return nil
			}
			errMsg := fmt.Sprintf("webhook returned HTTP %d", resp.StatusCode)
			d.recordError(ctx, bot, upd, attempt, resp.StatusCode, respBody, errMsg, durMs)
			lastErr = fmt.Errorf("%s", errMsg)
		}

		if attempt < policy.MaxAttempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(policy.BaseBackoff * time.Duration(attempt)):
			}
		}
	}
	return lastErr
}

func (d *Dispatcher) recordError(ctx context.Context, bot *storage.BotRecord, upd *storage.UpdateRecord, attempt, statusCode int, respBody, errMsg string, durMs int64) {
	rec := &storage.WebhookDeliveryRecord{
		ProjectID:    bot.ProjectID,
		BotID:        bot.ID,
		UpdateID:     upd.UpdateID,
		URL:          bot.WebhookURL,
		StatusCode:   statusCode,
		Attempt:      attempt,
		Success:      false,
		DurationMs:   durMs,
		RequestBody:  upd.PayloadJSON,
		ResponseBody: respBody,
		ErrorMessage: errMsg,
	}
	_ = d.store.CreateWebhookDelivery(ctx, rec)

	if freshBot, err := d.store.GetBotByID(ctx, bot.ID); err == nil {
		freshBot.WebhookLastErrorDate = time.Now().Unix()
		freshBot.WebhookLastErrorMessage = errMsg
		_ = d.store.UpdateBot(ctx, freshBot)
	}
	if d.bus != nil {
		d.bus.Publish(events.Event{
			Type:      "webhook_delivery",
			ProjectID: bot.ProjectID,
			BotID:     bot.ID,
			Data:      rec,
		})
	}
}

func isAllowedUpdate(allowedJSON, updType string, enforceDefaults bool) bool {
	if strings.TrimSpace(allowedJSON) == "" || allowedJSON == "[]" || allowedJSON == "null" {
		if enforceDefaults && (updType == "chat_member" || updType == "message_reaction" || updType == "message_reaction_count") {
			return false
		}
		return true
	}
	var allowed []string
	if err := json.Unmarshal([]byte(allowedJSON), &allowed); err != nil || len(allowed) == 0 {
		if enforceDefaults && (updType == "chat_member" || updType == "message_reaction" || updType == "message_reaction_count") {
			return false
		}
		return true
	}
	for _, a := range allowed {
		if a == updType {
			return true
		}
	}
	return false
}
