#!/usr/bin/env bash
# Bump the extension version. Updates version.json (source of truth) and keeps
# ext/manifest.json and ext/package.json in sync, so the version users see in
# chrome://extensions is always the released one.
#
# Usage:
#   ./update-version.sh {major|minor|patch}
#   ./update-version.sh ext {major|minor|patch}   # component form, same thing
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

VERSION_FILE="${SCRIPT_DIR}/version.json"
MANIFEST_FILE="${SCRIPT_DIR}/ext/manifest.json"
PKG_FILE="${SCRIPT_DIR}/ext/package.json"
COMPONENT="ext"

# Allow an optional leading component arg for parity with the store.
if [[ "${1:-}" == "$COMPONENT" ]]; then
  shift
fi
BUMP="${1:-}"

case "$BUMP" in
  major|minor|patch) ;;
  *) echo "Usage: $0 {major|minor|patch}"; exit 1 ;;
esac

CURRENT=$(node -p "require('$VERSION_FILE').$COMPONENT.version" 2>/dev/null || echo "0.0.0")

IFS='.' read -r MAJOR MINOR PATCH <<< "$CURRENT"
MAJOR=${MAJOR:-0}; MINOR=${MINOR:-0}; PATCH=${PATCH:-0}

case "$BUMP" in
  major) MAJOR=$((MAJOR + 1)); MINOR=0; PATCH=0 ;;
  minor) MINOR=$((MINOR + 1)); PATCH=0 ;;
  patch) PATCH=$((PATCH + 1)) ;;
esac

NEW_VERSION="$MAJOR.$MINOR.$PATCH"
BUILD_TIME=$(date +"%Y-%m-%d %H:%M:%S")

echo "Component : $COMPONENT"
echo "Current   : $CURRENT"
echo "New       : $NEW_VERSION"

# Update version.json (component version + builttime)
node -e '
const fs = require("fs");
const [file, comp, version, builttime] = process.argv.slice(1);
const data = JSON.parse(fs.readFileSync(file, "utf8"));
data[comp] = { ...(data[comp] || {}), version, builttime };
fs.writeFileSync(file, JSON.stringify(data, null, 2) + "\n");
console.log("Updated " + file);
' "$VERSION_FILE" "$COMPONENT" "$NEW_VERSION" "$BUILD_TIME"

# Keep the extension manifest in sync (what chrome://extensions displays).
node -e '
const fs = require("fs");
const [file, version] = process.argv.slice(1);
const data = JSON.parse(fs.readFileSync(file, "utf8"));
data.version = version;
fs.writeFileSync(file, JSON.stringify(data, null, 2) + "\n");
console.log("Updated " + file);
' "$MANIFEST_FILE" "$NEW_VERSION"

# Keep ext/package.json in sync (Node-project convention).
node -e '
const fs = require("fs");
const [file, version] = process.argv.slice(1);
const data = JSON.parse(fs.readFileSync(file, "utf8"));
data.version = version;
fs.writeFileSync(file, JSON.stringify(data, null, 2) + "\n");
console.log("Updated " + file);
' "$PKG_FILE" "$NEW_VERSION"

echo "Done. Next: ./build.sh"
