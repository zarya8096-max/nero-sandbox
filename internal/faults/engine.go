package faults

import (
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// FaultType enumerates supported simulated fault modes.
type FaultType string

const (
	FaultHTTP400          FaultType = "http_400"
	FaultHTTP401          FaultType = "http_401"
	FaultHTTP403          FaultType = "http_403"
	FaultHTTP429          FaultType = "http_429"
	FaultHTTP500          FaultType = "http_500"
	FaultHTTP502          FaultType = "http_502"
	FaultHTTP503          FaultType = "http_503"
	FaultHTTP504          FaultType = "http_504"
	FaultRateLimit        FaultType = "rate_limit"
	FaultTimeout          FaultType = "timeout"
	FaultNetworkDelay     FaultType = "network_delay"
	FaultConnectionReset  FaultType = "connection_reset"
	FaultDuplicateUpdate  FaultType = "duplicate_update"
	FaultOutOfOrderUpdate FaultType = "out_of_order_update"
	FaultDroppedUpdate    FaultType = "dropped_update"
	FaultWebhookFailure   FaultType = "webhook_failure"
	FaultInvalidResponse  FaultType = "invalid_api_response"
)

// Rule configures a single fault injection rule.
type Rule struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Type        FaultType  `json:"type"`
	Enabled     bool       `json:"enabled"`
	BotID       int64      `json:"bot_id,omitempty"`      // 0 = all bots
	Method      string     `json:"method,omitempty"`      // "" = all methods (e.g. "sendMessage")
	Probability float64    `json:"probability"`           // 0.0..1.0 (default 1.0)
	DelayMs     int        `json:"delay_ms,omitempty"`    // for network_delay or timeout
	RetryAfter  int        `json:"retry_after,omitempty"` // for http_429 / rate_limit
	MaxCount    int        `json:"max_count,omitempty"`   // 0 = unlimited
	HitCount    int        `json:"hit_count"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	Description string     `json:"description,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// APIFaultDecision tells the HTTP emulator how to perturb an incoming Bot API request.
type APIFaultDecision struct {
	Matched         bool
	RuleID          string
	RuleType        FaultType
	Delay           time.Duration
	HTTPStatus      int
	RetryAfter      int
	ErrorMessage    string
	ConnectionReset bool
	InvalidBody     bool
}

// UpdateFaultDecision tells the update dispatcher how to perturb outgoing updates.
type UpdateFaultDecision struct {
	Drop       bool
	Duplicate  bool
	OutOfOrder bool
	RuleID     string
}

// Engine evaluates fault injection rules deterministically when seeded.
type Engine struct {
	mu    sync.Mutex
	rules map[string]*Rule
	order []string
	seed  int64
	rng   *rand.Rand
}

// NewEngine creates a Fault Injection Engine.
func NewEngine(seed int64) *Engine {
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	return &Engine{
		rules: make(map[string]*Rule),
		seed:  seed,
		rng:   rand.New(rand.NewSource(seed)),
	}
}

// SetSeed resets the PRNG with a specific seed for deterministic reproducible tests.
func (e *Engine) SetSeed(seed int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seed = seed
	e.rng = rand.New(rand.NewSource(seed))
}

// Seed returns the active PRNG seed.
func (e *Engine) Seed() int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.seed
}

// AddRule validates and activates a fault rule.
func (e *Engine) AddRule(r Rule) (*Rule, error) {
	if !IsValidFaultType(r.Type) {
		return nil, fmt.Errorf("unsupported fault type: %q", r.Type)
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	if r.ID == "" {
		r.ID = "flt_" + uuid.NewString()[:8]
	}
	if r.Probability <= 0 || r.Probability > 1 {
		r.Probability = 1.0
	}
	if r.Name == "" {
		r.Name = string(r.Type)
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	r.Enabled = true

	cp := r
	if _, exists := e.rules[cp.ID]; !exists {
		e.order = append(e.order, cp.ID)
	}
	e.rules[cp.ID] = &cp
	res := cp
	return &res, nil
}

// DisableRule disables or removes a fault rule by ID.
func (e *Engine) DisableRule(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.rules[id]
	if !ok {
		return false
	}
	r.Enabled = false
	delete(e.rules, id)
	return true
}

// Clear removes all active fault rules.
func (e *Engine) Clear() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules = make(map[string]*Rule)
	e.order = nil
}

// ListRules returns all configured rules.
func (e *Engine) ListRules() []Rule {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Rule, 0, len(e.rules))
	for _, id := range e.order {
		if r, ok := e.rules[id]; ok {
			out = append(out, *r)
		}
	}
	return out
}

// EvaluateAPI checks if any active API fault matches this bot and method.
func (e *Engine) EvaluateAPI(botID int64, method string) APIFaultDecision {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := time.Now().UTC()
	for _, id := range e.order {
		r, ok := e.rules[id]
		if !ok || !r.Enabled {
			continue
		}
		if r.ExpiresAt != nil && now.After(*r.ExpiresAt) {
			r.Enabled = false
			continue
		}
		if r.MaxCount > 0 && r.HitCount >= r.MaxCount {
			r.Enabled = false
			continue
		}
		if r.BotID != 0 && r.BotID != botID {
			continue
		}
		if r.Method != "" && !strings.EqualFold(r.Method, method) {
			continue
		}
		// Skip update/webhook-specific faults here
		switch r.Type {
		case FaultDuplicateUpdate, FaultOutOfOrderUpdate, FaultDroppedUpdate, FaultWebhookFailure:
			continue
		}
		if r.Probability < 1.0 && e.rng.Float64() > r.Probability {
			continue
		}
		r.HitCount++
		return buildAPIDecision(r)
	}
	return APIFaultDecision{}
}

// EvaluateUpdate checks update-delivery faults (drop, duplicate, out-of-order).
func (e *Engine) EvaluateUpdate(botID int64) UpdateFaultDecision {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := time.Now().UTC()
	var dec UpdateFaultDecision
	for _, id := range e.order {
		r, ok := e.rules[id]
		if !ok || !r.Enabled {
			continue
		}
		if r.ExpiresAt != nil && now.After(*r.ExpiresAt) {
			r.Enabled = false
			continue
		}
		if r.MaxCount > 0 && r.HitCount >= r.MaxCount {
			r.Enabled = false
			continue
		}
		if r.BotID != 0 && r.BotID != botID {
			continue
		}
		switch r.Type {
		case FaultDroppedUpdate, FaultDuplicateUpdate, FaultOutOfOrderUpdate:
		default:
			continue
		}
		if r.Probability < 1.0 && e.rng.Float64() > r.Probability {
			continue
		}
		r.HitCount++
		dec.RuleID = r.ID
		switch r.Type {
		case FaultDroppedUpdate:
			dec.Drop = true
		case FaultDuplicateUpdate:
			dec.Duplicate = true
		case FaultOutOfOrderUpdate:
			dec.OutOfOrder = true
		}
		return dec
	}
	return dec
}

// EvaluateWebhookFailure checks if webhook delivery should simulate a failure.
func (e *Engine) EvaluateWebhookFailure(botID int64) (bool, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now().UTC()
	for _, id := range e.order {
		r, ok := e.rules[id]
		if !ok || !r.Enabled || r.Type != FaultWebhookFailure {
			continue
		}
		if r.ExpiresAt != nil && now.After(*r.ExpiresAt) {
			r.Enabled = false
			continue
		}
		if r.MaxCount > 0 && r.HitCount >= r.MaxCount {
			r.Enabled = false
			continue
		}
		if r.BotID != 0 && r.BotID != botID {
			continue
		}
		if r.Probability < 1.0 && e.rng.Float64() > r.Probability {
			continue
		}
		r.HitCount++
		return true, r.ID
	}
	return false, ""
}

func buildAPIDecision(r *Rule) APIFaultDecision {
	d := APIFaultDecision{
		Matched:  true,
		RuleID:   r.ID,
		RuleType: r.Type,
	}
	switch r.Type {
	case FaultHTTP400:
		d.HTTPStatus = 400
		d.ErrorMessage = fallbackMsg(r.Description, "Bad Request: injected fault")
	case FaultHTTP401:
		d.HTTPStatus = 401
		d.ErrorMessage = fallbackMsg(r.Description, "Unauthorized: injected fault")
	case FaultHTTP403:
		d.HTTPStatus = 403
		d.ErrorMessage = fallbackMsg(r.Description, "Forbidden: injected fault")
	case FaultHTTP429, FaultRateLimit:
		d.HTTPStatus = 429
		retry := r.RetryAfter
		if retry <= 0 {
			retry = 3
		}
		d.RetryAfter = retry
		d.ErrorMessage = fallbackMsg(r.Description, fmt.Sprintf("Too Many Requests: retry after %d", retry))
	case FaultHTTP500:
		d.HTTPStatus = 500
		d.ErrorMessage = fallbackMsg(r.Description, "Internal Server Error: injected fault")
	case FaultHTTP502:
		d.HTTPStatus = 502
		d.ErrorMessage = fallbackMsg(r.Description, "Bad Gateway: injected fault")
	case FaultHTTP503:
		d.HTTPStatus = 503
		d.ErrorMessage = fallbackMsg(r.Description, "Service Unavailable: injected fault")
	case FaultHTTP504:
		d.HTTPStatus = 504
		d.ErrorMessage = fallbackMsg(r.Description, "Gateway Timeout: injected fault")
	case FaultNetworkDelay:
		ms := r.DelayMs
		if ms <= 0 {
			ms = 500
		}
		d.Delay = time.Duration(ms) * time.Millisecond
	case FaultTimeout:
		ms := r.DelayMs
		if ms <= 0 {
			ms = 5000
		}
		d.Delay = time.Duration(ms) * time.Millisecond
		d.HTTPStatus = 504
		d.ErrorMessage = fallbackMsg(r.Description, "Gateway Timeout: simulated request timeout")
	case FaultConnectionReset:
		d.ConnectionReset = true
	case FaultInvalidResponse:
		d.HTTPStatus = 200
		d.InvalidBody = true
	}
	return d
}

func fallbackMsg(s, def string) string {
	if strings.TrimSpace(s) != "" {
		return s
	}
	return def
}

// IsValidFaultType validates supported fault type strings.
func IsValidFaultType(t FaultType) bool {
	switch t {
	case FaultHTTP400, FaultHTTP401, FaultHTTP403, FaultHTTP429,
		FaultHTTP500, FaultHTTP502, FaultHTTP503, FaultHTTP504,
		FaultRateLimit, FaultTimeout, FaultNetworkDelay, FaultConnectionReset,
		FaultDuplicateUpdate, FaultOutOfOrderUpdate, FaultDroppedUpdate,
		FaultWebhookFailure, FaultInvalidResponse:
		return true
	default:
		return false
	}
}
