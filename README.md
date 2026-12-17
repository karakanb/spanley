# Spanley

Self-hosted session history, transcript search, and spend tracking for coding agents.

When an engineering team uses Claude Code, Codex, Antigravity, OpenCode, or Claude Cowork, every session stays buried in local JSONL or SQLite files on individual laptops. Spanley runs a lightweight Go daemon on developer machines and syncs those traces to a PostgreSQL-backed server you control — so you can search past sessions, inspect tool calls, and see where token spend actually goes.

![Spanley Overview Dashboard](docs/src/assets/screenshots/dashboard.png)

## What you get

- **Multi-agent collection** — Works out of the box with `claude_code`, `claude_cowork`, `antigravity`, `codex`, and `opencode`.
- **Searchable transcripts** — Browse sessions by agent, repo, branch, model, or teammate, and inspect prompts, responses, and raw events.
- **Token & cost visibility** — Track daily activity, cached vs. uncached tokens, tool calls, and estimated spend across agents and models.
- **Fleet management** — Onboard laptops with browser device login or headless enrollment tokens (including Jamf Pro MDM), scope device permissions, pause collection, or run allowlisted remote actions.
- **Self-hosted by default** — Single Go binary + PostgreSQL 16, optional S3/R2 payload offloading, Docker Compose for single-host setups, and a Helm chart for Kubernetes.

### Sessions & transcripts

![Spanley Sessions List](docs/src/assets/screenshots/sessions.png)

### Usage & spend analytics

![Spanley Analytics](docs/src/assets/screenshots/analytics.png)

### Enrolled devices

![Spanley Devices](docs/src/assets/screenshots/devices.png)

## Quick start (Docker Compose)

You'll need Docker Compose v2 and `openssl`. Generate the secrets first and keep them somewhere safe (like a `.env` file or password manager) so restarts don't lock you out of your database:

```bash
export POSTGRES_PASSWORD=$(openssl rand -hex 24)
export APP_KEY="base64:$(openssl rand -base64 32)"
export SPANLEY_BOOTSTRAP_TOKEN=$(openssl rand -hex 32)

docker compose build server
docker compose up -d --no-build --wait
```

Compose starts PostgreSQL 16, runs migrations, and boots `server`, `worker`, and `scheduler` on `http://localhost:8000` (bound to `127.0.0.1` by default). Check that it's up:

```bash
curl -fsS http://localhost:8000/up
curl -fsS http://localhost:8000/api/v1/health
```

Open `http://localhost:8000/register` and create the first workspace owner using `SPANLEY_BOOTSTRAP_TOKEN`. Once that's done, signup closes automatically — unset the bootstrap token and recreate the app containers:

```bash
unset SPANLEY_BOOTSTRAP_TOKEN
docker compose up -d --no-build --force-recreate server worker scheduler
```

## Try the CLI safely

Build the client binary (requires Go 1.24+) and see what Spanley finds on your machine before uploading anything:

```bash
make client-build
./bin/spanley sources
./bin/spanley sync --dry-run
```

> Running `spanley sync` against your default home directory will upload every session it discovers. If you just want to test the pipeline end-to-end without touching your real history, follow the isolated synthetic trace walkthrough in the [Quickstart](docs/src/content/docs/docs/quickstart.md).

## Deploying for a team

- **Single host**: Pull a published container image (`SPANLEY_IMAGE=ghcr.io/karakanb/spanley:v0.1.0`), put Caddy or Nginx in front for TLS, and set `APP_URL` to your HTTPS origin with `SESSION_SECURE_COOKIE=true`. See [Enterprise Deployment](docs/src/content/docs/docs/enterprise.md).
- **Kubernetes**: Use the Helm chart in [charts/spanley](charts/spanley/README.md) with an external PostgreSQL 16 database and optional S3/R2 storage. See [Kubernetes Deployment](docs/src/content/docs/docs/kubernetes.md).
- **Workstation rollout**: Install signed client binaries with `sh server/public/install.sh --version 0.1.0` (requires Cosign 3), or roll out via MDM. See [Workstation Clients](docs/src/content/docs/docs/clients.md).

## Documentation

Full docs live in [docs/src/content/docs/docs/](docs/src/content/docs/docs/index.md) (published at `https://spanley.dev/docs/`):

- [Overview](docs/src/content/docs/docs/index.md) & [Quickstart](docs/src/content/docs/docs/quickstart.md)
- [Workstation Clients](docs/src/content/docs/docs/clients.md)
- [Enterprise Deployment](docs/src/content/docs/docs/enterprise.md)
- [Kubernetes](docs/src/content/docs/docs/kubernetes.md) & [Operations](docs/src/content/docs/docs/operations.md)
- [Security & Privacy](docs/src/content/docs/docs/security.md)
- [Releases & Verification](docs/src/content/docs/docs/releases.md)
- [Local Development](docs/src/content/docs/docs/development.md)

## A note on privacy

Coding agent traces contain whatever was in the session — prompts, code snippets, file paths, command output, and sometimes secrets that happened to be printed in a terminal. Spanley includes best-effort secret redaction, but you should treat your Spanley database and S3 bucket with the same care as your source code. Within a workspace, all members can view all traces (teams are used for organization and filtering, not access isolation).

## License

Apache 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
