package events

import (
	"encoding/json"
	"sync"
	"time"
)

// Event represents a real-time event published to WebSocket clients and internal subscribers.
type Event struct {
	Type      string    `json:"type"` // message_created, message_edited, message_deleted, update_queued, api_request, callback_answered, payment_updated, webhook_delivery, chat_action, fault_triggered, state_reset
	ProjectID string    `json:"project_id"`
	BotID     int64     `json:"bot_id,omitempty"`
	ChatID    int64     `json:"chat_id,omitempty"`
	Data      any       `json:"data,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// Bus manages pub/sub subscribers and per-bot long-polling notification channels.
type Bus struct {
	mu           sync.RWMutex
	subscribers  map[uint64]chan Event
	nextSubID    uint64
	botWaiters   map[int64]map[uint64]chan struct{}
	nextWaiterID uint64
}

// NewBus constructs a new Event Bus.
func NewBus() *Bus {
	return &Bus{
		subscribers: make(map[uint64]chan Event),
		botWaiters:  make(map[int64]map[uint64]chan struct{}),
	}
}

// Subscribe registers a listener channel for real-time events.
func (b *Bus) Subscribe(bufSize int) (<-chan Event, func()) {
	if bufSize <= 0 {
		bufSize = 64
	}
	ch := make(chan Event, bufSize)
	b.mu.Lock()
	b.nextSubID++
	id := b.nextSubID
	b.subscribers[id] = ch
	b.mu.Unlock()

	cancel := func() {
		b.mu.Lock()
		if c, ok := b.subscribers[id]; ok {
			delete(b.subscribers, id)
			close(c)
		}
		b.mu.Unlock()
	}
	return ch, cancel
}

// Publish emits an event to all subscribers without blocking slow consumers.
func (b *Bus) Publish(ev Event) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	b.mu.RLock()
	for _, ch := range b.subscribers {
		select {
		case ch <- ev:
		default:
			// Drop oldest event semantics: skip if consumer buffer is full to keep emulator fast.
		}
	}
	b.mu.RUnlock()
}

// NotifyBot wakes up all long-polling getUpdates waiters for a specific bot.
func (b *Bus) NotifyBot(botID int64) {
	b.mu.RLock()
	waiters := b.botWaiters[botID]
	for _, ch := range waiters {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	b.mu.RUnlock()
}

// WaitForBot registers a wake-up channel for long polling on botID.
func (b *Bus) WaitForBot(botID int64) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	b.mu.Lock()
	b.nextWaiterID++
	id := b.nextWaiterID
	if b.botWaiters[botID] == nil {
		b.botWaiters[botID] = make(map[uint64]chan struct{})
	}
	b.botWaiters[botID][id] = ch
	b.mu.Unlock()

	cancel := func() {
		b.mu.Lock()
		if m, ok := b.botWaiters[botID]; ok {
			delete(m, id)
			if len(m) == 0 {
				delete(b.botWaiters, botID)
			}
		}
		b.mu.Unlock()
	}
	return ch, cancel
}

// EncodeJSON marshals an event for WebSocket frames.
func (e Event) EncodeJSON() ([]byte, error) {
	return json.Marshal(e)
}
