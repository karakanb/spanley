# Spanley Server

The `server/` directory contains the Spanley HTTP server, web UI assets, queue worker, scheduler, and PostgreSQL migrations.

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

Set `APP_KEY` and `DATABASE_URL` in `.env`. Build the server binary (`../bin/spanley-server`) and frontend bundle (`public/build`) from the repository root.

```bash
cd ..
make build
```

## Run Server Processes

Run `../bin/spanley-server` from inside `server/` so it loads `.env` and serves `public/build`.

```bash
../bin/spanley-server migrate --force
../bin/spanley-server serve --host 127.0.0.1 --port 8000
```

Background jobs and scheduled maintenance run as separate processes.

```bash
../bin/spanley-server queue:work
../bin/spanley-server schedule:work
```

Check liveness and readiness through `/up`, `/api/v1/health`, or `../bin/spanley-server healthcheck`.

## Tests and Installer Script

Run the test suite from the repository root with `make test`.

The script at `public/install.sh` verifies a published GitHub release of the CLI with Cosign 3 and installs it to `$HOME/.local/bin`. See [Install the client](https://spanley.dev/docs/clients/).

See [Operations](https://spanley.dev/docs/operations/) and [Development](https://spanley.dev/docs/development/) for deployment and development details.
