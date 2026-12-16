---
title: Releases and Verification
description: Verify signed Tracey client binaries, checksums, Helm charts, and container images, and follow the maintainer release checklist.
---

Tracey release workflows publish signed client binaries, Helm chart archives, checksum manifests, and multi-architecture container images from `main`. All version numbers below such as `v0.1.0` are examples. Verify the exact tag you intend to deploy from the GitHub Releases page once releases are published.

## Install a verified client binary

Run the public installer from a trusted local checkout of the repository. Never pipe a remote URL directly into `sh`. The script requires Cosign 3, downloads the binary and its `.sigstore.json` bundle from GitHub Releases, verifies the keyless signature, and installs `tracey` into `$HOME/.local/bin`.

```bash
sh server/public/install.sh --version 0.1.0
```

Pass `--dir /usr/local/bin` to choose a different absolute installation directory.

## Verify release artifacts manually

Public stable `vX.Y.Z` tags are signed by `.github/workflows/release.yml` using Cosign 3 keyless signing. Each client binary, the Helm chart `.tgz`, and `SHA256SUMS` has an individual `.sigstore.json` bundle.

Verify a client binary directly with Cosign 3.

```bash
VERSION=0.1.0
ASSET="tracey-${VERSION}-linux-amd64"
REPO="https://github.com/karakanb/tracey"

cosign verify-blob \
  --bundle "${ASSET}.sigstore.json" \
  --certificate-identity "${REPO}/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  "${ASSET}"
```

Verify the `SHA256SUMS` manifest signature and then validate downloaded files against it.

```bash
cosign verify-blob \
  --bundle "SHA256SUMS.sigstore.json" \
  --certificate-identity "${REPO}/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  SHA256SUMS

grep "  ${ASSET}$" SHA256SUMS | shasum -a 256 -c -
```

Verify the Helm chart archive before running `helm upgrade`.

```bash
cosign verify-blob \
  --bundle "tracey-${VERSION}.tgz.sigstore.json" \
  --certificate-identity "${REPO}/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  "tracey-${VERSION}.tgz"
```

## Verify container images

Public releases publish multi-architecture (`linux/amd64` and `linux/arm64`) server images to `ghcr.io/karakanb/tracey:vX.Y.Z` and sign them by digest. Resolve the manifest digest and verify the signature with Cosign 3.

```bash
DIGEST=$(docker buildx imagetools inspect ghcr.io/karakanb/tracey:v0.1.0 --format '{{json .Manifest.Digest}}' | tr -d '"')

cosign verify \
  --certificate-identity "https://github.com/karakanb/tracey/.github/workflows/release.yml@refs/tags/v0.1.0" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  "ghcr.io/karakanb/tracey@${DIGEST}"
```

To deploy a published image with Docker Compose, set `TRACEY_IMAGE` before pulling and starting services.

```bash
export TRACEY_IMAGE="ghcr.io/karakanb/tracey:v0.1.0"
docker compose pull server postgres
docker compose up -d --no-build --wait
```

## Rehearsal tags and release limitations

Private release candidate tags such as `v0.1.0-rc.1` are signed with an ephemeral test key (`rehearsal.pub`) offline so private metadata is never submitted to public Sigstore services. Rehearsal assets are for pipeline testing only and must never be used in production.

Tracey client binaries do not include native Apple notarization on macOS or Windows Authenticode code signing. The Helm chart is distributed as a `.tgz` asset on GitHub Releases.

## Maintainer release checklist

Complete these checks on `main` before tagging a public stable release.

1. Run `make test`, `make docs-build`, `make chart-test`, and `scripts/package.sh 0.1.0` locally and confirm all checks pass.
2. Confirm no secrets, `.env` files, or `rehearsal.pub` keys are staged or tracked in git.
3. Verify the GHCR package visibility for `ghcr.io/karakanb/tracey` is set appropriately before making the repository public.
4. Enable GitHub Pages from GitHub Actions in repository settings so the documentation site publishes to `https://karakanb.github.io/tracey/`.
5. Push the signed stable tag `vX.Y.Z` from `main` and confirm `.github/workflows/release.yml` verifies all signatures and publishes the GitHub Release and GHCR images.
