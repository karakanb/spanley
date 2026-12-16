# Tracey

Tracey collects, indexes, and serves coding agent traces for engineering teams. It pairs a Go workstation CLI and daemon with a PostgreSQL-backed server for searching sessions across `claude_code`, `claude_cowork`, `antigravity`, `codex`, and `opencode`.

## Run Locally with Docker Compose

Local evaluation requires Docker Compose v2, `openssl`, and a checkout of this repository. Generate and persist the required secrets in a password manager or secret store before starting the stack.

```bash
export POSTGRES_PASSWORD=$(openssl rand -hex 24)
export APP_KEY="base64:$(openssl rand -base64 32)"
export TRACEY_BOOTSTRAP_TOKEN=$(openssl rand -hex 32)
docker compose build server
docker compose up -d --no-build --wait
```

Docker Compose runs `postgres:16`, executes a one-shot `migrate` container, and starts `server`, `worker`, and `scheduler`. By default `APP_URL` is `http://localhost:8000` and the server binds to `127.0.0.1:8000`. Verify readiness with the health endpoints.

```bash
curl -fsS http://localhost:8000/up
curl -fsS http://localhost:8000/api/v1/health
```

Open `http://localhost:8000/register` and create the first workspace owner using `TRACEY_BOOTSTRAP_TOKEN`. Unset `TRACEY_BOOTSTRAP_TOKEN` and recreate the containers afterward so signup remains closed.

```bash
unset TRACEY_BOOTSTRAP_TOKEN
docker compose up -d --no-build --force-recreate server worker scheduler
```

## Inspect Local Sources and Dry-Run

Build the Go 1.24 or newer client binary from the repository root and inspect local agent trace files before sending any data. Running a live sync against your default home directory uploads every discovered session on the workstation, so start with `sources` and `--dry-run` to prevent unintentional bulk uploads. To test end-to-end ingestion safely with an isolated synthetic trace, follow [Quickstart](docs/src/content/docs/quickstart.md).

```bash
make client-build
./bin/tracey sources
./bin/tracey sync --dry-run
```

## Deploy and Distribute

- **Container image** Set `TRACEY_IMAGE=ghcr.io/karakanb/tracey:v0.1.0` (example tag) for a published release, run `docker compose pull server postgres`, and start with `docker compose up -d --no-build --wait`. Set `APP_URL` to your HTTPS origin and `SESSION_SECURE_COOKIE=true` for remote deployments.
- **Kubernetes** Deploy `server`, `worker`, `scheduler`, and a pre-upgrade migration job with the Helm chart in [charts/tracey/](charts/tracey/README.md).
- **Client installer** After a public release is published, verify and install the CLI to `$HOME/.local/bin` from a trusted checkout using Cosign 3 with `sh server/public/install.sh --version 0.1.0` (example version). Never pipe `curl` to `sh`.

## Documentation

Source documentation lives in [docs/src/content/docs/](docs/src/content/docs/index.md) and will publish to `https://karakanb.github.io/tracey/` once GitHub Pages is enabled.

- [Overview](docs/src/content/docs/index.md) and [Quickstart](docs/src/content/docs/quickstart.md)
- [Client CLI and Daemon](docs/src/content/docs/clients.md)
- [Enterprise Enrollment and MDM](docs/src/content/docs/enterprise.md)
- [Kubernetes Deployment](docs/src/content/docs/kubernetes.md) and [Operations](docs/src/content/docs/operations.md)
- [Security](docs/src/content/docs/security.md), [Releases](docs/src/content/docs/releases.md), and [Development](docs/src/content/docs/development.md)

## Privacy

Agent traces may contain raw prompts, source code, tool output, file paths, and credentials. Secret masking is best effort. Every member of a workspace can view all traces in that workspace, and teams act as organizational filters.

## License

Tracey is licensed under the Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE) for terms and attribution notices.
