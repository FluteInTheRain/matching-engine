// Command exchange runs the matching engine with a REST API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/FluteInTheRain/matching-engine/engine"
	"github.com/FluteInTheRain/matching-engine/internal/api"
)

// parseSymbols parses "AAA:1,BBB:5" (symbol:tickSize).
func parseSymbols(s string) ([]engine.SymbolConfig, error) {
	var out []engine.SymbolConfig
	for _, part := range strings.Split(s, ",") {
		sym, tick, ok := strings.Cut(strings.TrimSpace(part), ":")
		if !ok {
			return nil, fmt.Errorf("bad symbol %q, want SYMBOL:TICK", part)
		}
		n, err := strconv.ParseInt(tick, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("bad tick size in %q: %w", part, err)
		}
		out = append(out, engine.SymbolConfig{Symbol: sym, TickSize: engine.Price(n)})
	}
	return out, nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	symbols := flag.String("symbols", "AAA:1,BBB:5", "symbols as SYMBOL:TICK, comma separated")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg, err := parseSymbols(*symbols)
	if err != nil {
		log.Error("invalid -symbols", "err", err)
		os.Exit(2)
	}
	eng, err := engine.New(cfg)
	if err != nil {
		log.Error("cannot create engine", "err", err)
		os.Exit(2)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           api.Handler(eng),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Info("listening", "addr", *addr, "symbols", *symbols)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server failed", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "err", err)
		os.Exit(1)
	}
	log.Info("stopped")
}
