Documentation is published at `https://karakanb.github.io/tracey/` once GitHub Pages is enabled.

## Release Assets

- Client binaries for supported platforms, the Helm chart `.tgz` archive, and `SHA256SUMS`
- Individual Cosign 3 keyless `.sigstore.json` signature bundles for every release asset
- Multi-architecture container image `ghcr.io/karakanb/tracey:@TAG@` (`linux/amd64` and `linux/arm64`) signed by digest

Release binaries do not include native Apple notarization or Windows Authenticode signatures. Private rehearsal assets signed with ephemeral `rehearsal.pub` keys are for testing only and are never for production use.

## Verify Release Signatures

Verify `SHA256SUMS` and each downloaded artifact with Cosign 3 before installation.

```bash
cosign verify-blob \
  --bundle SHA256SUMS.sigstore.json \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity 'https://github.com/karakanb/tracey/.github/workflows/release.yml@refs/tags/@TAG@' \
  SHA256SUMS

shasum -a 256 -c SHA256SUMS
```

To verify and install the CLI into `$HOME/.local/bin` from a trusted checkout, run the installer script.

```bash
sh server/public/install.sh --version @VERSION@
```
