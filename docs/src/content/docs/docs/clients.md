---
title: Workstation Clients
description: Install, enroll, and run the Spanley CLI and background daemon on developer laptops.
---

The `spanley` CLI finds local coding agent logs, tracks where it left off with per-file cursors, redacts obvious secrets on a best-effort basis, and batches new events to your Spanley server.

## Installing the CLI

Build from source:

```bash
make client-build
./bin/spanley version
```

Or install a signed release binary into `$HOME/.local/bin` using the installer script in the repo (requires Cosign 3 to verify the signature before installing):

```bash
sh server/public/install.sh --version 0.1.0
```

Note that release binaries aren't Apple-notarized or Windows Authenticode-signed yet — verification is handled via Cosign keyless signatures instead. See [Releases](../releases/) if you want to verify artifacts by hand.

## Enrolling a machine

The CLI requires HTTPS for any non-loopback server and rejects HTTP redirects. Plain HTTP only works against `localhost` / `127.0.0.1` for local dev.

### Browser login (most developers)

```bash
spanley login --server https://spanley.example.com
```

Add `--no-browser` on headless machines or over SSH. By default this requests `ingest:write,config:read,command:exec` and writes the device token to `~/.config/spanley/config.json` with `0600` permissions.

### Headless / enrollment token

For CI boxes, cloud dev environments, or scripted installs, create an enrollment token in **Devices** and pass it over stdin (or `SPANLEY_ENROLL_TOKEN`) so it doesn't show up in `ps`:

```bash
printf '%s\n' "$SPANLEY_ENROLL_TOKEN" | spanley enroll --server https://spanley.example.com --token-stdin
```

You can pass `--name` and `--email` to tag the device. Note that `git_email` (from `--email` or `git config --global user.email`) is just display metadata — it doesn't link the device to a user account. An admin can do that from **Devices** → **Assign to member**.

### macOS MDM rollout (Jamf Pro, Mosyle, Kandji, Fleet, Intune)

Because MDM tools run as `root` and don't set `com.apple.quarantine`, Spanley deploys cleanly without Apple notarization. Pick whichever flow fits your MDM:

1. **All-in-one install & enroll script (recommended — works in Jamf Pro, Mosyle, Kandji, Fleet, and Intune)**
   Run `deploy/mdm/macos-install-and-enroll.sh` as root. It detects `arm64`/`amd64`, downloads the matching release binary and `SHA256SUMS` from GitHub Releases over HTTPS, verifies the SHA-256 checksum, and installs it for the logged-in user at `~/.local/bin/spanley`, owned by that user, so the daemon can [update itself](#automatic-updates). It then enrolls the user via `--token-stdin` if they aren't enrolled yet and installs the user LaunchAgent.
   - It's safe to run again: use it to upgrade or repair existing installs. Already-enrolled devices don't need the server URL or token. It also removes the root-owned `/usr/local/bin/spanley` left by older versions of the script.
   - **Jamf Pro parameters**: `$4` = HTTPS server URL, `$5` = enrollment token, `$6` = optional release version (defaults to the latest release), `$7` = optional GitHub `owner/repo` (defaults to `karakanb/spanley`), `$8` = `false` to turn off automatic updates.
   - **Mosyle / Kandji / Fleet / Intune**: set `SPANLEY_SERVER` and `SPANLEY_ENROLL_TOKEN` (plus optional `SPANLEY_VERSION`, `SPANLEY_REPO` and `SPANLEY_AUTO_UPDATE=false`) at the top of the script or in the MDM environment. Or push the `dev.spanley.agent` configuration profile (see below) and the script reads the server URL and token from it, so the script itself holds no secrets.
   - If nobody is logged in, the script exits without changes. Schedule it to run at login so new users get set up.

2. **Unsigned universal `.pkg` + Managed Preferences (Jamf Pro / Kandji / Fleet)**
   Download `spanley-X.Y.Z-macos-universal.pkg` from GitHub Releases (covers both Apple Silicon and Intel Macs) and push a configuration profile based on `deploy/mdm/dev.spanley.agent.mobileconfig` with `ServerURL` and `EnrollToken`. The `.pkg`'s `postinstall` script reads `/Library/Managed Preferences/dev.spanley.agent.plist`, enrolls the active console user, and installs the LaunchAgent automatically.
   - If you prefer enrolling in a separate policy step after deploying `/usr/local/bin/spanley`, `deploy/mdm/jamf-enroll.sh` is also available (`$4` = server URL, `$5` = enrollment token).

## Running the background daemon

On macOS and Linux, install the user service so Spanley syncs automatically in the background:

```bash
spanley install-service
```

This creates a macOS LaunchAgent (`~/Library/LaunchAgents/dev.spanley.daemon.plist`) or a Linux `systemd --user` unit. Remove it anytime with `spanley uninstall-service`.

On Windows, run the daemon in the foreground or under your process supervisor of choice:

```bash
spanley daemon --log-file C:\Users\alice\spanley.log
```

`--log-file` rotates automatically at 10 MB and keeps 3 files.

## Automatic updates

The daemon keeps itself up to date. A few minutes after it starts, and then about every 6 hours, it checks GitHub for the latest published release (pre-releases are ignored). When a newer version is out, it:

1. Downloads the binary for your platform and its `.sigstore.json` bundle.
2. Verifies the keyless Cosign signature: the certificate must come from this repository's `release.yml` workflow running for that exact tag. This is the same check `install.sh` runs with `cosign verify-blob`.
3. Runs the new binary once to confirm it starts and reports the expected version.
4. Swaps it in place of the old binary and restarts onto it.

If any step fails, the old binary stays and the daemon tries again later. Each step is logged to the daemon log.

To turn automatic updates off, install the service with `--no-auto-update`:

```bash
spanley install-service --no-auto-update
```

The flag is written into the LaunchAgent or systemd unit, so it survives restarts. Run `spanley install-service` again without it to turn updates back on. If you run the daemon yourself, pass `spanley daemon --no-auto-update`.

You can also update by hand. `spanley update --check` reports whether a newer release exists, and `spanley update` installs it and restarts the background service.

Automatic updates need a binary the daemon's user can replace, such as one installed by `install.sh` or the MDM script into `~/.local/bin`. A root-owned binary, such as `/usr/local/bin/spanley` from the `.pkg`, is left alone: the daemon logs that updates are disabled, and you roll out new versions through your MDM instead. Builds from source report version `dev` and never update themselves. Self-update isn't available on Windows.

The daemon needs outbound HTTPS to `github.com`, `release-assets.githubusercontent.com` and Sigstore's `tuf-repo-cdn.sigstore.dev`. It caches Sigstore's trusted root in `~/.local/share/spanley/sigstore`.

## Telemetry

Official releases send an anonymous liveness ping to `events.getbruin.com` at most every 3 hours, containing only the operating system and a hashed machine ID. Turn it off with `spanley install-service --no-telemetry`. When you run `install-service` again, pass every flag you want to keep. See [Anonymous telemetry](/docs/security/#anonymous-telemetry).

## Where Spanley looks for logs

| Agent | Default paths | Format |
| --- | --- | --- |
| `claude_code` | `~/.claude/projects/**/*.jsonl` | JSONL |
| `claude_cowork` | `~/Library/Application Support/Claude/local-agent-mode-sessions` and `~/Library/Application Support/Claude/claude-code-sessions` (macOS), `~/.config/Claude/local-agent-mode-sessions` (Linux), `%APPDATA%\Claude\local-agent-mode-sessions` (Windows) | `audit.jsonl`, `*.jsonl` |
| `antigravity` | `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl` and `~/.gemini/antigravity/brain/*/.system_generated/logs/transcript.jsonl` | JSONL |
| `codex` | `~/.codex/sessions/**/*.jsonl` and `~/.codex/archived_sessions/**/*.jsonl` | JSONL |
| `opencode` | `~/.local/share/opencode/opencode.db` | Read-only SQLite (v1 & v2) |

Config lives at `~/.config/spanley/config.json` (override with `SPANLEY_CONFIG` or `--config`) and cursor state lives at `~/.local/share/spanley/state.json` (`SPANLEY_STATE` or `--state`).

## Filtering, dry runs, and limits

Check what Spanley finds on disk before syncing:

```bash
spanley sources          # human-readable summary
spanley sources --json   # machine-readable paths and sizes
spanley sync --dry-run   # parse locally without uploading
```

If you have a huge backlog, chip away at it with `--agents`, `--max-files`, and `--max-events`:

```bash
spanley sync --agents codex,claude_code --max-files 20 --max-events 500
```

A few guardrails built into the client and server:

- **Per-line cap**: JSONL collectors skip lines larger than 64 MiB.
- **Rate limits**: The server defaults to 180 ingest requests/min per device (`SPANLEY_INGEST_RATE_PER_MIN`) and 1,800/min per org (`SPANLEY_ORG_INGEST_RATE_PER_MIN`), returning `429` with `Retry-After` when hit.
- **Remote actions**: Devices with `command:exec` only run five allowlisted actions (`diagnostics`, `sync_now`, `list_sources`, `pause`, `resume`) under a 5-minute delivery lease.
- **Session identity**: Sessions are keyed by `(org, device, agent, external_session_id)`. Re-enrolling a laptop gives it a new device ID, which can split an in-progress session across two device records.

## Troubleshooting

Start with `spanley status`. It shows the server URL, org, device ID, watched agents, cursor count, and whether the connection is `HEALTHY`.

- **Destination mismatch error**: Your `state.json` cursor file is tied to a different server URL or org. Point back to the original config or pass a separate `--state` file.
- **Corrupt state warning**: If `state.json` can't be parsed, Spanley moves it aside to a timestamped `.corrupt-*` file and resyncs cleanly (the server deduplicates events).
- **Collection is paused**: Either the device was paused in the UI, or none of the device's watched agents overlap with the org's allowed agents.
- **HTTP 403 Forbidden**: Usually means the device token was revoked, it lacks a required scope (`ingest:write`, `config:read`, `command:exec`), or the linked user was removed from the org. Check `spanley status` and server audit logs before wiping `~/.config/spanley/config.json` and re-enrolling, since re-enrolling creates a new device ID.
