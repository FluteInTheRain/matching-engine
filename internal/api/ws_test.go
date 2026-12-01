package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/FluteInTheRain/matching-engine/engine"
)

func wsURL(srv *httptest.Server, path string) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http") + path
}

func readMsg(t *testing.T, ctx context.Context, c *websocket.Conn) wsMessage {
	t.Helper()
	var m wsMessage
	if err := wsjson.Read(ctx, c, &m); err != nil {
		t.Fatalf("read: %v", err)
	}
	return m
}

func TestWebSocketSnapshotThenEvents(t *testing.T) {
	h := newServer(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"SELL","price":100,"quantity":5}`)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, wsURL(srv, "/ws?symbol=AAA"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()

	snap := readMsg(t, ctx, c)
	if snap.Type != "snapshot" || snap.Depth == nil || len(snap.Depth.Asks) != 1 || snap.Depth.Seq != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}

	do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":100,"quantity":2}`)
	do(t, h, "POST", "/orders", `{"symbol":"BBB","side":"BUY","price":5,"quantity":1}`) // other symbol: must not arrive
	do(t, h, "DELETE", "/orders/1", "")

	want := []engine.EventType{engine.EventAccepted, engine.EventTrade, engine.EventCancelled}
	last := snap.Depth.Seq
	for _, typ := range want {
		m := readMsg(t, ctx, c)
		if m.Type != "event" || m.Event == nil || m.Event.Type != typ || m.Event.Symbol != "AAA" || m.Event.Seq <= last {
			t.Fatalf("want %s after seq %d, got %+v", typ, last, m)
		}
		last = m.Event.Seq
	}
}

func TestWebSocketUnknownSymbolIs404(t *testing.T) {
	srv := httptest.NewServer(newServer(t))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, wsURL(srv, "/ws?symbol=ZZZ"), nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("want 404, got resp=%v err=%v", resp, err)
	}
}

// A page on another origin must not be able to read the stream (CSWSH).
func TestWebSocketRejectsCrossOrigin(t *testing.T) {
	srv := httptest.NewServer(newServer(t))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, wsURL(srv, "/ws?symbol=AAA"), &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"https://evil.example"}},
	})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("want 403, got resp=%v err=%v", resp, err)
	}
}

// A client that disconnects must release its subscription (no leak, no panic).
func TestWebSocketDisconnectReleasesSubscription(t *testing.T) {
	h := newServer(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, wsURL(srv, "/ws?symbol=AAA"), nil)
	if err != nil {
		t.Fatal(err)
	}
	readMsg(t, ctx, c) // snapshot
	c.Close(websocket.StatusNormalClosure, "bye")
	for i := 0; i < 20; i++ { // events after the client left must not hurt the engine
		do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":1,"quantity":1}`)
	}
}
