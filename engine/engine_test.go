package engine

import (
	"reflect"
	"testing"
)

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := New([]SymbolConfig{{Symbol: "AAA", TickSize: 1}, {Symbol: "BBB", TickSize: 5}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func submit(t *testing.T, e *Engine, side Side, price Price, qty Quantity) Result {
	t.Helper()
	r, err := e.Submit(NewOrder{Symbol: "AAA", Side: side, Price: price, Quantity: qty})
	if err != nil {
		t.Fatalf("submit %s %d x %d: %v", side, price, qty, err)
	}
	mustHold(t, e)
	return r
}

func cancel(t *testing.T, e *Engine, id OrderID) Result {
	t.Helper()
	r, err := e.Cancel(id)
	if err != nil {
		t.Fatalf("cancel %d: %v", id, err)
	}
	mustHold(t, e)
	return r
}

func mustHold(t *testing.T, e *Engine) {
	t.Helper()
	if err := e.checkInvariants(); err != nil {
		t.Fatalf("invariant violated: %v", err)
	}
}

type fill struct {
	price Price
	qty   Quantity
}

func tradesOf(r Result) []fill {
	var out []fill
	for _, ev := range r.Events {
		if ev.Type == EventTrade {
			out = append(out, fill{ev.Trade.Price, ev.Trade.Quantity})
		}
	}
	return out
}

func eqFills(a, b []fill) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func order(t *testing.T, e *Engine, id OrderID) Order {
	t.Helper()
	o, ok := e.Order(id)
	if !ok {
		t.Fatalf("order %d missing", id)
	}
	return o
}

func depth(t *testing.T, e *Engine) Depth {
	t.Helper()
	d, err := e.Depth("AAA", 0)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Example 1 of specs/01-matching-engine-analysis.md: sweep several levels and
// get a better price than the limit.
func TestSweepMultipleLevels(t *testing.T) {
	e := newTestEngine(t)
	a1 := submit(t, e, Sell, 100, 5).Order
	a2 := submit(t, e, Sell, 100, 3).Order
	a3 := submit(t, e, Sell, 101, 4).Order

	r := submit(t, e, Buy, 101, 10)

	want := []fill{{100, 5}, {100, 3}, {101, 2}}
	if got := tradesOf(r); !eqFills(got, want) {
		t.Fatalf("trades = %v, want %v", got, want)
	}
	if r.Order.Status != StatusFilled || r.Order.Filled != 10 {
		t.Fatalf("taker = %+v", r.Order)
	}
	if order(t, e, a1.ID).Status != StatusFilled || order(t, e, a2.ID).Status != StatusFilled {
		t.Fatal("A1 and A2 should be FILLED")
	}
	if o := order(t, e, a3.ID); o.Status != StatusPartiallyFilled || o.Remaining() != 2 {
		t.Fatalf("A3 = %+v", o)
	}
	d := depth(t, e)
	if len(d.Asks) != 1 || d.Asks[0].Price != 101 || d.Asks[0].Quantity != 2 || len(d.Bids) != 0 {
		t.Fatalf("depth = %+v", d)
	}
}

// Example 2: partial fill, remainder rests at the limit price.
func TestPartialFillRemainderRests(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 4)
	submit(t, e, Sell, 101, 5)

	r := submit(t, e, Buy, 100, 10)

	if got := tradesOf(r); !eqFills(got, []fill{{100, 4}}) {
		t.Fatalf("trades = %v", got)
	}
	if r.Order.Status != StatusPartiallyFilled || r.Order.Remaining() != 6 {
		t.Fatalf("taker = %+v", r.Order)
	}
	d := depth(t, e)
	if d.BestBid == nil || d.BestBid.Price != 100 || d.BestBid.Quantity != 6 {
		t.Fatalf("best bid = %+v", d.BestBid)
	}
	if d.BestAsk == nil || d.BestAsk.Price != 101 || d.BestAsk.Quantity != 5 {
		t.Fatalf("best ask = %+v", d.BestAsk)
	}
}

// Example 3: same price, earlier order trades first; a partly filled order keeps its place.
func TestTimePriorityAtSamePrice(t *testing.T) {
	e := newTestEngine(t)
	a1 := submit(t, e, Sell, 100, 5).Order
	a2 := submit(t, e, Sell, 100, 3).Order

	r := submit(t, e, Buy, 100, 6)

	if r.Events[1].Trade.SellOrderID != a1.ID || r.Events[2].Trade.SellOrderID != a2.ID {
		t.Fatalf("A1 must trade before A2: %+v", r.Events)
	}
	if o := order(t, e, a2.ID); o.Status != StatusPartiallyFilled || o.Remaining() != 2 {
		t.Fatalf("A2 = %+v", o)
	}

	// A new sell at the same price must queue behind A2.
	a3 := submit(t, e, Sell, 100, 1).Order
	r2 := submit(t, e, Buy, 100, 2)
	if r2.Events[1].Trade.SellOrderID != a2.ID {
		t.Fatalf("A2 keeps front of queue, got %+v", r2.Events[1].Trade)
	}
	if order(t, e, a3.ID).Filled != 0 {
		t.Fatal("A3 should not have traded yet")
	}
}

// Example 4: cancel after a partial fill keeps the executed trade.
func TestCancelAfterPartialFill(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 5)
	a2 := submit(t, e, Sell, 100, 3).Order
	submit(t, e, Buy, 100, 6)

	r := cancel(t, e, a2.ID)

	if r.Order.Status != StatusCancelled || r.Order.Filled != 1 {
		t.Fatalf("order = %+v", r.Order)
	}
	if r.Events[0].Type != EventCancelled || r.Events[0].CancelledQuantity != 2 {
		t.Fatalf("event = %+v", r.Events[0])
	}
	if d := depth(t, e); len(d.Asks) != 0 || d.BestAsk != nil {
		t.Fatalf("ask side should be empty: %+v", d)
	}
	trades, _ := e.Trades("AAA", 0)
	if len(trades) != 2 {
		t.Fatalf("trades kept = %d, want 2", len(trades))
	}
}

// Example 5: sell side, trade at the resting bid's price.
func TestSellTradesAtRestingBidPrice(t *testing.T) {
	e := newTestEngine(t)
	b1 := submit(t, e, Buy, 100, 5).Order

	r := submit(t, e, Sell, 99, 2)

	if got := tradesOf(r); !eqFills(got, []fill{{100, 2}}) {
		t.Fatalf("trades = %v", got)
	}
	if r.Events[1].Trade.TakerSide != Sell {
		t.Fatal("taker side should be SELL")
	}
	if o := order(t, e, b1.ID); o.Remaining() != 3 {
		t.Fatalf("B1 = %+v", o)
	}
}

func TestPriceEqualToOppositeMatches(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 1)
	if r := submit(t, e, Buy, 100, 1); r.Order.Status != StatusFilled {
		t.Fatalf("equal price must match: %+v", r.Order)
	}
}

func TestNoMatchRestsBothSides(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 101, 3)
	r := submit(t, e, Buy, 100, 3)
	if len(tradesOf(r)) != 0 || r.Order.Status != StatusNew {
		t.Fatalf("no match expected: %+v", r)
	}
	d := depth(t, e)
	if d.BestBid.Price != 100 || d.BestAsk.Price != 101 {
		t.Fatalf("depth = %+v", d)
	}
}

func TestEmptyBookHasNoBestQuote(t *testing.T) {
	e := newTestEngine(t)
	d := depth(t, e)
	if d.BestBid != nil || d.BestAsk != nil || len(d.Bids) != 0 || len(d.Asks) != 0 {
		t.Fatalf("empty book depth = %+v", d)
	}
}

func TestDepthAggregatesAndLimitsLevels(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Buy, 100, 2)
	submit(t, e, Buy, 100, 3)
	submit(t, e, Buy, 99, 1)
	submit(t, e, Buy, 98, 1)

	d, err := e.Depth("AAA", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Bids) != 2 || d.Bids[0] != (Level{100, 5, 2}) || d.Bids[1] != (Level{99, 1, 1}) {
		t.Fatalf("bids = %+v", d.Bids)
	}
	if d2, _ := e.Depth("AAA", 50); len(d2.Bids) != 3 {
		t.Fatalf("asking for more levels than exist should return all: %+v", d2.Bids)
	}
}

func TestEmptiedLevelDisappearsAndQueueResets(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 1)
	submit(t, e, Buy, 100, 1) // empties the 100 level
	if d := depth(t, e); len(d.Asks) != 0 {
		t.Fatalf("level should be gone: %+v", d.Asks)
	}
	submit(t, e, Sell, 100, 2)
	if d := depth(t, e); len(d.Asks) != 1 || d.Asks[0].Quantity != 2 || d.Asks[0].Orders != 1 {
		t.Fatalf("fresh level expected: %+v", d.Asks)
	}
}

func TestIDsAndSequenceNeverReused(t *testing.T) {
	e := newTestEngine(t)
	a := submit(t, e, Sell, 100, 1).Order
	cancel(t, e, a.ID)
	b := submit(t, e, Sell, 100, 1).Order
	if b.ID <= a.ID || b.Sequence <= a.Sequence {
		t.Fatalf("ids/sequence must keep increasing: %+v then %+v", a, b)
	}
}

func TestRejectedOrderGetsNoIDAndChangesNothing(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 1)
	before := depth(t, e)
	tradesBefore, _ := e.Trades("AAA", 0)
	seqBefore := e.seq

	cases := []struct {
		name string
		in   NewOrder
		code ErrorCode
	}{
		{"zero qty", NewOrder{"AAA", Buy, 100, 0}, CodeInvalidQuantity},
		{"negative qty", NewOrder{"AAA", Buy, 100, -1}, CodeInvalidQuantity},
		{"huge qty", NewOrder{"AAA", Buy, 100, MaxQuantity + 1}, CodeInvalidQuantity},
		{"zero price", NewOrder{"AAA", Buy, 0, 1}, CodeInvalidPrice},
		{"negative price", NewOrder{"AAA", Buy, -5, 1}, CodeInvalidPrice},
		{"huge price", NewOrder{"AAA", Buy, MaxPrice + 1, 1}, CodeInvalidPrice},
		{"bad side", NewOrder{"AAA", "HOLD", 100, 1}, CodeInvalidSide},
		{"empty side", NewOrder{"AAA", "", 100, 1}, CodeInvalidSide},
		{"unknown symbol", NewOrder{"ZZZ", Buy, 100, 1}, CodeUnknownSymbol},
		{"empty symbol", NewOrder{"", Buy, 100, 1}, CodeUnknownSymbol},
		{"off tick", NewOrder{"BBB", Buy, 102, 1}, CodePriceNotOnTick},
	}
	for _, c := range cases {
		_, err := e.Submit(c.in)
		if code, _ := CodeOf(err); code != c.code {
			t.Errorf("%s: code = %q (err %v), want %q", c.name, code, err, c.code)
		}
	}
	if _, ok := e.Order(2); ok {
		t.Fatal("rejected orders must not create a record")
	}
	if tradesAfter, _ := e.Trades("AAA", 0); !reflect.DeepEqual(tradesAfter, tradesBefore) || e.seq != seqBefore {
		t.Fatal("rejected orders must not add trades or consume sequence numbers")
	}
	if got := depth(t, e); !reflect.DeepEqual(got, before) {
		t.Fatalf("book changed by rejected orders: %+v -> %+v", before, got)
	}
	next := submit(t, e, Buy, 99, 1).Order
	if next.ID != 2 {
		t.Fatalf("rejected orders must not consume IDs, next id = %d", next.ID)
	}
	if _, err := e.Submit(NewOrder{"BBB", Buy, 105, 1}); err != nil {
		t.Fatalf("on-tick price should be accepted: %v", err)
	}
}

func TestCancelErrors(t *testing.T) {
	e := newTestEngine(t)
	a := submit(t, e, Sell, 100, 1).Order
	submit(t, e, Buy, 100, 1) // fills a
	b := submit(t, e, Sell, 101, 1).Order
	cancel(t, e, b.ID)

	for _, c := range []struct {
		name string
		id   OrderID
		code ErrorCode
	}{
		{"filled", a.ID, CodeAlreadyFilled},
		{"cancelled twice", b.ID, CodeAlreadyCancelled},
		{"unknown", 999, CodeOrderNotFound},
	} {
		_, err := e.Cancel(c.id)
		if code, _ := CodeOf(err); code != c.code {
			t.Errorf("%s: code = %q, want %q", c.name, code, c.code)
		}
	}
	if order(t, e, b.ID).Status != StatusCancelled {
		t.Fatal("status must not change on failed cancel")
	}
	mustHold(t, e)
}

func TestCancelFrontOfQueueKeepsOrderOfOthers(t *testing.T) {
	e := newTestEngine(t)
	a1 := submit(t, e, Sell, 100, 1).Order
	a2 := submit(t, e, Sell, 100, 1).Order
	a3 := submit(t, e, Sell, 100, 1).Order
	cancel(t, e, a1.ID)
	r := submit(t, e, Buy, 100, 2)
	if r.Events[1].Trade.SellOrderID != a2.ID || r.Events[2].Trade.SellOrderID != a3.ID {
		t.Fatalf("queue order broken: %+v", r.Events)
	}
}

func TestNewValidatesConfig(t *testing.T) {
	for name, cfg := range map[string][]SymbolConfig{
		"none":      nil,
		"empty":     {{Symbol: "", TickSize: 1}},
		"tick":      {{Symbol: "A", TickSize: 0}},
		"duplicate": {{Symbol: "A", TickSize: 1}, {Symbol: "A", TickSize: 1}},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

// Event fields not listed for a type must stay zero (documented on Event).
func TestEventFieldsPerType(t *testing.T) {
	e := newTestEngine(t)
	a := submit(t, e, Sell, 100, 2).Order
	r := submit(t, e, Buy, 100, 1)
	c := cancel(t, e, a.ID)

	acc, tr := r.Events[0], r.Events[1]
	if acc.Type != EventAccepted || acc.Trade != nil || acc.TakerStatus != "" || acc.MakerStatus != "" || acc.CancelledQuantity != 0 || acc.OrderID == 0 ||
		acc.Side != Buy || acc.Price != 100 || acc.Quantity != 1 {
		t.Fatalf("accepted event = %+v", acc)
	}
	if tr.Type != EventTrade || tr.Trade == nil || tr.OrderID != 0 || tr.CancelledQuantity != 0 || tr.TakerStatus != StatusFilled || tr.MakerStatus != StatusPartiallyFilled {
		t.Fatalf("trade event = %+v", tr)
	}
	can := c.Events[0]
	if can.Type != EventCancelled || can.Trade != nil || can.TakerStatus != "" || can.MakerStatus != "" || can.OrderID != a.ID || can.CancelledQuantity != 1 ||
		can.Side != Sell || can.Price != 100 || can.Quantity != 0 {
		t.Fatalf("cancel event = %+v", can)
	}
}

func TestLimitsAreInclusive(t *testing.T) {
	e := newTestEngine(t)
	r, err := e.Submit(NewOrder{Symbol: "AAA", Side: Buy, Price: MaxPrice, Quantity: MaxQuantity})
	if err != nil {
		t.Fatalf("exactly MaxPrice x MaxQuantity must be accepted: %v", err)
	}
	if r.Order.Price*Price(r.Order.Quantity) <= 0 {
		t.Fatal("price*quantity overflowed int64")
	}
	mustHold(t, e)
}

// Taker bigger than the whole opposite side: everything matches, the rest rests.
func TestTakerLargerThanWholeOppositeSide(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 2)
	submit(t, e, Sell, 101, 3)

	r := submit(t, e, Buy, 105, 20)

	if got := tradesOf(r); !eqFills(got, []fill{{100, 2}, {101, 3}}) {
		t.Fatalf("trades = %v", got)
	}
	if r.Order.Status != StatusPartiallyFilled || r.Order.Remaining() != 15 {
		t.Fatalf("taker = %+v", r.Order)
	}
	d := depth(t, e)
	if len(d.Asks) != 0 || d.BestBid == nil || d.BestBid.Price != 105 || d.BestBid.Quantity != 15 {
		t.Fatalf("depth = %+v", d)
	}
}

func TestSymbolsAreIndependent(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 5) // AAA
	r, err := e.Submit(NewOrder{Symbol: "BBB", Side: Buy, Price: 100, Quantity: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(tradesOf(r)) != 0 || r.Order.Status != StatusNew {
		t.Fatalf("BBB buy must not match AAA sell: %+v", r)
	}
	if d := depth(t, e); d.BestAsk == nil || d.BestAsk.Quantity != 5 || d.BestBid != nil {
		t.Fatalf("AAA book touched by BBB: %+v", d)
	}
	if tr, _ := e.Trades("BBB", 0); len(tr) != 0 {
		t.Fatal("no trades expected on BBB")
	}
}
