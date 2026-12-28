---
title: Operations
description: Background workers, safe PostgreSQL + S3 backups and restores, retention, rate limits, upgrades, and common errors.
---

Spanley runs four container roles against PostgreSQL 16 (plus optional S3-compatible object storage):

- **`migrate`**: One-shot schema migration runner.
- **`server`**: Serves the web UI and device API on port `8000`, exposes `/up` and `/api/v1/health`, and includes `/app/spanley-server healthcheck`.
- **`scheduler`**: Runs `/app/spanley-server schedule:work` to enqueue non-overlapping jobs: `TraceStorage` every minute (payload offloading, session expiration, orphan cleanup), `SummarizeSessions` every five minutes (does nothing unless [summaries](../sessions/#ai-summaries) are on), and `SyncModelPricing` every hour (refreshes pricing cache in `/app/storage`). It also deletes expired API tokens daily.
- **`worker`**: Runs `/app/spanley-server queue:work` to execute those jobs.

Keep both `worker` and `scheduler` running — without them, S3 offloading, retention cleanup, summaries, and pricing refreshes won't run.

## Backups and restores (especially with S3)

When S3 offloading is on, raw payloads move from `trace_events.raw_payload` to object keys under `traces/org-ID/session-ID/`. Before uploading, Spanley registers candidate keys in `trace_object_cleanup` with a 1-hour retry window and removes those rows in the same transaction that publishes `storage_key`. Deleted sessions and replaced events also enqueue dropped keys into `trace_object_cleanup`.

Because `CleanObjects` permanently deletes S3 keys listed in `trace_object_cleanup`, **turn on S3 bucket versioning** so deleted objects can be recovered during a point-in-time restore.

To take a clean Docker Compose backup:

```bash
docker compose stop worker scheduler server
docker compose exec -T postgres pg_dump -U spanley -Fc spanley > spanley-backup.dump
```

To restore PostgreSQL without the worker deleting objects out from under you:

1. Stop `worker` and `scheduler` so `CleanObjects` and `DrainUploads` can't touch S3.
2. Stop `server` so no new writes land mid-restore.
3. Restore the PostgreSQL backup into a clean database.
4. Check `trace_object_cleanup` in the restored DB and verify that keys referenced by live `trace_events` rows still exist in S3.
5. Start `server`, confirm `/api/v1/health` is green, then start `worker` and `scheduler`.

After maintenance on Docker Compose, check container status and `stderr` logs:

```bash
docker compose ps
docker compose logs --tail=100 server worker scheduler
```

## Retention and storage cleanup

Each organization sets `retention_days` (minimum `7`). Every minute, `ExpireSessions` deletes up to 100 sessions whose `last_activity_at` is past the retention window. Deleting a session cascades to its `trace_events` and queues any offloaded keys in `trace_object_cleanup` for `CleanObjects` to remove from S3 (failed deletes retry after 5 minutes).

If an S3 upload fails mid-batch, Spanley keeps the inline `raw_payload` in Postgres and leaves the pre-registered key in `trace_object_cleanup` so nothing leaks.

## Ingestion rate limits

Two rate limits protect the ingest API:

- `SPANLEY_INGEST_RATE_PER_MIN`: per device (default `180`)
- `SPANLEY_ORG_INGEST_RATE_PER_MIN`: per organization (default `1800`)

Hitting either returns HTTP `429` with `Retry-After` and `X-RateLimit-Limit` headers. Each server process also caps concurrent large-batch uploads at 2, returning `429` with `{"error":"busy"}` and `Retry-After: 5` when saturated.

The [read API](../api/) allows 120 requests per minute per person.

## Ollama for session summaries

To keep summaries on your own hardware, set `SPANLEY_OLLAMA_URL` on `server`, `worker`, and `scheduler`, then restart them. **Ollama** then appears as a provider in **Settings** → **AI summaries**.

```bash
SPANLEY_OLLAMA_URL=http://ollama.internal:11434
```

The address has to be reachable from the containers, where `localhost` means the container itself. Only the server's environment can set it, so workspace admins can't point the server at other addresses. Pull the model first and enter its name in Settings.

If the provider rejects a request or runs out of credit, summaries pause for 15 minutes and Settings shows the reason.

## Someone lost their authenticator

People sign in with a recovery code and set up two-factor login again. If they have lost those too, check it's really them, then turn it off for them:

```bash
docker compose exec server /app/spanley-server user:reset-two-factor person@example.com
```

## Upgrades and migrations

Always take a PostgreSQL 16 backup before upgrading and verify it restores cleanly.

With Docker Compose, change the version in `SPANLEY_IMAGE` in your `.env`, download that release's Compose file again (this replaces any edits you made to it), and restart. `migrate` runs before the server starts:

```bash
curl -fsSLO https://raw.githubusercontent.com/karakanb/spanley/v0.0.9/docker-compose.yml
docker compose pull
docker compose up -d --no-build --wait
```

- **Backward-compatible upgrades**: Run the pre-upgrade migration job first, deploy the matching version to `server`, `worker`, and `scheduler`, and check `/up` and `/api/v1/health`.
- **Breaking schema changes** (for example, changing session identity keys): Schedule a short maintenance window so old and new versions don't hit the database at the same time. Stop all app replicas, run `migrate`, and start `server`, `worker`, and `scheduler` together on the new version.
- **Rolling back**: Stop the new `server`, `worker`, and `scheduler` instances, restore your pre-upgrade Postgres backup, and restart the previous version.

## Common errors

Run with `LOG_CHANNEL=stderr` and `LOG_LEVEL=info` when debugging.

- **HTTP `423 Locked` on ingest** — The device is paused, or the org's `AllowedAgents` policy leaves no enabled agents for it.
- **HTTP `403 Forbidden` on ingest/heartbeat** — Revoked device token, missing token scope, blocked agent (`agent_not_enabled`), or the linked user was removed from the org.
- **HTTP `429 Too Many Requests`**: Device/org rate limit or concurrent large-upload cap reached.
- **Stale pricing data across Kubernetes pods** — `server`, `worker`, and `scheduler` aren't sharing `/app/storage` because `storageClaim` is empty (`emptyDir`). Mount a shared `ReadWriteMany` PVC (see [Kubernetes](../kubernetes/)).
- **Growing `trace_object_cleanup` table** — S3 deletes are failing or `worker` is missing S3 credentials. Check `AWS_BUCKET`, region, endpoint, and IAM permissions.
