#!/usr/bin/env bash
set -euo pipefail
version=${1:?version}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]] || exit 2
cd "$(dirname "$0")/../dist/$version"
shasum -a 256 -c SHA256SUMS
if [[ $version == *-rc.* ]]; then
  # Test-only keys. Never submit private project metadata to public Sigstore services.
  keydir=$(mktemp -d)
  trap 'rm -r "$keydir"' EXIT
  export COSIGN_PASSWORD=""
  cosign generate-key-pair --output-key-prefix "$keydir/test"
  cp "$keydir/test.pub" rehearsal.pub
  echo '{"mediaType":"application/vnd.dev.sigstore.signingconfig.v0.2+json"}' > "$keydir/offline.json"
  sign=(--key "$keydir/test.key" --signing-config "$keydir/offline.json")
  verify=(--key rehearsal.pub --insecure-ignore-tlog)
else
  [[ ${GITHUB_REF:-} == "refs/tags/v$version" && ${GITHUB_REPOSITORY:-} == karakanb/spanley ]]
  sign=()
  verify=(--certificate-identity "https://github.com/karakanb/spanley/.github/workflows/release.yml@refs/tags/v$version"
    --certificate-oidc-issuer https://token.actions.githubusercontent.com)
fi
for asset in "spanley-$version-"{darwin-arm64,darwin-amd64,linux-amd64,linux-arm64,windows-amd64.exe,macos-universal.pkg} "spanley-$version.tgz" SHA256SUMS; do
  cosign sign-blob --yes "${sign[@]}" --bundle "$asset.sigstore.json" "$asset"
  cosign verify-blob "${verify[@]}" --bundle "$asset.sigstore.json" "$asset"
done
