package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/zarya8096-max/nero-sandbox/internal/events"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

// PreCheckoutResponse represents the bot's reply to answerPreCheckoutQuery.
type PreCheckoutResponse struct {
	OK           bool
	ErrorMessage string
}

// UpdateEmitter allows the payment engine to emit Telegram updates and chat messages through the emulator.
type UpdateEmitter interface {
	EmitPreCheckoutQuery(ctx context.Context, bot *storage.BotRecord, pcq telegram.PreCheckoutQuery) error
	EmitSuccessfulPaymentMessage(ctx context.Context, bot *storage.BotRecord, chatID int64, user *storage.UserRecord, sp telegram.SuccessfulPayment) (*telegram.Message, error)
	EmitRefundedPaymentMessage(ctx context.Context, bot *storage.BotRecord, chatID int64, user *storage.UserRecord, rp telegram.RefundedPayment) (*telegram.Message, error)
}

// Engine manages 100% virtual invoices, pre-checkout queries, Telegram Stars (XTR), and refunds.
type Engine struct {
	store   *storage.Store
	bus     *events.Bus
	mu      sync.Mutex
	waiters map[string]chan PreCheckoutResponse
}

// NewEngine creates a virtual payment & Stars engine.
func NewEngine(store *storage.Store, bus *events.Bus) *Engine {
	return &Engine{
		store:   store,
		bus:     bus,
		waiters: make(map[string]chan PreCheckoutResponse),
	}
}

// CreateInvoiceInput specifies parameters for sendInvoice or createInvoiceLink.
type CreateInvoiceInput struct {
	ProjectID   string
	BotID       int64
	ChatID      int64
	MessageID   int64
	Title       string
	Description string
	Payload     string
	Currency    string
	Prices      []telegram.LabeledPrice
	BaseURL     string
}

// CreateInvoice persists a new virtual invoice and returns its record.
func (e *Engine) CreateInvoice(ctx context.Context, in CreateInvoiceInput) (*storage.InvoiceRecord, error) {
	if in.Title == "" {
		return nil, errors.New("invoice title is required")
	}
	if in.Currency == "" {
		in.Currency = "XTR"
	}
	total := 0
	for _, p := range in.Prices {
		if p.Amount < 0 {
			return nil, errors.New("price amount must be non-negative")
		}
		total += p.Amount
	}
	if total <= 0 {
		return nil, errors.New("total invoice amount must be positive")
	}
	pricesJSON, _ := json.Marshal(in.Prices)
	id := "inv_" + uuid.NewString()[:12]
	baseURL := in.BaseURL
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8787"
	}
	rec := &storage.InvoiceRecord{
		ID:          id,
		ProjectID:   in.ProjectID,
		BotID:       in.BotID,
		ChatID:      in.ChatID,
		MessageID:   in.MessageID,
		Title:       in.Title,
		Description: in.Description,
		Payload:     in.Payload,
		Currency:    in.Currency,
		PricesJSON:  string(pricesJSON),
		TotalAmount: total,
		InvoiceLink: fmt.Sprintf("%s/virtual-invoice/%s", baseURL, id),
		Status:      "pending",
	}
	if err := e.store.CreateInvoice(ctx, rec); err != nil {
		return nil, err
	}
	if e.bus != nil {
		e.bus.Publish(events.Event{
			Type:      "payment_updated",
			ProjectID: in.ProjectID,
			BotID:     in.BotID,
			ChatID:    in.ChatID,
			Data:      rec,
		})
	}
	return rec, nil
}

// SimulatePaymentInput configures how a virtual payment should be simulated.
type SimulatePaymentInput struct {
	InvoiceID          string `json:"invoice_id"`
	UserID             int64  `json:"user_id"`
	Status             string `json:"status"` // success, failed, cancelled, delay, duplicate
	DelayMs            int    `json:"delay_ms,omitempty"`
	SkipPreCheckout    bool   `json:"skip_pre_checkout,omitempty"`
	PreCheckoutTimeout int    `json:"pre_checkout_timeout_ms,omitempty"`
	ErrorMessage       string `json:"error_message,omitempty"`
}

// SimulatePayment executes a virtual payment workflow (PreCheckoutQuery -> SuccessfulPayment / Failure / Cancel).
func (e *Engine) SimulatePayment(ctx context.Context, in SimulatePaymentInput, emitter UpdateEmitter) (*storage.InvoiceRecord, error) {
	inv, err := e.store.GetInvoice(ctx, in.InvoiceID)
	if err != nil {
		return nil, fmt.Errorf("invoice not found: %w", err)
	}
	bot, err := e.store.GetBotByID(ctx, inv.BotID)
	if err != nil {
		return nil, fmt.Errorf("bot not found: %w", err)
	}
	user, err := e.store.GetUserByID(ctx, in.UserID)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}

	mode := in.Status
	if mode == "" {
		mode = "success"
	}

	if mode == "delay" || in.DelayMs > 0 {
		ms := in.DelayMs
		if ms <= 0 {
			ms = 500
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(ms) * time.Millisecond):
		}
		if mode == "delay" {
			mode = "success"
		}
	}

	if inv.Status == "paid" && mode != "duplicate" {
		return nil, fmt.Errorf("invoice %s is already paid (use status='duplicate' to simulate duplicate payment)", inv.ID)
	}

	inv.UserID = user.ID

	switch mode {
	case "cancelled":
		inv.Status = "cancelled"
		inv.PreCheckoutError = fallback(in.ErrorMessage, "Payment cancelled by user")
		_ = e.store.UpdateInvoice(ctx, inv)
		e.publishPayment(inv)
		return inv, nil

	case "failed":
		inv.Status = "failed"
		inv.PreCheckoutError = fallback(in.ErrorMessage, "Simulated virtual payment failure")
		_ = e.store.UpdateInvoice(ctx, inv)
		e.publishPayment(inv)
		return inv, nil

	case "success", "duplicate":
		// Check virtual Stars balance if currency is XTR
		if inv.Currency == "XTR" && user.StarBalance < inv.TotalAmount && mode != "duplicate" {
			inv.Status = "failed"
			inv.PreCheckoutError = fmt.Sprintf("insufficient virtual Stars balance (%d < %d)", user.StarBalance, inv.TotalAmount)
			_ = e.store.UpdateInvoice(ctx, inv)
			e.publishPayment(inv)
			return inv, fmt.Errorf("%s", inv.PreCheckoutError)
		}

		// Step 1: Send PreCheckoutQuery to bot and wait for answerPreCheckoutQuery unless skipped
		if !in.SkipPreCheckout && emitter != nil {
			pcqID := "pcq_" + uuid.NewString()[:12]
			inv.PreCheckoutQueryID = pcqID
			inv.Status = "pre_checkout"
			_ = e.store.UpdateInvoice(ctx, inv)

			waitCh := make(chan PreCheckoutResponse, 1)
			e.mu.Lock()
			e.waiters[pcqID] = waitCh
			e.mu.Unlock()
			defer func() {
				e.mu.Lock()
				delete(e.waiters, pcqID)
				e.mu.Unlock()
			}()

			pcq := telegram.PreCheckoutQuery{
				ID: pcqID,
				From: telegram.User{
					ID:           user.ID,
					IsBot:        false,
					FirstName:    user.FirstName,
					LastName:     user.LastName,
					Username:     user.Username,
					LanguageCode: user.LanguageCode,
					IsPremium:    user.IsPremium,
				},
				Currency:       inv.Currency,
				TotalAmount:    inv.TotalAmount,
				InvoicePayload: inv.Payload,
			}
			if err := emitter.EmitPreCheckoutQuery(ctx, bot, pcq); err != nil {
				return nil, err
			}

			timeoutMs := in.PreCheckoutTimeout
			if timeoutMs <= 0 {
				timeoutMs = 3000
			}
			select {
			case resp := <-waitCh:
				okVal := resp.OK
				inv.PreCheckoutOK = &okVal
				if !resp.OK {
					inv.Status = "failed"
					inv.PreCheckoutError = fallback(resp.ErrorMessage, "Bot rejected pre_checkout_query")
					_ = e.store.UpdateInvoice(ctx, inv)
					e.publishPayment(inv)
					return inv, nil
				}
			case <-time.After(time.Duration(timeoutMs) * time.Millisecond):
				// If no bot answered in time during manual UI exploration or headless test without precheckout handler,
				// mark pre-checkout timeout failure strictly!
				okFalse := false
				inv.PreCheckoutOK = &okFalse
				inv.Status = "failed"
				inv.PreCheckoutError = "pre_checkout_query timed out waiting for bot answerPreCheckoutQuery"
				_ = e.store.UpdateInvoice(ctx, inv)
				e.publishPayment(inv)
				return inv, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}

		// Step 2: Finalize virtual payment & Stars ledger
		chargeID := "nero_chg_" + uuid.NewString()[:14]
		provChargeID := "nero_prov_" + uuid.NewString()[:12]
		inv.Status = "paid"
		inv.TelegramPaymentChargeID = chargeID
		inv.ProviderPaymentChargeID = provChargeID
		_ = e.store.UpdateInvoice(ctx, inv)

		if inv.Currency == "XTR" {
			user.StarBalance -= inv.TotalAmount
			if user.StarBalance < 0 {
				user.StarBalance = 0
			}
			_ = e.store.UpdateUser(ctx, user)

			bot.StarBalance += inv.TotalAmount
			_ = e.store.UpdateBot(ctx, bot)

			_ = e.store.CreateStarTransaction(ctx, &storage.StarTransactionRecord{
				ProjectID:      inv.ProjectID,
				BotID:          bot.ID,
				UserID:         user.ID,
				Amount:         inv.TotalAmount,
				Direction:      "incoming",
				InvoiceID:      inv.ID,
				InvoicePayload: inv.Payload,
				ChargeID:       chargeID,
			})
		}

		chatID := inv.ChatID
		if chatID == 0 {
			chatID = user.ID
		}
		if emitter != nil {
			sp := telegram.SuccessfulPayment{
				Currency:                inv.Currency,
				TotalAmount:             inv.TotalAmount,
				InvoicePayload:          inv.Payload,
				TelegramPaymentChargeID: chargeID,
				ProviderPaymentChargeID: provChargeID,
			}
			_, _ = emitter.EmitSuccessfulPaymentMessage(ctx, bot, chatID, user, sp)
		}

		e.publishPayment(inv)
		return inv, nil
	default:
		return nil, fmt.Errorf("unsupported payment simulation status %q", mode)
	}
}

// AnswerPreCheckoutQuery handles the Bot API answerPreCheckoutQuery call.
func (e *Engine) AnswerPreCheckoutQuery(ctx context.Context, pcqID string, ok bool, errorMessage string) error {
	inv, err := e.store.GetInvoiceByPreCheckoutID(ctx, pcqID)
	if err != nil {
		return fmt.Errorf("Bad Request: query is too old and response timeout expired or query ID is invalid")
	}
	inv.PreCheckoutOK = &ok
	inv.PreCheckoutError = errorMessage
	_ = e.store.UpdateInvoice(ctx, inv)

	e.mu.Lock()
	ch, exists := e.waiters[pcqID]
	e.mu.Unlock()
	if exists {
		select {
		case ch <- PreCheckoutResponse{OK: ok, ErrorMessage: errorMessage}:
		default:
		}
	}
	return nil
}

// RefundStarPayment refunds a virtual Telegram Stars payment back to the test user.
func (e *Engine) RefundStarPayment(ctx context.Context, bot *storage.BotRecord, userID int64, chargeID string, emitter UpdateEmitter) error {
	inv, err := e.store.GetInvoiceByChargeID(ctx, chargeID)
	if err != nil {
		return fmt.Errorf("Bad Request: CHARGE_ID_INVALID")
	}
	if inv.BotID != bot.ID {
		return fmt.Errorf("Bad Request: CHARGE_ID_INVALID")
	}
	if inv.UserID != userID {
		return fmt.Errorf("Bad Request: USER_ID_INVALID")
	}
	if inv.Status == "refunded" {
		return fmt.Errorf("Bad Request: CHARGE_ALREADY_REFUNDED")
	}
	if inv.Status != "paid" {
		return fmt.Errorf("Bad Request: CHARGE_NOT_PAID")
	}
	if bot.StarBalance < inv.TotalAmount {
		return fmt.Errorf("Bad Request: BOT_PRECHECKOUT_BALANCE_LOW")
	}

	bot.StarBalance -= inv.TotalAmount
	_ = e.store.UpdateBot(ctx, bot)

	user, err := e.store.GetUserByID(ctx, userID)
	if err == nil {
		user.StarBalance += inv.TotalAmount
		_ = e.store.UpdateUser(ctx, user)
	}

	inv.Status = "refunded"
	_ = e.store.UpdateInvoice(ctx, inv)

	_ = e.store.CreateStarTransaction(ctx, &storage.StarTransactionRecord{
		ProjectID:      inv.ProjectID,
		BotID:          bot.ID,
		UserID:         userID,
		Amount:         inv.TotalAmount,
		Direction:      "refund",
		InvoiceID:      inv.ID,
		InvoicePayload: inv.Payload,
		ChargeID:       chargeID,
	})

	if emitter != nil && user != nil {
		chatID := inv.ChatID
		if chatID == 0 {
			chatID = user.ID
		}
		_, _ = emitter.EmitRefundedPaymentMessage(ctx, bot, chatID, user, telegram.RefundedPayment{
			Currency:                inv.Currency,
			TotalAmount:             inv.TotalAmount,
			InvoicePayload:          inv.Payload,
			TelegramPaymentChargeID: chargeID,
			ProviderPaymentChargeID: inv.ProviderPaymentChargeID,
		})
	}
	e.publishPayment(inv)
	return nil
}

func (e *Engine) publishPayment(inv *storage.InvoiceRecord) {
	if e.bus != nil {
		e.bus.Publish(events.Event{
			Type:      "payment_updated",
			ProjectID: inv.ProjectID,
			BotID:     inv.BotID,
			ChatID:    inv.ChatID,
			Data:      inv,
		})
	}
}

func fallback(s, def string) string {
	if s != "" {
		return s
	}
	return def
}
