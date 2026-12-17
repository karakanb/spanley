---
title: Quickstart
description: Run Spanley locally with Docker Compose and test end-to-end ingestion with a synthetic Codex session.
---

This walkthrough gets a local Spanley stack running with Docker Compose and syncs a throwaway synthetic trace so you can verify everything works without touching your real coding agent history.

## What you need

- Docker Compose v2
- `openssl`
- Go 1.24+ (for building the client CLI)
- A local checkout of `github.com/karakanb/spanley`

## 1. Start the server stack

Generate secrets for PostgreSQL, app encryption, and first-owner signup. Save them in a local `.env` file or secret manager if you plan to keep this instance around across restarts.

```bash
export POSTGRES_PASSWORD=$(openssl rand -hex 24)
export APP_KEY="base64:$(openssl rand -base64 32)"
export SPANLEY_BOOTSTRAP_TOKEN=$(openssl rand -hex 32)
```

Build the server image and bring up the stack:

```bash
docker compose build server
docker compose up -d --no-build --wait
```

Compose starts `postgres` (PostgreSQL 16), runs a one-shot `migrate` container, and starts `server`, `worker`, and `scheduler`. By default, `server` listens on `127.0.0.1:8000` with `APP_URL=http://localhost:8000`.

If you'd rather pull a published container image instead of building locally:

```bash
export SPANLEY_IMAGE=ghcr.io/karakanb/spanley:v0.1.0
docker compose pull server postgres
docker compose up -d --no-build --wait
```

Confirm the server is healthy:

```bash
curl -fsS http://localhost:8000/up
curl -fsS http://localhost:8000/api/v1/health
```

## 2. Create the first workspace owner

Spanley has no default admin account and doesn't seed production data. Open `http://localhost:8000/register`, fill in your details and organization name, and paste in your `SPANLEY_BOOTSTRAP_TOKEN`.

Once that first workspace exists, public registration closes automatically. Clear `SPANLEY_BOOTSTRAP_TOKEN` from your shell (and `.env`, if you put it there) and recreate the containers so the token isn't sitting in their environment:

```bash
unset SPANLEY_BOOTSTRAP_TOKEN
docker compose up -d --no-build --force-recreate server worker scheduler
```

## 3. Build the CLI

```bash
make client-build
./bin/spanley version
```

## 4. Sync a synthetic test trace

Pointing `spanley sync` at your real home directory will upload every local agent session it finds. To test the pipeline cleanly first, isolate `HOME`, `SPANLEY_CONFIG`, and `SPANLEY_STATE` in a temp directory and drop in a small synthetic Codex session:

```bash
export DEMO_DIR=$(mktemp -d)
export SPANLEY_CONFIG="$DEMO_DIR/config.json"
export SPANLEY_STATE="$DEMO_DIR/state.json"
mkdir -p "$DEMO_DIR/.codex/sessions/2026/01/01"

NOW=$(date -u +%Y-%m-%dT%H:%M:%SZ)
cat <<EOF > "$DEMO_DIR/.codex/sessions/2026/01/01/rollout-demo.jsonl"
{"timestamp":"$NOW","type":"session_meta","payload":{"id":"demo-codex-001","cwd":"/tmp/demo"}}
{"timestamp":"$NOW","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Summarize the quickstart check."}]}}
{"timestamp":"$NOW","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Quickstart check succeeded."}]}}
EOF
```

Log the test device in against your local server:

```bash
HOME="$DEMO_DIR" ./bin/spanley login --server http://localhost:8000 --no-browser
```

Open the URL it prints, sign in, and click **Approve**. The CLI writes the device token to `$SPANLEY_CONFIG` (`0600`).

Now inspect what it sees, run a dry run, and push the trace:

```bash
HOME="$DEMO_DIR" ./bin/spanley sources
HOME="$DEMO_DIR" ./bin/spanley sync --agents codex --dry-run
HOME="$DEMO_DIR" ./bin/spanley sync --agents codex
HOME="$DEMO_DIR" ./bin/spanley status
```

You should see one synced session, `HEALTHY` in `spanley status`, and `demo-codex-001` waiting for you at `http://localhost:8000/sessions`.

## 5. Tear down when you're done

> `docker compose down -v` deletes the PostgreSQL volume and everything in it. Only run `-v` on disposable local setups.

```bash
rm -r "${DEMO_DIR:?}"
unset DEMO_DIR SPANLEY_CONFIG SPANLEY_STATE
docker compose down -v
```

## Next steps

- Set up the background daemon on your actual machine in [Workstation Clients](../clients/).
- Put Spanley behind HTTPS for your team in [Enterprise Deployment](../enterprise/).
- Read the [Security & Privacy](../security/) page before rolling it out broadly.
