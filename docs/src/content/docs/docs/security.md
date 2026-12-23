---
title: Security and Privacy
description: Trust boundaries, trace privacy, workspace visibility, device scopes, secret handling, and vulnerability reporting.
---

Before rolling Spanley out to your team, it's worth being clear about what it collects, who can see it, and where the trust boundaries are.

## What's inside a trace

Coding agent traces capture what happened during a session: prompts, code snippets, tool output, file paths, and sometimes environment variables or credentials that happened to be printed in a terminal.

Spanley runs best-effort secret redaction (`redact_secrets`), but regex-based masking will never catch everything. Treat your Spanley PostgreSQL database, backups, and S3 bucket with the same access controls and encryption you use for production source code and secrets.

## Workspace visibility and tenancy

- **Within a workspace**, every member can view all traces. Teams are organizational filters — they do **not** restrict trace visibility between teammates.
- **Across organizations** (single-org or multi-tenant mode), Spanley enforces org-level data scoping at the application layer, while all orgs share the same server process, database, and operator trust boundary.
- **Registration** is open only when the database has zero organizations and locks itself permanently once the first owner registers. There are no default credentials and no production seeding. For public-internet installs, you can optionally set `SPANLEY_BOOTSTRAP_TOKEN` to require a setup token on `/register`.

## Device identity and scopes

Device tokens are stored on the server as cryptographic hashes (`token_hash`) and carry explicit scopes checked on every request:

- `ingest:write` — Upload trace batches
- `config:read` — Heartbeat polling and remote config
- `command:exec` — Poll for and report results of remote actions

A few important behaviors:

- **Browser approval vs. MDM**: Devices linked to a user via browser approval at `/device` are automatically revoked (HTTP `403`) if that user is removed from the org. Headless/MDM-enrolled devices only store `git_email` as self-reported metadata and start out unassigned. Once an admin assigns one to a member in **Devices**, removing that member revokes it too. Unassigned devices must be revoked separately during offboarding.
- **Session scoping**: Sessions are keyed by `(organization, device, agent, external_session_id)`. Re-enrolling a laptop issues a new device ID and can split an ongoing session across two records.
- **Remote controls**: Admins can restrict `AllowedAgents`, toggle `AllowRemoteCommands`, and pause collection remotely (collection also pauses automatically if a device's watched agents have no overlap with the org's allowed agents). Devices with `command:exec` only execute five allowlisted actions (`diagnostics`, `sync_now`, `list_sources`, `pause`, `resume`) under an at-least-once 5-minute delivery lease (the server records the first reported result and ignores duplicates).

## Transport and container hardening

- The CLI requires HTTPS for all non-loopback servers and rejects HTTP redirects. In production, set `APP_URL` to your `https://` origin and `SESSION_SECURE_COOKIE=true`.
- Official container images and Helm charts run as non-root user `10001` with a read-only root filesystem, `no-new-privileges`, dropped Linux capabilities, and disabled Kubernetes service account token automounting.

## Anonymous telemetry

Official releases send a few anonymous events to `events.getbruin.com` so we can see how many installs are active and which features are used. Builds from source send nothing.

| Sent by | When | Contents |
| --- | --- | --- |
| Daemon | At most every 3 hours while running | `daemon.alive`, operating system, hashed machine ID |
| Server | Every hour | `server.alive`, operating system, hashed server ID |
| Server | When an audited action happens, such as `device.enrolled` or `session.exported`, and at most hourly for trace ingestion | The action's name, operating system, hashed server ID |

Events never include traces, prompts, names, email addresses, hostnames, or organization, user, device, or session IDs. The machine and server IDs are one-way hashes (HMAC-SHA256) of the operating system's machine ID and of `APP_KEY`; the originals are never sent. As with any HTTPS request, the receiving service can see the sender's IP address.

To turn telemetry off:

- **Server**: set `SPANLEY_TELEMETRY=false` in the environment of `server`, `worker`, and `scheduler`.
- **Daemon**: run `spanley install-service --no-telemetry`, or pass `--no-telemetry` to `spanley daemon`. Background services don't see variables from your shell, so use the flag for them.
- **Both** also honor `DO_NOT_TRACK=1`, and the daemon honors `SPANLEY_TELEMETRY=false`.

## Managing secrets

Generate random secrets with `openssl` and keep them in a secret manager or Kubernetes Secret — never commit `.env` files, `APP_KEY`, DB passwords, OAuth secrets, mail keys, or S3 credentials:

```bash
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export APP_KEY="base64:$(openssl rand -base64 32)"
```

Back up `APP_KEY` carefully: losing or rotating it invalidates encrypted values and active sessions.

## Reporting vulnerabilities

Check the **Security** tab on [github.com/karakanb/spanley](https://github.com/karakanb/spanley) to see if GitHub private vulnerability reporting is enabled before disclosing a finding.
