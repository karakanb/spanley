.PHONY: help dev server-build client-build build migrate seed test lint release-client clean docs-build docs-dev chart-test smoke

SHELL := /bin/bash
VERSION ?= 0.1.0

help:
	@echo "Tracey Monorepo Commands:"
	@echo "  make dev            - Run migrations, seed demo data, build UI, and start Laravel Go dev stack"
	@echo "  make build          - Build production server binary + React assets + client CLI binary"
	@echo "  make test           - Run Go and frontend tests, type checks and lint"
	@echo "  make migrate        - Run PostgreSQL migrations"
	@echo "  make seed           - Seed demo organization, devices, and multi-agent traces"
	@echo "  make release-client - Package client binaries and the Helm chart for VERSION"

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
	./scripts/package.sh $(VERSION)

docs-build:
	cd docs && npm ci && npm run build

docs-dev:
	cd docs && npm run dev

chart-test:
	helm lint --strict charts/tracey
	helm template smoke charts/tracey --set ingress.enabled=true,ingress.tlsSecret=tracey-tls >/dev/null

smoke:
	./scripts/smoke-compose.sh

clean:
	rm -rf bin dist server/public/build
