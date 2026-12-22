package irc

import (
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type EventType string

const (
	EventIRCMessage        EventType = "irc_message"
	EventConnectionStatus  EventType = "connection_status"
	EventSearchResult      EventType = "search_result"
	EventSearchBotDetected EventType = "search_bot_detected"
	EventDownloadProgress  EventType = "download_progress"
	EventDownloadStatus    EventType = "download_status"
	EventNotification      EventType = "notification"
	EventError             EventType = "error_event"
	EventRealmUpdated      EventType = "realm_updated"
	EventCapabilities      EventType = "capabilities"
	EventFileExtract       EventType = "file_extract"
	EventDiscovery         EventType = "discovery"
)

// ErrorEvent is the payload for EventError bus events.
type ErrorEvent struct {
	ErrorType string `json:"error_type"` // "irc_disconnect", "download_failed", "hook_failed"
	ServerID  int64  `json:"server_id,omitempty"`
	Message   string `json:"message"`
	Timestamp string `json:"timestamp"` // RFC3339
}

type Event struct {
	Type      EventType   `json:"type"`
	ServerID  int64       `json:"server_id"`
	Channel   string      `json:"channel,omitempty"`
	Nick      string      `json:"nick,omitempty"`
	Timestamp string      `json:"timestamp"` // RFC3339Nano
	Data      interface{} `json:"data"`
}

// busBuffer is each subscriber's backlog; events beyond it are dropped.
const busBuffer = 1024

type EventBus struct {
	mu          sync.RWMutex
	subscribers map[chan Event]*subscriber

	dropLogInterval time.Duration // at most one drop report per subscriber; a field so tests can shorten it
}

type subscriber struct {
	types      []EventType // empty: all
	dropped    atomic.Int64
	reportedAt atomic.Int64 // unix nanos of the last drop report
}

// lost returns the number of drops to report now: 0 until interval has passed
// since the last report.
func (s *subscriber) lost(interval time.Duration) int64 {
	if s.dropped.Load() == 0 {
		return 0
	}
	now, last := time.Now().UnixNano(), s.reportedAt.Load()
	if now-last < int64(interval) || !s.reportedAt.CompareAndSwap(last, now) {
		return 0
	}
	return s.dropped.Swap(0)
}

func NewEventBus() *EventBus {
	return &EventBus{
		subscribers:     make(map[chan Event]*subscriber),
		dropLogInterval: time.Minute,
	}
}

// Subscribe returns a channel receiving events of the given types, or all
// events when none are given.
func (b *EventBus) Subscribe(types ...EventType) <-chan Event {
	ch := make(chan Event, busBuffer)
	b.mu.Lock()
	b.subscribers[ch] = &subscriber{types: types}
	b.mu.Unlock()
	return ch
}

func (b *EventBus) Unsubscribe(rch <-chan Event) {
	// We need a bidirectional channel to delete from the map and close.
	// We iterate to find the matching channel.
	b.mu.Lock()
	for ch := range b.subscribers {
		if (<-chan Event)(ch) == rch {
			delete(b.subscribers, ch)
			b.mu.Unlock()
			close(ch)
			return
		}
	}
	b.mu.Unlock()
}

// Publish never blocks: a subscriber whose backlog is full loses the event.
func (b *EventBus) Publish(ev Event) {
	type report struct {
		types []EventType
		lost  int64
	}
	var reports []report

	b.mu.RLock()
	for ch, s := range b.subscribers {
		if len(s.types) > 0 && !slices.Contains(s.types, ev.Type) {
			continue
		}
		select {
		case ch <- ev:
		default:
			s.dropped.Add(1) // slow subscriber: drop rather than block
		}
		if n := s.lost(b.dropLogInterval); n > 0 {
			reports = append(reports, report{s.types, n})
		}
	}
	b.mu.RUnlock()

	// Logged outside the lock, so nothing behind the log writer can deadlock the bus.
	for _, r := range reports {
		log.Printf("event bus: a subscriber to %q reads too slowly, %d event(s) lost", r.types, r.lost)
	}
}
