package engine

import "testing"

// M2 edge cases. Each test names the business rule it protects.
// The submit/cancel helpers also check the book invariants after every call.

// 1. Cancelling an order in the MIDDLE of a queue must not disturb the others.
func TestCancelMiddleOfQueueKeepsOrderOfOthers(t *testing.T) {
	e := newTestEngine(t)
	a := submit(t, e, Sell, 100, 3).Order
	b := submit(t, e, Sell, 100, 5).Order
	c := submit(t, e, Sell, 100, 2).Order
	cancel(t, e, b.ID)

	r := submit(t, e, Buy, 100, 4)
	if got, want := tradesOf(r), []fill{{100, 3}, {100, 1}}; !eqFills(got, want) {
		t.Fatalf("trades = %v, want %v", got, want)
	}
	if r.Events[1].Trade.SellOrderID != a.ID || r.Events[2].Trade.SellOrderID != c.ID {
		t.Fatalf("must fill A then C, never the cancelled B: %+v", r.Events)
	}
	if o := order(t, e, c.ID); o.Status != StatusPartiallyFilled || o.Remaining() != 1 {
		t.Fatalf("C = %+v", o)
	}
}

// 2a. A new ask level inserted BETWEEN existing levels is matched in price order.
func TestNewAskLevelBetweenExistingLevels(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 1)
	submit(t, e, Sell, 103, 1)
	submit(t, e, Sell, 101, 1) // arrives last, sits in the middle

	d := depth(t, e)
	if len(d.Asks) != 3 || d.Asks[0].Price != 100 || d.Asks[1].Price != 101 || d.Asks[2].Price != 103 {
		t.Fatalf("asks must be 100,101,103: %+v", d.Asks)
	}
	r := submit(t, e, Buy, 102, 3)
	if got, want := tradesOf(r), []fill{{100, 1}, {101, 1}}; !eqFills(got, want) {
		t.Fatalf("trades = %v, want %v", got, want)
	}
	// 103 is above the limit 102: untouched. The unfilled 1 rests as a bid.
	d = depth(t, e)
	if d.BestBid == nil || d.BestBid.Price != 102 || d.BestBid.Quantity != 1 ||
		d.BestAsk == nil || d.BestAsk.Price != 103 {
		t.Fatalf("depth = %+v", d)
	}
}

// 2b. Same for bids: 99, 97, then 98 in the middle.
func TestNewBidLevelBetweenExistingLevels(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Buy, 99, 1)
	submit(t, e, Buy, 97, 1)
	submit(t, e, Buy, 98, 1)

	d := depth(t, e)
	if len(d.Bids) != 3 || d.Bids[0].Price != 99 || d.Bids[1].Price != 98 || d.Bids[2].Price != 97 {
		t.Fatalf("bids must be 99,98,97: %+v", d.Bids)
	}
	r := submit(t, e, Sell, 97, 3)
	if got, want := tradesOf(r), []fill{{99, 1}, {98, 1}, {97, 1}}; !eqFills(got, want) {
		t.Fatalf("trades = %v, want %v", got, want)
	}
}

// 3. A sell sweeps several bid levels, best (highest) first, at each BID's price.
func TestSellSweepsMultipleBidLevels(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Buy, 100, 2)
	submit(t, e, Buy, 99, 2)
	submit(t, e, Buy, 98, 2)

	r := submit(t, e, Sell, 99, 3)
	if got, want := tradesOf(r), []fill{{100, 2}, {99, 1}}; !eqFills(got, want) {
		t.Fatalf("trades = %v, want %v", got, want)
	}
	if r.Order.Status != StatusFilled {
		t.Fatalf("taker = %+v", r.Order)
	}
	d := depth(t, e)
	if len(d.Bids) != 2 || d.Bids[0].Price != 99 || d.Bids[0].Quantity != 1 || d.Bids[1].Price != 98 {
		t.Fatalf("bids = %+v", d.Bids)
	}
	if len(d.Asks) != 0 {
		t.Fatalf("a filled taker must not rest: %+v", d.Asks)
	}
}

// 4. Taker quantity exactly equal to the whole level: level vanishes, taker does not rest.
func TestTakerEqualsWholeLevel(t *testing.T) {
	e := newTestEngine(t)
	m1 := submit(t, e, Sell, 100, 2).Order
	m2 := submit(t, e, Sell, 100, 3).Order

	r := submit(t, e, Buy, 100, 5)
	if got, want := tradesOf(r), []fill{{100, 2}, {100, 3}}; !eqFills(got, want) {
		t.Fatalf("trades = %v, want %v", got, want)
	}
	if r.Order.Status != StatusFilled {
		t.Fatalf("taker = %+v", r.Order)
	}
	if order(t, e, m1.ID).Status != StatusFilled || order(t, e, m2.ID).Status != StatusFilled {
		t.Fatal("both makers must be FILLED")
	}
	d := depth(t, e)
	if len(d.Asks) != 0 || len(d.Bids) != 0 || d.BestAsk != nil || d.BestBid != nil {
		t.Fatalf("book must be empty: %+v", d)
	}
}

// 5. After a cancel, the level's order count and total quantity shrink accordingly.
func TestDepthAfterCancel(t *testing.T) {
	e := newTestEngine(t)
	a := submit(t, e, Buy, 100, 3).Order
	submit(t, e, Buy, 100, 4)
	if l := depth(t, e).Bids[0]; l.Orders != 2 || l.Quantity != 7 {
		t.Fatalf("before cancel: %+v", l)
	}
	cancel(t, e, a.ID)
	d := depth(t, e)
	if len(d.Bids) != 1 || d.Bids[0].Orders != 1 || d.Bids[0].Quantity != 4 {
		t.Fatalf("after cancel: %+v", d.Bids)
	}
	if d.BestBid == nil || d.BestBid.Quantity != 4 {
		t.Fatalf("best bid = %+v", d.BestBid)
	}
}

// 6. Trades(limit) returns the NEWEST `limit` trades, oldest first.
func TestTradesLimitReturnsNewest(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 1)
	submit(t, e, Sell, 101, 1)
	submit(t, e, Sell, 102, 1)
	submit(t, e, Buy, 102, 3) // three trades at 100, 101, 102

	all, _ := e.Trades("AAA", 0)
	if len(all) != 3 {
		t.Fatalf("limit 0 = all, got %d", len(all))
	}
	got, err := e.Trades("AAA", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Price != 101 || got[1].Price != 102 {
		t.Fatalf("limit 2 must be the last two trades (101, 102): %+v", got)
	}
	if got[0].ID >= got[1].ID {
		t.Fatalf("must be oldest first: %+v", got)
	}
	if got, _ := e.Trades("AAA", 10); len(got) != 3 {
		t.Fatalf("limit above count returns all, got %d", len(got))
	}
}

// 7. Event Seq values are strictly consecutive, within one call and across calls.
func TestEventSeqIsConsecutive(t *testing.T) {
	e := newTestEngine(t)
	var last uint64
	check := func(name string, r Result) {
		t.Helper()
		for _, ev := range r.Events {
			if uint64(ev.Seq) != last+1 {
				t.Fatalf("%s: seq %d after %d, want %d (events %+v)", name, ev.Seq, last, last+1, r.Events)
			}
			last = uint64(ev.Seq)
		}
	}
	check("sell1", submit(t, e, Sell, 100, 1))
	check("sell2", submit(t, e, Sell, 101, 1))
	check("sweep", submit(t, e, Buy, 101, 3)) // accepted + 2 trades
	check("cancel", cancel(t, e, 3))
	if last == 0 {
		t.Fatal("no events seen")
	}
}

// 8a. A level emptied by trading, then reused at the same price (bid side).
func TestBidLevelReusedAfterEmptied(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Buy, 100, 2)
	submit(t, e, Sell, 100, 2) // empties bid level 100
	if d := depth(t, e); len(d.Bids) != 0 || d.BestBid != nil {
		t.Fatalf("level must be gone: %+v", d)
	}

	n := submit(t, e, Buy, 100, 5).Order
	r := submit(t, e, Sell, 100, 2)
	if got, want := tradesOf(r), []fill{{100, 2}}; !eqFills(got, want) {
		t.Fatalf("trades = %v, want %v", got, want)
	}
	d := depth(t, e)
	if len(d.Bids) != 1 || d.Bids[0].Quantity != 3 || d.Bids[0].Orders != 1 {
		t.Fatalf("bids = %+v", d.Bids)
	}
	if o := order(t, e, n.ID); o.Status != StatusPartiallyFilled || o.Remaining() != 3 {
		t.Fatalf("new bid = %+v", o)
	}
}

// 8b. A level emptied by CANCEL, then reused at the same price (ask side).
func TestAskLevelReusedAfterCancelledEmpty(t *testing.T) {
	e := newTestEngine(t)
	a := submit(t, e, Sell, 100, 2).Order
	cancel(t, e, a.ID)
	if d := depth(t, e); len(d.Asks) != 0 {
		t.Fatalf("level must be gone: %+v", d)
	}
	submit(t, e, Sell, 100, 4)
	r := submit(t, e, Buy, 100, 1)
	if got, want := tradesOf(r), []fill{{100, 1}}; !eqFills(got, want) {
		t.Fatalf("trades = %v, want %v", got, want)
	}
	if d := depth(t, e); len(d.Asks) != 1 || d.Asks[0].Quantity != 3 || d.Asks[0].Orders != 1 {
		t.Fatalf("asks = %+v", d.Asks)
	}
}
