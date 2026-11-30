.PHONY: test race vet fmt run demo build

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
