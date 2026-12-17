---
title: Kubernetes Deployment
description: Deploy Tracey on Kubernetes with the Helm chart, external PostgreSQL over TLS, Ingress, and S3 storage.
---

The Helm chart in `charts/tracey` deploys the Tracey HTTP server, queue worker, scheduler, and a pre-upgrade migration Job on Kubernetes 1.25+. You bring your own PostgreSQL 16 database, DNS, TLS certs, and Ingress controller.

## 1. Create the environment Secret

Generate `APP_KEY` and `TRACEY_BOOTSTRAP_TOKEN`:

```bash
export APP_KEY="base64:$(openssl rand -base64 32)"
export TRACEY_BOOTSTRAP_TOKEN="$(openssl rand -hex 32)"
```

Write a local Secret manifest (`tracey-env.yaml`, `chmod 600`, kept out of git) pointing at your PostgreSQL 16 instance over TLS:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: tracey-env
  namespace: tracey
type: Opaque
stringData:
  APP_KEY: "base64:REPLACE_WITH_GENERATED_KEY"
  DATABASE_URL: "postgres://tracey:REPLACE_WITH_DB_PASSWORD@pg.example.internal:5432/tracey?sslmode=verify-full"
  TRACEY_BOOTSTRAP_TOKEN: "REPLACE_WITH_BOOTSTRAP_TOKEN"
  AWS_ACCESS_KEY_ID: "REPLACE_WITH_ACCESS_KEY"
  AWS_SECRET_ACCESS_KEY: "REPLACE_WITH_SECRET_KEY"
```

Create the namespace and apply the Secret:

```bash
kubectl create namespace tracey
kubectl apply -f tracey-env.yaml
```

## 2. Configure Helm values

Create `values-prod.yaml`. The chart requires `appUrl` to be HTTPS and requires `ingress.tlsSecret` whenever Ingress is enabled.

```yaml
image:
  repository: ghcr.io/karakanb/tracey
  tag: v0.1.0
  pullPolicy: IfNotPresent

appUrl: https://tracey.example.com
existingSecret: tracey-env
serverReplicas: 2
workerReplicas: 2
migrate: true
storageClaim: tracey-storage-rwx

extraEnv:
  TRACEY_S3_DISK: s3
  AWS_DEFAULT_REGION: us-east-1
  AWS_BUCKET: tracey-traces-prod
  AWS_ENDPOINT: ""
  AWS_USE_PATH_STYLE_ENDPOINT: "false"
  DB_STICKY: "true"

ingress:
  enabled: true
  className: nginx
  tlsSecret: tracey-tls
  annotations:
    nginx.ingress.kubernetes.io/proxy-body-size: "128m"
    nginx.ingress.kubernetes.io/proxy-read-timeout: "120"
```

If you want immutable deploys, pin `image.digest` to the verified `sha256` digest from the release.

## 3. Install and run migrations

With `migrate: true`, Helm runs a `pre-install` / `pre-upgrade` Job executing `/app/tracey-server migrate --force` (`backoffLimit: 1`, `activeDeadlineSeconds: 900`). Successful jobs are cleaned up automatically.

```bash
helm upgrade --install tracey ./charts/tracey \
  --namespace tracey \
  -f values-prod.yaml \
  --wait --timeout 10m
```

## 4. Verify and lock down bootstrap signup

Check rollout status and health endpoints:

```bash
kubectl -n tracey rollout status deployment/tracey-tracey-server
kubectl -n tracey rollout status deployment/tracey-tracey-worker
kubectl -n tracey rollout status deployment/tracey-tracey-scheduler
curl -fsS https://tracey.example.com/up
curl -fsS https://tracey.example.com/api/v1/health
```

`/api/v1/health` returns JSON with `"status":"ok"` and `"service":"tracey"`.

Create the first workspace owner at `https://tracey.example.com/register` using `TRACEY_BOOTSTRAP_TOKEN`. Then remove `TRACEY_BOOTSTRAP_TOKEN` from `tracey-env.yaml`, re-apply the Secret, and restart the deployments so the token is gone from pod environments:

```bash
kubectl apply -f tracey-env.yaml
kubectl -n tracey rollout restart \
  deployment/tracey-tracey-server \
  deployment/tracey-tracey-worker \
  deployment/tracey-tracey-scheduler
```

## Upgrading

Take a fresh Postgres backup first (see [Operations](../operations/)), bump `image.tag` or `image.digest` in `values-prod.yaml`, and run:

```bash
helm upgrade tracey ./charts/tracey \
  --namespace tracey \
  -f values-prod.yaml \
  --wait --timeout 10m
```

## Things to keep in mind

- **Shared storage (`/app/storage`)**: If `storageClaim` is empty, each pod gets its own `emptyDir` at `/app/storage`, which means the server, worker, and scheduler won't share the model pricing cache or local storage fallback. Provision a `ReadWriteMany` PVC and set `storageClaim` in production.
- **Scheduler**: Fixed at 1 replica with a `Recreate` strategy so scheduled jobs don't double-enqueue.
- **Pod security**: All pods disable service account token automounting, run as UID/GID `10001` with a read-only root filesystem, drop all Linux capabilities, and use the `RuntimeDefault` seccomp profile.
