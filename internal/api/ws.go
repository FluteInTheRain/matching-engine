package api

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/FluteInTheRain/matching-engine/engine"
)

const (
	wsBuffer       = 256 // events a client may fall behind before it is dropped (ADR-0010)
	wsWriteTimeout = 5 * time.Second
)

// wsMessage is the only frame the server sends. Type "snapshot" carries the
// whole book once, right after connecting; type "event" carries one engine
// event. Apply events whose seq is greater than the snapshot's seq (ADR-0010).
type wsMessage struct {
	Type  string        `json:"type"`
	Depth *engine.Depth `json:"depth,omitempty"`
	Event *engine.Event `json:"event,omitempty"`
}

// ws streams one symbol: GET /ws?symbol=AAA upgrades to a WebSocket. The server
// is send-only. A client that cannot keep up is closed with 1013 (try again
// later) and must reconnect to get a fresh snapshot.
func (s *server) ws(w http.ResponseWriter, r *http.Request) {
	// Subscribe before upgrading so an unknown symbol is a normal HTTP 404.
	snap, sub, err := s.e.Subscribe(r.URL.Query().Get("symbol"), wsBuffer)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	defer sub.Close()

	// Accept refuses cross-origin browsers by default, so another web page cannot
	// read the stream through the user's browser (cross-site WebSocket hijacking).
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept already answered the client
	}
	defer c.CloseNow()
	ctx := c.CloseRead(r.Context()) // we never read; this also answers pings and notices a closed client

	if !send(ctx, c, wsMessage{Type: "snapshot", Depth: &snap}) {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.Events:
			if !ok {
				_ = c.Close(websocket.StatusTryAgainLater, "too slow, reconnect for a new snapshot")
				return
			}
			if !send(ctx, c, wsMessage{Type: "event", Event: &ev}) {
				return
			}
		}
	}
}

func send(ctx context.Context, c *websocket.Conn, m wsMessage) bool {
	ctx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
	defer cancel()
	return wsjson.Write(ctx, c, m) == nil
}
