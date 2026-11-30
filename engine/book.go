package engine

import (
	"container/list"
	"sort"
)

// Data structure from ADR-0006. Each side keeps price levels sorted by rank
// ascending, so the best level is always the last element.
//
//	bid rank = price   (best = highest price = last)
//	ask rank = -price  (best = lowest price  = last)

// level is a FIFO queue of resting orders at one price.
type level struct {
	price  Price
	orders *list.List // of *Order, front = earliest sequence
	total  Quantity   // sum of Remaining() of orders in the list
}

type side struct {
	bid    bool
	levels []*level
}

func (s *side) rank(p Price) Price {
	if s.bid {
		return p
	}
	return -p
}

// search returns the index where a level with price p is, or would be inserted.
func (s *side) search(p Price) (int, bool) {
	r := s.rank(p)
	i := sort.Search(len(s.levels), func(i int) bool { return s.rank(s.levels[i].price) >= r })
	return i, i < len(s.levels) && s.levels[i].price == p
}

func (s *side) best() *level {
	if len(s.levels) == 0 {
		return nil
	}
	return s.levels[len(s.levels)-1]
}

func (s *side) removeLevel(p Price) {
	i, found := s.search(p)
	if !found {
		panic("engine: removeLevel on missing price level") // internal invariant, never user input
	}
	copy(s.levels[i:], s.levels[i+1:])
	s.levels[len(s.levels)-1] = nil
	s.levels = s.levels[:len(s.levels)-1]
}

// top returns up to n aggregated levels, best first. n <= 0 means all.
func (s *side) top(n int) []Level {
	out := []Level{}
	for i := len(s.levels) - 1; i >= 0 && (n <= 0 || len(out) < n); i-- {
		l := s.levels[i]
		out = append(out, Level{Price: l.price, Quantity: l.total, Orders: l.orders.Len()})
	}
	return out
}

// resting locates a resting order so it can be removed in O(1).
type resting struct {
	lvl  *level
	elem *list.Element
}

type book struct {
	symbol  string
	tick    Price
	bids    side
	asks    side
	resting map[OrderID]resting
	trades  []Trade
}

func newBook(c SymbolConfig) *book {
	return &book{
		symbol:  c.Symbol,
		tick:    c.TickSize,
		bids:    side{bid: true},
		resting: map[OrderID]resting{},
	}
}

func (b *book) sideFor(s Side) *side {
	if s == Buy {
		return &b.bids
	}
	return &b.asks
}

// opposite returns the side a taker of side s trades against.
func (b *book) opposite(s Side) *side {
	if s == Buy {
		return &b.asks
	}
	return &b.bids
}

// rest puts o at the back of the queue for its price.
func (b *book) rest(o *Order) {
	s := b.sideFor(o.Side)
	i, found := s.search(o.Price)
	var lvl *level
	if found {
		lvl = s.levels[i]
	} else {
		lvl = &level{price: o.Price, orders: list.New()}
		s.levels = append(s.levels, nil)
		copy(s.levels[i+1:], s.levels[i:])
		s.levels[i] = lvl
	}
	elem := lvl.orders.PushBack(o)
	lvl.total += o.Remaining()
	b.resting[o.ID] = resting{lvl: lvl, elem: elem}
}

// unrest removes a resting order from the book. lvl.total must already
// reflect every fill of o, so that subtracting o.Remaining() is correct
// (Cancel calls it before any change; match calls it when Remaining() is 0).
func (b *book) unrest(o *Order) {
	r := b.resting[o.ID]
	r.lvl.orders.Remove(r.elem)
	r.lvl.total -= o.Remaining()
	delete(b.resting, o.ID)
	if r.lvl.orders.Len() == 0 {
		b.sideFor(o.Side).removeLevel(r.lvl.price)
	}
}
