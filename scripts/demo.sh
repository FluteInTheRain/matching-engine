#!/usr/bin/env bash
# Walks through the 5 examples of the analysis doc against a running server.
# Start the server first: make run
set -euo pipefail
BASE=${BASE:-http://127.0.0.1:8080}
post() { curl -s -X POST "$BASE/orders" -H 'Content-Type: application/json' -d "$1"; echo; }  # JSON content type is required
show() { echo "--- book"; curl -s "$BASE/books/AAA?levels=5"; echo; }

echo "== Example 1: three sells, then a buy that sweeps two levels"
post '{"symbol":"AAA","side":"SELL","price":100,"quantity":5}' >/dev/null
post '{"symbol":"AAA","side":"SELL","price":100,"quantity":3}' >/dev/null
post '{"symbol":"AAA","side":"SELL","price":101,"quantity":4}' >/dev/null
show
echo "-- buy 10 @ 101 (expect trades 5@100, 3@100, 2@101)"
post '{"symbol":"AAA","side":"BUY","price":101,"quantity":10}'
show

echo "== Example 2: buy that only partly fills, the rest rests"
post '{"symbol":"AAA","side":"SELL","price":102,"quantity":4}' >/dev/null
echo "-- buy 10 @ 102 (expect 2@101 and 4@102, the remaining 4 rests as a bid at 102)"
post '{"symbol":"AAA","side":"BUY","price":102,"quantity":10}'
show

echo "== Cancel the resting bid (use the order id from the response above)"
echo "   curl -X DELETE $BASE/orders/<id>"
echo "== Trades"
curl -s "$BASE/trades?symbol=AAA"; echo
