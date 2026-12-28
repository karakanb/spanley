# Spanley Helm Chart

This chart deploys the Spanley `server`, `worker`, and `scheduler` workloads along with an optional pre-install and pre-upgrade database migration job on Kubernetes `>=1.25.0-0`.

## Prerequisites

- Kubernetes `>=1.25.0-0` and Helm v3
- An external PostgreSQL 16 database (the chart does not provision PostgreSQL)
- A Kubernetes Secret named by `existingSecret` (default `spanley-env`) containing `APP_KEY` and `DATABASE_URL` (plus optional `SPANLEY_BOOTSTRAP_TOKEN` if you want to lock `/register` on a public Ingress)
- Operator-managed DNS and TLS certificates if enabling Ingress

## Install or Upgrade

Store production environment variables in a mode `0600` file outside version control (such as `/secure/path/spanley.env`) containing `APP_KEY`, `DATABASE_URL` with `sslmode=verify-full`, `APP_URL`, `SESSION_SECURE_COOKIE=true`, and any OAuth, mail, or S3 credentials. Pre-create the Kubernetes Secret in the `default` namespace from that file so passwords never appear in shell history or Helm values files.

```bash
kubectl create secret generic spanley-env \
  --namespace default \
  --from-env-file=/secure/path/spanley.env
```

Reference `spanley-env` in your Helm values (as documented in [Kubernetes Deployment](https://spanley.dev/docs/kubernetes/)) so `server`, `worker`, `scheduler`, and the pre-upgrade migration job mount the same environment secret.

Install the chart from a release. Each release publishes it as `spanley-X.Y.Z.tgz`.

```bash
helm upgrade --install spanley https://github.com/karakanb/spanley/releases/download/v0.0.8/spanley-0.0.8.tgz \
  --set appUrl=https://spanley.example.com \
  --set existingSecret=spanley-env \
  --set ingress.enabled=true \
  --set ingress.tlsSecret=spanley-tls
```

Verify that the migration job completed and the deployments became ready.

```bash
kubectl rollout status deployment/spanley-spanley-server
kubectl rollout status deployment/spanley-spanley-worker
kubectl rollout status deployment/spanley-spanley-scheduler
```

Open `https://spanley.example.com` to create the first workspace and owner account. Signup closes automatically once the first workspace exists.

## Key Defaults

| Value | Default | Notes |
| --- | --- | --- |
| `image.repository` | `ghcr.io/karakanb/spanley` | Container image repository |
| `image.tag` | `""` | Defaults to `v` plus `Chart.AppVersion` (`v0.1.0`) |
| `image.digest` | `""` | Pins image by digest and overrides `image.tag` |
| `appUrl` | `https://spanley.example.com` | Must be an `https://` origin |
| `existingSecret` | `spanley-env` | Required secret loaded via `envFrom` |
| `serverReplicas` | `1` | Replica count for `server` |
| `workerReplicas` | `1` | Replica count for `worker` |
| `migrate` | `true` | Runs `migrate --force` as a `pre-install,pre-upgrade` Job |
| `storageClaim` | `""` | Existing PVC name for `/app/storage` (uses `emptyDir` when empty) |
| `extraEnv` | `{}` | Additional plain environment variables merged with production defaults |
| `ingress.enabled` | `false` | Requires `ingress.tlsSecret` when `true` |

## Security and Operational Caveats

- Every pod runs with `automountServiceAccountToken: false`, `runAsNonRoot: true`, UID and GID `10001`, `RuntimeDefault` seccomp profile, `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, and all Linux capabilities dropped.
- The chart fixes `APP_ENV=production`, `APP_DEBUG=false`, `SESSION_SECURE_COOKIE=true`, `SESSION_DRIVER=database`, `CACHE_STORE=database`, `QUEUE_CONNECTION=database`, and `LOG_CHANNEL=stderr`.
- The `scheduler` deployment is fixed at one replica with a `Recreate` strategy to prevent duplicate scheduled runs.
- Leaving `storageClaim` empty mounts an ephemeral `emptyDir` at `/app/storage`. Provide a PersistentVolumeClaim or configure S3-compatible object storage environment variables in `existingSecret` for durable trace storage.
- For private registries or prerelease rehearsals, configure `imagePullSecrets` and pin `image.digest`. Never deploy rehearsal images or charts signed with `rehearsal.pub` to production.
