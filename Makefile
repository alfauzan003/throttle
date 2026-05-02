.PHONY: dev dev-down test test-race test-integration build build-limiter build-gateway web-build lint fmt clean

GO ?= go
DB_URL ?= postgres://throttle:throttle@localhost:5432/throttle?sslmode=disable

dev:
	docker compose -f deploy/docker-compose.dev.yml up --build redis postgres db-init limiter gateway

dev-down:
	docker compose -f deploy/docker-compose.dev.yml down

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

build: build-limiter build-gateway

build-limiter:
	$(GO) build -o bin/limiter ./cmd/limiter

build-gateway:
	$(GO) build -o bin/gateway ./cmd/gateway

web-build:
	cd web && npm.cmd run build

lint:
	golangci-lint run

fmt:
	$(GO) fmt ./...
	$(GO) vet ./...

clean:
	@if exist bin rmdir /s /q bin
	@if exist coverage.out del /q coverage.out
	@if exist coverage.html del /q coverage.html
