---
title: Operations
description: Maintain Tracey workloads, back up PostgreSQL and S3 safely, manage retention, and diagnose failures.
---

Tracey runs four container roles against PostgreSQL 16 and optional S3-compatible object storage.

## Understand background workloads

The `migrate` command runs schema migrations as a one-shot task. The `server` process serves the web UI and device API on port `8000` with `/up` and `/api/v1/health` endpoints and an internal `/app/tracey-server healthcheck` command.

The `scheduler` process runs `/app/tracey-server schedule:work`. It enqueues two non-overlapping jobs. `TraceStorage` runs every minute to offload staged payloads, expire old sessions, and remove orphaned objects. `SyncModelPricing` runs hourly to refresh pricing data under `/app/storage`.

The `worker` process runs `/app/tracey-server queue:work` to execute those queued jobs. Both `worker` and `scheduler` must stay running for retention, S3 offloading, and cleanup to operate.

## Back up and restore safely

When S3 offloading is enabled, raw event payloads move from `trace_events.raw_payload` in PostgreSQL to object keys under `traces/org-ID/session-ID/`. Before uploading objects, Tracey inserts candidate keys into `trace_object_cleanup` with a one-hour retry window and removes those cleanup rows inside the same database transaction that publishes the `storage_key`. Deleting sessions or replacing offloaded events also inserts dropped keys into `trace_object_cleanup`.

Because `CleanObjects` permanently deletes S3 keys listed in `trace_object_cleanup`, coordinate database restores with object storage protection.

Enable bucket versioning on your S3 bucket so deleted objects remain recoverable during a point-in-time restore. Take consistent PostgreSQL backups with `pg_dump` or continuous WAL archiving.

Follow this sequence to restore PostgreSQL without losing offloaded objects.

1. Stop `worker` and `scheduler` so `CleanObjects` and `DrainUploads` cannot modify S3 while restoring.
2. Stop `server` to prevent new writes during recovery.
3. Restore the PostgreSQL backup into a clean database.
4. Inspect `trace_object_cleanup` in the restored database and confirm that keys referenced by live `trace_events` rows still exist in S3.
5. Start `server`, verify `/api/v1/health`, and then start `worker` and `scheduler`.

```bash
docker compose stop worker scheduler server
docker compose exec -T postgres pg_dump -U tracey -Fc tracey > tracey-backup.dump
```

To verify a Docker Compose deployment after maintenance, confirm container health and check logs on `stderr`.

```bash
docker compose ps
docker compose logs --tail=100 server worker scheduler
```

## Manage retention and storage cleanup

Workspace retention is controlled per organization with `retention_days` set to at least `7`. Each minute, `ExpireSessions` deletes up to 100 sessions whose `last_activity_at` is older than the workspace retention window.

Deleting a session cascades to its `trace_events` rows and queues any offloaded object keys in `trace_object_cleanup`. `CleanObjects` removes those objects from S3 and local fallback storage. Failed deletions are retried after five minutes.

If an S3 upload fails mid-batch, Tracey keeps the inline `raw_payload` in PostgreSQL and leaves the pre-registered key in `trace_object_cleanup` for later removal.

## Tune ingestion rate limits

Tracey enforces per-device and per-organization ingestion limits via `TRACEY_INGEST_RATE_PER_MIN` (default `180`) and `TRACEY_ORG_INGEST_RATE_PER_MIN` (default `1800`). Exceeding either limit returns HTTP `429` with `Retry-After`, and `X-RateLimit-Limit` headers.

Each server process allows two concurrent large-batch uploads. Additional large uploads receive HTTP `429` with `{"error":"busy"}` and `Retry-After: 5`.

## Plan Upgrades and Schema Migrations

Take a full PostgreSQL 16 backup before any version upgrade and verify that the dump restores cleanly into an isolated database.

Schema changes that modify session identity, such as migrating from `org+agent+external` to `org+device+agent+external`, require a maintenance window so mixed versions of `server`, `worker`, and `scheduler` never access the database concurrently. Scale down or stop all application replicas, run the one-shot `migrate` step for the target version, and start `server`, `worker`, and `scheduler` together on the same release image or binary.

For backward-compatible rolling upgrades, run the pre-upgrade migration job first, deploy the matching version across `server`, `worker`, and `scheduler`, and confirm `/up` and `/api/v1/health` return success before completing the rollout.

If an upgrade or migration fails, stop the new `server`, `worker`, and `scheduler` instances, restore the pre-upgrade PostgreSQL 16 backup, and restart the previous release image or binary version.

## Diagnose common failures

Check `LOG_CHANNEL=stderr` output with `LOG_LEVEL=info` when investigating issues.

- **HTTP `423 Locked` on ingest** indicates the device is paused or the organization `AllowedAgents` policy leaves no enabled agents for that device.
- **HTTP `403 Forbidden` on ingest or heartbeat** indicates a revoked device token, an insufficient device scope, an agent blocked by `AllowedAgents` (`agent_not_enabled`), or a device user removed from the organization.
- **HTTP `429 Too Many Requests`** indicates device or organization rate limits or concurrent large-upload saturation.
- **Stale pricing data across pods** on Kubernetes occurs when `server`, `worker`, and `scheduler` use separate `emptyDir` mounts for `/app/storage`. Configure a shared `ReadWriteMany` PVC as described in [Kubernetes Deployment](../kubernetes/).
- **Growing `trace_object_cleanup` table** indicates S3 delete failures or missing S3 credentials on the `worker` process. Verify `AWS_BUCKET`, region, endpoint, and IAM permissions.
