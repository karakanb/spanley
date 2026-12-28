---
title: Quickstart
description: Run Spanley on your own machine and sync a sample session, in about ten minutes and without touching your real agent history.
---

By the end you'll have a local server, a connected device and one session open in the web app. The session is a made-up Codex conversation in a temporary folder, so nothing from your real history is uploaded.

## What you need

- Docker Compose v2
- `openssl`
- [Cosign 3](https://docs.sigstore.dev/cosign/system_config/installation/), which checks the client's signature (`brew install cosign` on macOS)

You don't need the source code. Windows users can follow along in WSL2.

## 1. Start the server stack

Make a folder, download the Compose file, and generate secrets for PostgreSQL and app encryption:

```bash
mkdir spanley && cd spanley
curl -fsSLO https://raw.githubusercontent.com/karakanb/spanley/v0.0.9/docker-compose.yml
(umask 077 && cat > .env <<EOF
SPANLEY_IMAGE=ghcr.io/karakanb/spanley:v0.0.9
POSTGRES_PASSWORD=$(openssl rand -hex 24)
APP_KEY=base64:$(openssl rand -base64 32)
EOF
)
```

Keep `.env` if you plan to keep this instance: without it, the database can't be opened again. Then start everything from the same folder:

```bash
docker compose pull
docker compose up -d --no-build --wait
```

Compose starts `postgres` (PostgreSQL 16), runs a one-shot `migrate` container, and starts `server`, `worker`, and `scheduler`. By default, `server` listens on `127.0.0.1:8000` with `APP_URL=http://localhost:8000`.

Confirm the server is healthy:

```bash
curl -fsS http://localhost:8000/up
curl -fsS http://localhost:8000/api/v1/health
```

## 2. Create the first workspace owner

Spanley has no default admin account and doesn't seed production data. Open `http://localhost:8000` (which redirects to `/register` on an empty database) and create your owner account and organization.

Once that first workspace exists, public registration closes automatically. *(On public-internet installs, you can optionally set `SPANLEY_BOOTSTRAP_TOKEN` to require a setup token on `/register`.)*

## 3. Install the CLI

```bash
curl -fsSL https://raw.githubusercontent.com/karakanb/spanley/main/server/public/install.sh | sh -s -- --version 0.0.9
export PATH="$HOME/.local/bin:$PATH"
spanley version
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
HOME="$DEMO_DIR" spanley login --server http://localhost:8000 --no-browser
```

Open the URL it prints, sign in, and click **Approve**. The CLI writes the device token to `$SPANLEY_CONFIG` (`0600`).

Now inspect what it sees, run a dry run, and push the trace:

```bash
HOME="$DEMO_DIR" spanley sources
HOME="$DEMO_DIR" spanley sync --agents codex --dry-run
HOME="$DEMO_DIR" spanley sync --agents codex
HOME="$DEMO_DIR" spanley status
```

You should see one synced session, `HEALTHY` in `spanley status`, and `demo-codex-001` waiting for you at `http://localhost:8000/sessions`.

## 5. Tear down when you're done

> `docker compose down -v` deletes the PostgreSQL volume and everything in it. Only run `-v` on disposable local setups.

```bash
rm -r "${DEMO_DIR:?}"
unset DEMO_DIR SPANLEY_CONFIG SPANLEY_STATE
docker compose down -v
cd .. && rm -r spanley
```

The client stays in `~/.local/bin/spanley`. Delete that file if you don't need it.

## Next steps

- See [how it works](../how-it-works/) behind the scenes.
- Connect your real agent history in [Install the client](../clients/).
- Plan a [rollout to your team](../rollout/).
