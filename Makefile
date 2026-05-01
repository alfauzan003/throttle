.PHONY: dev test test-race test-integration build lint fmt clean

GO ?= go
DB_URL ?= postgres://throttle:throttle@localhost:5432/throttle?sslmode=disable

dev:
	docker compose -f deploy/docker-compose.dev.yml up

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

test-integration:
	$(GO) test -tags=integration ./...

migrate-up:
	migrate -path migrations -database "$(DB_URL)" up

migrate-down:
	migrate -path migrations -database "$(DB_URL)" down 1

migrate-force:
	migrate -path migrations -database "$(DB_URL)" force $(VERSION)

build:
	$(GO) build -o bin/limiter ./cmd/limiter

lint:
	golangci-lint run

fmt:
	$(GO) fmt ./...
	$(GO) vet ./...

clean:
	@if exist bin rmdir /s /q bin
	@if exist coverage.out del /q coverage.out
	@if exist coverage.html del /q coverage.html
