#!/bin/bash
# All-in-one macOS MDM installer and enrollment script for Jamf Pro, Mosyle, Kandji, Fleet, and Intune.
# Downloads the official Spanley binary for the host architecture, verifies its SHA-256 checksum against
# the release SHA256SUMS manifest, installs /usr/local/bin/spanley (root:wheel 0755), enrolls the active
# console user, and installs the user LaunchAgent.
#
# Jamf Pro parameters:
#   $4 = HTTPS server URL (e.g. https://spanley.example.com)
#   $5 = Organization enrollment token
#   $6 = Spanley release version without leading "v" (e.g. 0.1.0)
#   $7 = Optional GitHub repository (default: karakanb/spanley)
#
# Mosyle / Kandji / Fleet / Intune:
#   Set SPANLEY_SERVER, SPANLEY_ENROLL_TOKEN, SPANLEY_VERSION (and optionally SPANLEY_REPO) above or in your MDM.

set -euo pipefail

server="${4:-${SPANLEY_SERVER:-}}"
token="${5:-${SPANLEY_ENROLL_TOKEN:-}}"
version="${6:-${SPANLEY_VERSION:-}}"
repo="${7:-${SPANLEY_REPO:-karakanb/spanley}}"
version="${version#v}"

[[ "$(id -u)" == 0 ]] || { echo "Must run as root." >&2; exit 2; }
[[ "$server" == https://?* ]] || { echo "Server URL must start with https://" >&2; exit 2; }
[[ -n "$token" ]] || { echo "Enrollment token is required." >&2; exit 2; }
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Release version (X.Y.Z) is required." >&2; exit 2; }
[[ "$repo" =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]] || { echo "Invalid GitHub repo: $repo" >&2; exit 2; }

case "$(uname -m)" in
  arm64|aarch64) arch="arm64" ;;
  x86_64|amd64)  arch="amd64" ;;
  *) echo "Unsupported architecture: $(uname -m)" >&2; exit 2 ;;
esac

asset="spanley-${version}-darwin-${arch}"
base_url="https://github.com/${repo}/releases/download/v${version}"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

for name in "$asset" SHA256SUMS; do
  curl --proto '=https' --proto-redir '=https' --fail --silent --show-error --location --retry 3 \
    "${base_url}/${name}" -o "${tmp}/${name}"
done

(
  cd "$tmp"
  grep "  ${asset}$" SHA256SUMS | shasum -a 256 -c -
)

bin="/usr/local/bin/spanley"
mkdir -p /usr/local/bin
stage=$(mktemp /usr/local/bin/.spanley.XXXXXXXX)
trap 'rm -rf "$tmp"; rm -f "$stage"' EXIT
install -o root -g wheel -m 0755 "${tmp}/${asset}" "$stage"
xattr -dr com.apple.quarantine "$stage" 2>/dev/null || true
mv -f "$stage" "$bin"

user="$(stat -f %Su /dev/console)"
[[ -n "$user" && "$user" != root && "$user" != loginwindow && "$user" != _mbsetupuser ]] || {
  echo "Installed $bin (no active console user logged in yet; enrollment deferred)."
  exit 0
}

uid_num="$(id -u "$user")"
home="$(dscl . -read "/Users/$user" NFSHomeDirectory | cut -d ' ' -f2-)"
[[ "$home" == /* ]] || exit 1

if [[ ! -e "$home/.config/spanley/config.json" ]]; then
  printf '%s\n' "$token" | launchctl asuser "$uid_num" sudo -H -u "$user" -- "$bin" enroll --server "$server" --token-stdin
fi
unset token SPANLEY_ENROLL_TOKEN

launchctl asuser "$uid_num" sudo -H -u "$user" -- "$bin" install-service
