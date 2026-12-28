---
title: Kubernetes
description: Deploy Spanley on Kubernetes with the Helm chart, external PostgreSQL over TLS, Ingress, and S3 storage.
---

The [Helm chart](https://github.com/karakanb/spanley/tree/main/charts/spanley) deploys the Spanley HTTP server, queue worker, scheduler, and a pre-upgrade migration Job on Kubernetes 1.25+. You bring your own PostgreSQL 16 database, DNS, TLS certs, and Ingress controller.

## 1. Create the environment Secret

Generate `APP_KEY`:

```bash
export APP_KEY="base64:$(openssl rand -base64 32)"
```

Write a local Secret manifest (`spanley-env.yaml`, `chmod 600`, kept out of git) pointing at your PostgreSQL 16 instance over TLS:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: spanley-env
  namespace: spanley
type: Opaque
stringData:
  APP_KEY: "base64:REPLACE_WITH_GENERATED_KEY"
  DATABASE_URL: "postgres://spanley:REPLACE_WITH_DB_PASSWORD@pg.example.internal:5432/spanley?sslmode=verify-full"
  AWS_ACCESS_KEY_ID: "REPLACE_WITH_ACCESS_KEY"
  AWS_SECRET_ACCESS_KEY: "REPLACE_WITH_SECRET_KEY"
```

*(If your Ingress is publicly reachable during first boot, you can optionally include `SPANLEY_BOOTSTRAP_TOKEN` to lock `/register` until you create the first owner.)*

Create the namespace and apply the Secret:

```bash
kubectl create namespace spanley
kubectl apply -f spanley-env.yaml
```

## 2. Configure Helm values

Create `values-prod.yaml`. The chart requires `appUrl` to be HTTPS and requires `ingress.tlsSecret` whenever Ingress is enabled.

```yaml
image:
  repository: ghcr.io/karakanb/spanley
  tag: v0.0.9
  pullPolicy: IfNotPresent

appUrl: https://spanley.example.com
existingSecret: spanley-env
serverReplicas: 2
workerReplicas: 2
migrate: true
storageClaim: spanley-storage-rwx

extraEnv:
  SPANLEY_S3_DISK: s3
  AWS_DEFAULT_REGION: us-east-1
  AWS_BUCKET: spanley-traces-prod
  AWS_ENDPOINT: ""
  AWS_USE_PATH_STYLE_ENDPOINT: "false"
  DB_STICKY: "true"

ingress:
  enabled: true
  className: nginx
  tlsSecret: spanley-tls
  annotations:
    nginx.ingress.kubernetes.io/proxy-body-size: "128m"
    nginx.ingress.kubernetes.io/proxy-read-timeout: "120"
```

If you want immutable deploys, pin `image.digest` to the verified `sha256` digest from the release.

## 3. Install and run migrations

With `migrate: true`, Helm runs a `pre-install` / `pre-upgrade` Job executing `/app/spanley-server migrate --force` (`backoffLimit: 1`, `activeDeadlineSeconds: 900`). Successful jobs are cleaned up automatically.

Helm installs the chart straight from the release:

```bash
CHART=https://github.com/karakanb/spanley/releases/download/v0.0.9/spanley-0.0.9.tgz
helm upgrade --install spanley "$CHART" \
  --namespace spanley \
  -f values-prod.yaml \
  --wait --timeout 10m
```

## 4. Verify and create the first workspace

Check rollout status and health endpoints:

```bash
kubectl -n spanley rollout status deployment/spanley-spanley-server
kubectl -n spanley rollout status deployment/spanley-spanley-worker
kubectl -n spanley rollout status deployment/spanley-spanley-scheduler
curl -fsS https://spanley.example.com/up
curl -fsS https://spanley.example.com/api/v1/health
```

`/api/v1/health` returns JSON with `"status":"ok"` and `"service":"spanley"`.

Open `https://spanley.example.com` to create the first workspace and owner account. Signup closes automatically once the workspace is created.

## Upgrading

Take a fresh Postgres backup first (see [Operations](../operations/)), bump `image.tag` or `image.digest` in `values-prod.yaml`, and run this with the chart from the same release:

```bash
CHART=https://github.com/karakanb/spanley/releases/download/v0.0.9/spanley-0.0.9.tgz
helm upgrade spanley "$CHART" \
  --namespace spanley \
  -f values-prod.yaml \
  --wait --timeout 10m
```

## Things to keep in mind

- **Shared storage (`/app/storage`)**: If `storageClaim` is empty, each pod gets its own `emptyDir` at `/app/storage`, which means the server, worker, and scheduler won't share the model pricing cache or local storage fallback. Provision a `ReadWriteMany` PVC and set `storageClaim` in production.
- **Scheduler**: Fixed at 1 replica with a `Recreate` strategy so scheduled jobs don't double-enqueue.
- **Pod security**: All pods disable service account token automounting, run as UID/GID `10001` with a read-only root filesystem, drop all Linux capabilities, and use the `RuntimeDefault` seccomp profile.
