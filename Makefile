.PHONY: test race vet fmt run demo build bench

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

build:
	go build -o bin/exchange ./cmd/exchange

run:
	go run ./cmd/exchange

demo:
	./scripts/demo.sh

# Baseline book benchmarks (M3). -count=3 to see run-to-run noise.
bench:
	go test -run '^$$' -bench . -benchmem -benchtime=500ms -count=3 ./engine
