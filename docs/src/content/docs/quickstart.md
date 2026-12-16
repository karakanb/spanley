---
title: Quickstart
description: Start Tracey locally with Docker Compose and verify end-to-end sync using a synthetic Codex trace.
---

This guide starts a local Tracey stack from a trusted checkout and verifies ingestion with a synthetic Codex session isolated from your real workstation history. Private rehearsal assets in the repository are for automated tests only.

## Prerequisites

Install Docker Compose v2, `openssl`, and the Go toolchain required by `make client-build`. Clone a trusted checkout of `github.com/karakanb/tracey` on the `main` branch.

## Start the Stack with Docker Compose

Generate random secrets for PostgreSQL, application encryption, and initial owner registration. Save these values in a restricted `.env` file or secret manager so restarts preserve the database password and encryption key.

```bash
export POSTGRES_PASSWORD=$(openssl rand -hex 24)
export APP_KEY="base64:$(openssl rand -base64 32)"
export TRACEY_BOOTSTRAP_TOKEN=$(openssl rand -hex 32)
```

Build the server image and start the stack.

```bash
docker compose build server
docker compose up -d --no-build --wait
```

Compose starts `postgres` (PostgreSQL 16), runs the one-shot `migrate` service, and then starts `server`, `worker`, and `scheduler`. By default, `APP_URL` is `http://localhost:8000` and the server binds to `127.0.0.1:8000`.

When a published container image is available (using `v0.1.0` as an example tag), you can pull and run it directly.

```bash
export TRACEY_IMAGE=ghcr.io/karakanb/tracey:v0.1.0
docker compose pull server postgres
docker compose up -d --no-build --wait
```

Verify both health endpoints return success.

```bash
curl -fsS http://localhost:8000/up
curl -fsS http://localhost:8000/api/v1/health
```

## Register the First Owner

Tracey ships with no default production credentials and runs no production database seeding. Open `http://localhost:8000/register` in your browser, submit your name, email, password, organization name, and the `TRACEY_BOOTSTRAP_TOKEN` value.

After the first workspace is created, signup closes automatically. Remove `TRACEY_BOOTSTRAP_TOKEN` from your shell and `.env` file, then recreate the services.

```bash
unset TRACEY_BOOTSTRAP_TOKEN
docker compose up -d --no-build --wait
```

## Build the Client Binary

Build the CLI from your trusted checkout and check the binary version.

```bash
make client-build
./bin/tracey version
```

## Sync a Synthetic Codex Trace

Real coding agent traces may contain raw prompts, source code, tool output, file paths, and credentials, and secret masking is best effort. Isolate `HOME`, `TRACEY_CONFIG`, and `TRACEY_STATE` inside a temporary folder so this test never reads your real agent logs or modifies your real workstation configuration.

```bash
export DEMO_DIR=$(mktemp -d)
export TRACEY_CONFIG="$DEMO_DIR/config.json"
export TRACEY_STATE="$DEMO_DIR/state.json"
mkdir -p "$DEMO_DIR/.codex/sessions/2026/01/01"

NOW=$(date -u +%Y-%m-%dT%H:%M:%SZ)
cat <<EOF > "$DEMO_DIR/.codex/sessions/2026/01/01/rollout-demo.jsonl"
{"timestamp":"$NOW","type":"session_meta","payload":{"id":"demo-codex-001","cwd":"/tmp/demo"}}
{"timestamp":"$NOW","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Summarize the quickstart check."}]}}
{"timestamp":"$NOW","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Quickstart check succeeded."}]}}
EOF
```

Authenticate the test device against the local server without launching a browser automatically.

```bash
HOME="$DEMO_DIR" ./bin/tracey login --server http://localhost:8000 --no-browser
```

Open the verification URL printed by the CLI, sign in as the owner, and approve the device. The CLI writes scoped credentials to `$TRACEY_CONFIG` with mode `0600`.

Inspect discovered sources, run a dry run, and then upload the synthetic trace.

```bash
HOME="$DEMO_DIR" ./bin/tracey sources
HOME="$DEMO_DIR" ./bin/tracey sync --agents codex --dry-run
HOME="$DEMO_DIR" ./bin/tracey sync --agents codex
HOME="$DEMO_DIR" ./bin/tracey status
```

Confirm that `tracey sync` reports one synced session, `tracey status` reports a `HEALTHY` connection, and the `demo-codex-001` session appears on the dashboard at `http://localhost:8000`.

## Clean Up

Removing Docker Compose volumes permanently destroys the PostgreSQL database along with all stored traces, user accounts, and device registrations. Reserve volume-wiping resets strictly for disposable local evaluation environments.

```bash
rm -r "${DEMO_DIR:?}"
unset DEMO_DIR TRACEY_CONFIG TRACEY_STATE
docker compose down -v
```

## Next Steps

Continue to [Workstation Clients](../clients/) for persistent daemon setup, [Enterprise Deployment](../enterprise/) for TLS and identity configuration, or [Security](../security/) for the scope and trust model.
