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

You'll need Docker Compose v2 and `openssl`, but not the source code. Download the Compose file and generate your secrets into a `.env` file. Keep that file: without it, a restart can't open your database.

```bash
mkdir spanley && cd spanley
curl -fsSLO https://raw.githubusercontent.com/karakanb/spanley/v0.0.8/docker-compose.yml
(umask 077 && cat > .env <<EOF
SPANLEY_IMAGE=ghcr.io/karakanb/spanley:v0.0.8
POSTGRES_PASSWORD=$(openssl rand -hex 24)
APP_KEY=base64:$(openssl rand -base64 32)
EOF
)

docker compose pull
docker compose up -d --no-build --wait
```

Compose starts PostgreSQL 16, runs migrations, and boots `server`, `worker`, and `scheduler` on `http://localhost:8000` (bound to `127.0.0.1` by default). Check that it's up:

```bash
curl -fsS http://localhost:8000/up
curl -fsS http://localhost:8000/api/v1/health
```

Open `http://localhost:8000` to create the first workspace and owner account. Once the first workspace exists, public signup closes automatically. *(If you're exposing a fresh instance to the public internet before registering, you can optionally set `SPANLEY_BOOTSTRAP_TOKEN` to lock `/register` behind a secret.)*

## Try the CLI safely

Install the client on macOS or Linux (needs [Cosign 3](https://docs.sigstore.dev/cosign/system_config/installation/) to check its signature) and see what Spanley finds on your machine before uploading anything:

```bash
curl -fsSL https://raw.githubusercontent.com/karakanb/spanley/main/server/public/install.sh | sh -s -- --version 0.0.8
export PATH="$HOME/.local/bin:$PATH"
spanley sources
spanley sync --dry-run
```

> Running `spanley sync` against your default home directory will upload every session it discovers. If you just want to test the pipeline end-to-end without touching your real history, follow the isolated synthetic trace walkthrough in the [Quickstart](https://spanley.dev/docs/quickstart/).

## Deploying for a team

- **Single host**: Pull a published container image (`SPANLEY_IMAGE=ghcr.io/karakanb/spanley:v0.0.8`), put Caddy or Nginx in front for TLS, and set `APP_URL` to your HTTPS origin with `SESSION_SECURE_COOKIE=true`. See [Production deployment](https://spanley.dev/docs/enterprise/).
- **Kubernetes**: Use the Helm chart in [charts/spanley](charts/spanley/README.md) with an external PostgreSQL 16 database and optional S3/R2 storage. See [Kubernetes Deployment](https://spanley.dev/docs/kubernetes/).
- **Workstation rollout**: Install signed client binaries with the installer script above, or roll out via MDM. See [Install the client](https://spanley.dev/docs/clients/).

## Documentation

Read the docs at **[spanley.dev/docs](https://spanley.dev/docs/)**:

- [Overview](https://spanley.dev/docs/) & [Quickstart](https://spanley.dev/docs/quickstart/)
- [Install the client](https://spanley.dev/docs/clients/)
- [Production deployment](https://spanley.dev/docs/enterprise/)
- [Kubernetes](https://spanley.dev/docs/kubernetes/) & [Operations](https://spanley.dev/docs/operations/)
- [Security & Privacy](https://spanley.dev/docs/security/)
- [Releases & Verification](https://spanley.dev/docs/releases/)
- [Sessions](https://spanley.dev/docs/sessions/), [Analytics](https://spanley.dev/docs/analytics/) & [Read API](https://spanley.dev/docs/api/)
- [Local Development](https://spanley.dev/docs/development/)

## A note on privacy

Coding agent traces contain whatever was in the session — prompts, code snippets, file paths, command output, and sometimes secrets that happened to be printed in a terminal. Spanley includes best-effort secret redaction, but you should treat your Spanley database and S3 bucket with the same care as your source code. Within a workspace, all members can view all traces (teams are used for organization and filtering, not access isolation).

## Telemetry

Official releases send a few anonymous events to `events.getbruin.com`, so we can see how many installs are active and which features are used. **This is on by default.** Builds from source send nothing.

- **The daemon** sends its operating system and a hashed machine ID, at most every 3 hours.
- **The server** sends its operating system and a hashed server ID every hour, plus the names of actions such as `device.enrolled` when they happen.

Events never include sessions, prompts, names, email addresses or hostnames. To turn them off, set `SPANLEY_TELEMETRY=false` on the server and run `spanley install-service --no-telemetry` on each machine. Both also honor `DO_NOT_TRACK=1`. See [exactly what is sent](https://spanley.dev/docs/security/#anonymous-telemetry).

## Security

Please report vulnerabilities privately, as described in [SECURITY.md](SECURITY.md).

## License

Apache 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
