package engine

import (
	"fmt"
	"testing"
)

// Baseline benchmarks for the sorted-slice book (ADR-0006), M3.
// Question they answer: how does the cost of one operation grow with the
// number of price levels on a side? Run: make bench
//
// Every benchmark keeps the book at a constant size (add then remove), so the
// level count N really is N for the whole run.

var levelCounts = []int{10, 100, 1000, 10000}

const (
	basePrice  Price = 1_000_000
	priceStep  Price = 2 // gaps leave room to insert a level between two others
	symbolName       = "AAA"
)

// bidBook returns an engine with n bid levels at basePrice, basePrice+2, ...
// (one order of quantity 1 each). The best bid is the highest price.
func bidBook(b *testing.B, n int) *Engine {
	b.Helper()
	e, err := New([]SymbolConfig{{Symbol: symbolName, TickSize: 1}})
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if _, err := e.Submit(NewOrder{Symbol: symbolName, Side: Buy, Price: basePrice + Price(i)*priceStep, Quantity: 1}); err != nil {
			b.Fatal(err)
		}
	}
	return e
}

func mustSubmit(b *testing.B, e *Engine, o NewOrder) Result {
	r, err := e.Submit(o)
	if err != nil {
		b.Fatal(err)
	}
	return r
}

func mustCancel(b *testing.B, e *Engine, id OrderID) {
	if _, err := e.Cancel(id); err != nil {
		b.Fatal(err)
	}
}

// addCancelAt rests a new bid at `price` and cancels it again. When price is a
// brand-new level, this is "insert level + remove level" at that position.
func addCancelAt(b *testing.B, n int, price Price) {
	e := bidBook(b, n)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := mustSubmit(b, e, NewOrder{Symbol: symbolName, Side: Buy, Price: price, Quantity: 1})
		mustCancel(b, e, r.Order.ID)
	}
}

// New level next to the best price: the cheap end of the slice.
func BenchmarkNewLevelNearBest(b *testing.B) {
	for _, n := range levelCounts {
		b.Run(fmt.Sprintf("levels=%d", n), func(b *testing.B) {
			addCancelAt(b, n, basePrice+Price(n)*priceStep+10)
		})
	}
}

// New level in the middle of the slice.
func BenchmarkNewLevelMiddle(b *testing.B) {
	for _, n := range levelCounts {
		b.Run(fmt.Sprintf("levels=%d", n), func(b *testing.B) {
			addCancelAt(b, n, basePrice+Price(n/2)*priceStep+1)
		})
	}
}

// New level far from the best price: the expensive end (everything shifts).
func BenchmarkNewLevelFarFromBest(b *testing.B) {
	for _, n := range levelCounts {
		b.Run(fmt.Sprintf("levels=%d", n), func(b *testing.B) {
			addCancelAt(b, n, basePrice-10)
		})
	}
}

// Order joins a level that already exists: only the level lookup, no shifting.
func BenchmarkJoinExistingLevel(b *testing.B) {
	for _, n := range levelCounts {
		b.Run(fmt.Sprintf("levels=%d", n), func(b *testing.B) {
			addCancelAt(b, n, basePrice+Price(n/2)*priceStep)
		})
	}
}

// Match: a sell hits the best bid, which is refilled each time so the book
// keeps N levels. Measures "find best + trade + remove emptied level" plus the
// refill (insert at the best end).
func BenchmarkMatchBestLevel(b *testing.B) {
	for _, n := range levelCounts {
		b.Run(fmt.Sprintf("levels=%d", n), func(b *testing.B) {
			e := bidBook(b, n)
			best := basePrice + Price(n-1)*priceStep
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				mustSubmit(b, e, NewOrder{Symbol: symbolName, Side: Sell, Price: best, Quantity: 1})
				mustSubmit(b, e, NewOrder{Symbol: symbolName, Side: Buy, Price: best, Quantity: 1})
			}
		})
	}
}
