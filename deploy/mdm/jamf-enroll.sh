#!/bin/bash
# Tracey MDM Zero-Touch Rollout Script (Jamf Pro / Kandji / Microsoft Intune)
#
# Parameter 4 (Jamf): TRACEY_SERVER  (e.g. https://tracey.acme.dev)
# Parameter 5 (Jamf): ENROLL_TOKEN   (e.g. tracey_enr_...)
#
# Runs as root under MDM, installs the binary, then enrolls and starts the user-level
# LaunchAgent under the currently logged-in macOS console user so it can read
# ~/.claude, ~/.codex, ~/.gemini, ~/.local/share/opencode, and ~/Library/Application Support/Claude.
set -euo pipefail

TRACEY_SERVER="${4:-${TRACEY_SERVER:-}}"
ENROLL_TOKEN="${5:-${TRACEY_ENROLL_TOKEN:-}}"
TRACEY_BIN="/usr/local/bin/tracey"

if [[ -z "$TRACEY_SERVER" || -z "$ENROLL_TOKEN" ]]; then
    echo "ERROR: TRACEY_SERVER and ENROLL_TOKEN must be provided." >&2
    exit 1
fi

CONSOLE_USER="$(stat -f%Su /dev/console)"
CONSOLE_UID="$(id -u "$CONSOLE_USER")"

if [[ -z "$CONSOLE_USER" || "$CONSOLE_USER" == "root" || "$CONSOLE_USER" == "loginwindow" ]]; then
    echo "No interactive user logged in; deferring enrollment to next check-in."
    exit 0
fi

USER_HOME="$(dscl . -read "/Users/$CONSOLE_USER" NFSHomeDirectory | awk '{print $2}')"
CONFIG_FILE="${USER_HOME}/.config/tracey/config.json"

if [[ ! -x "$TRACEY_BIN" ]]; then
    curl -fsSL "${TRACEY_SERVER}/install.sh" | sh -s -- --dir /usr/local/bin
fi

if [[ ! -f "$CONFIG_FILE" ]]; then
    sudo -u "$CONSOLE_USER" -H "$TRACEY_BIN" enroll \
        --server "$TRACEY_SERVER" \
        --token "$ENROLL_TOKEN"
fi

sudo -u "$CONSOLE_USER" -H launchctl asuser "$CONSOLE_UID" "$TRACEY_BIN" install-service
echo "Tracey enrolled and running for ${CONSOLE_USER} against ${TRACEY_SERVER}"
