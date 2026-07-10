#!/usr/bin/env bash
#
# install-host.sh <EXTENSION_ID>
#
# Builds the reach-dl native host and installs its native-messaging manifest for
# every Chromium-family browser found on this machine. Pass the extension ID
# shown on chrome://extensions after loading ext/ unpacked.
#
set -euo pipefail

HOST_NAME="com.e_tang.reach_dl"
ext_id="${1:-}"
[ -n "$ext_id" ] || { echo "usage: install-host.sh <EXTENSION_ID>" >&2; exit 1; }

command -v go >/dev/null || { echo "go not found — install Go to build the host" >&2; exit 1; }

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
bin_dir="$HOME/.local/bin"
mkdir -p "$bin_dir"
bin_path="$bin_dir/reach-dl-host"

echo "building host -> $bin_path"
( cd "$repo_root/host" && go build -o "$bin_path" . )

# Native-messaging manifest directories per browser/OS.
case "$(uname -s)" in
  Darwin)
    base="$HOME/Library/Application Support"
    dirs=(
      "$base/Google/Chrome/NativeMessagingHosts"
      "$base/BraveSoftware/Brave-Browser/NativeMessagingHosts"
      "$base/Chromium/NativeMessagingHosts"
    ) ;;
  *)
    base="$HOME/.config"
    dirs=(
      "$base/google-chrome/NativeMessagingHosts"
      "$base/BraveSoftware/Brave-Browser/NativeMessagingHosts"
      "$base/chromium/NativeMessagingHosts"
    ) ;;
esac

manifest_json() {
  cat <<EOF
{
  "name": "$HOST_NAME",
  "description": "reach-dl native host",
  "path": "$bin_path",
  "type": "stdio",
  "allowed_origins": [ "chrome-extension://$ext_id/" ]
}
EOF
}

installed=0
for parent in "${dirs[@]}"; do
  browser_dir="$(dirname "$parent")"
  [ -d "$browser_dir" ] || continue        # only for browsers that exist
  mkdir -p "$parent"
  manifest_json > "$parent/$HOST_NAME.json"
  echo "installed manifest -> $parent/$HOST_NAME.json"
  installed=$((installed + 1))
done

[ "$installed" -gt 0 ] || echo "warning: no Chromium-family browser dirs found" >&2
echo "done. Restart the browser if the button was already loaded."
