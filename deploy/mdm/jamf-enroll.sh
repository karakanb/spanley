#!/bin/bash
# Install the verified binary separately as a root-owned MDM payload.
set -euo pipefail
server="${4:-${SPANLEY_SERVER:-}}"
token="${5:-${SPANLEY_ENROLL_TOKEN:-}}"
bin=/usr/local/bin/spanley
[[ "$(id -u)" == 0 && "$server" == https://?* && -n "$token" ]] || exit 2
[[ -x "$bin" && ! -L "$bin" && "$(stat -f %u "$bin")" == 0 ]] || exit 2
user="$(stat -f %Su /dev/console)"
[[ -n "$user" && "$user" != root && "$user" != loginwindow && "$user" != _mbsetupuser ]] || exit 1
uid_num="$(id -u "$user")"
home="$(dscl . -read "/Users/$user" NFSHomeDirectory | cut -d ' ' -f2-)"
[[ "$home" == /* ]] || exit 1
if [[ ! -e "$home/.config/spanley/config.json" ]]; then
    printf '%s\n' "$token" | launchctl asuser "$uid_num" sudo -H -u "$user" -- "$bin" enroll --server "$server" --token-stdin
fi
unset token SPANLEY_ENROLL_TOKEN
launchctl asuser "$uid_num" sudo -H -u "$user" -- "$bin" install-service
