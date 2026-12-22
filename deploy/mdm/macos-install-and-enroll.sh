#!/bin/bash
# All-in-one macOS MDM installer for Jamf Pro, Mosyle, Kandji, Fleet, and Intune. Safe to run again to
# upgrade or repair an existing install.
#
# Runs as root. Downloads the Spanley release binary for the host architecture, checks it against the
# release SHA256SUMS, and installs it for the logged-in console user at ~/.local/bin/spanley, owned by
# that user, so the daemon can keep itself up to date with signed releases. It then enrolls the user if
# they are not enrolled yet, (re)installs the user LaunchAgent, and removes the root-owned
# /usr/local/bin/spanley left by older installs. Add ~/.local/bin to PATH to use the CLI in a terminal.
#
# Settings (Jamf Pro parameter, or environment variable for other MDMs):
#   $4 SPANLEY_SERVER        HTTPS server URL. Needed only to enroll a new device.
#   $5 SPANLEY_ENROLL_TOKEN  Organization enrollment token. Needed only to enroll a new device.
#                            Both default to the values in the dev.spanley.agent configuration profile.
#   $6 SPANLEY_VERSION       Release version without "v" (e.g. 0.0.4). Default: the latest release.
#   $7 SPANLEY_REPO          GitHub repository. Default: karakanb/spanley.
#   $8 SPANLEY_AUTO_UPDATE   Set to "false" to keep this version instead of updating automatically.

set -euo pipefail

# The server URL and token can also come from the dev.spanley.agent configuration profile (see
# dev.spanley.agent.mobileconfig), which keeps the enrollment token out of the MDM script.
managed="/Library/Managed Preferences/dev.spanley.agent.plist"
read_managed() {
  if [[ -f "$managed" ]]; then /usr/libexec/PlistBuddy -c "Print :$1" "$managed" 2>/dev/null || true; fi
}
server="${4:-${SPANLEY_SERVER:-$(read_managed ServerURL)}}"
token="${5:-${SPANLEY_ENROLL_TOKEN:-$(read_managed EnrollToken)}}"
version="${6:-${SPANLEY_VERSION:-}}"
repo="${7:-${SPANLEY_REPO:-karakanb/spanley}}"
auto_update="${8:-${SPANLEY_AUTO_UPDATE:-true}}"
version="${version#v}"
pinned="$version"

fail() { echo "spanley: $*" >&2; exit 2; }

[[ "$(id -u)" == 0 ]] || fail "must run as root"
[[ "$repo" =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]] || fail "invalid GitHub repo: $repo"
[[ -z "$server" || "$server" == https://?* ]] || fail "server URL must start with https://"

user="$(stat -f %Su /dev/console)"
if [[ -z "$user" || "$user" == root || "$user" == loginwindow || "$user" == _mbsetupuser ]]; then
  echo "spanley: no user is logged in; run this again once someone is (e.g. at login)."
  exit 0
fi
uid_num="$(id -u "$user")"
home="$(dscl . -read "/Users/$user" NFSHomeDirectory | cut -d ' ' -f2-)"
[[ "$home" == /* && -d "$home" ]] || fail "cannot find the home folder of $user"

# Run a command as the console user in their login session, so launchctl and file ownership are theirs.
as_user() { launchctl asuser "$uid_num" sudo -H -u "$user" -- "$@"; }

bin_dir="$home/.local/bin"
bin="$bin_dir/spanley"
legacy="/usr/local/bin/spanley"
agent="$home/Library/LaunchAgents/dev.spanley.daemon.plist"

# True if the user's binary can update itself: v0.0.4 added that. It runs as the user, since they can
# change the file.
self_updating() {
  local v
  v="$(as_user "$bin" version 2>/dev/null | awk '$1 == "spanley" { sub(/^v/, "", $2); print $2; exit }')"
  [[ "$v" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || return 1
  (( 10#${BASH_REMATCH[1]} * 1000000 + 10#${BASH_REMATCH[2]} * 1000 + 10#${BASH_REMATCH[3]} >= 4 ))
}

# Once set up, the daemon keeps itself current, so scheduled runs only repair a broken install. Pass a
# version to force a reinstall.
if [[ -z "$pinned" && -x "$bin" && ! -e "$legacy" && -e "$home/.config/spanley/config.json" ]] &&
  grep -qF "<string>$bin</string>" "$agent" 2>/dev/null && self_updating &&
  launchctl print "gui/$uid_num/dev.spanley.daemon" >/dev/null 2>&1; then
  echo "spanley: already installed at $bin and running; it updates itself"
  exit 0
fi

if [[ -z "$version" ]]; then
  latest="$(curl --proto '=https' --fail --silent --show-error --head --retry 3 \
    "https://github.com/${repo}/releases/latest" | tr -d '\r' | awk 'tolower($1) == "location:" { print $2 }')"
  version="${latest##*/v}"
fi
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "could not determine a release version (got '$version')"

case "$(uname -m)" in
  arm64|aarch64) arch="arm64" ;;
  x86_64|amd64)  arch="amd64" ;;
  *) fail "unsupported architecture: $(uname -m)" ;;
esac

asset="spanley-${version}-darwin-${arch}"
base_url="https://github.com/${repo}/releases/download/v${version}"
# Not root's default temp folder (/var/folders/...), which the user cannot enter to copy the binary.
tmp="$(mktemp -d /private/tmp/spanley.XXXXXXXX)"
trap 'rm -rf "$tmp"' EXIT

for name in "$asset" SHA256SUMS; do
  curl --proto '=https' --proto-redir '=https' --fail --silent --show-error --location --retry 3 \
    "${base_url}/${name}" -o "${tmp}/${name}"
done
(cd "$tmp" && grep "  ${asset}\$" SHA256SUMS | shasum -a 256 -c -)
xattr -c "${tmp}/${asset}" 2>/dev/null || true
# The user copies the verified file into their own folder, so nothing runs as root inside it.
chmod 0755 "$tmp"
chmod 0644 "${tmp}/${asset}"

as_user mkdir -p "$bin_dir"
# Also clears stage files that earlier failed runs left behind.
# shellcheck disable=SC2016 # The inner shell expands these.
as_user /bin/sh -c 'set -e; find "$1" -maxdepth 1 -type f -name ".spanley.*" -delete
  stage=$(mktemp "$1/.spanley.XXXXXXXX"); trap "rm -f \"$stage\"" EXIT
  cp "$2" "$stage"; chmod 0755 "$stage"; mv -f "$stage" "$3"' \
  sh "$bin_dir" "${tmp}/${asset}" "$bin"
as_user "$bin" version

if [[ ! -e "$home/.config/spanley/config.json" ]]; then
  [[ "$server" == https://?* && -n "$token" ]] || fail "$user is not enrolled; set the server URL and enrollment token"
  printf '%s\n' "$token" | as_user "$bin" enroll --server "$server" --token-stdin
fi
unset token SPANLEY_ENROLL_TOKEN

# install-service stops the running daemon and loads the new one. Up to v0.0.4 it loaded it before
# launchd had finished stopping the old one, which fails, so load it here until it is running.
if [[ "$auto_update" == false ]]; then
  as_user "$bin" install-service --no-auto-update || true
else
  as_user "$bin" install-service || true
fi
for _ in 1 2 3 4 5 6 7 8 9 10; do
  launchctl print "gui/$uid_num/dev.spanley.daemon" >/dev/null 2>&1 && break
  sleep 1
  as_user launchctl bootstrap "gui/$uid_num" "$agent" 2>/dev/null || true
done
launchctl print "gui/$uid_num/dev.spanley.daemon" >/dev/null 2>&1 || fail "the LaunchAgent at $agent did not start"

# Older installs put a root-owned binary here; the LaunchAgent now runs the user's copy instead. No
# symlink replaces it: a root-owned path must never lead to a file the user can change.
if [[ -f "$legacy" && ! -L "$legacy" && "$(stat -f %u "$legacy")" == 0 ]] && "$legacy" version 2>/dev/null | grep -q '^spanley v'; then
  rm -f "$legacy"
  pkgutil --forget dev.spanley.cli >/dev/null 2>&1 || true
fi

echo "spanley: installed v${version} for ${user} at ${bin} (automatic updates: ${auto_update})"
