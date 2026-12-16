---
title: Tracey Documentation
description: Self-hosted agent trace collection, inspection, and cost tracking for engineering teams.
---

Tracey collects session transcripts, tool calls, and token usage from coding agents into a PostgreSQL-backed server you operate.

Developers inspect individual tool inputs, outputs, and failures across agent runs. Platform teams track model usage, token spend, and device activity across workspaces.

Agent traces may contain raw prompts, source code, tool output, file paths, and credentials. Built-in secret masking is best effort. Every member of a workspace can view all traces in that workspace, and teams serve as organizational filters.

## Start here

- Follow the [Quickstart](./quickstart/) to launch the server with Docker Compose, register the initial owner, and sync your first trace.
- Configure the CLI and enrollment flow in [Clients](./clients/).
- Plan fleet rollouts and Jamf packaging in [Enterprise](./enterprise/).

## Deploy and operate

- Run multi-replica workloads on clusters with [Kubernetes](./kubernetes/).
- Manage upgrades, backups, and health checks in [Operations](./operations/).
- Review data handling, access boundaries, and HTTPS rules in [Security](./security/).
- Verify signed binaries and container images in [Releases](./releases/).
- Build, test, and contribute from source in [Development](./development/).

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
