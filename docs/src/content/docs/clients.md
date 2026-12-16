---
title: Workstation Clients
description: Install, enroll, operate, and troubleshoot the Tracey CLI and background daemon on developer workstations.
---

The `tracey` CLI discovers local coding agent logs, tracks incremental read cursors, and uploads trace batches to your Tracey server.

## Install the CLI Binary

Build the binary from a trusted checkout of the repository.

```bash
make client-build
./bin/tracey version
```

When a signed public release is published (using `0.1.0` as an example version), you can verify and install it into `$HOME/.local/bin` with Cosign 3 using the repository installer script.

```bash
sh server/public/install.sh --version 0.1.0
```

Obtain scripts and binaries from a trusted checkout or verified release artifact. Never pipe remote download commands into a shell. Release binaries do not include native Apple notarization or Windows Authenticode signatures.

## Privacy and Transport Rules

Agent traces may contain raw prompts, source code, tool output, file paths, and credentials. Secret masking (`redact_secrets`) is best effort. Every member of a workspace can view all traces in that workspace, and teams act as organizational filters.

The CLI enforces HTTPS for all non-loopback servers and rejects HTTP redirects. Plain HTTP is allowed only for loopback addresses during local testing.

Device session identity is scoped to the organization, device, agent, and external session ID. Re-enrolling a workstation issues a new device ID and can split ongoing session history across device records.

## Onboard a Workstation

### Self-Service Login

Run device authorization from the terminal and approve the request in the browser.

```bash
tracey login --server https://tracey.example.com
```

Add `--no-browser` on headless hosts. By default, `tracey login` requests `ingest:write,config:read,command:exec` and stores credentials in `~/.config/tracey/config.json` with mode `0600`.

### Managed Enrollment

Use an organization enrollment token generated in the web UI. Pipe the token on standard input or set `TRACEY_ENROLL_TOKEN` so it stays out of process arguments.

```bash
printf '%s\n' "$TRACEY_ENROLL_TOKEN" | tracey enroll --server https://tracey.example.com --token-stdin
```

Optional `--name` and `--email` flags record display metadata. The `git_email` field (from `--email` or `git config --global user.email`) is stored as metadata only and does not link a device to an employee account.

### Jamf-Managed macOS Rollout

Install the verified `tracey` binary separately as a root-owned MDM payload at `/usr/local/bin/tracey` (executable, owned by root, and not a symlink). Then run `deploy/mdm/jamf-enroll.sh` from Jamf Pro with parameter 4 set to the HTTPS server URL and parameter 5 set to the enrollment token. The script runs as root, identifies the active console user, enrolls under that user via `--token-stdin` when `~/.config/tracey/config.json` does not exist, clears the token from memory, and installs the user LaunchAgent.

## Run the Background Service

On macOS and Linux, install the user-level background daemon.

```bash
tracey install-service
```

This creates a macOS LaunchAgent at `~/Library/LaunchAgents/dev.tracey.daemon.plist` or a Linux `systemd --user` unit. Remove it with `tracey uninstall-service`.

On Windows, run the daemon in the foreground or under your preferred process supervisor.

```bash
tracey daemon --log-file C:\Users\alice\tracey.log
```

Passing `--log-file` enables log rotation at 10 MB with three retained files.

## Agent Paths, Isolation, and Sync Limits

Tracey supports five agents (`claude_code`, `claude_cowork`, `antigravity`, `codex`, and `opencode`) and reads their default local trace directories under the user home directory. Run `tracey sources` or `tracey sources --json` to inspect discovered file paths and byte sizes before syncing.

Configuration defaults to `~/.config/tracey/config.json` (`TRACEY_CONFIG`) and cursor state defaults to `~/.local/share/tracey/state.json` (`TRACEY_STATE`). Keep tests separate from real developer history by setting isolated `HOME`, `TRACEY_CONFIG`, and `TRACEY_STATE` paths or passing `--config` and `--state`.

Manual sync supports agent filters, file caps, event caps, and dry runs.

```bash
tracey sync --dry-run
tracey sync --agents codex,claude_code --max-files 20 --max-events 500
```

The server also applies ingestion rate limits (`TRACEY_INGEST_RATE_PER_MIN`, default 180 per device, and `TRACEY_ORG_INGEST_RATE_PER_MIN`, default 1800 per organization) and returns HTTP `429` with `Retry-After`.

Devices holding the `command:exec` scope execute only allowlisted remote actions (`diagnostics`, `sync_now`, `list_sources`, `pause`, `resume`) under a five-minute delivery lease.

## Troubleshooting

Run `tracey status` to verify the server URL, organization, device ID, watched agents, cursor count, and `HEALTHY` connectivity.

- **Destination mismatch error** occurs when a cursor state file belongs to another server or organization. Use the original configuration or pass a dedicated `--state` file.
- **Corrupt state warning** moves the unreadable file to a timestamped `.corrupt-*` sibling and resyncs cleanly because the server deduplicates events.
- **Paused collection** occurs when the device is paused or when the intersection of device watched agents and organization allowed agents is empty.
- **HTTP 403 Forbidden** indicates permanent device token revocation. Delete the old configuration file and re-enroll the workstation, noting that new uploads attach to the new device ID.

For server setup and fleet policies, see [Enterprise Deployment](../enterprise/) and [Security](../security/).
