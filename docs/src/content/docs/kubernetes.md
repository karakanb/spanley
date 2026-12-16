---
title: Kubernetes Deployment
description: Deploy Tracey on Kubernetes with Helm, external PostgreSQL over TLS, Ingress, and S3 object storage.
---

The Helm chart in `charts/tracey` deploys the Tracey HTTP server, queue worker, scheduler, and a database migration hook on Kubernetes 1.25 or newer. You provide PostgreSQL 16, DNS, TLS certificates, and an Ingress controller.

## Create the environment Secret

Store application keys, database credentials, and object storage credentials in a precreated Kubernetes Secret. Generate random secrets with `openssl` and write a local manifest outside version control.

```bash
export APP_KEY="base64:$(openssl rand -base64 32)"
export TRACEY_BOOTSTRAP_TOKEN="$(openssl rand -hex 32)"
```

Save the Secret manifest to `tracey-env.yaml` with `chmod 600 tracey-env.yaml`. Use TLS for external PostgreSQL connections.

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

Apply the namespace and Secret from the file.

```bash
kubectl create namespace tracey
kubectl apply -f tracey-env.yaml
```

## Configure Helm values

Create `values-prod.yaml` with your HTTPS origin, Secret name, Ingress TLS secret, and managed S3 settings. The chart requires `appUrl` to be an HTTPS origin and requires `ingress.tlsSecret` when Ingress is enabled.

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

The tag `v0.1.0` is an example. For immutable deployments, set `image.digest` to a verified `sha256` digest from a published release.

## Install and run migrations

When `migrate` is `true`, Helm runs a `pre-install` and `pre-upgrade` Job that executes `/app/tracey-server migrate --force` with `backoffLimit: 1` and `activeDeadlineSeconds: 900`. Successful migration jobs are deleted automatically by the hook policy.

Install from a trusted repository checkout or from a verified chart `.tgz` release asset.

```bash
helm upgrade --install tracey ./charts/tracey \
  --namespace tracey \
  -f values-prod.yaml \
  --wait --timeout 10m
```

## Verify the deployment

Check that all workloads are ready and that the health endpoints respond over HTTPS.

```bash
kubectl -n tracey rollout status deployment/tracey-tracey-server
kubectl -n tracey rollout status deployment/tracey-tracey-worker
kubectl -n tracey rollout status deployment/tracey-tracey-scheduler
curl -fsS https://tracey.example.com/up
curl -fsS https://tracey.example.com/api/v1/health
```

The `/api/v1/health` endpoint returns JSON containing `"status":"ok"` and `"service":"tracey"`.

Create the first workspace owner at `https://tracey.example.com/register` using `TRACEY_BOOTSTRAP_TOKEN`. Remove `TRACEY_BOOTSTRAP_TOKEN` from `tracey-env.yaml`, re-apply the Secret, and restart the workloads so the token is no longer present in pod environments.

```bash
kubectl apply -f tracey-env.yaml
kubectl -n tracey rollout restart deployment/tracey-tracey-server deployment/tracey-tracey-worker deployment/tracey-tracey-scheduler
```

## Upgrade a release

Review [Operations](../operations/) before upgrading so PostgreSQL backups are current. Update the image tag or digest in `values-prod.yaml` and run `helm upgrade`.

```bash
helm upgrade tracey ./charts/tracey \
  --namespace tracey \
  -f values-prod.yaml \
  --wait --timeout 10m
```

## Operational limits

By default, `storageClaim` is empty and each pod mounts a separate `emptyDir` at `/app/storage`. Separate server, worker, and scheduler pods do not share the model pricing refresh cache or local storage fallback when using `emptyDir`. Provision an existing `ReadWriteMany` PersistentVolumeClaim and set `storageClaim` so all pods share `/app/storage`.

The scheduler Deployment is fixed at one replica with a `Recreate` strategy. All pods disable service account token automounting, run as UID and GID `10001` with a read-only root filesystem, drop all Linux capabilities, and use the `RuntimeDefault` seccomp profile.
