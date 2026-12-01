package engine

import (
	"math/rand"
	"sync"
	"testing"
)

// bookModel is what a consumer of the stream keeps: price levels only, rebuilt
// from a Depth snapshot plus events. It proves the events are self-contained.
type bookModel struct {
	bids, asks map[Price]*Level
	orders     map[OrderID]orderRef // only orders accepted after the snapshot
}

type orderRef struct {
	side  Side
	price Price
}

func newModel(d Depth) *bookModel {
	m := &bookModel{bids: map[Price]*Level{}, asks: map[Price]*Level{}, orders: map[OrderID]orderRef{}}
	for _, l := range d.Bids {
		l := l
		m.bids[l.Price] = &l
	}
	for _, l := range d.Asks {
		l := l
		m.asks[l.Price] = &l
	}
	return m
}

func (m *bookModel) level(s Side, p Price) *Level {
	side := m.bids
	if s == Sell {
		side = m.asks
	}
	if side[p] == nil {
		side[p] = &Level{Price: p}
	}
	return side[p]
}

func (m *bookModel) apply(ev Event) {
	switch ev.Type {
	case EventAccepted:
		l := m.level(ev.Side, ev.Price)
		l.Quantity += ev.Quantity
		l.Orders++
		m.orders[ev.OrderID] = orderRef{ev.Side, ev.Price}
	case EventTrade:
		tr := ev.Trade
		makerSide, takerID := Sell, tr.BuyOrderID
		if tr.TakerSide == Buy {
			makerSide, takerID = Sell, tr.BuyOrderID
		} else {
			makerSide, takerID = Buy, tr.SellOrderID
		}
		ml := m.level(makerSide, tr.Price)
		ml.Quantity -= tr.Quantity
		if ev.MakerStatus == StatusFilled {
			ml.Orders--
		}
		ref := m.orders[takerID]
		tl := m.level(tr.TakerSide, ref.price)
		tl.Quantity -= tr.Quantity
		if ev.TakerStatus == StatusFilled {
			tl.Orders--
		}
	case EventCancelled:
		l := m.level(ev.Side, ev.Price)
		l.Quantity -= ev.CancelledQuantity
		l.Orders--
	}
}

func (m *bookModel) equalTo(t *testing.T, d Depth) {
	t.Helper()
	cmp := func(name string, got map[Price]*Level, want []Level) {
		n := 0
		for p, l := range got {
			if l.Quantity == 0 {
				if l.Orders != 0 {
					t.Fatalf("%s level %d: qty 0 but %d orders", name, p, l.Orders)
				}
				continue
			}
			n++
		}
		if n != len(want) {
			t.Fatalf("%s: model has %d levels, engine %d", name, n, len(want))
		}
		for _, w := range want {
			g := got[w.Price]
			if g == nil || *g != w {
				t.Fatalf("%s level %d: model %+v, engine %+v", name, w.Price, g, w)
			}
		}
	}
	cmp("bids", m.bids, d.Bids)
	cmp("asks", m.asks, d.Asks)
}

func drain(s *Subscription) []Event {
	var out []Event
	for {
		select {
		case ev, ok := <-s.Events:
			if !ok {
				return out
			}
			out = append(out, ev)
		default:
			return out
		}
	}
}

// The core promise: snapshot + events after snapshot.Seq rebuild the exact book,
// even when the subscriber joins in the middle of a busy market and other
// symbols are active at the same time.
func TestSnapshotPlusEventsRebuildTheBook(t *testing.T) {
	for seed := int64(1); seed <= 30; seed++ {
		rng := rand.New(rand.NewSource(seed))
		e, err := New([]SymbolConfig{{Symbol: "AAA", TickSize: 1}, {Symbol: "BBB", TickSize: 1}})
		if err != nil {
			t.Fatal(err)
		}
		var ids []OrderID
		var model *bookModel
		var sub *Subscription
		var snap Depth
		for i := 0; i < 400; i++ {
			if i == 150 {
				snap, sub, err = e.Subscribe("AAA", 100000)
				if err != nil {
					t.Fatal(err)
				}
				model = newModel(snap)
			}
			if len(ids) > 0 && rng.Intn(100) < 30 {
				_, _ = e.Cancel(ids[rng.Intn(len(ids))]) // may be rejected; that is fine
			} else {
				side := Buy
				if rng.Intn(2) == 0 {
					side = Sell
				}
				sym := "AAA"
				if rng.Intn(3) == 0 {
					sym = "BBB"
				}
				r, err := e.Submit(NewOrder{Symbol: sym, Side: side, Price: Price(95 + rng.Intn(11)), Quantity: Quantity(1 + rng.Intn(10))})
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, r.Order.ID)
			}
			if sub != nil && i%25 == 0 { // check mid-stream, between operations
				for _, ev := range drain(sub) {
					model.apply(ev)
				}
				d, _ := e.Depth("AAA", 0)
				model.equalTo(t, d)
			}
		}
		last := snap.Seq
		for _, ev := range drain(sub) {
			if ev.Symbol != "AAA" || ev.Seq <= last {
				t.Fatalf("seed %d: unexpected event %+v after seq %d", seed, ev, last)
			}
			last = ev.Seq
			model.apply(ev)
		}
		d, _ := e.Depth("AAA", 0)
		model.equalTo(t, d)
		sub.Close()
	}
}

func TestSubscribeSnapshotSeqAndUnknownSymbol(t *testing.T) {
	e := newTestEngine(t)
	submit(t, e, Sell, 100, 1)
	snap, sub, err := e.Subscribe("AAA", 8)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if snap.Seq != 1 || len(snap.Asks) != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if got := drain(sub); len(got) != 0 {
		t.Fatalf("events before snapshot must not be replayed: %+v", got)
	}
	r := submit(t, e, Buy, 100, 1)
	got := drain(sub)
	if len(got) != len(r.Events) || got[0].Seq != snap.Seq+1 {
		t.Fatalf("got %+v want %+v", got, r.Events)
	}
	if _, _, err := e.Subscribe("ZZZ", 8); err == nil {
		t.Fatal("unknown symbol must fail")
	}
}

func TestSubscriberOnlySeesItsSymbol(t *testing.T) {
	e := newTestEngine(t)
	_, sub, _ := e.Subscribe("BBB", 8)
	defer sub.Close()
	submit(t, e, Sell, 100, 1) // AAA
	if got := drain(sub); len(got) != 0 {
		t.Fatalf("BBB subscriber saw AAA events: %+v", got)
	}
}

// A consumer that does not read must not block trading; it is dropped, and what
// it already received is a valid prefix (no silent gap).
func TestSlowSubscriberIsDroppedWithoutBlockingEngine(t *testing.T) {
	e := newTestEngine(t)
	_, slow, _ := e.Subscribe("AAA", 2)
	_, fast, _ := e.Subscribe("AAA", 1000)
	defer fast.Close()
	for i := 0; i < 5; i++ { // 5 accepted events; engine must not hang
		submit(t, e, Sell, Price(100+i), 1)
	}
	var got []Event
	for ev := range slow.Events { // closed => range ends
		got = append(got, ev)
	}
	if len(got) != 2 || got[0].Seq != 1 || got[1].Seq != 2 {
		t.Fatalf("slow got %+v, want the first two events then close", got)
	}
	if n := len(drain(fast)); n != 5 {
		t.Fatalf("fast subscriber got %d events, want 5", n)
	}
	slow.Close() // already dropped: must be a no-op
}

func TestCloseStopsDeliveryAndIsIdempotent(t *testing.T) {
	e := newTestEngine(t)
	_, sub, _ := e.Subscribe("AAA", 8)
	sub.Close()
	sub.Close()
	if _, ok := <-sub.Events; ok {
		t.Fatal("channel must be closed")
	}
	submit(t, e, Sell, 100, 1) // must not panic sending to a closed channel
}

// Run with -race: producers, a subscriber that joins late, and Close together.
func TestSubscribeConcurrentUse(t *testing.T) {
	e := newTestEngine(t)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(g)))
			for i := 0; i < 500; i++ {
				side := Buy
				if rng.Intn(2) == 0 {
					side = Sell
				}
				_, _ = e.Submit(NewOrder{Symbol: "AAA", Side: side, Price: Price(95 + rng.Intn(11)), Quantity: 1})
			}
		}(g)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			snap, sub, err := e.Subscribe("AAA", 4)
			if err != nil {
				return
			}
			last := snap.Seq
		read:
			for i := 0; i < 20; i++ {
				select {
				case ev, ok := <-sub.Events:
					if !ok {
						break read
					}
					if ev.Seq <= last {
						t.Errorf("seq went backwards: %d after %d", ev.Seq, last)
						sub.Close()
						return
					}
					last = ev.Seq
				case <-stop: // producers finished: no more events will come
					break read
				}
			}
			sub.Close()
		}
	}()
	wg.Wait()
	close(stop)
	<-done
}
