package ws

import (
	"log"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = (pongWait * 9) / 10
)

// ServeClient handles a single WebSocket connection.
// It registers with the hub, reads incoming messages (for future use),
// and writes outgoing events from the hub until Hub.Kick(userID).
// stillValid is asked once after registering: access that ended during the
// upgrade came before any Kick could reach this client.
func ServeClient(hub *Hub, conn *websocket.Conn, userID int64, admin bool, stillValid func() bool) {
	sendCh := make(chan []byte, 256)
	done := hub.Register(sendCh, userID, admin)

	defer func() {
		hub.Unregister(sendCh)
		conn.Close()
	}()
	if !stillValid() {
		return
	}
	conn.SetReadLimit(4096) // clients never send anything

	// Reader goroutine — reads and discards (or handles future commands)
	go func() {
		conn.SetReadDeadline(time.Now().Add(pongWait))
		conn.SetPongHandler(func(string) error {
			conn.SetReadDeadline(time.Now().Add(pongWait))
			return nil
		})
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				break
			}
		}
	}()

	// Writer
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			conn.SetWriteDeadline(time.Now().Add(writeWait))
			conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "access ended"))
			return
		case msg := <-sendCh:
			select {
			case <-done:
				continue // kicked: send nothing that is still buffered
			default:
			}
			conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				log.Printf("ws write error: %v", err)
				return
			}
		case <-ticker.C:
			conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
