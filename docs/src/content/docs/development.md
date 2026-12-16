---
title: Local Development
description: Build and run Tracey natively, run automated tests, build documentation, and validate Helm charts.
---

This guide covers building the Tracey server, web UI, client CLI, documentation site, and Helm chart from a local checkout.

## Install prerequisites

Install these toolchains before building or running tests.

- Go 1.24 or newer for `client/`
- Go 1.27 for `server/`
- Node 24 for `server/` and `docs/`
- PostgreSQL 16 with an isolated local development role that has `CREATEDB` permission
- Docker Compose v2 and `openssl` for container testing
- Helm 3 for chart validation

## Configure the local environment

Install frontend dependencies in `server/` and create `server/.env` from `server/.env.example`.

```bash
cd server
npm ci
cp -n .env.example .env
cd ..
```

Generate a development `APP_KEY` and set `DATABASE_URL` in `server/.env` to point at your local PostgreSQL 16 database.

```bash
echo "APP_KEY=base64:$(openssl rand -base64 32)"
```

## Build and run natively

Build the production server binary (`bin/tracey-server`), compiled React assets (`server/public/build`), and client CLI (`bin/tracey`) from the repository root.

```bash
make build
```

To build only the client CLI binary, run `make client-build`.

Run the compiled server binary from inside `server/` so it resolves local assets and `server/.env`. Apply migrations first.

```bash
(cd server && ../bin/tracey-server migrate)
```

Start the server, queue worker, and scheduler in three separate terminals from the repository root.

```bash
# Terminal 1
cd server && ../bin/tracey-server serve --host 127.0.0.1 --port 8000

# Terminal 2
cd server && ../bin/tracey-server queue:work

# Terminal 3
cd server && ../bin/tracey-server schedule:work
```

Verify the local server responds on loopback.

```bash
curl -fsS http://127.0.0.1:8000/up
curl -fsS http://127.0.0.1:8000/api/v1/health
```

## Run the developer demo stack

For iterative UI and API work, run migrations, seed sample data, and launch the live development server. Seeding creates demo data for local development only and must never be run in production.

```bash
make migrate
make seed
make dev
```

## Run automated tests

Ensure `server/node_modules` is installed via `npm ci`, `server/.env` has valid `APP_KEY` and `DATABASE_URL` values, and PostgreSQL 16 is reachable with a dev role that can create test databases.

```bash
make test
```

`make test` runs `go vet` and `go test -v ./...` in both `server/` and `client/`, plus TypeScript type checks, linting, and frontend tests in `server/`.

## Build documentation and GitHub Pages

Documentation is built with Astro Starlight under `docs/` using Node 24. Run a local preview server or a production build with link checking.

```bash
cd docs
npm ci
npm run dev
```

Build the static site into `docs/dist` and verify internal links.

```bash
make docs-build
```

The build defaults to `DOCS_BASE=/tracey` for GitHub Pages at `https://karakanb.github.io/tracey/`. When deploying to a custom root domain, set `DOCS_BASE=/` and `DOCS_SITE=https://docs.example.com` before running `npm run build`. Once the repository is public and GitHub Pages is configured to deploy from GitHub Actions, pushes to `main` publish automatically.

## Validate charts and release packaging

Validate the Helm chart templates and schemas.

```bash
make chart-test
```

Test cross-compiled client binaries, chart packaging, and `SHA256SUMS` generation locally.

```bash
scripts/package.sh 0.1.0
```

## Build on Windows

The client CLI cross-compiles to `windows-amd64` with `CGO_ENABLED=0` via `make release-client` or `scripts/package.sh 0.1.0`, producing `tracey-0.1.0-windows-amd64.exe`.

```bash
cd client
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags="-s -w -X main.Version=0.1.0" -o ../bin/tracey.exe ./cmd/tracey
```

Server development scripts and `Makefile` targets assume a POSIX shell environment such as WSL2 on Windows. See [Releases and Verification](../releases/) for signing details and platform limitations.
