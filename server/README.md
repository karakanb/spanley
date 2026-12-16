# Tracey Server

The `server/` directory contains the Tracey HTTP server, web UI assets, queue worker, scheduler, and PostgreSQL migrations.

## Prerequisites

- Go 1.27
- Node 24 for frontend asset builds
- PostgreSQL 16 with an isolated development database role that has `CREATEDB`

## Configure and Build

Install frontend dependencies and create a local `.env` file from `.env.example`.

```bash
npm ci
cp -n .env.example .env
```

Set `APP_KEY` and `DATABASE_URL` in `.env`. Build the server binary (`../bin/tracey-server`) and frontend bundle (`public/build`) from the repository root.

```bash
cd ..
make build
```

## Run Server Processes

Run `../bin/tracey-server` from inside `server/` so it loads `.env` and serves `public/build`.

```bash
../bin/tracey-server migrate --force
../bin/tracey-server serve --host 127.0.0.1 --port 8000
```

Background jobs and scheduled maintenance run as separate processes.

```bash
../bin/tracey-server queue:work
../bin/tracey-server schedule:work
```

Check liveness and readiness through `/up`, `/api/v1/health`, or `../bin/tracey-server healthcheck`.

## Tests and Installer Script

Run the test suite from the repository root with `make test`.

The script at `public/install.sh` verifies and installs published public GitHub releases of the CLI using Cosign 3 to `$HOME/.local/bin`. Run it from a trusted checkout and never pipe `curl` to `sh`.

See [../docs/src/content/docs/operations.md](../docs/src/content/docs/operations.md) and [../docs/src/content/docs/development.md](../docs/src/content/docs/development.md) for deployment and development details.
