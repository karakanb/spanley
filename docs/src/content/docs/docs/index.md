---
title: Spanley
description: Self-hosted session history, transcript search, and spend tracking for coding agents.
---

Spanley collects session transcripts, tool calls, and token usage from coding agents on developer laptops and stores them in a PostgreSQL-backed server you run yourself.

If your team uses Claude Code, Codex, Antigravity, OpenCode, or Claude Cowork, Spanley gives you one place to search past sessions, see what tools an agent ran, and understand where token spend is going.

![Spanley Overview Dashboard](../../../assets/screenshots/dashboard.png)

## How it works

```text
Local coding agents (JSONL / SQLite logs)
                  |
                  v
   spanley CLI / daemon (incremental cursors, secret masking)
                  |  HTTPS (loopback HTTP allowed locally, no redirects)
                  v
   Spanley server (auth, rate limits, deduplication)
          |                      |
          v                      v
    PostgreSQL 16     S3 / R2 / MinIO (optional)
          ^
          |
   worker + scheduler (offloading, retention, model pricing)
```

A lightweight Go daemon watches local agent log directories, tracks file offsets so it only sends new events, runs best-effort secret redaction, and batches uploads to the Spanley server. On the server side, PostgreSQL stores metadata and transcripts (with optional S3-compatible offloading for raw payloads), while a background worker and scheduler handle retention and pricing updates.

## Where to go next

- **[Quickstart](./quickstart/)** — Boot Spanley locally with Docker Compose and sync a synthetic test trace in a few minutes.
- **[Workstation Clients](./clients/)** — Install the CLI, enroll laptops (self-service or Jamf MDM), and run the background daemon.
- **[Enterprise Deployment](./enterprise/)** — Put Caddy in front for TLS, hook up S3 storage, and configure Google Workspace SSO or directory sync.
- **[Kubernetes](./kubernetes/)** — Deploy multi-replica server and worker pods with the Helm chart.
- **[Operations](./operations/)** — Backups, restores, retention, rate limits, upgrades, and troubleshooting.
- **[Security & Privacy](./security/)** — Trust boundaries, workspace visibility, device scopes, and secret handling.
- **[Releases](./releases/)** — Verify Cosign signatures on client binaries, Helm charts, and container images.
- **[Local Development](./development/)** — Build from source, seed demo data, and run the test suite.
