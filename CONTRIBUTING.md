# Contributing to Spanley

Spanley is licensed under Apache-2.0 and accepts pull requests against `main`.

## Prerequisites

- Go 1.27 for `server/` and Go 1.24 or newer for `client/`
- Node 24 for the web UI and `docs/`
- PostgreSQL 16 with an isolated local development role that has `createdb`
- Docker Compose v2 and Helm for container and chart checks

## Local setup

Copy `server/.env.example` to `server/.env`, set `DATABASE_URL` to your local PostgreSQL database, and generate `APP_KEY` with `openssl`.

```bash
export APP_KEY="base64:$(openssl rand -base64 32)"
(cd server && npm ci)
```

## Build and verify

Run the full build and test suite before opening a pull request.

```bash
make build
make test
```

`make build` produces `bin/spanley`, `bin/spanley-server`, and `server/public/build`. Start the compiled server from `server/` with `../bin/spanley-server serve`.

Run the additional checks that match the files you changed.

```bash
make docs-build
make chart-test
make smoke
./scripts/package.sh 0.1.0
```

- `make docs-build` installs `docs/` dependencies and verifies Astro Starlight links into `docs/dist` using `DOCS_SITE=https://spanley.dev` and `DOCS_BASE=/` by default.
- `make chart-test` runs `helm lint --strict` and renders `charts/spanley`.
- `make smoke` builds the server container, runs migrations, checks `/up`, `/register`, and `/api/v1/health`, and verifies non-root execution.

## Pull request guidelines

- Keep changes focused and include tests for server, client, or chart behavior.
- Never commit `.env` files, default credentials, or production database seeding.
- Treat agent traces as sensitive data that may hold prompts, source code, tool output, or credentials, and preserve strict HTTPS enforcement and redirect rejection in `client/`.
- Report security issues privately once GitHub private vulnerability reporting is enabled on the repository.
