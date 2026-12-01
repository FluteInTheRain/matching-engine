// Package api exposes the engine over REST. It only translates HTTP to engine
// calls; all trading logic stays in package engine.
package api

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/FluteInTheRain/matching-engine/engine"
)

//go:embed web/index.html
var web embed.FS

const (
	maxBodyBytes = 1 << 20
	// maxPage bounds how many levels or trades one response may hold. 0 means
	// "as many as allowed" (this), not "everything"; larger values are rejected.
	maxPage = 1000
)

type server struct{ e *engine.Engine }

// Handler returns the HTTP handler for the engine.
func Handler(e *engine.Engine) http.Handler {
	s := &server{e: e}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /symbols", s.symbols)
	mux.HandleFunc("POST /orders", s.submit)
	mux.HandleFunc("GET /orders/{id}", s.getOrder)
	mux.HandleFunc("DELETE /orders/{id}", s.cancel)
	mux.HandleFunc("GET /books/{symbol}", s.book)
	mux.HandleFunc("GET /trades", s.trades)
	mux.HandleFunc("GET /ws", s.ws)
	return mux
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // client already gone if this fails; nothing useful to do
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var b errorBody
	b.Error.Code, b.Error.Message = code, msg
	writeJSON(w, status, b)
}

func statusFor(code engine.ErrorCode) int {
	switch code {
	case engine.CodeUnknownSymbol, engine.CodeOrderNotFound:
		return http.StatusNotFound
	case engine.CodeAlreadyFilled, engine.CodeAlreadyCancelled:
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

func writeEngineError(w http.ResponseWriter, err error) {
	var ee *engine.Error
	if errors.As(err, &ee) {
		writeError(w, statusFor(ee.Code), string(ee.Code), ee.Message)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
}

func (s *server) index(w http.ResponseWriter, _ *http.Request) {
	data, err := web.ReadFile("web/index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "demo page missing")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *server) symbols(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.e.Symbols())
}

func (s *server) submit(w http.ResponseWriter, r *http.Request) {
	// Requiring application/json forces a CORS preflight for cross-site pages,
	// which this server never approves, so a random web page cannot place orders
	// through the user's browser (CSRF). DELETE already triggers a preflight.
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
		return
	}
	var in engine.NewOrder
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	if _, err := dec.Token(); err != io.EOF { // reject anything after the first JSON value
		writeError(w, http.StatusBadRequest, "bad_request", "unexpected data after JSON body")
		return
	}
	res, err := s.e.Submit(in)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func parseOrderID(w http.ResponseWriter, r *http.Request) (engine.OrderID, bool) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "order id must be a positive integer")
		return 0, false
	}
	return engine.OrderID(id), true
}

func (s *server) getOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := parseOrderID(w, r)
	if !ok {
		return
	}
	o, found := s.e.Order(id)
	if !found {
		writeError(w, http.StatusNotFound, string(engine.CodeOrderNotFound), "order not found")
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *server) cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseOrderID(w, r)
	if !ok {
		return
	}
	res, err := s.e.Cancel(id)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// intParam reads an optional page-size query parameter in 0..maxPage (0 = maxPage).
func intParam(w http.ResponseWriter, r *http.Request, name string, def int) (int, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > maxPage {
		writeError(w, http.StatusBadRequest, "bad_request", name+" must be an integer from 0 to "+strconv.Itoa(maxPage))
		return 0, false
	}
	if n == 0 {
		n = maxPage
	}
	return n, true
}

func (s *server) book(w http.ResponseWriter, r *http.Request) {
	levels, ok := intParam(w, r, "levels", 10)
	if !ok {
		return
	}
	d, err := s.e.Depth(r.PathValue("symbol"), levels)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *server) trades(w http.ResponseWriter, r *http.Request) {
	limit, ok := intParam(w, r, "limit", 50)
	if !ok {
		return
	}
	t, err := s.e.Trades(r.URL.Query().Get("symbol"), limit)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}
