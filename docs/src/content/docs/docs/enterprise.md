---
title: Enterprise Deployment
description: Run Spanley in production behind Caddy, connect external PostgreSQL and S3 storage, and set up Google Workspace SSO and offboarding.
---

For most teams, a single VM running Docker Compose behind Caddy is the simplest way to run Spanley in production. As volume grows, move PostgreSQL and raw trace payloads to managed Postgres + S3/R2, or switch to the [Kubernetes Helm chart](../kubernetes/).

## Single-host Docker Compose behind Caddy

Keep `docker-compose.yml` bound to loopback (`BIND_ADDRESS=127.0.0.1`, `PORT=8000` — both are the defaults) so the app isn't exposed directly to the internet. Put your production config in a `0600` `.env` file:

```bash
APP_URL=https://spanley.example.com
SESSION_SECURE_COOKIE=true
SPANLEY_MULTI_TENANT=false
POSTGRES_PASSWORD=REPLACE_WITH_OPENSSL_HEX_24
APP_KEY=base64:REPLACE_WITH_OPENSSL_BASE64_32
# Optional: require a setup token on /register when exposing a fresh instance publicly
# SPANLEY_BOOTSTRAP_TOKEN=REPLACE_WITH_OPENSSL_HEX_32
```

Point Caddy at `127.0.0.1:8000` for automatic TLS:

```text
spanley.example.com {
    reverse_proxy 127.0.0.1:8000
}
```

Start the stack (either build locally or pull a tagged image from GHCR):

```bash
# Build from source
docker compose build server
docker compose up -d --no-build --wait

# Or pull a published image
export SPANLEY_IMAGE=ghcr.io/karakanb/spanley:v0.1.0
docker compose pull server postgres
docker compose up -d --no-build --wait
```

Open `https://spanley.example.com` to create the first workspace and owner account. Signup closes automatically afterward. *(If you set `SPANLEY_BOOTSTRAP_TOKEN`, you can remove it from `.env` and recreate the containers once setup is complete.)*

Verify TLS and health from outside:

```bash
curl -fsS https://spanley.example.com/up
curl -fsS https://spanley.example.com/api/v1/health
```

## External PostgreSQL and S3 storage

The bundled `docker-compose.yml` runs its own `postgres:16` container and ignores `DATABASE_URL`. To use a managed PostgreSQL 16 database (RDS, Cloud SQL, Neon, etc.), run the server binary directly or deploy with the [Helm chart](../kubernetes/) and set `DATABASE_URL` with `sslmode=verify-full`. If you have read replicas, configure `DB_READ_HOSTS` alongside `DB_STICKY=true`.

To offload raw trace event payloads from Postgres to AWS S3, Cloudflare R2, or MinIO, set these variables on `server`, `worker`, and `scheduler`:

```bash
AWS_BUCKET=example-spanley-traces
AWS_DEFAULT_REGION=us-east-1
AWS_ACCESS_KEY_ID=REPLACE_WITH_KEY_ID
AWS_SECRET_ACCESS_KEY=REPLACE_WITH_SECRET
AWS_ENDPOINT=https://account-id.r2.cloudflarestorage.com
AWS_USE_PATH_STYLE_ENDPOINT=true
```

For standard AWS S3, leave `AWS_ENDPOINT` unset and `AWS_USE_PATH_STYLE_ENDPOINT=false`. Once configured, switch the organization's storage driver to S3 in **Settings** and trigger the migration action to move existing payloads over — old Postgres payloads stay readable the entire time.

## Invitations, SSO, and directory sync

Public signup stays closed after you create the first workspace.

### Invitations

Create invite links in **Team** and send them yourself; Spanley doesn't email them. Existing users sign in normally.

- **Without email configured**: the link is enough for a new person to join. Anyone who has it can use it once within 14 days, so share it privately and revoke unused ones.
- **With email configured** (such as `MAIL_MAILER=resend`, `RESEND_API_KEY`, `MAIL_FROM_ADDRESS`): new or unverified email addresses also confirm ownership with a 15-minute code.
- **With `SPANLEY_MULTI_TENANT=true`**: the code is always required, so email must be configured.

To give someone admin access, choose the **Admin** role when you create the invitation.

### Members without a login

Use **Team** → **Add without login** for people who should own devices and appear in analytics but don't need the web UI. They can't sign in with a password or Google. Invite them later to give them access; accepting the invitation keeps their devices and sessions.

### Google Workspace SSO and domain auto-join

Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`, and register `https://spanley.example.com/auth/google/callback` as an authorized redirect URI in Google Cloud.

To let anyone on your Google Workspace domain join automatically without an invite:

1. Verify you control the domain outside Spanley.
2. Set `SPANLEY_VERIFIED_DOMAINS=example.com=1` (comma-separated `domain=organization_id` pairs) in the server environment.
3. Turn on **Auto-Join by Domain** in workspace settings.

Only Google Workspace accounts with a verified email and a matching hosted domain (`hd` claim) can auto-join.

### Google Workspace directory sync

In **Settings**, save your corporate domain, default role, and toggles for auto-provisioning users and syncing Google Groups as teams. A few things to know about how it behaves:

- **Live sync needs a token**: You supply an Admin SDK access token (with read access to users, groups, and memberships) when triggering a sync. Saved service account JSON does not mint tokens automatically.
- **Preview mode is dry-only**: It describes what your current settings will do without calling Google or modifying anything.
- **Skipped accounts**: Suspended directory users and unverified password accounts are skipped.
- **Teams are organizational**: Direct group memberships sync into teams, which help filter traces — they don't hide traces from other workspace members.
- **Account linking & departures**: Provisioned accounts link automatically on first Google sign-in. Directory sync won't switch an already signed-in user's workspace, and it won't automatically remove departed employees.

## Rollout and offboarding

Create scoped enrollment tokens in **Devices** with an expiration date and only the scopes you need (`ingest:write`, `config:read`, `command:exec`). Use `deploy/mdm/jamf-enroll.sh` for managed Macs and `spanley login` for unmanaged Linux or contractor machines.

When someone leaves the company:

1. **Remove the user from the organization.** Any device they approved in the browser at `/device` is revoked immediately (receiving HTTP `403`), and future directory syncs won't re-add them unless they accept a fresh invite.
2. **Revoke MDM / headless devices separately.** Because MDM-enrolled devices only record `git_email` as metadata and aren't tied to a user account, removing a user does **not** revoke those devices. Revoke them in **Devices** and expire any unused enrollment tokens.

Next, check [Operations](../operations/) for backup/restore procedures and [Security & Privacy](../security/) for the trust model.
