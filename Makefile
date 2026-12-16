.PHONY: help dev server-build client-build build migrate seed test lint release-client clean

SHELL := /bin/bash
VERSION ?= 0.1.0

help:
	@echo "Tracey Monorepo Commands:"
	@echo "  make dev            - Run migrations, seed demo data, build UI, and start Laravel Go dev stack"
	@echo "  make build          - Build production server binary + React assets + client CLI binary"
	@echo "  make test           - Run Go and frontend tests, type checks and lint"
	@echo "  make migrate        - Run PostgreSQL migrations"
	@echo "  make seed           - Seed demo organization, devices, and multi-agent traces"
	@echo "  make release-client - Cross-compile client binary for macOS, Linux, and Windows"

dev:
	cd server && npm run dev

migrate:
	cd server && go run . migrate

seed:
	cd server && go run . db:seed

server-build:
	cd server && npm run build && go build -o ../bin/tracey-server .

client-build:
	cd client && CGO_ENABLED=0 go build -ldflags="-s -w -X main.Version=$(VERSION)" -o ../bin/tracey ./cmd/tracey

build: server-build client-build

test:
	cd server && go vet ./... && go test -v ./...
	cd server && npm run types:check && npm run check && npm test
	cd client && go vet ./... && go test -v ./...

release-client:
	@mkdir -p dist
	cd client && CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -ldflags="-s -w -X main.Version=$(VERSION)" -o ../dist/tracey-$(VERSION)-darwin-arm64 ./cmd/tracey
	cd client && CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -ldflags="-s -w -X main.Version=$(VERSION)" -o ../dist/tracey-$(VERSION)-darwin-amd64 ./cmd/tracey
	cd client && CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -ldflags="-s -w -X main.Version=$(VERSION)" -o ../dist/tracey-$(VERSION)-linux-amd64 ./cmd/tracey
	cd client && CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -ldflags="-s -w -X main.Version=$(VERSION)" -o ../dist/tracey-$(VERSION)-linux-arm64 ./cmd/tracey
	cd client && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -X main.Version=$(VERSION)" -o ../dist/tracey-$(VERSION)-windows-amd64.exe ./cmd/tracey
	@ls -lh dist/

clean:
	rm -rf bin dist server/public/build
