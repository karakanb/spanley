# Enterprise Rollout Guide (500+ Engineers)

This guide covers deploying **Tracey** cleanly across a 500-person engineering organization with zero manual ticket overhead.

## Recommended 4-Step Rollout Plan

### Phase 1: Central Server & Storage Setup (Day 1)
1. Deploy `server/` behind HTTPS (`APP_URL=https://tracey.yourcompany.com`) connected to managed PostgreSQL 16 (RDS / Cloud SQL / Neon).
2. Start with `TRACEY_MULTI_TENANT=false` (single-org mode) and PostgreSQL inline storage (`database`), or configure S3/R2 immediately in `.env`:
   ```ini
   AWS_BUCKET=acme-tracey-traces
   AWS_DEFAULT_REGION=us-east-1
   # Optional for R2 / MinIO:
   # AWS_ENDPOINT=https://<account>.r2.cloudflarestorage.com
   # AWS_USE_PATH_STYLE_ENDPOINT=true
   ```
3. In **Settings → Trace Storage**, flip the organization to **S3 Object Storage** anytime. Existing Postgres payloads remain transparently readable and can be offloaded incrementally.

### Phase 2: Google Workspace SSO & Directory Sync (Day 1)
1. Configure Google OAuth credentials (`GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET`) with callback URL `https://tracey.yourcompany.com/auth/google/callback`.
2. In **Settings → Google Workspace Sync**, enter your corporate domain (e.g. `acme.dev`), enable **Auto-Provision Employees** and **Sync Google Groups as Teams**, and run your initial directory sync.
3. Supply an Admin SDK access token with read access to users, groups and memberships for a live sync. The server reads all pages and applies direct group memberships to local organization members. Preview only describes the selected options. Stored service account credentials do not generate the access token.
4. To opt in to Google auto-join, verify ownership outside Tracey, set `TRACEY_VERIFIED_DOMAINS=example.com=42` on the server (replace 42 with the organization ID, separate multiple pairs with commas) and enable auto-join in workspace settings. New Google identities must have verified email and a matching hosted domain. Removing a member revokes their devices and blocks directory re-enrollment until a new invitation is accepted.
5. For password invitations, configure a mail provider such as `MAIL_MAILER=resend`, `RESEND_API_KEY` and `MAIL_FROM_ADDRESS`. Administrators share the invite link. Existing users sign in with the invited account. New accounts and unverified addresses require a code sent to the invited mailbox. Codes expire after 15 minutes.

### Phase 3: Zero-Touch MDM Fleet Enrollment (Days 2–3)
1. Open **Devices & Rollout → Generate Token**.
2. Create a scoped enrollment token (e.g. `Jamf Pro — Engineering Fleet`, scopes: `ingest:write`, `config:read`, `command:exec`, expiry: `90 days`).
3. Deploy [`deploy/mdm/jamf-enroll.sh`](../deploy/mdm/jamf-enroll.sh) via Jamf Pro, Kandji, or Intune:
   - Installs `/usr/local/bin/tracey` (universal or arch-specific static binary).
   - Runs `tracey enroll --server https://tracey.yourcompany.com --token <ENROLL_TOKEN>` under the console user.
   - The server exchanges the shared enrollment token for a **unique per-device bearer token** (`tracey_dev_...`) stored with `0600` permissions in `~/.config/tracey/config.json`.
   - Automatically matches the laptop to the employee's Tracey account via `git config --global user.email`.
   - Installs the macOS LaunchAgent (`~/Library/LaunchAgents/dev.tracey.daemon.plist`) or Linux `systemd --user` service.

### Phase 4: Self-Service Contractors & Linux Workstations (Ongoing)
For developers on unmanaged Linux boxes or VMs, send a single command:
```bash
tracey login --server https://tracey.yourcompany.com
```
They click the link, authenticate with Google Workspace SSO, review the requested scopes, and approve the device in one click.

---

## Security & Scope Model

Every device token carries explicit scopes enforced server-side:

| Scope | Capabilities |
|---|---|
| `ingest:write` | Upload incremental trace batches to `POST /api/v1/ingest/batch` |
| `config:read` | Send heartbeats and pull remote collection policy (`watched_agents`, `redact_secrets`, `sync_interval_seconds`) |
| `command:exec` | Poll and execute allowlisted remote actions (`diagnostics`, `sync_now`, `list_sources`, `pause`, `resume`) |

- **No arbitrary shell execution by default**: Remote commands are restricted to an explicit allowlist on both server and client.
- **Instant per-device revocation**: Revoking a compromised laptop in **Devices** immediately rejects its bearer token (`403 Forbidden`) without affecting any other employee.
- **Full Audit Trail**: Every enrollment, device authorization, revocation, export, Google Workspace sync, and remote command is logged in `audit_logs`.

## Device recovery and exports

Revocation is permanent for a device token. Enroll again to restore access. A device collects only agents enabled on the device and allowed by the organization. An empty intersection pauses collection.

Commands use a five-minute delivery lease. If the server receives no result, it can dispatch the command again. A device may run an action twice after a lost acknowledgement. The server keeps the first terminal result and records one completion.

Bulk exports capture the matching session IDs in the selected order and stream the records in batches. Sessions deleted during the export are skipped. CSV prefixes formula-like cells with an apostrophe. Use JSON for the unmodified values.
