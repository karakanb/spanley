---
title: Enterprise Deployment
description: Deploy Tracey in production with Caddy, external PostgreSQL, S3 object storage, Google Workspace SSO, and fleet lifecycle controls.
---

This guide covers production deployment choices, reverse proxy setup, external storage, enterprise identity, and workstation lifecycle management.

## Choose a Deployment Topology

A single host running Docker Compose behind Caddy on the same host provides a clean production baseline with automatic TLS. Separating state into managed PostgreSQL 16 and S3-compatible object storage simplifies backups and capacity planning. For multi-replica or cluster deployments, follow [Kubernetes Deployment](../kubernetes/).

## Single-Host Production Compose Behind Caddy

Keep `docker-compose.yml` bound to `127.0.0.1:8000` (the default `BIND_ADDRESS=127.0.0.1` and `PORT=8000`) so the application container listens only on the host loopback network. Store generated secrets and HTTPS settings in a mode `0600` `.env` file.

```bash
APP_URL=https://tracey.example.com
SESSION_SECURE_COOKIE=true
TRACEY_MULTI_TENANT=false
POSTGRES_PASSWORD=REPLACE_WITH_OPENSSL_HEX_24
APP_KEY=base64:REPLACE_WITH_OPENSSL_BASE64_32
TRACEY_BOOTSTRAP_TOKEN=REPLACE_WITH_OPENSSL_HEX_32
```

Configure Caddy on the host to terminate TLS and proxy requests to `127.0.0.1:8000`.

```text
tracey.example.com {
    reverse_proxy 127.0.0.1:8000
}
```

Build and start the stack from a trusted checkout.

```bash
docker compose build server
docker compose up -d --no-build --wait
```

When using a published container image (using `v0.1.0` as an example tag), pull the images first.

```bash
export TRACEY_IMAGE=ghcr.io/karakanb/tracey:v0.1.0
docker compose pull server postgres
docker compose up -d --no-build --wait
```

Register the initial owner at `https://tracey.example.com/register` with `TRACEY_BOOTSTRAP_TOKEN`, remove `TRACEY_BOOTSTRAP_TOKEN` from `.env`, and recreate the containers so signup remains closed.

```bash
docker compose up -d --no-build --wait
```

Confirm external TLS health checks succeed.

```bash
curl -fsS https://tracey.example.com/up
curl -fsS https://tracey.example.com/api/v1/health
```

## External PostgreSQL and S3 Storage

The standard `docker-compose.yml` stack provisions its own `postgres:16` container and ignores `DATABASE_URL`. To connect Tracey to an external managed PostgreSQL 16 database, run the server binary directly or deploy the Helm chart with `DATABASE_URL` configured for full TLS verification (`sslmode=verify-full`). Optional read replicas can be configured through `DB_READ_HOSTS` with `DB_STICKY=true`.

To offload trace event payloads to AWS S3, Cloudflare R2, or MinIO, configure the S3 variables on the server, worker, and scheduler containers.

```bash
AWS_BUCKET=example-tracey-traces
AWS_DEFAULT_REGION=us-east-1
AWS_ACCESS_KEY_ID=REPLACE_WITH_KEY_ID
AWS_SECRET_ACCESS_KEY=REPLACE_WITH_SECRET
AWS_ENDPOINT=https://account-id.r2.cloudflarestorage.com
AWS_USE_PATH_STYLE_ENDPOINT=true
```

Omit `AWS_ENDPOINT` and leave `AWS_USE_PATH_STYLE_ENDPOINT=false` for standard AWS S3. In **Settings**, switch the organization trace storage driver to S3 and run the migration action to move existing PostgreSQL event payloads to object storage. Existing PostgreSQL payloads remain readable throughout the transition.

## Enterprise Identity and Invitations

Public signup stays closed after the first workspace is created.

### Email Invitations

Configure an email provider such as Resend (`MAIL_MAILER=resend`, `RESEND_API_KEY`, and `MAIL_FROM_ADDRESS`). Administrators share generated invitation links. Existing users sign in with their invited account, and new or unverified addresses verify mailbox ownership with a 15-minute code.

### Google Workspace SSO and Auto-Join

Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`, and configure `https://tracey.example.com/auth/google/callback` as the authorized redirect URI.

Automatic domain join requires three explicit steps. Verify ownership of the domain outside Tracey, set `TRACEY_VERIFIED_DOMAINS=example.com=1` (comma-separated `domain=organization_id` pairs) in the server environment, and enable **Auto-Join by Domain** in workspace settings. Only Google Workspace identities with a verified email and matching hosted domain (`hd`) can auto-join.

### Google Workspace Directory Sync

In **Settings**, save the corporate domain, default role, and toggles for auto-provisioning users and syncing groups as teams. Keep these directory sync behaviors in mind.

- Live sync requires supplying an Admin SDK access token with read access to users, groups, and group memberships when triggering the sync. Stored service account JSON does not mint access tokens automatically.
- Preview mode only describes the selected options and fetches or changes no directory data.
- Suspended directory accounts and unverified password accounts are skipped.
- Direct group memberships sync into teams. Teams organize traces within a workspace and do not restrict trace visibility among workspace members.
- Directory-provisioned accounts link automatically on their first Google Workspace sign-in. Directory sync does not change the active workspace of an already signed-in user and does not remove departed employees automatically.

## Employee Rollout and Offboarding

Create scoped enrollment tokens in **Devices** with an expiration window and only the required scopes (`ingest:write`, `config:read`, `command:exec`). Roll out managed macOS fleets with `deploy/mdm/jamf-enroll.sh` and unmanaged Linux or contractor machines with `tracey login --server https://tracey.example.com`. MDM `git_email` is recorded as metadata only and does not link devices to user accounts. See [Workstation Clients](../clients/) for installation and daemon details.

To offboard an employee, remove the user from the organization in Tracey. Removal immediately revokes devices linked to that user through browser approval at `/device` (returning HTTP `403`) and records an organization removal so subsequent directory syncs skip re-enrolling the account until a new invitation is accepted.

Headless and MDM-enrolled devices record `git_email` as metadata only and stay unlinked from user accounts, so removing a user leaves those devices active. During offboarding, separately revoke any MDM-enrolled devices and expire or revoke unused enrollment tokens in **Devices**, then continue to [Operations](../operations/) and [Security](../security/) for backup procedures, audit trails, and hardening.
