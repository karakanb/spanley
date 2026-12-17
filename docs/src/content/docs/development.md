---
title: Local Development
description: Build and run Tracey natively, seed demo data, run tests, and build the docs site.
---

## Prerequisites

- **Go 1.24+** for `client/` and **Go 1.27** for `server/`
- **Node 24** for `server/` and `docs/`
- **PostgreSQL 16** with a local dev role that has `CREATEDB` permission (used by tests)
- **Docker Compose v2** and `openssl` (for container smoke tests)
- **Helm 3** (for chart validation)

## Setup

Install frontend dependencies and copy the example env file:

```bash
cd server
npm ci
cp -n .env.example .env
cd ..
```

Generate a dev `APP_KEY` and set `DATABASE_URL` in `server/.env` to your local PostgreSQL 16 database:

```bash
echo "APP_KEY=base64:$(openssl rand -base64 32)"
```

## Running the dev stack (with demo data)

For UI and API work, run migrations, seed the Acme Engineering demo workspace, and start the dev server with hot reload:

```bash
make migrate
make seed
make dev
```

Demo seeding is strictly for local development (it's disabled in production).

## Building and running production binaries locally

Build the server binary (`bin/tracey-server`), frontend bundle (`server/public/build`), and client CLI (`bin/tracey`):

```bash
make build          # everything
make client-build   # client CLI only
```

Run migrations and start the three server processes from inside `server/` so they pick up `server/.env` and local assets:

```bash
(cd server && ../bin/tracey-server migrate)

# Terminal 1
cd server && ../bin/tracey-server serve --host 127.0.0.1 --port 8000

# Terminal 2
cd server && ../bin/tracey-server queue:work

# Terminal 3
cd server && ../bin/tracey-server schedule:work
```

Check health:

```bash
curl -fsS http://127.0.0.1:8000/up
curl -fsS http://127.0.0.1:8000/api/v1/health
```

## Tests, charts, and packaging

```bash
make test                # Go vet/tests (server + client), TS check, lint, frontend tests
make chart-test          # helm lint --strict + template smoke test
scripts/package.sh 0.1.0 # cross-compile client binaries, package chart, generate SHA256SUMS
```

Make sure `server/node_modules` is installed, `server/.env` has valid `APP_KEY` and `DATABASE_URL`, and Postgres is reachable before running `make test`.

## Docs site

The docs are built with Astro Starlight in `docs/`:

```bash
cd docs && npm ci && npm run dev   # local preview
make docs-build                    # production build + link check into docs/dist
```

Builds default to `DOCS_BASE=/tracey` for GitHub Pages (`https://karakanb.github.io/tracey/`). For a custom root domain, set `DOCS_BASE=/` and `DOCS_SITE=https://docs.example.com` before building.

## Cross-compiling for Windows

The client CLI cross-compiles cleanly to `windows-amd64` with `CGO_ENABLED=0`:

```bash
cd client
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags="-s -w -X main.Version=0.1.0" -o ../bin/tracey.exe ./cmd/tracey
```

Server dev scripts and `Makefile` targets expect a POSIX shell (use WSL2 on Windows).
