package engine

// A Subscription delivers, in order, every event of one symbol produced after
// the snapshot it was created with. Design (ADR-0010):
//
//   - The snapshot and the registration happen under the same lock, so no event
//     falls between them and none is repeated.
//   - Events are pushed to a buffered channel without ever blocking the engine.
//     A consumer that falls behind and fills its buffer is dropped: its channel
//     is closed and it must subscribe again for a fresh snapshot. This keeps a
//     slow reader from slowing trading, and never leaves a silent gap.
type Subscription struct {
	// Events is closed when the subscription ends (Close, or dropped as slow).
	Events <-chan Event

	e      *Engine
	symbol string
	ch     chan Event
	closed bool // guarded by e.mu
}

// Subscribe returns a snapshot of the symbol's book (all levels) and a
// Subscription for the events after snapshot.Seq. buffer is the channel size
// (at least 1).
func (e *Engine) Subscribe(symbol string, buffer int) (Depth, *Subscription, error) {
	if buffer < 1 {
		buffer = 1
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	b, ok := e.books[symbol]
	if !ok {
		return Depth{}, nil, newError(CodeUnknownSymbol, "unknown symbol %q", symbol)
	}
	d := e.depthLocked(b, 0)
	ch := make(chan Event, buffer)
	s := &Subscription{Events: ch, e: e, symbol: symbol, ch: ch}
	if e.subs == nil {
		e.subs = map[string]map[*Subscription]struct{}{}
	}
	if e.subs[symbol] == nil {
		e.subs[symbol] = map[*Subscription]struct{}{}
	}
	e.subs[symbol][s] = struct{}{}
	return d, s, nil
}

// Close ends the subscription. It is safe to call more than once.
func (s *Subscription) Close() {
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	s.e.dropLocked(s)
}

func (e *Engine) dropLocked(s *Subscription) {
	if s.closed {
		return
	}
	s.closed = true
	delete(e.subs[s.symbol], s)
	close(s.ch)
}

// publish hands events to subscribers. Caller holds e.mu. Never blocks.
func (e *Engine) publish(events []Event) {
	for _, ev := range events {
		for s := range e.subs[ev.Symbol] {
			select {
			case s.ch <- ev:
			default:
				e.dropLocked(s) // too slow: end it rather than lose events silently
			}
		}
	}
}
