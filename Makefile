.PHONY: help dev server-build client-build build migrate seed test lint release-client clean docs-build docs-dev chart-test smoke

SHELL := /bin/bash
VERSION ?= 0.1.0

help:
	@echo "Spanley Monorepo Commands:"
	@echo "  make dev            - Start the development server, queue worker and UI"
	@echo "  make build          - Build production server binary + React assets + client CLI binary"
	@echo "  make test           - Run Go and frontend tests, type checks and lint"
	@echo "  make migrate        - Run PostgreSQL migrations"
	@echo "  make seed           - Seed demo organization, devices, and multi-agent traces"
	@echo "  make release-client - Package client binaries and the Helm chart for VERSION"
	@echo "  make release-pkg    - Build unsigned universal macOS .pkg for VERSION (macOS only)"

dev:
	cd server && npm run dev

migrate:
	cd server && go run . migrate

seed:
	cd server && go run . db:seed

server-build:
	cd server && npm run build && go build -o ../bin/spanley-server .

client-build:
	cd client && CGO_ENABLED=0 go build -ldflags="-s -w -X main.Version=$(VERSION)" -o ../bin/spanley ./cmd/spanley

build: server-build client-build

test:
	cd server && go vet ./... && go test -v ./...
	cd server && npm run types:check && npm run check && npm test
	cd client && go vet ./... && go test -v ./...

release-client:
	./scripts/package.sh $(VERSION)

release-pkg:
	./scripts/package-macos-pkg.sh $(VERSION)

docs-build:
	cd docs && npm ci && npm run build

docs-dev:
	cd docs && npm run dev

chart-test:
	helm lint --strict charts/spanley
	helm template smoke charts/spanley --set ingress.enabled=true,ingress.tlsSecret=spanley-tls >/dev/null

smoke:
	./scripts/smoke-compose.sh

clean:
	rm -rf bin dist server/public/build
