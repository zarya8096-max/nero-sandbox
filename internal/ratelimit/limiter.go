package ratelimit

import (
	"fmt"
	"math"
	"sync"
	"time"
)

// Config defines Telegram-realistic flood control ceilings.
type Config struct {
	Enabled        bool    `json:"enabled"`
	GlobalPerSec   float64 `json:"global_per_sec"`   // Telegram default ~30 msg/s across all chats
	GlobalBurst    float64 `json:"global_burst"`     // Short burst allowance
	PrivatePerSec  float64 `json:"private_per_sec"`  // Telegram default ~1 msg/s per private chat
	PrivateBurst   float64 `json:"private_burst"`    // Short burst (~3 msgs)
	GroupPerMinute float64 `json:"group_per_minute"` // Telegram default ~20 msg/min per group/supergroup
	GroupBurst     float64 `json:"group_burst"`      // Burst allowance within a minute
}

// DefaultConfig returns realistic Telegram flood limits (disabled by default until Strict Rate Limits is toggled on).
func DefaultConfig() Config {
	return Config{
		Enabled:        false,
		GlobalPerSec:   30,
		GlobalBurst:    30,
		PrivatePerSec:  1,
		PrivateBurst:   3,
		GroupPerMinute: 20,
		GroupBurst:     20,
	}
}

type bucket struct {
	tokens   float64
	capacity float64
	rate     float64 // tokens per second
	last     time.Time
}

func (b *bucket) refillAndPeek(now time.Time) (bool, int) {
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(b.capacity, b.tokens+elapsed*b.rate)
		b.last = now
	}
	if b.tokens >= 1.0 {
		return true, 0
	}
	needed := (1.0 - b.tokens) / b.rate
	retry := int(math.Ceil(needed))
	if retry < 1 {
		retry = 1
	}
	return false, retry
}

func (b *bucket) consume() {
	b.tokens -= 1.0
	if b.tokens < 0 {
		b.tokens = 0
	}
}

type botChatKey struct {
	botID  int64
	chatID int64
}

// Limiter implements Telegram-realistic multi-level flood control (global + per-private-chat + per-group-chat).
type Limiter struct {
	mu      sync.Mutex
	cfg     Config
	global  map[int64]*bucket
	perChat map[botChatKey]*bucket
}

// New creates a new Limiter with cfg.
func New(cfg Config) *Limiter {
	return &Limiter{
		cfg:     cfg,
		global:  make(map[int64]*bucket),
		perChat: make(map[botChatKey]*bucket),
	}
}

// SetConfig updates rate limiter thresholds and resets buckets when toggled.
func (l *Limiter) SetConfig(cfg Config) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if cfg.GlobalPerSec <= 0 {
		cfg.GlobalPerSec = 30
	}
	if cfg.GlobalBurst <= 0 {
		cfg.GlobalBurst = cfg.GlobalPerSec
	}
	if cfg.PrivatePerSec <= 0 {
		cfg.PrivatePerSec = 1
	}
	if cfg.PrivateBurst <= 0 {
		cfg.PrivateBurst = 3
	}
	if cfg.GroupPerMinute <= 0 {
		cfg.GroupPerMinute = 20
	}
	if cfg.GroupBurst <= 0 {
		cfg.GroupBurst = cfg.GroupPerMinute
	}
	l.cfg = cfg
	l.global = make(map[int64]*bucket)
	l.perChat = make(map[botChatKey]*bucket)
}

// Config returns the active limiter config.
func (l *Limiter) Config() Config {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

// Reset clears all active token buckets.
func (l *Limiter) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.global = make(map[int64]*bucket)
	l.perChat = make(map[botChatKey]*bucket)
}

// Allow checks whether botID may send/edit a message in chatID (of chatType).
// Returns (allowed, retryAfterSeconds, reason).
func (l *Limiter) Allow(botID, chatID int64, chatType string) (bool, int, string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.cfg.Enabled {
		return true, 0, ""
	}
	now := time.Now()

	// 1. Global per-bot bucket (30 msg/s) — peek before consuming so per-chat rejection doesn't leak global tokens
	gb := l.global[botID]
	if gb == nil {
		gb = &bucket{tokens: l.cfg.GlobalBurst, capacity: l.cfg.GlobalBurst, rate: l.cfg.GlobalPerSec, last: now}
		l.global[botID] = gb
	}
	if ok, retry := gb.refillAndPeek(now); !ok {
		return false, retry, fmt.Sprintf("Too Many Requests: retry after %d (global bot rate limit exceeded)", retry)
	}

	if chatID == 0 {
		gb.consume()
		return true, 0, ""
	}

	// Evict stale per-chat buckets if map grows large during long-running tests
	if len(l.perChat) > 4096 {
		for k, b := range l.perChat {
			if now.Sub(b.last) > 5*time.Minute {
				delete(l.perChat, k)
			}
		}
	}

	// 2. Per-chat bucket (1/s private, 20/min group/supergroup/channel)
	key := botChatKey{botID: botID, chatID: chatID}
	cb := l.perChat[key]
	if cb == nil {
		if chatType == "private" {
			cb = &bucket{tokens: l.cfg.PrivateBurst, capacity: l.cfg.PrivateBurst, rate: l.cfg.PrivatePerSec, last: now}
		} else {
			cb = &bucket{tokens: l.cfg.GroupBurst, capacity: l.cfg.GroupBurst, rate: l.cfg.GroupPerMinute / 60.0, last: now}
		}
		l.perChat[key] = cb
	}
	if ok, retry := cb.refillAndPeek(now); !ok {
		return false, retry, fmt.Sprintf("Too Many Requests: retry after %d (%s chat rate limit exceeded)", retry, chatType)
	}
	gb.consume()
	cb.consume()
	return true, 0, ""
}
