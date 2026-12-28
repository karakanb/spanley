#!/bin/sh
# Installs a Spanley release from GitHub after verifying its Cosign signature.
set -eu
version=
dest="${HOME}/.local/bin"
while [ "$#" -gt 0 ]; do
    case "$1" in
        --version) version=${2#v}; shift 2 ;;
        --dir) dest=$2; shift 2 ;;
        *) echo "Usage: install.sh --version X.Y.Z [--dir PATH]" >&2; exit 2 ;;
    esac
done
case "$version" in ''|*[!0-9.]*) exit 2;; esac
printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || exit 2
case "$dest" in /*) ;; *) echo "Use an absolute directory" >&2; exit 2;; esac
command -v cosign >/dev/null || { echo 'Install Cosign 3 before running this installer.' >&2; exit 1; }
case "$(uname -s)" in Darwin) os=darwin;; Linux) os=linux;; *) exit 2;; esac
case "$(uname -m)" in x86_64|amd64) arch=amd64;; arm64|aarch64) arch=arm64;; *) exit 2;; esac
asset="spanley-$version-$os-$arch"
repo=https://github.com/karakanb/spanley
url="$repo/releases/download/v$version"
tmp=$(mktemp -d)
trap 'rm -r "$tmp"' EXIT
trap 'exit 1' INT TERM HUP
for name in "$asset" "$asset.sigstore.json"; do
    curl --proto '=https' --proto-redir '=https' --fail --silent --show-error --location --retry 3 "$url/$name" -o "$tmp/$name"
done
cosign verify-blob --bundle "$tmp/$asset.sigstore.json" \
    --certificate-identity "$repo/.github/workflows/release.yml@refs/tags/v$version" \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com "$tmp/$asset"
mkdir -p "$dest"
stage=$(mktemp "$dest/.spanley.XXXXXXXX")
trap 'rm -r "$tmp"; rm -f "$stage"' EXIT
install -m 0755 "$tmp/$asset" "$stage"
mv -f "$stage" "$dest/spanley"
printf 'Installed %s/spanley\n' "$dest"
