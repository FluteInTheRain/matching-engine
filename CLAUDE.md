# matching-engine

Project 1 of the Trading System Platform. Context and decisions live in the hub repo, next to this one:

- Requirements, edge cases, invariants: `../trading-hub/specs/01-matching-engine-analysis.md`
- Design: `../trading-hub/architecture/p1-design.md`
- Decisions: `../trading-hub/adr/` (0002 integer price, 0003 IDs, 0004 symbol, 0005 events, 0006 book structure, 0007 mutex, 0008 keep slice, 0009 keep mutex, 0010 event stream)
- Progress: GitHub Project "Trading Platform" (https://github.com/users/FluteInTheRain/projects/1)

Work with `claude --add-dir ../trading-hub` so the hub's skills (`trading-mentor`, `adr`, `new-repo`, `hub-sync`) load.

## Rules

- Personal identity only: git user `FluteInTheRain` / `khangnl2000@gmail.com`. Push with the personal token (see hub skill `new-repo`). Public repo: no company info.
- `engine/` stays pure: no `net/http`, no `time.Now()`, no I/O. Same input must give the same events.
- Prices and quantities are integers, never float.
- Keep the book structure behind the `book` boundary and keep the invariant tests (`engine/invariants_test.go`) passing: they are the safety net.
- Working mode: the AI writes the code, Khang co-decides and must understand each decision. Explain options and trade-offs and get his OK before design decisions; explain what changed afterwards (hub skill `trading-mentor`).
- Before commit: `gofmt -l .`, `go vet ./...`, `go test -race ./...`.
