Documentation is published at <https://spanley.dev/docs/>.

## Release Assets

- Client binaries for macOS (`arm64`, `amd64`), Linux (`amd64`, `arm64`), and Windows (`amd64`), an unsigned universal macOS `.pkg` installer for MDM, the Helm chart `.tgz` archive, and `SHA256SUMS`
- Individual Cosign 3 keyless `.sigstore.json` signature bundles for every release asset
- Multi-architecture container image `ghcr.io/karakanb/spanley:@TAG@` (`linux/amd64` and `linux/arm64`) signed by digest

Release binaries do not include native Apple notarization or Windows Authenticode signatures. Private rehearsal assets signed with ephemeral `rehearsal.pub` keys are for testing only and are never for production use.

## Verify Release Signatures

Verify `SHA256SUMS` and each downloaded artifact with Cosign 3 before installation.

```bash
cosign verify-blob \
  --bundle SHA256SUMS.sigstore.json \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity 'https://github.com/karakanb/spanley/.github/workflows/release.yml@refs/tags/@TAG@' \
  SHA256SUMS

shasum -a 256 -c SHA256SUMS
```

To verify and install the CLI into `$HOME/.local/bin` run the installer script. It needs Cosign 3.

```bash
curl -fsSL https://raw.githubusercontent.com/karakanb/spanley/@TAG@/server/public/install.sh | sh -s -- --version @VERSION@
```
