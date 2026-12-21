---
title: Releases and Verification
description: Install and verify Cosign-signed client binaries, Helm charts, and container images.
---

Release builds publish signed client binaries (`darwin-arm64`, `darwin-amd64`, `linux-amd64`, `linux-arm64`, `windows-amd64.exe`), an unsigned universal macOS `.pkg` (`spanley-X.Y.Z-macos-universal.pkg`), the Helm chart `.tgz`, `SHA256SUMS`, and multi-architecture container images (`linux/amd64`, `linux/arm64`) from `main`. Check the [GitHub Releases](https://github.com/karakanb/spanley/releases) page for the latest tag — `0.1.0` below is an example.

## Installing a verified client binary

Run the installer script from a local checkout (rather than piping `curl` into `sh`). It requires Cosign 3, downloads the binary and its `.sigstore.json` bundle from GitHub Releases, verifies the keyless signature, and installs `spanley` to `$HOME/.local/bin`:

```bash
sh server/public/install.sh --version 0.1.0
```

Use `--dir /usr/local/bin` to install somewhere else.

## Verifying release artifacts manually

Stable `vX.Y.Z` releases are signed by `.github/workflows/release.yml` using Cosign 3 keyless signing. Every binary, the Helm chart archive, and `SHA256SUMS` ships with a matching `.sigstore.json` bundle.

Verify a client binary:

```bash
VERSION=0.1.0
ASSET="spanley-${VERSION}-linux-amd64"
REPO="https://github.com/karakanb/spanley"

cosign verify-blob \
  --bundle "${ASSET}.sigstore.json" \
  --certificate-identity "${REPO}/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  "${ASSET}"
```

Verify `SHA256SUMS` and check downloaded files against it:

```bash
cosign verify-blob \
  --bundle "SHA256SUMS.sigstore.json" \
  --certificate-identity "${REPO}/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  SHA256SUMS

grep "  ${ASSET}$" SHA256SUMS | shasum -a 256 -c -
```

Verify the Helm chart archive:

```bash
cosign verify-blob \
  --bundle "spanley-${VERSION}.tgz.sigstore.json" \
  --certificate-identity "${REPO}/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  "spanley-${VERSION}.tgz"
```

## Verifying container images

Resolve the manifest digest for `ghcr.io/karakanb/spanley:vX.Y.Z` and verify it with Cosign 3:

```bash
DIGEST=$(docker buildx imagetools inspect ghcr.io/karakanb/spanley:v0.1.0 --format '{{json .Manifest.Digest}}' | tr -d '"')

cosign verify \
  --certificate-identity "https://github.com/karakanb/spanley/.github/workflows/release.yml@refs/tags/v0.1.0" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  "ghcr.io/karakanb/spanley@${DIGEST}"
```

To run a published image with Docker Compose:

```bash
export SPANLEY_IMAGE="ghcr.io/karakanb/spanley:v0.1.0"
docker compose pull server postgres
docker compose up -d --no-build --wait
```

## Signing caveats

- **No Apple notarization or Windows Authenticode**: Client binaries rely on Cosign signatures rather than macOS notarization or Windows Authenticode certificates.
- **Rehearsal tags (`vX.Y.Z-rc.N`)**: Pre-release pipeline test tags are signed offline with an ephemeral test key (`rehearsal.pub`) so test metadata stays out of public Sigstore logs. Don't deploy rehearsal assets in production.

## Maintainer checklist (going public)

Before cutting the first public stable tag on GitHub:

1. Protect `main` and `v*` tag rules so only maintainers can push or delete release tags (Cosign keyless signatures bind directly to `.github/workflows/release.yml@refs/tags/vX.Y.Z`).
2. Add a `release` GitHub environment with required reviewers so stable tags wait for manual approval before signing.
3. Clean up any old private workflow runs, rehearsal releases, or test container images you don't want public.
4. Deploy the `docs/` site to Cloudflare Pages (build command `npm run build`, output directory `dist`) on `https://spanley.dev`.
5. Check GHCR package visibility separately — making a repo public doesn't automatically make its container packages public.
6. Enable GitHub private vulnerability reporting under the repository's Security tab.

If a release workflow fails mid-run, delete the incomplete draft release, fix the issue on `main`, and cut a new tag.
