---
title: Security and Privacy
description: Review Tracey's trust model, trace privacy risks, access scopes, secret handling, and vulnerability reporting.
---

Tracey collects developer AI agent activity across workstations and stores it in your PostgreSQL database and optional S3 bucket. Review the trust boundaries and data handling behavior before deploying to production.

## Understand trace privacy and masking

Agent traces can contain raw user prompts, source code, tool output, local file paths, environment details, and credentials typed or displayed during a session.

Built-in masking is best effort. Tracey provides no guarantee of complete redaction and makes no compliance claims. Treat your Tracey database, backups, and S3 buckets with the same access controls and encryption standards used for production source code and secrets.

## Workspace access and trust model

Tracey enforces organization-level data scoping in both single-organization and multi-tenant modes, while all organizations share the same server process, database, and operator trust boundary without process-level or operator-level tenancy isolation.

Within a workspace, all members can view all traces in that workspace. Teams act as organizational filters and do not isolate trace visibility between workspace members.

Registration is closed after initial setup. The first owner registers at `/register` with `TRACEY_BOOTSTRAP_TOKEN`. Production deployments have no default credentials and perform no automatic seeding. Remove `TRACEY_BOOTSTRAP_TOKEN` immediately after creating the first owner and recreate the server, worker, and scheduler containers or pods.

## Device identity and enrollment

Device tokens are stored as cryptographic hashes on the server (`token_hash`). When a device is linked to a user through browser approval at `/device`, removing that user from the organization immediately blocks the device with HTTP `403`.

During headless or MDM enrollment, `git_email` is recorded as self-reported metadata only. Tracey never links an enrolled device to a user account based on `git_email`. Only browser approval proves account ownership.

Session identity is scoped to the combination of organization, device, agent type, and external session ID. Re-enrolling a workstation creates a new device record and can split ongoing session history across devices.

## Device scopes and remote policies

Device tokens carry explicit scopes enforced on every API request.

- `ingest:write` permits uploading trace batches.
- `config:read` permits heartbeat polling and fetching remote configuration.
- `command:exec` permits polling for and reporting remote device commands.

Newly enrolled devices default to collecting from supported local agents within the limits set by the organization remote configuration, where administrators can restrict `AllowedAgents`, toggle `AllowRemoteCommands`, and pause collection remotely (collection also pauses automatically if the intersection of device watched agents and organization allowed agents is empty). Devices holding the `command:exec` scope execute only the five allowlisted remote actions (`diagnostics`, `sync_now`, `list_sources`, `pause`, `resume`). Commands are dispatched under an at-least-once five-minute delivery lease, so a slow action or transient network drop can cause a command to be delivered again after the lease expires, and the server records the first reported result while ignoring duplicate reports.

## Transport and container hardening

The Tracey CLI requires HTTPS for every non-loopback server URL and rejects HTTP redirects on API calls. Configure `APP_URL` with an `https://` origin and set `SESSION_SECURE_COOKIE=true` behind your TLS terminator.

Official container and Helm configurations run as non-root user `10001` with a read-only root filesystem, `no-new-privileges`, dropped Linux capabilities, and disabled Kubernetes service account token automounting.

## Manage secrets

Generate cryptographic secrets with `openssl` and store them in your secret manager or Kubernetes Secret. Never commit `.env` files, `APP_KEY`, database passwords, OAuth client secrets, mail API keys, or S3 credentials to version control.

```bash
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export APP_KEY="base64:$(openssl rand -base64 32)"
export TRACEY_BOOTSTRAP_TOKEN="$(openssl rand -hex 32)"
```

Keep `APP_KEY` backed up securely. Rotating or losing `APP_KEY` invalidates encrypted values and active sessions.

## Report vulnerabilities

Once the repository is public on GitHub, check whether GitHub private vulnerability reporting is enabled under the Security tab at `https://github.com/karakanb/tracey` before disclosing a finding. Do not assume private vulnerability reporting is enabled until you verify it in the repository UI.
