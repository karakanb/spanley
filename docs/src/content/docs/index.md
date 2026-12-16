---
title: Tracey Documentation
description: Self-hosted trace collection and workspace visibility for coding agents.
---

Tracey is an Apache-2.0 self-hosted platform for collecting, inspecting, and managing coding agent session traces across developer workstations. The source repository is `github.com/karakanb/tracey` on the `main` branch, and documentation publishes at `https://karakanb.github.io/tracey/` once GitHub Pages is enabled.

## Why Run Tracey

Local coding agents (`claude_code`, `claude_cowork`, `antigravity`, `codex`, and `opencode`) store session logs on individual machines. Tracey aggregates those traces into a central server backed by PostgreSQL 16 and optional S3-compatible object storage, giving platform engineers visibility into agent usage, token consumption, and session history inside their own infrastructure.

Agent traces may contain raw prompts, source code, tool output, file paths, and credentials. Built-in secret masking is best effort. Every member of a workspace can view all traces in that workspace, and teams serve as organizational filters.

## How Data Flows

```text
Local Coding Agents (JSONL and SQLite logs)
                  |
                  v
   tracey CLI / Daemon (cursors, best-effort masking)
                  |  HTTPS (loopback HTTP locally, redirects rejected)
                  v
   Tracey Server (auth, rate limits, deduplication)
          |                      |
          v                      v
    PostgreSQL 16     S3-Compatible Storage (optional)
          ^
          |
   Worker and Scheduler (maintenance, pricing)
```

## Documentation Guides

- [Quickstart](./quickstart/) covers running Tracey locally with Docker Compose and syncing a synthetic Codex trace from an isolated temporary directory.
- [Workstation Clients](./clients/) covers installing, enrolling, running, and troubleshooting the CLI and background daemon on macOS, Linux, and Windows.
- [Enterprise Deployment](./enterprise/) covers single-host production Compose behind Caddy, external PostgreSQL and S3 storage, Google Workspace SSO and directory sync, and employee rollout and offboarding.
- [Kubernetes Deployment](./kubernetes/) covers deploying Tracey on a Kubernetes cluster.
- [Operations](./operations/) covers health checks, backups, upgrades, and maintenance tasks.
- [Security](./security/) covers the device scope model, transport rules, and audit logging.
- [Releases](./releases/) covers release verification and installation artifacts.
- [Development](./development/) covers building and testing Tracey from source.
