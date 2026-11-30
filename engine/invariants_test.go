package engine

import (
	"fmt"
	"math/rand"
	"reflect"
	"sync"
	"testing"
)

// checkInvariants verifies the invariants of specs/01-matching-engine-analysis.md
// (I1, I2, I3, I6, I8 and the consistency of the resting index). It reads
// internals, so it lives in a test file.
func (e *Engine) checkInvariants() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	for _, b := range e.books {
		restingSeen := 0
		for _, s := range []*side{&b.bids, &b.asks} {
			for i, l := range s.levels {
				if i > 0 && s.rank(s.levels[i-1].price) >= s.rank(l.price) {
					return fmt.Errorf("%s: levels not strictly sorted at %d", b.symbol, i)
				}
				if l.orders.Len() == 0 { // I8
					return fmt.Errorf("%s: empty level %d kept", b.symbol, l.price)
				}
				var sum Quantity
				var prevSeq uint64
				for el := l.orders.Front(); el != nil; el = el.Next() {
					o := el.Value.(*Order)
					if o.Remaining() <= 0 || !o.Status.IsOpen() { // I3
						return fmt.Errorf("order %d resting with remaining %d status %s", o.ID, o.Remaining(), o.Status)
					}
					if o.Price != l.price || (o.Side == Buy) != s.bid {
						return fmt.Errorf("order %d in wrong level or side", o.ID)
					}
					if o.Sequence <= prevSeq { // I6
						return fmt.Errorf("level %d: sequence not increasing at order %d", l.price, o.ID)
					}
					prevSeq = o.Sequence
					r, ok := b.resting[o.ID]
					if !ok || r.lvl != l || r.elem != el {
						return fmt.Errorf("order %d: resting index inconsistent", o.ID)
					}
					sum += o.Remaining()
					restingSeen++
				}
				if sum != l.total { // I8
					return fmt.Errorf("level %d: total %d != sum %d", l.price, l.total, sum)
				}
			}
		}
		if restingSeen != len(b.resting) {
			return fmt.Errorf("%s: resting index has %d, book has %d", b.symbol, len(b.resting), restingSeen)
		}
		if bb, ba := b.bids.best(), b.asks.best(); bb != nil && ba != nil && bb.price >= ba.price { // I1
			return fmt.Errorf("%s: crossed book bid %d >= ask %d", b.symbol, bb.price, ba.price)
		}
	}

	for _, o := range e.orders { // I2
		if o.Filled < 0 || o.Filled > o.Quantity {
			return fmt.Errorf("order %d filled %d of %d", o.ID, o.Filled, o.Quantity)
		}
		_, resting := e.books[o.Symbol].resting[o.ID]
		if resting != o.Status.IsOpen() {
			return fmt.Errorf("order %d status %s but resting=%v", o.ID, o.Status, resting)
		}
		if (o.Status == StatusFilled) != (o.Filled == o.Quantity) {
			return fmt.Errorf("order %d status %s with filled %d of %d", o.ID, o.Status, o.Filled, o.Quantity)
		}
	}
	return nil
}

// checkTradeInvariants verifies I4, I5, I7 and I9 from the recorded trades.
func checkTradeInvariants(e *Engine, symbol string) error {
	trades, _ := e.Trades(symbol, 0)
	perOrder := map[OrderID]Quantity{}
	var lastID TradeID
	var lastSeq uint64
	for _, t := range trades {
		if t.ID <= lastID || t.Seq <= lastSeq { // I9
			return fmt.Errorf("trade %d: id/seq not increasing", t.ID)
		}
		lastID, lastSeq = t.ID, t.Seq
		buy, _ := e.Order(t.BuyOrderID)
		sell, _ := e.Order(t.SellOrderID)
		if buy.Side != Buy || sell.Side != Sell {
			return fmt.Errorf("trade %d: wrong sides", t.ID)
		}
		if t.Price > buy.Price || t.Price < sell.Price { // I7
			return fmt.Errorf("trade %d at %d outside [%d,%d]", t.ID, t.Price, sell.Price, buy.Price)
		}
		maker := sell
		if t.TakerSide == Sell {
			maker = buy
		}
		if t.Price != maker.Price { // I7: maker's price
			return fmt.Errorf("trade %d price %d != maker price %d", t.ID, t.Price, maker.Price)
		}
		perOrder[t.BuyOrderID] += t.Quantity
		perOrder[t.SellOrderID] += t.Quantity
	}
	var buyFilled, sellFilled Quantity
	seenSeq := map[uint64]OrderID{}
	for _, o := range e.snapshotOrders(symbol) {
		if o.Filled != perOrder[o.ID] { // I5, including orders with no trades
			return fmt.Errorf("order %d filled %d but trades sum to %d", o.ID, o.Filled, perOrder[o.ID])
		}
		if prev, dup := seenSeq[o.Sequence]; dup { // I9
			return fmt.Errorf("orders %d and %d share sequence %d", prev, o.ID, o.Sequence)
		}
		seenSeq[o.Sequence] = o.ID
		if o.Side == Buy {
			buyFilled += o.Filled
		} else {
			sellFilled += o.Filled
		}
	}
	if buyFilled != sellFilled { // I4
		return fmt.Errorf("buy filled %d != sell filled %d", buyFilled, sellFilled)
	}
	return nil
}

func (e *Engine) snapshotOrders(symbol string) []Order {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []Order
	for _, o := range e.orders {
		if o.Symbol == symbol {
			out = append(out, *o)
		}
	}
	return out
}

// runRandom drives an engine with a seeded random mix of orders and cancels,
// checking invariants after every step, and returns every event produced.
func runRandom(t *testing.T, seed int64, steps int) []Event {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	e, err := New([]SymbolConfig{{Symbol: "AAA", TickSize: 1}})
	if err != nil {
		t.Fatal(err)
	}
	var events []Event
	var ids []OrderID
	for i := 0; i < steps; i++ {
		if len(ids) > 0 && rng.Intn(100) < 30 {
			id := ids[rng.Intn(len(ids))]
			r, err := e.Cancel(id)
			if err != nil {
				if code, ok := CodeOf(err); !ok || (code != CodeAlreadyFilled && code != CodeAlreadyCancelled) {
					t.Fatalf("seed %d step %d: unexpected cancel error %v", seed, i, err)
				}
			} else {
				events = append(events, r.Events...)
			}
		} else {
			side := Buy
			if rng.Intn(2) == 0 {
				side = Sell
			}
			r, err := e.Submit(NewOrder{
				Symbol: "AAA", Side: side,
				Price:    Price(95 + rng.Intn(11)),
				Quantity: Quantity(1 + rng.Intn(10)),
			})
			if err != nil {
				t.Fatalf("seed %d step %d: %v", seed, i, err)
			}
			ids = append(ids, r.Order.ID)
			events = append(events, r.Events...)
		}
		if err := e.checkInvariants(); err != nil {
			t.Fatalf("seed %d step %d: %v", seed, i, err)
		}
	}
	if err := checkTradeInvariants(e, "AAA"); err != nil {
		t.Fatalf("seed %d: %v", seed, err)
	}
	for i := 1; i < len(events); i++ { // events strictly ordered
		if events[i].Seq <= events[i-1].Seq {
			t.Fatalf("seed %d: event seq not increasing at %d", seed, i)
		}
	}
	return events
}

func TestRandomOperationsKeepInvariants(t *testing.T) {
	for seed := int64(1); seed <= 50; seed++ {
		runRandom(t, seed, 400)
	}
}

// I10: same input, same output.
func TestDeterministic(t *testing.T) {
	for seed := int64(1); seed <= 10; seed++ {
		a := runRandom(t, seed, 300)
		b := runRandom(t, seed, 300)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %d: runs differ", seed)
		}
	}
}

// Many goroutines hammering one engine: with -race this catches data races,
// and the invariants must still hold afterwards (ADR-0007).
func TestConcurrentUse(t *testing.T) {
	e, err := New([]SymbolConfig{{Symbol: "AAA", TickSize: 1}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(g)))
			for i := 0; i < 300; i++ {
				side := Buy
				if rng.Intn(2) == 0 {
					side = Sell
				}
				r, err := e.Submit(NewOrder{Symbol: "AAA", Side: side, Price: Price(98 + rng.Intn(5)), Quantity: Quantity(1 + rng.Intn(5))})
				if err != nil {
					t.Error(err)
					return
				}
				if rng.Intn(3) == 0 {
					_, _ = e.Cancel(r.Order.ID) // may legitimately fail if already filled
				}
				d, _ := e.Depth("AAA", 5)
				if d.BestBid != nil && d.BestAsk != nil && d.BestBid.Price >= d.BestAsk.Price {
					t.Errorf("inconsistent snapshot, crossed book: %+v", d)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	if err := e.checkInvariants(); err != nil {
		t.Fatal(err)
	}
	if err := checkTradeInvariants(e, "AAA"); err != nil {
		t.Fatal(err)
	}
}
