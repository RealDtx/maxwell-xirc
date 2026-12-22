package ws

import (
	"encoding/json"
	"log"
	"sync"

	"github.com/RealDtx/maxwell-irc/irc"
)

// adminEvents reach only admin clients, like the REST endpoints behind them.
var adminEvents = map[irc.EventType]bool{
	irc.EventError:       true,
	irc.EventDiscovery:   true,
	irc.EventFileExtract: true,
}

type client struct {
	userID int64
	admin  bool
	done   chan struct{}
}

type Hub struct {
	mu      sync.RWMutex
	bus     *irc.EventBus
	eventCh <-chan irc.Event
	clients map[chan []byte]client
	stopCh  chan struct{}
}

func NewHub(bus *irc.EventBus) *Hub {
	return &Hub{
		bus:     bus,
		clients: make(map[chan []byte]client),
		stopCh:  make(chan struct{}),
	}
}

func (h *Hub) Start() {
	h.eventCh = h.bus.Subscribe()
	go h.loop()
}

func (h *Hub) Stop() {
	close(h.stopCh)
	h.bus.Unsubscribe(h.eventCh)
}

// Register adds a client. userID is 0 for a client without a user account
// (trusted network). The returned channel is closed when Kick removes it.
func (h *Hub) Register(ch chan []byte, userID int64, admin bool) <-chan struct{} {
	done := make(chan struct{})
	h.mu.Lock()
	h.clients[ch] = client{userID, admin, done}
	h.mu.Unlock()
	return done
}

// Kick disconnects all clients of a user, so they have to authenticate again.
// A nil hub and userID 0 do nothing.
func (h *Hub) Kick(userID int64) {
	if h == nil || userID == 0 {
		return
	}
	h.kick(userID)
}

// KickNetwork disconnects all clients that got in without a user account.
func (h *Hub) KickNetwork() {
	if h != nil {
		h.kick(0)
	}
}

func (h *Hub) kick(userID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, c := range h.clients {
		if c.userID == userID {
			close(c.done)
			delete(h.clients, ch)
		}
	}
}

func (h *Hub) Unregister(ch chan []byte) {
	h.mu.Lock()
	delete(h.clients, ch)
	h.mu.Unlock()
}

func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

func (h *Hub) loop() {
	for {
		select {
		case <-h.stopCh:
			return
		case ev, ok := <-h.eventCh:
			if !ok {
				return
			}
			data, err := json.Marshal(ev)
			if err != nil {
				log.Printf("failed to marshal event: %v", err)
				continue
			}
			h.broadcast(data, adminEvents[ev.Type])
		}
	}
}

func (h *Hub) broadcast(data []byte, adminOnly bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for ch, c := range h.clients {
		if adminOnly && !c.admin {
			continue
		}
		select {
		case ch <- data:
		default:
			// Slow client, drop
		}
	}
}
