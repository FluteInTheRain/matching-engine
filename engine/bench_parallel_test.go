package engine

import (
	"fmt"
	"sync/atomic"
	"testing"
)

// M4: how does the single engine-wide mutex (ADR-0007) behave when several
// goroutines use the engine at once? Run with several CPU counts:
//
//	go test -run '^$' -bench Parallel -cpu 1,2,4,8 ./engine
//
// If the mutex is the limit, ns/op stays flat or rises as CPUs grow (no speed-up).
// Each op is "rest a bid, then cancel it", so books stay small and stable.

const parallelSymbols = 8

func multiSymbolEngine(b *testing.B) (*Engine, []string) {
	b.Helper()
	cfg := make([]SymbolConfig, parallelSymbols)
	names := make([]string, parallelSymbols)
	for i := range cfg {
		names[i] = fmt.Sprintf("S%d", i)
		cfg[i] = SymbolConfig{Symbol: names[i], TickSize: 1}
	}
	e, err := New(cfg)
	if err != nil {
		b.Fatal(err)
	}
	return e, names
}

func restAndCancel(b *testing.B, e *Engine, symbol string, price Price) {
	r, err := e.Submit(NewOrder{Symbol: symbol, Side: Buy, Price: price, Quantity: 1})
	if err != nil {
		b.Error(err)
		return
	}
	if _, err := e.Cancel(r.Order.ID); err != nil {
		b.Error(err)
	}
}

// All goroutines hammer ONE symbol: the best case for no parallelism at all.
func BenchmarkParallelOneSymbol(b *testing.B) {
	e, names := multiSymbolEngine(b)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			restAndCancel(b, e, names[0], 1000)
		}
	})
}

// Each goroutine uses ITS OWN symbol. With a per-symbol lock this would scale;
// with one engine-wide mutex it cannot.
func BenchmarkParallelOwnSymbol(b *testing.B) {
	e, names := multiSymbolEngine(b)
	var next atomic.Int64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		sym := names[int(next.Add(1)-1)%parallelSymbols]
		for pb.Next() {
			restAndCancel(b, e, sym, 1000)
		}
	})
}

// Mostly reads (like the demo page polling Depth) with some writes, one symbol.
func BenchmarkParallelReadMostly(b *testing.B) {
	e, names := multiSymbolEngine(b)
	for i := 0; i < 50; i++ {
		if _, err := e.Submit(NewOrder{Symbol: names[0], Side: Buy, Price: 1000 + Price(i), Quantity: 1}); err != nil {
			b.Fatal(err)
		}
	}
	var n atomic.Int64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if n.Add(1)%10 == 0 {
				restAndCancel(b, e, names[0], 900)
			} else if _, err := e.Depth(names[0], 10); err != nil {
				b.Error(err)
			}
		}
	})
}

// Reads only, one symbol: the best case for a read lock.
func BenchmarkParallelReadOnly(b *testing.B) {
	e, names := multiSymbolEngine(b)
	for i := 0; i < 50; i++ {
		if _, err := e.Submit(NewOrder{Symbol: names[0], Side: Buy, Price: 1000 + Price(i), Quantity: 1}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := e.Depth(names[0], 10); err != nil {
				b.Error(err)
			}
		}
	})
}
