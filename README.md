# matching-engine

Order Book and Matching Engine in Go (Price-Time Priority, partial fills, cancel, REST API).
Project 1 of a learning project: a trading system platform. Docs, decisions and roadmap live in
[trading-hub](https://github.com/FluteInTheRain/trading-hub).

Status: **MVP** (in-memory, limit orders only, one mutex). Not production grade.

Security note: there is no authentication. It listens on `127.0.0.1` by default; do not expose it to a network.
`POST /orders` requires `Content-Type: application/json` (blocks cross-site form posts from a browser).

## Run

```
make run          # http://127.0.0.1:8080  (open it in a browser for the demo page)
make demo         # in another terminal: walks through the analysis examples with curl
make race         # tests with the race detector
```

Flags: `-addr 127.0.0.1:8080`, `-symbols AAA:1,BBB:5` (symbol:tick size).

### Docker

```
make docker       # build image matching-engine:dev (static binary, distroless, non-root, ~16 MB)
make docker-run   # http://127.0.0.1:8080
```

The server has **no authentication**. Always publish the port on localhost only
(`-p 127.0.0.1:8080:8080`, what `make docker-run` does); never `-p 8080:8080`.

### Known limits

No authentication, no protection against DNS rebinding (localhost use only), and
the engine keeps every order and trade in memory (issue #11).

## API

| Method | Path | What |
|---|---|---|
| POST | `/orders` | `{"symbol":"AAA","side":"BUY","price":100,"quantity":10}` |
| DELETE | `/orders/{id}` | cancel |
| GET | `/orders/{id}` | one order |
| GET | `/books/{symbol}?levels=N` | best bid/ask + depth (N from 0 to 1000, 0 = 1000, default 10) |
| GET | `/trades?symbol=AAA&limit=50` | recent trades (limit 0 to 1000, 0 = 1000, default 50) |
| GET | `/symbols`, `/healthz` | config, liveness |
| GET | `/ws?symbol=AAA` | WebSocket: one `snapshot` message, then one `event` message per engine event |

### WebSocket stream

Frames are JSON: `{"type":"snapshot","depth":{...,"seq":N}}` first, then
`{"type":"event","event":{...}}`. Apply only events with `seq` greater than the
snapshot's. Events carry side, price and quantity so the book can be rebuilt (the
demo page does exactly that). `seq` is engine-wide, so it can skip numbers used by
other symbols. A client too slow to keep up is closed with code 1013; reconnect to
get a fresh snapshot. Cross-origin browsers are refused. Design: hub ADR-0010.

Price and quantity are integers (ADR-0002). `POST` and `DELETE` return `{"order": ..., "events": [...]}`,
the ordered list of everything that happened (ADR-0005). Errors: `{"error":{"code","message"}}`.

## Layout

```
engine/          core, no I/O, importable by other repos
internal/api/    REST + demo page
cmd/exchange/    main
```

Design: trading-hub `architecture/p1-design.md`. Requirements and edge cases: `specs/01-matching-engine-analysis.md`.
