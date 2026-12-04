# matching-engine

[![CI](https://github.com/FluteInTheRain/matching-engine/actions/workflows/ci.yml/badge.svg)](https://github.com/FluteInTheRain/matching-engine/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/go-1.27%2B-00ADD8?logo=go&logoColor=white)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A limit order book and matching engine written in Go. It matches orders by
price-time priority, supports partial fills and cancels, and publishes every
change as an ordered event stream over REST and WebSocket.

It is Project 1 of a six-part learning platform that models how a trading system
is built. The requirements, design notes and decision records live in the companion
repository [trading-hub](https://github.com/FluteInTheRain/trading-hub).

> **Status:** complete for its scope (in-memory, limit orders, localhost only). It is a
> learning project, not production software. See [Limitations](#limitations).

## Highlights

- **Price-time priority matching** with partial fills, full fills and cancels. Trades
  execute at the resting order's price.
- **Deterministic core.** The `engine` package has no network code, no clock and no
  randomness: the same inputs always produce the same events, which makes replay
  and testing straightforward.
- **Integer prices and quantities** with a per-symbol tick size. No floating point.
- **Ordered event stream.** Every operation returns the exact list of events it caused.
  A WebSocket feed sends a book snapshot followed by those events, enough to rebuild
  the book on the client.
- **Safe under concurrency.** Verified with the Go race detector.
- **Measured design choices.** Data structure and locking decisions were benchmarked
  before being kept (see [Performance](#performance)).
- **Small and dependency-light.** One third-party dependency
  ([`coder/websocket`](https://github.com/coder/websocket)); the container image is
  about 16 MB (distroless, non-root).

## Quick start

Requires Go 1.27.1 or newer.

```bash
make run          # serves http://127.0.0.1:8080, open it for the live demo page
make demo         # in a second terminal: walks through worked examples with curl
```

With Docker:

```bash
make docker       # builds matching-engine:dev
make docker-run   # serves http://127.0.0.1:8080
```

Flags: `-addr 127.0.0.1:8080` and `-symbols AAA:1,BBB:5` (`SYMBOL:TICK_SIZE`, comma separated).

## How matching works

The book has two sides. Buyers (bids) list the highest price they will pay, sellers
(asks) the lowest they will accept. A new order trades against the best opposite
price while the prices cross; anything left over rests in the book.

1. **Price first:** the best price is served first.
2. **Time second:** at the same price, the earliest order goes first.
3. **Trade price** is the price of the order that was already resting.

Example: resting asks `5 @ 100`, `3 @ 100`, `4 @ 101`, then `BUY 10 @ 101` arrives.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/sweep-dark.svg">
  <img alt="A buy of 10 at 101 trades 5 at 100 with A1, 3 at 100 with A2 and 2 at 101 with A3. The buyer is filled in full and A3 keeps 2." src="docs/img/sweep-light.svg">
</picture>

The buyer is filled in full and pays 100 for the first 8, better than its 101 limit.
Order states: `NEW`, `PARTIALLY_FILLED`, `FILLED`, `CANCELLED`. Invalid orders are rejected
with an error code, receive no ID, and leave the book untouched.

## API

| Method | Path | Description |
|---|---|---|
| `POST` | `/orders` | Place a limit order (`Content-Type: application/json` required) |
| `DELETE` | `/orders/{id}` | Cancel an open order |
| `GET` | `/orders/{id}` | Read one order |
| `GET` | `/books/{symbol}?levels=N` | Best bid and ask plus depth (`N` 0 to 1000, `0` means 1000, default 10) |
| `GET` | `/trades?symbol=AAA&limit=N` | Recent trades, oldest first (`N` 0 to 1000, default 50) |
| `GET` | `/ws?symbol=AAA` | WebSocket stream, see below |
| `GET` | `/symbols`, `/healthz`, `/` | Configuration, liveness, demo page |

Place a buy that sweeps two price levels:

```bash
curl -s -X POST http://127.0.0.1:8080/orders \
  -H 'Content-Type: application/json' \
  -d '{"symbol":"AAA","side":"BUY","price":101,"quantity":7}'
```

```json
{
  "order": { "id": 3, "symbol": "AAA", "side": "BUY", "price": 101, "quantity": 7,
             "filled_quantity": 7, "status": "FILLED", "sequence": 3 },
  "events": [
    { "seq": 3, "type": "order_accepted", "order_id": 3, "side": "BUY", "price": 101, "quantity": 7 },
    { "seq": 4, "type": "trade", "trade": { "id": 1, "price": 100, "quantity": 5, "taker_side": "BUY" },
      "taker_status": "PARTIALLY_FILLED", "maker_status": "FILLED" },
    { "seq": 5, "type": "trade", "trade": { "id": 2, "price": 101, "quantity": 2, "taker_side": "BUY" },
      "taker_status": "FILLED", "maker_status": "PARTIALLY_FILLED" }
  ]
}
```

(Some fields are omitted here for readability.) Errors share one shape:

```json
{ "error": { "code": "invalid_price", "message": "price must be in 1..1000000000, got 0" } }
```

Error codes: `invalid_side`, `invalid_price`, `invalid_quantity`, `price_not_on_tick`,
`unknown_symbol`, `order_not_found`, `order_already_filled`, `order_already_cancelled`.

### WebSocket stream

`GET /ws?symbol=AAA` upgrades to a WebSocket and sends JSON frames:

1. `{"type":"snapshot","depth":{ ..., "seq": N }}` once, right after connecting.
2. `{"type":"event","event":{ ... }}` for every engine event after it.

Apply only events whose `seq` is greater than the snapshot's. Events carry side, price
and quantity, so a client can rebuild the book exactly (the demo page does this).
`seq` is engine-wide, so one symbol's stream can skip numbers used by another symbol.

The engine never waits for a client. A client that falls too far behind is closed with
code `1013`; reconnect to receive a fresh snapshot. Cross-origin browsers are refused.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/stream-dark.svg">
  <img alt="The client connects, receives a snapshot then events. The engine never waits: a client that falls behind is closed with code 1013 and reconnects." src="docs/img/stream-light.svg">
</picture>

## Architecture

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/architecture-dark.svg">
  <img alt="Clients call the API layer over HTTP and WebSocket. The API layer calls the engine, which holds one order book per symbol and all trading rules." src="docs/img/architecture-light.svg">
</picture>

```
cmd/exchange/    entry point: flags, wiring, graceful shutdown
internal/api/    REST routes, WebSocket stream, embedded demo page
engine/          the core: types, validation, matching, order books, subscriptions
experiments/     isolated benchmark of the book's container (separate Go module)
docs/img/        the diagrams above; regenerate with `python3 docs/img/generate.py`
```

Each symbol has its own book. A side is a slice of price levels kept sorted so the best
price is last; each level holds a FIFO queue of orders and its total quantity, and a map
from order ID to queue position makes cancels O(1). The whole engine is guarded by one mutex,
so concurrent calls behave as if they ran one after another.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/book-dark.svg">
  <img alt="Each side of the book is a slice of price levels sorted so the best price is last. Each level holds a first-in-first-out queue of orders and its total quantity. A map from order ID to position makes cancels one step." src="docs/img/book-light.svg">
</picture>

## Design decisions

Each decision is recorded with the options that were rejected, in the hub repository.

| ADR | Decision |
|---|---|
| [0001](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0001-multi-repo-with-hub.md) | Separate code repositories plus one documentation hub |
| [0002](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0002-integer-price-and-quantity.md) | Integer prices and quantities with a tick size |
| [0003](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0003-engine-assigned-ids.md) | The engine assigns order IDs, trade IDs and sequence numbers |
| [0004](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0004-symbol-in-api-from-start.md) | One book per symbol, symbol in the API from day one |
| [0005](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0005-command-returns-event-list.md) | Every operation returns an ordered list of events |
| [0006](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0006-orderbook-data-structure.md) | Sorted slice of levels, FIFO queues, map for cancels |
| [0007](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0007-mvp-concurrency-mutex.md) | A single mutex for the engine |
| [0008](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0008-keep-sorted-slice-after-benchmark.md) | Keep the sorted slice after benchmarking against a B-tree |
| [0009](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0009-keep-single-mutex-after-benchmark.md) | Keep the single mutex after measuring parallel load |
| [0010](https://github.com/FluteInTheRain/trading-hub/blob/main/adr/0010-event-stream-snapshot-plus-events.md) | Snapshot plus events stream; slow consumers are dropped |

## Testing

```bash
make test         # go test ./...
make race         # go test -race ./...
```

- **Examples and edge cases:** the worked examples of the analysis, plus cancels in the middle of
  a queue, levels inserted between others, exact-fit quantities, limit boundaries.
- **Invariants:** randomized operations on 50 seeds check after every step that the book is never
  crossed, quantities add up and queues stay in time order.
- **Determinism and concurrency:** identical inputs give identical events; concurrent use is
  race-detector clean.
- **Event stream:** a randomized test rebuilds the book from a snapshot plus events and compares
  it with the engine's own view, with two symbols active at once.
- **Fault injection:** the tests were checked by deliberately breaking the engine (comparison,
  trade price, bookkeeping, sort order, sequence numbers) and confirming they fail.

CI runs gofmt, `go vet`, the tests with the race detector, and CodeQL on every pull request.

## Performance

Measured on an Apple M2 with Go 1.27, median of three runs. Treat these as orders of
magnitude, not guarantees. Run them with `make bench`.

Adding and removing a price level, sorted slice (the implementation) against `google/btree`:

| New level | Structure | 10 levels | 1,000 | 100,000 |
|---|---|---|---|---|
| Near the best price (common) | slice | 13 ns | 19 ns | 29 ns |
| | B-tree | 34 ns | 67 ns | 120 ns |
| Far from the best price | slice | 15 ns | 207 ns | 28,449 ns |
| | B-tree | 38 ns | 74 ns | 243 ns |

The slice wins where orders cluster, near the market price. The B-tree only pays off with
thousands of levels and distant inserts, which is the documented trigger for revisiting the decision.

With one engine-wide mutex, throughput does not grow with more CPUs (about 600 ns per
operation on 1 and on 8 CPUs). A read-write lock was tried and rejected because it did not
help under a 90% read, 10% write mix. The isolated container benchmark is in
[`experiments/btree-vs-slice`](experiments/btree-vs-slice).

## Limitations

- **No authentication, and no protection against DNS rebinding.** Use on localhost only. The
  Docker target publishes the port on `127.0.0.1` for this reason; never expose it to a network.
- **Everything is in memory.** State is lost on restart, and the engine keeps every order and
  trade, so memory grows without bound ([#11](https://github.com/FluteInTheRain/matching-engine/issues/11)).
- **Limit orders only.** No market orders and no time-in-force options.
- **One lock for the whole engine.** Simple and correct, but operations never run in parallel.

## License

[MIT](LICENSE). The diagram icons keep their own licences, listed in [`docs/img/icons/README.md`](docs/img/icons/README.md).

## Project context

This is Project 1 of 6: order book and matching engine (this repo), market data, paper trading,
backtesting, FIX gateway, and risk and observability. Requirements, the design, all decision
records and the roadmap are in [trading-hub](https://github.com/FluteInTheRain/trading-hub).
