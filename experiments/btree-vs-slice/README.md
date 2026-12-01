# Sorted slice vs google/btree (M3 experiment)

Isolated micro-benchmark of the price-level container only (no engine, no
GC noise from order history). It is a separate Go module so `google/btree`
does not enter the engine's `go.mod`.

Run: `cd experiments/btree-vs-slice && go test -run '^$' -bench . -benchmem -count=3`

The slice side copies the logic of `engine/book.go` (sorted ascending, best
last). The btree uses degree 32 (not tuned).
