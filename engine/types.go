// Package engine is a single-process, in-memory limit order book and matching
// engine using Price-Time Priority. It has no I/O and does not read the wall
// clock, so the same input always produces the same output.
package engine

type (
	OrderID  uint64
	TradeID  uint64
	Price    int64 // smallest currency unit, see ADR-0002
	Quantity int64
)

// Limits keep price*quantity inside int64 (ADR-0002).
const (
	MaxPrice    Price    = 1_000_000_000
	MaxQuantity Quantity = 1_000_000_000
)

type Side string

const (
	Buy  Side = "BUY"
	Sell Side = "SELL"
)

type Status string

const (
	StatusNew             Status = "NEW"
	StatusPartiallyFilled Status = "PARTIALLY_FILLED"
	StatusFilled          Status = "FILLED"
	StatusCancelled       Status = "CANCELLED"
)

// IsOpen reports whether an order with this status can still trade or be cancelled.
func (s Status) IsOpen() bool { return s == StatusNew || s == StatusPartiallyFilled }

// SymbolConfig describes a tradable symbol. TickSize is the minimum price step.
type SymbolConfig struct {
	Symbol   string `json:"symbol"`
	TickSize Price  `json:"tick_size"`
}

// NewOrder is the input for Submit. Only limit orders exist in P1.
type NewOrder struct {
	Symbol   string   `json:"symbol"`
	Side     Side     `json:"side"`
	Price    Price    `json:"price"`
	Quantity Quantity `json:"quantity"`
}

type Order struct {
	ID       OrderID  `json:"id"`
	Symbol   string   `json:"symbol"`
	Side     Side     `json:"side"`
	Price    Price    `json:"price"`
	Quantity Quantity `json:"quantity"`
	Filled   Quantity `json:"filled_quantity"`
	Status   Status   `json:"status"`
	// Sequence decides time priority. It is the Seq of the order's accepted event.
	Sequence uint64 `json:"sequence"`
}

func (o Order) Remaining() Quantity { return o.Quantity - o.Filled }

type Trade struct {
	ID          TradeID  `json:"id"`
	Symbol      string   `json:"symbol"`
	Price       Price    `json:"price"` // always the resting (maker) order's price
	Quantity    Quantity `json:"quantity"`
	BuyOrderID  OrderID  `json:"buy_order_id"`
	SellOrderID OrderID  `json:"sell_order_id"`
	TakerSide   Side     `json:"taker_side"`
	Seq         uint64   `json:"seq"`
}

type EventType string

const (
	EventAccepted  EventType = "order_accepted"
	EventTrade     EventType = "trade"
	EventCancelled EventType = "order_cancelled"
)

// Event is one thing that happened, in the order it happened (ADR-0005).
// Seq is strictly increasing across the whole engine and never reused.
// Fields set per Type (the others are zero):
//
//	order_accepted:  OrderID, Side, Price, Quantity (the full order as accepted)
//	trade:           Trade, TakerStatus, MakerStatus
//	order_cancelled: OrderID, Side, Price, CancelledQuantity
//
// Side, Price and Quantity make the stream self-contained: a consumer can
// rebuild the book from a Depth snapshot plus the events after its Seq.

// Event.Seq and Event.Symbol intentionally repeat Trade.Seq and Trade.Symbol.
type Event struct {
	Seq      uint64    `json:"seq"`
	Type     EventType `json:"type"`
	Symbol   string    `json:"symbol"`
	OrderID  OrderID   `json:"order_id,omitempty"` // accepted, cancelled
	Side     Side      `json:"side,omitempty"`     // accepted, cancelled
	Price    Price     `json:"price,omitempty"`    // accepted, cancelled
	Quantity Quantity  `json:"quantity,omitempty"` // accepted: the original order quantity

	Trade       *Trade `json:"trade,omitempty"`
	TakerStatus Status `json:"taker_status,omitempty"` // after the trade
	MakerStatus Status `json:"maker_status,omitempty"` // after the trade

	CancelledQuantity Quantity `json:"cancelled_quantity,omitempty"`
}

// Result is what Submit and Cancel return: the order after the operation and
// everything that happened, in order.
type Result struct {
	Order  Order   `json:"order"`
	Events []Event `json:"events"`
}

// Level is one price level, aggregated.
type Level struct {
	Price    Price    `json:"price"`
	Quantity Quantity `json:"quantity"`
	Orders   int      `json:"orders"`
}

// Depth is a consistent snapshot of one book. Bids are best (highest) first,
// asks are best (lowest) first. BestBid/BestAsk are nil when that side is empty.
//
// Seq is the Seq of the last event the engine had produced when the snapshot
// was taken (engine-wide, so other symbols' events may sit between). A consumer
// applies only events with Seq greater than this.
type Depth struct {
	Seq     uint64  `json:"seq"`
	Symbol  string  `json:"symbol"`
	BestBid *Level  `json:"best_bid"`
	BestAsk *Level  `json:"best_ask"`
	Bids    []Level `json:"bids"`
	Asks    []Level `json:"asks"`
}
