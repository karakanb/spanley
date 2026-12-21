#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
version=${1:?version without v}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]] || {
  echo "Invalid version: $version" >&2
  exit 2
}

if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "package-macos-pkg.sh must be run on macOS (requires lipo, pkgbuild, productbuild)." >&2
  exit 1
fi

out="$PWD/dist/$version"
arm_bin="$out/spanley-$version-darwin-arm64"
amd_bin="$out/spanley-$version-darwin-amd64"

if [[ ! -f "$arm_bin" || ! -f "$amd_bin" ]]; then
  echo "Missing darwin binaries in $out. Run scripts/package.sh $version first." >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

root="$work/root"
scripts_dir="$work/scripts"
mkdir -p "$root/usr/local/bin" "$scripts_dir"

# Combine arm64 + amd64 into a universal Mach-O binary and ad-hoc sign for Apple Silicon.
lipo -create -output "$root/usr/local/bin/spanley" "$arm_bin" "$amd_bin"
chmod 0755 "$root/usr/local/bin/spanley"
codesign --force --sign - "$root/usr/local/bin/spanley"

# Postinstall supports optional zero-touch MDM enrollment via Managed Preferences:
#   /Library/Managed Preferences/dev.spanley.agent.plist (ServerURL, EnrollToken)
cat <<'EOF' > "$scripts_dir/postinstall"
#!/bin/bash
set -euo pipefail

bin="/usr/local/bin/spanley"
chown root:wheel "$bin"
chmod 0755 "$bin"
xattr -dr com.apple.quarantine "$bin" 2>/dev/null || true

plist=""
for candidate in \
  "/Library/Managed Preferences/dev.spanley.agent.plist" \
  "/Library/Preferences/dev.spanley.agent.plist"; do
  if [[ -f "$candidate" ]]; then
    plist="$candidate"
    break
  fi
done

[[ -n "$plist" ]] || exit 0

server=$(/usr/libexec/PlistBuddy -c "Print :ServerURL" "$plist" 2>/dev/null || true)
token=$(/usr/libexec/PlistBuddy -c "Print :EnrollToken" "$plist" 2>/dev/null || true)
[[ "$server" == https://?* && -n "$token" ]] || exit 0

user=$(stat -f %Su /dev/console 2>/dev/null || true)
[[ -n "$user" && "$user" != root && "$user" != loginwindow && "$user" != _mbsetupuser ]] || exit 0

uid_num=$(id -u "$user")
home=$(dscl . -read "/Users/$user" NFSHomeDirectory | cut -d ' ' -f2-)
[[ "$home" == /* ]] || exit 0

if [[ ! -e "$home/.config/spanley/config.json" ]]; then
  printf '%s\n' "$token" | launchctl asuser "$uid_num" sudo -H -u "$user" -- "$bin" enroll --server "$server" --token-stdin || true
fi
unset token
launchctl asuser "$uid_num" sudo -H -u "$user" -- "$bin" install-service || true
exit 0
EOF
chmod 0755 "$scripts_dir/postinstall"

component_pkg="$work/spanley-component.pkg"
final_pkg="$out/spanley-$version-macos-universal.pkg"

pkgbuild \
  --root "$root" \
  --scripts "$scripts_dir" \
  --identifier "dev.spanley.cli" \
  --version "$version" \
  --install-location "/" \
  "$component_pkg"

productbuild \
  --package "$component_pkg" \
  "$final_pkg"

echo "Built $final_pkg"
