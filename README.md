# Tracey

**Open-source coding agent trace collection, observability, and analytics platform for engineering organizations.**

Tracey pairs a lightweight, zero-CGO **Go daemon** running on employee laptops with a high-throughput, multi-tenant **Laravel Go** + **Inertia / React (shadcn/ui dark mode)** + **PostgreSQL** central server.

It incrementally collects raw traces across all five major coding agent runtimes:
- **Claude Code** (`~/.claude/projects/*/*.jsonl`)
- **Claude Cowork** (`~/Library/Application Support/Claude/local-agent-mode-sessions/...` & Linux/Windows equivalents)
- **Antigravity** (`~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl`)
- **OpenAI Codex** (`~/.codex/sessions/**/*.jsonl` & `archived_sessions`)
- **OpenCode** (`~/.local/share/opencode/opencode.db` SQLite WAL read-only)

---

## Key Features

- **Incremental, Resumable Collection**: Byte-offset tracking for JSONL logs and `(time_updated, id)` watermarks for OpenCode SQLite, persisted atomically in `~/.local/share/tracey/state.json`. Idempotent server deduplication by `(trace_session_id, event_key)`.
- **Client-Side Secret Redaction**: Masks API keys (`sk-ant-`, `sk-`, `ghp_`, `AKIA`, bearer tokens, PEM private keys) before traces ever leave the employee device.
- **Single-Org Self-Hosting + Multi-Tenant SaaS Mode**: Starts in single-organization mode by default (`TRACEY_MULTI_TENANT=false`) for frictionless self-hosting, or flip `TRACEY_MULTI_TENANT=true` to operate a multi-tenant hosted platform with strict tenant isolation.
- **Pluggable Trace Storage (PostgreSQL + Optional S3)**: Starts with zero-dependency inline PostgreSQL `JSONB` payloads; switch any organization to S3-compatible object storage (AWS S3, Cloudflare R2, MinIO) and offload historical payloads with one click — transparent reads across both.
- **Built for 500-Person Rollouts**:
  - **Single-Command Developer Login**: `tracey login --server https://tracey.yourcompany.com` (OAuth 2.0 Device Flow with Google Workspace SSO + scoped credential approval).
  - **Zero-Touch MDM Enrollment**: Generate scoped Enrollment Tokens (`tracey_enr_...`) and push `deploy/mdm/jamf-enroll.sh` via Jamf Pro, Kandji, or Microsoft Intune. Automatically links devices to employees by `git config user.email`.
  - **Google Workspace Directory Sync**: Import employees and engineering Google Groups directly into Tracey teams.
  - **Audited Remote Device Actions**: Scoped (`command:exec`), allowlisted remote actions (`diagnostics`, `sync_now`, `list_sources`, `pause`, `resume`) pushed on daemon heartbeat and logged in the security audit trail.
- **Deep Trace Explorer, Analytics & Exports**: Filter by agent, repo, branch, contributor, device, or storage backend; inspect raw JSON payloads and exact local origin paths; export as **JSON**, **JSONL**, **Markdown**, or **CSV**.

---

## Repository Structure

```text
tracey/
├── server/          # Laravel Go application (Inertia v3 + React 19 + Tailwind v4 + shadcn/ui + PostgreSQL)
├── client/          # Cross-platform Go daemon & CLI (`tracey`, pure Go, zero CGO)
├── deploy/          # Dockerfile, MDM rollout scripts (Jamf/Kandji/Intune)
├── docs/            # Enterprise 500-person rollout guide & architecture docs
├── docker-compose.yml
├── Makefile
├── LICENSE          # Functional Source License 1.1 (Apache 2.0 Future License)
├── CONTRIBUTING.md
└── SECURITY.md
```

---

## Quick Start (Local Development)

### Prerequisites
- Go 1.27+ (for `server/`) and Go 1.24+ (for `client/`)
- Node.js 22+
- PostgreSQL 16+

### 1. Start the Tracey Server

```bash
# Create the database
createdb tracey

# Configure environment
cp server/.env.example server/.env
# Edit DATABASE_URL in server/.env if needed

# Run migrations and seed demo data (creates admin@tracey.dev / password123)
cd server
go run . migrate --seed

# Build frontend & start server
npm install
npm run build
go run . serve

# In two more terminals: the queue worker and the scheduler. The scheduler queues a job every hour
# that fetches model prices from https://models.dev and re-prices stored sessions when they change.
go run . queue:work
go run . schedule:work
```

Spend estimates use models.dev list prices (`go run . pricing:refresh` fetches them and re-prices everything
right away). Models models.dev doesn't list are counted at $0.

Visit `http://localhost:8000` and sign in with:
- **Email**: `admin@tracey.dev`
- **Password**: `password123`

For live hot-reloading during development, run `cd server && npm run dev` (or `laravel dev`).

### 2. Build & Run the Tracey Client Daemon

```bash
make client-build

# Inspect coding agent trace sources discovered on your machine
./bin/tracey sources

# Single-command browser-approved device login
./bin/tracey login --server http://localhost:8000

# Run a single incremental sync pass
./bin/tracey sync

# Or install as a background macOS launchd / Linux systemd service
./bin/tracey install-service
```

### Sync and recovery

Use the final server URL for login and enrollment. The CLI rejects HTTP redirects. Use HTTPS outside local development.

- `tracey sync --dry-run` parses locally without uploading or modifying checkpoints. For uploads, `--agents codex,opencode` can narrow the configured list. The server rejects the whole batch if an agent is outside the device or organization policy.
- `tracey sync --max-events 100` processes up to 100 events per source per pass. Both OpenCode schemas share one database limit. The next pass resumes at the saved checkpoint. JSONL discovery skips symlinked files. Lines over 64 MiB stop collection with an error and the cursor stays before the line.
- The daemon and CLI share an exclusive lock during each real sync. A checkpoint is bound to the server URL and organization ID. Existing unbound checkpoints adopt the destination on their first saved sync after upgrade.
- When switching destinations, choose a separate file with `--state` or `TRACEY_STATE` for both the CLI and daemon. **A new checkpoint uploads matching local history to that destination.** Check the selected sources first.

---

## Self-Hosting with Docker Compose

```bash
export APP_KEY="base64:$(openssl rand -base64 32)"
export APP_URL="https://tracey.yourcompany.com"
# Generate these once for a new installation and save them in your secret manager.
export POSTGRES_PASSWORD="$(openssl rand -hex 32)"
export TRACEY_BOOTSTRAP_TOKEN="$(openssl rand -hex 32)"
# Set RESEND_API_KEY and MAIL_FROM_ADDRESS for invitation verification.

# PostgreSQL + Tracey server
docker compose up -d --build

# Or with optional local MinIO. Set separate AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY first.
docker compose --profile s3 up -d --build
```

---

Open `/register` to create the first workspace with the setup token. Remove the token after setup. Later accounts require invitations, directory provisioning or an explicitly approved Google Workspace domain. The default Compose network keeps PostgreSQL internal. Existing databases retain their original password until an operator rotates it.

### Upgrading an existing installation

Back up PostgreSQL and keep the existing `APP_KEY`. Review retention settings before starting the scheduler. Stop old workers, deploy the new server and run `go run . migrate --force` (Compose runs migrations on startup). Restart the worker and scheduler with the same key and storage configuration. Upgrade clients after the server.

- The migration encrypts stored Google credentials, cancels unfinished plaintext device approvals, clears unverified password-only email flags and repairs invalid tenant/team references. Users with unfinished approvals should run `tracey login` again. Review existing memberships and rotate previously exposed credentials. Historical uploads and usage totals are not rewritten.
- Every minute, a queued job removes whole sessions past each organization's inactivity window (default 90 days), retries object deletions and offloads newly staged S3 data. Data remains readable in PostgreSQL until the object upload succeeds. Configure object-store lifecycle rules for noncurrent versions and backups.
- The normal ingest route accepts up to 250 events and 8 MiB. The client sends a single large event to `/api/v1/ingest/large` with a 64 MiB limit. Both limits include the JSON envelope and apply before and after decompression. Larger events remain unacknowledged. Configure your reverse proxy accordingly.
- Analytics use inclusive UTC calendar days. Session counts represent distinct sessions with activity in the selected window.

## Enterprise 500-Person Rollout

See [docs/enterprise-rollout.md](docs/enterprise-rollout.md) for the complete blueprint covering:
1. Google Workspace SSO + Admin Directory group sync
2. Scoped MDM enrollment tokens & Jamf Pro / Kandji / Intune deployment
3. S3 / Cloudflare R2 trace payload offloading & retention policies
4. Security scoping (`ingest:write`, `config:read`, `command:exec`) & audit logging

---

## License

Tracey is licensed under the **Functional Source License, Version 1.1, Apache 2.0 Future License (FSL-1.1-Apache-2.0)** — see [LICENSE](LICENSE).

- Organizations are explicitly permitted to self-host, modify, and operate Tracey internally for their employees and contractors.
- Building a competing commercial product or hosted service from Tracey is prohibited until each release converts to **Apache 2.0** two years after publication.
