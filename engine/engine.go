package engine

import (
	"errors"
	"sync"
)

// Engine owns one order book per symbol. Create it with New; the zero value
// has no symbols and rejects every order. All methods are safe for concurrent
// use: a single mutex serialises every operation (ADR-0007), so the outcome is
// the same as if the calls had been made one after another.
type Engine struct {
	mu          sync.Mutex
	books       map[string]*book
	symbols     []SymbolConfig
	orders      map[OrderID]*Order // every accepted order, including finished ones
	seq         uint64
	lastOrderID OrderID
	lastTradeID TradeID
	subs        map[string]map[*Subscription]struct{} // by symbol; see subscribe.go
}

// New creates an engine for the given symbols.
func New(symbols []SymbolConfig) (*Engine, error) {
	if len(symbols) == 0 {
		return nil, errors.New("engine: at least one symbol is required")
	}
	e := &Engine{
		books:  make(map[string]*book, len(symbols)),
		orders: map[OrderID]*Order{},
	}
	for _, c := range symbols {
		if c.Symbol == "" {
			return nil, errors.New("engine: empty symbol")
		}
		if c.TickSize <= 0 {
			return nil, errors.New("engine: tick size must be positive for " + c.Symbol)
		}
		if _, dup := e.books[c.Symbol]; dup {
			return nil, errors.New("engine: duplicate symbol " + c.Symbol)
		}
		e.books[c.Symbol] = newBook(c)
		e.symbols = append(e.symbols, c)
	}
	return e, nil
}

// Symbols returns the configured symbols.
func (e *Engine) Symbols() []SymbolConfig {
	return append([]SymbolConfig(nil), e.symbols...) // immutable after New, no lock needed
}

func (e *Engine) nextSeq() uint64 {
	e.seq++
	return e.seq
}

func validate(n NewOrder, b *book) error {
	if n.Side != Buy && n.Side != Sell {
		return newError(CodeInvalidSide, "side must be BUY or SELL, got %q", n.Side)
	}
	if n.Price <= 0 || n.Price > MaxPrice {
		return newError(CodeInvalidPrice, "price must be in 1..%d, got %d", MaxPrice, n.Price)
	}
	if n.Quantity <= 0 || n.Quantity > MaxQuantity {
		return newError(CodeInvalidQuantity, "quantity must be in 1..%d, got %d", MaxQuantity, n.Quantity)
	}
	if n.Price%b.tick != 0 {
		return newError(CodePriceNotOnTick, "price %d is not a multiple of tick size %d", n.Price, b.tick)
	}
	return nil
}

// Submit places a limit order. It matches against the opposite side by
// Price-Time Priority and rests any remainder. A rejected order returns an
// error, gets no ID and leaves the book untouched.
func (e *Engine) Submit(n NewOrder) (Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	b, ok := e.books[n.Symbol]
	if !ok {
		return Result{}, newError(CodeUnknownSymbol, "unknown symbol %q", n.Symbol)
	}
	if err := validate(n, b); err != nil {
		return Result{}, err
	}

	e.lastOrderID++
	o := &Order{
		ID: e.lastOrderID, Symbol: n.Symbol, Side: n.Side,
		Price: n.Price, Quantity: n.Quantity, Status: StatusNew,
	}
	acceptedSeq := e.nextSeq()
	o.Sequence = acceptedSeq
	e.orders[o.ID] = o

	events := []Event{{
		Seq: acceptedSeq, Type: EventAccepted, Symbol: o.Symbol, OrderID: o.ID,
		Side: o.Side, Price: o.Price, Quantity: o.Quantity,
	}}
	events = e.match(b, o, events)
	if o.Remaining() > 0 {
		b.rest(o)
	}
	e.publish(events)
	return Result{Order: *o, Events: events}, nil
}

func crosses(taker *Order, makerPrice Price) bool {
	if taker.Side == Buy {
		return taker.Price >= makerPrice
	}
	return taker.Price <= makerPrice
}

func setStatus(o *Order) {
	switch {
	case o.Filled == o.Quantity:
		o.Status = StatusFilled
	case o.Filled > 0:
		o.Status = StatusPartiallyFilled
	}
}

// match trades taker against the opposite side until it is filled or no longer
// crosses. Each trade is at the resting order's price.
func (e *Engine) match(b *book, taker *Order, events []Event) []Event {
	opp := b.opposite(taker.Side)
	for taker.Remaining() > 0 {
		lvl := opp.best()
		if lvl == nil || !crosses(taker, lvl.price) {
			break
		}
		maker := lvl.orders.Front().Value.(*Order)
		qty := min(taker.Remaining(), maker.Remaining())

		taker.Filled += qty
		maker.Filled += qty
		lvl.total -= qty
		setStatus(taker)
		setStatus(maker)

		e.lastTradeID++
		tr := Trade{
			ID: e.lastTradeID, Symbol: b.symbol, Price: lvl.price, Quantity: qty,
			TakerSide: taker.Side, Seq: e.nextSeq(),
		}
		if taker.Side == Buy {
			tr.BuyOrderID, tr.SellOrderID = taker.ID, maker.ID
		} else {
			tr.BuyOrderID, tr.SellOrderID = maker.ID, taker.ID
		}
		b.trades = append(b.trades, tr)
		events = append(events, Event{
			Seq: tr.Seq, Type: EventTrade, Symbol: b.symbol, Trade: &tr,
			TakerStatus: taker.Status, MakerStatus: maker.Status,
		})

		if maker.Remaining() == 0 {
			b.unrest(maker)
		}
	}
	return events
}

// Cancel removes an open order. Finished or unknown orders are rejected with a
// distinct error code and change nothing.
func (e *Engine) Cancel(id OrderID) (Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	o, ok := e.orders[id]
	if !ok {
		return Result{}, newError(CodeOrderNotFound, "order %d not found", id)
	}
	switch o.Status {
	case StatusFilled:
		return Result{}, newError(CodeAlreadyFilled, "order %d is already filled", id)
	case StatusCancelled:
		return Result{}, newError(CodeAlreadyCancelled, "order %d is already cancelled", id)
	}

	remaining := o.Remaining()
	e.books[o.Symbol].unrest(o)
	o.Status = StatusCancelled
	ev := Event{
		Seq: e.nextSeq(), Type: EventCancelled, Symbol: o.Symbol,
		OrderID: o.ID, Side: o.Side, Price: o.Price, CancelledQuantity: remaining,
	}
	e.publish([]Event{ev})
	return Result{Order: *o, Events: []Event{ev}}, nil
}

// Order returns a copy of an order, finished or not.
func (e *Engine) Order(id OrderID) (Order, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	o, ok := e.orders[id]
	if !ok {
		return Order{}, false
	}
	return *o, true
}

// Depth returns a snapshot of the book with up to levels price levels per
// side (levels <= 0 means all).
func (e *Engine) Depth(symbol string, levels int) (Depth, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, ok := e.books[symbol]
	if !ok {
		return Depth{}, newError(CodeUnknownSymbol, "unknown symbol %q", symbol)
	}
	return e.depthLocked(b, levels), nil
}

// depthLocked builds a snapshot. Caller holds e.mu.
func (e *Engine) depthLocked(b *book, levels int) Depth {
	d := Depth{Seq: e.seq, Symbol: b.symbol, Bids: b.bids.top(levels), Asks: b.asks.top(levels)}
	if l := b.bids.best(); l != nil {
		d.BestBid = &Level{Price: l.price, Quantity: l.total, Orders: l.orders.Len()}
	}
	if l := b.asks.best(); l != nil {
		d.BestAsk = &Level{Price: l.price, Quantity: l.total, Orders: l.orders.Len()}
	}
	return d
}

// Trades returns the most recent trades for a symbol, oldest first.
// limit <= 0 means all.
func (e *Engine) Trades(symbol string, limit int) ([]Trade, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, ok := e.books[symbol]
	if !ok {
		return nil, newError(CodeUnknownSymbol, "unknown symbol %q", symbol)
	}
	t := b.trades
	if limit > 0 && len(t) > limit {
		t = t[len(t)-limit:]
	}
	return append([]Trade{}, t...), nil
}
