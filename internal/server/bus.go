package server

import (
	"sync"
	"time"
)

// LogEntry is a structured log line for web tail and slog bridge.
type LogEntry struct {
	Time       time.Time `json:"time"`
	Level      string    `json:"level"`
	ClientID   string    `json:"client_id,omitempty"`
	Tunnel     string    `json:"tunnel,omitempty"`
	Message    string    `json:"message"`
	RemoteAddr string    `json:"remote_addr,omitempty"`
}

// EventBus handles in-memory pub/sub for web UI.
type EventBus struct {
	mu          sync.RWMutex
	logSubs     map[chan LogEntry]struct{}
	clientsSubs map[chan struct{}]struct{}
	logRing     []LogEntry
	logRingMax  int
}

func NewEventBus(logRingMax int) *EventBus {
	if logRingMax <= 0 {
		logRingMax = 500
	}
	return &EventBus{
		logSubs:     make(map[chan LogEntry]struct{}),
		clientsSubs: make(map[chan struct{}]struct{}),
		logRingMax:  logRingMax,
	}
}

func (b *EventBus) LogBroadcast(e LogEntry) {
	b.mu.Lock()
	b.logRing = append(b.logRing, e)
	if len(b.logRing) > b.logRingMax {
		b.logRing = b.logRing[len(b.logRing)-b.logRingMax:]
	}
	subs := make([]chan LogEntry, 0, len(b.logSubs))
	for ch := range b.logSubs {
		subs = append(subs, ch)
	}
	b.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- e:
		default:
		}
	}
}

func (b *EventBus) SubscribeLogs(buf int) chan LogEntry {
	ch := make(chan LogEntry, buf)
	b.mu.Lock()
	b.logSubs[ch] = struct{}{}
	hist := append([]LogEntry(nil), b.logRing...)
	b.mu.Unlock()
	go func() {
		for _, e := range hist {
			select {
			case ch <- e:
			default:
			}
		}
	}()
	return ch
}

func (b *EventBus) UnsubscribeLogs(ch chan LogEntry) {
	b.mu.Lock()
	delete(b.logSubs, ch)
	b.mu.Unlock()
}

func (b *EventBus) EmitClientsUpdate() {
	b.mu.RLock()
	subs := make([]chan struct{}, 0, len(b.clientsSubs))
	for ch := range b.clientsSubs {
		subs = append(subs, ch)
	}
	b.mu.RUnlock()
	for _, ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (b *EventBus) SubscribeClients() chan struct{} {
	ch := make(chan struct{}, 8)
	b.mu.Lock()
	b.clientsSubs[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *EventBus) UnsubscribeClients(ch chan struct{}) {
	b.mu.Lock()
	delete(b.clientsSubs, ch)
	b.mu.Unlock()
}

func (b *EventBus) RecentLogs() []LogEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]LogEntry, len(b.logRing))
	copy(out, b.logRing)
	return out
}
