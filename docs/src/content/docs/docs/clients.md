---
title: Install the client
description: Install Spanley on a developer's machine, connect it to your server, and keep it running in the background.
---

Most developers need three commands. The first one uses [Cosign 3](https://docs.sigstore.dev/cosign/system_config/installation/) to check the download, so install that first (`brew install cosign` on macOS):

```bash
curl -fsSL https://raw.githubusercontent.com/karakanb/spanley/main/server/public/install.sh | sh -s -- --version 0.0.8
spanley login --server https://spanley.example.com
spanley install-service
```

They install the client, connect the machine to your server, and keep it syncing in the background.

The first sync uploads the agent history already on the machine. To see what that includes, run `spanley sources` before you start the service.

## Installing the CLI

On macOS and Linux, the [installer script](https://github.com/karakanb/spanley/blob/main/server/public/install.sh) downloads a release from GitHub, verifies its signature with Cosign 3, and puts it in `~/.local/bin`:

```bash
curl -fsSL https://raw.githubusercontent.com/karakanb/spanley/main/server/public/install.sh | sh -s -- --version 0.0.8
```

Add `--dir /usr/local/bin` to install somewhere else. If your shell can't find `spanley` afterwards, add the folder to your `PATH`:

```bash
export PATH="$HOME/.local/bin:$PATH"
```

On Windows, download `spanley-0.0.8-windows-amd64.exe` from [GitHub Releases](https://github.com/karakanb/spanley/releases) and rename it to `spanley.exe`.

To build it yourself, see [Local development](../development/).

Note that release binaries aren't Apple-notarized or Windows Authenticode-signed yet. Verification uses Cosign keyless signatures instead. See [Releases](../releases/) if you want to verify artifacts by hand.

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

You can pass `--name` and `--email` to tag the device. Note that `git_email` (from `--email` or `git config --global user.email`) is just display metadata. It doesn't link the device to a member; an admin [assigns the owner](../access/#device-owners).

### Many machines at once

To install and enroll Macs with Jamf Pro, Mosyle, Kandji, Fleet or Intune, see [Deploy with MDM](../mdm/).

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

Official releases send an anonymous liveness ping to `events.getbruin.com` at most every 3 hours, containing only the operating system and a hashed machine ID. Turn it off with `spanley install-service --no-telemetry`. When you run `install-service` again, pass every flag you want to keep. See [Anonymous telemetry](../security/#anonymous-telemetry).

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
- **Session identity**: Sessions are keyed by `(org, device, agent, external_session_id)`. Re-enrolling a laptop gives it a new device ID, so an in-progress session can end up split across two device records.

## Troubleshooting

Start with `spanley status`. It shows the server URL, org, device ID, watched agents, cursor count, and whether the connection is `HEALTHY`.

- **Destination mismatch error**: Your `state.json` cursor file is tied to a different server URL or org. Point back to the original config or pass a separate `--state` file.
- **Corrupt state warning**: If `state.json` can't be parsed, Spanley moves it aside to a timestamped `.corrupt-*` file and resyncs cleanly (the server deduplicates events).
- **Collection is paused**: Either the device was paused in the UI, or none of the device's watched agents overlap with the org's allowed agents.
- **HTTP 403 Forbidden**: Usually means the device token was revoked, it lacks a required scope (`ingest:write`, `config:read`, `command:exec`), or the linked user was removed from the org. Check `spanley status` and server audit logs before wiping `~/.config/spanley/config.json` and re-enrolling, since re-enrolling creates a new device ID.
