BIN := $(CURDIR)/bin
export PATH := $(BIN):$(PATH)
BUF := go run github.com/bufbuild/buf/cmd/buf@v1.47.2

.PHONY: tools proto

# Installs the protoc plugins into ./bin (ignored by git).
tools:
	GOBIN=$(BIN) go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.0
	GOBIN=$(BIN) go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1

# Regenerates gen/segments/v1/*.pb.go from proto/. Generated code is committed.
proto: tools
	$(BUF) generate
	go mod tidy

.PHONY: run test-unit

# Starts the service locally (needs nats and mongo from docker compose in the next steps).
run:
	go run ./cmd/segments

test-unit:
	go test ./internal/...

.PHONY: up down test-component test-smoke demo

# Starts NATS and MongoDB and waits until they are ready.
up:
	docker compose up -d --wait

down:
	docker compose down

# Component tests (Godog) against the real NATS and MongoDB. Run `make up` first.
test-component:
	go test ./test/component/... -count=1

# Only the scenarios tagged @smoke (the top ones; CI runs this). The rest are run by hand.
test-smoke:
	TAGS=@smoke go test ./test/component/... -count=1

# Live demo scenarios (test/component/demo): they pause so you can look into MongoDB.
demo:
	DEMO=1 go test ./test/component/... -count=1 -v
