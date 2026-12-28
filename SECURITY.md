# Security Policy

## Scope

This policy covers the Spanley server (`server/`), the Go client CLI and daemon (`client/`), the Docker Compose deployment (`docker-compose.yml`), the Helm chart (`charts/spanley/`), and the release packaging and installer scripts (`scripts/`, `server/public/install.sh`).

## Reporting a Vulnerability

Do not open a public GitHub issue for security vulnerabilities.

Report them privately through [GitHub's vulnerability form](https://github.com/karakanb/spanley/security/advisories/new). Only the maintainers can see your report. Include steps to reproduce, the affected versions, and what an attacker could do.

## Data Privacy and Access Boundaries

- Agent traces may contain raw prompts, source code, tool output, file paths, and credentials.
- Client-side secret masking is best effort and does not guarantee removal of every secret.
- Workspace members can view all traces stored in that workspace. Teams function as organizational filters for viewing and organizing traces.

## Operator Security Guidance

### Secrets and Bootstrap

Generate high-entropy values for `POSTGRES_PASSWORD`, `APP_KEY`, and `SPANLEY_BOOTSTRAP_TOKEN` and store them in your secret manager. Spanley has no default production credentials and disables production seeding. After creating the first workspace owner at `/register`, remove `SPANLEY_BOOTSTRAP_TOKEN` from the runtime environment and recreate the server, worker, and scheduler containers or pods. Signup stays closed after initial bootstrap.

### Transport Security

Terminate TLS at your reverse proxy or Kubernetes Ingress controller. DNS and TLS lifecycle management are operator controlled. Set `APP_URL` to your HTTPS origin and set `SESSION_SECURE_COOKIE=true` on remote deployments.

The Spanley CLI enforces HTTPS for all non-loopback server URLs and rejects HTTP redirects so credentials and trace payloads are never forwarded across unexpected hosts.

### Client Installation and Verification

The installer script checks each client binary's Cosign signature before installing it, and stops if the check fails. It needs Cosign 3:

```bash
curl -fsSL https://raw.githubusercontent.com/karakanb/spanley/main/server/public/install.sh | sh -s -- --version 0.0.9
```

The signature covers the binary, not the script itself, which you trust GitHub to serve over HTTPS. If your policy doesn't allow piping a download into a shell, download [`install.sh`](server/public/install.sh), read it, and run it as a file. You can also [verify a release by hand](https://spanley.dev/docs/releases/).

Release binaries are signed with Cosign 3 keyless bundles (`.sigstore.json`) for public `vX.Y.Z` tags. Client binaries do not include native Apple notarization or Windows Authenticode signatures. Prerelease rehearsal assets signed with `rehearsal.pub` are for testing only and must never be deployed to production.

### Managed Enrollment and Device Identity

When enrolling workstations with MDM or automation scripts, supply enrollment tokens through `--token-stdin` or the `SPANLEY_ENROLL_TOKEN` environment variable so secrets stay out of command-line arguments and shell history.

Device session identity is derived from the combination of organization, device, agent, and external session ID. Re-enrolling a workstation creates a new device identity and can split session history. The `git_email` field sent during MDM enrollment is stored as metadata only and does not link user accounts.
