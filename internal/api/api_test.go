package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/FluteInTheRain/matching-engine/engine"
)

func newServer(t *testing.T) http.Handler {
	t.Helper()
	e, err := engine.New([]engine.SymbolConfig{{Symbol: "AAA", TickSize: 1}, {Symbol: "BBB", TickSize: 5}})
	if err != nil {
		t.Fatal(err)
	}
	return Handler(e)
}

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func errCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	return decode[errorBody](t, rec).Error.Code
}

func TestSubmitMatchAndBook(t *testing.T) {
	h := newServer(t)

	rec := do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"SELL","price":100,"quantity":5}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	rec = do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":101,"quantity":8}`)
	res := decode[engine.Result](t, rec)
	if res.Order.Status != engine.StatusPartiallyFilled || res.Order.Filled != 5 || len(res.Events) != 2 {
		t.Fatalf("result = %+v", res)
	}
	if res.Events[0].Type != engine.EventAccepted || res.Events[1].Type != engine.EventTrade ||
		res.Events[1].TakerStatus != engine.StatusPartiallyFilled || res.Events[1].MakerStatus != engine.StatusFilled {
		t.Fatalf("events = %+v", res.Events)
	}

	rec = do(t, h, "GET", "/books/AAA", "")
	d := decode[engine.Depth](t, rec)
	if d.BestBid == nil || d.BestBid.Price != 101 || d.BestBid.Quantity != 3 || d.BestAsk != nil {
		t.Fatalf("depth = %+v", d)
	}
	if !strings.Contains(rec.Body.String(), `"best_ask":null`) {
		t.Fatalf("empty side must be null, not 0: %s", rec.Body)
	}

	rec = do(t, h, "GET", "/trades?symbol=AAA", "")
	if tr := decode[[]engine.Trade](t, rec); len(tr) != 1 || tr[0].Price != 100 || tr[0].Quantity != 5 {
		t.Fatalf("trades = %+v", tr)
	}
}

func TestCancelFlow(t *testing.T) {
	h := newServer(t)
	do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":100,"quantity":5}`)

	rec := do(t, h, "DELETE", "/orders/1", "")
	if rec.Code != http.StatusOK || decode[engine.Result](t, rec).Order.Status != engine.StatusCancelled {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	rec = do(t, h, "DELETE", "/orders/1", "")
	if rec.Code != http.StatusConflict || errCode(t, rec) != "order_already_cancelled" {
		t.Fatalf("second cancel: %d %s", rec.Code, rec.Body)
	}
	rec = do(t, h, "DELETE", "/orders/99", "")
	if rec.Code != http.StatusNotFound || errCode(t, rec) != "order_not_found" {
		t.Fatalf("unknown cancel: %d %s", rec.Code, rec.Body)
	}
	rec = do(t, h, "GET", "/orders/1", "")
	if rec.Code != http.StatusOK || decode[engine.Order](t, rec).Status != engine.StatusCancelled {
		t.Fatalf("get order: %d %s", rec.Code, rec.Body)
	}
}

func TestErrors(t *testing.T) {
	h := newServer(t)
	for _, c := range []struct {
		name, method, path, body string
		status                   int
		code                     string
	}{
		{"bad json", "POST", "/orders", `{`, 400, "bad_request"},
		{"unknown field", "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":1,"quantity":1,"x":1}`, 400, "bad_request"},
		{"trailing data", "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":1,"quantity":1} {}`, 400, "bad_request"},
		{"float price", "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":1.5,"quantity":1}`, 400, "bad_request"},
		{"zero qty", "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":1,"quantity":0}`, 400, "invalid_quantity"},
		{"bad side", "POST", "/orders", `{"symbol":"AAA","side":"X","price":1,"quantity":1}`, 400, "invalid_side"},
		{"off tick", "POST", "/orders", `{"symbol":"BBB","side":"BUY","price":7,"quantity":1}`, 400, "price_not_on_tick"},
		{"unknown symbol", "POST", "/orders", `{"symbol":"ZZZ","side":"BUY","price":1,"quantity":1}`, 404, "unknown_symbol"},
		{"book unknown", "GET", "/books/ZZZ", "", 404, "unknown_symbol"},
		{"bad order id", "GET", "/orders/abc", "", 400, "bad_request"},
		{"bad levels", "GET", "/books/AAA?levels=-1", "", 400, "bad_request"},
		{"get unknown order", "GET", "/orders/99", "", 404, "order_not_found"},
		{"trades unknown", "GET", "/trades?symbol=ZZZ", "", 404, "unknown_symbol"},
	} {
		rec := do(t, h, c.method, c.path, c.body)
		if rec.Code != c.status || errCode(t, rec) != c.code {
			t.Errorf("%s: got %d %s, want %d %s", c.name, rec.Code, rec.Body, c.status, c.code)
		}
	}
}

func TestMiscEndpoints(t *testing.T) {
	h := newServer(t)
	if rec := do(t, h, "GET", "/healthz", ""); rec.Code != 200 {
		t.Fatalf("healthz %d", rec.Code)
	}
	rec := do(t, h, "GET", "/symbols", "")
	if s := decode[[]engine.SymbolConfig](t, rec); len(s) != 2 {
		t.Fatalf("symbols = %+v", s)
	}
	rec = do(t, h, "GET", "/", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Matching Engine") {
		t.Fatalf("index %d", rec.Code)
	}
}

func TestCancelFilledOrderIs409(t *testing.T) {
	h := newServer(t)
	do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"SELL","price":100,"quantity":1}`)
	do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":100,"quantity":1}`)
	rec := do(t, h, "DELETE", "/orders/1", "")
	if rec.Code != http.StatusConflict || errCode(t, rec) != "order_already_filled" {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestOversizedBodyRejected(t *testing.T) {
	h := newServer(t)
	big := `{"symbol":"` + strings.Repeat("A", maxBodyBytes+10) + `"}`
	if rec := do(t, h, "POST", "/orders", big); rec.Code != http.StatusBadRequest {
		t.Fatalf("got %d", rec.Code)
	}
}

// levels=0 means "up to maxPage", not unbounded.
func TestZeroMeansMax(t *testing.T) {
	h := newServer(t)
	for i := 0; i < 3; i++ {
		do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":`+strings.Repeat("1", i+1)+`,"quantity":1}`)
	}
	if d := decode[engine.Depth](t, do(t, h, "GET", "/books/AAA?levels=0", "")); len(d.Bids) != 3 {
		t.Fatalf("levels=0 should return all 3, got %d", len(d.Bids))
	}
}

func TestPageSizeIsBounded(t *testing.T) {
	h := newServer(t)
	for i := 0; i < maxPage+5; i++ {
		do(t, h, "POST", "/orders", `{"symbol":"AAA","side":"BUY","price":`+strconv.Itoa(i+1)+`,"quantity":1}`)
	}
	if d := decode[engine.Depth](t, do(t, h, "GET", "/books/AAA?levels=0", "")); len(d.Bids) != maxPage {
		t.Fatalf("levels=0 must be capped at %d, got %d", maxPage, len(d.Bids))
	}
	for _, path := range []string{"/books/AAA?levels=1001", "/trades?symbol=AAA&limit=1001"} {
		if rec := do(t, h, "GET", path, ""); rec.Code != http.StatusBadRequest || errCode(t, rec) != "bad_request" {
			t.Errorf("%s: got %d %s", path, rec.Code, rec.Body)
		}
	}
}

// CSRF guard: a cross-site form can send text/plain without a preflight.
func TestSubmitRequiresJSONContentType(t *testing.T) {
	h := newServer(t)
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data"} {
		req := httptest.NewRequest("POST", "/orders", strings.NewReader(`{"symbol":"AAA","side":"BUY","price":1,"quantity":1}`))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType || errCode(t, rec) != "unsupported_media_type" {
			t.Errorf("content-type %q: got %d %s", ct, rec.Code, rec.Body)
		}
	}
	req := httptest.NewRequest("POST", "/orders", strings.NewReader(`{"symbol":"AAA","side":"BUY","price":1,"quantity":1}`))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Errorf("json with charset must be accepted, got %d", rec.Code)
	}
}
