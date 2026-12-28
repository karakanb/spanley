---
title: Releases and verification
description: Install and verify Cosign-signed client binaries, Helm charts, and container images.
---

Release builds publish signed client binaries (`darwin-arm64`, `darwin-amd64`, `linux-amd64`, `linux-arm64`, `windows-amd64.exe`), an unsigned universal macOS `.pkg` (`spanley-X.Y.Z-macos-universal.pkg`), the Helm chart `.tgz`, `SHA256SUMS`, and multi-architecture container images (`linux/amd64`, `linux/arm64`) from `main`. Check the [GitHub Releases](https://github.com/karakanb/spanley/releases) page for the latest version and use it in place of `0.0.9` below.

## Installing a verified client binary

The [installer script](https://github.com/karakanb/spanley/blob/main/server/public/install.sh) requires Cosign 3. It downloads the binary and its `.sigstore.json` bundle from GitHub Releases, verifies the keyless signature, and installs `spanley` to `$HOME/.local/bin`:

```bash
curl -fsSL https://raw.githubusercontent.com/karakanb/spanley/main/server/public/install.sh | sh -s -- --version 0.0.9
```

Add `--dir /usr/local/bin` to install somewhere else. To read the script before running it:

```bash
curl -fsSLO https://raw.githubusercontent.com/karakanb/spanley/main/server/public/install.sh
less install.sh
sh install.sh --version 0.0.9
```

## Verifying release artifacts manually

Stable `vX.Y.Z` releases are signed by `.github/workflows/release.yml` using Cosign 3 keyless signing. Every binary, the Helm chart archive, and `SHA256SUMS` ships with a matching `.sigstore.json` bundle.

Download a client binary and its signature, then verify it:

```bash
VERSION=0.0.9
ASSET="spanley-${VERSION}-linux-amd64"
REPO="https://github.com/karakanb/spanley"

curl -fsSLO "${REPO}/releases/download/v${VERSION}/${ASSET}"
curl -fsSLO "${REPO}/releases/download/v${VERSION}/${ASSET}.sigstore.json"

cosign verify-blob \
  --bundle "${ASSET}.sigstore.json" \
  --certificate-identity "${REPO}/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  "${ASSET}"
```

Verify `SHA256SUMS` and check downloaded files against it:

```bash
curl -fsSLO "${REPO}/releases/download/v${VERSION}/SHA256SUMS"
curl -fsSLO "${REPO}/releases/download/v${VERSION}/SHA256SUMS.sigstore.json"

cosign verify-blob \
  --bundle "SHA256SUMS.sigstore.json" \
  --certificate-identity "${REPO}/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  SHA256SUMS

grep "  ${ASSET}$" SHA256SUMS | shasum -a 256 -c -
```

Verify the Helm chart archive:

```bash
curl -fsSLO "${REPO}/releases/download/v${VERSION}/spanley-${VERSION}.tgz"
curl -fsSLO "${REPO}/releases/download/v${VERSION}/spanley-${VERSION}.tgz.sigstore.json"

cosign verify-blob \
  --bundle "spanley-${VERSION}.tgz.sigstore.json" \
  --certificate-identity "${REPO}/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  "spanley-${VERSION}.tgz"
```

## Verifying container images

Resolve the manifest digest for `ghcr.io/karakanb/spanley:vX.Y.Z` and verify it with Cosign 3:

```bash
DIGEST=$(docker buildx imagetools inspect ghcr.io/karakanb/spanley:v0.0.9 --format '{{json .Manifest.Digest}}' | tr -d '"')

cosign verify \
  --certificate-identity "https://github.com/karakanb/spanley/.github/workflows/release.yml@refs/tags/v0.0.9" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  "ghcr.io/karakanb/spanley@${DIGEST}"
```

To run a published image with Docker Compose, see [Production deployment](../enterprise/#one-machine-with-docker-compose).

## Signing caveats

- **No Apple notarization or Windows Authenticode**: Client binaries rely on Cosign signatures rather than macOS notarization or Windows Authenticode certificates.
- **Rehearsal tags (`vX.Y.Z-rc.N`)**: Pre-release pipeline test tags are signed offline with an ephemeral test key (`rehearsal.pub`) so test metadata stays out of public Sigstore logs. Don't deploy rehearsal assets in production.
