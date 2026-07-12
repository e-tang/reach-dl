#!/usr/bin/env bash
# Package the extension into a versioned zip under dist/, ready to share or
# upload. Does not bump the version — run ./update-version.sh first for a
# release. Test files and package.json (node-only tooling) are excluded;
# Chrome reads the version from the manifest, which update-version.sh keeps
# in sync with version.json.
#
# Usage: ./build.sh
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

VERSION_FILE="${SCRIPT_DIR}/version.json"
VERSION="$(node -p "require('${VERSION_FILE}').ext.version")"
MANIFEST_VERSION="$(node -p "require('${SCRIPT_DIR}/ext/manifest.json').version")"

if [[ "$VERSION" != "$MANIFEST_VERSION" ]]; then
  echo "version.json ($VERSION) and ext/manifest.json ($MANIFEST_VERSION) disagree." >&2
  echo "Run ./update-version.sh to bump, or fix the drift by hand." >&2
  exit 1
fi

OUT_DIR="${SCRIPT_DIR}/dist"
OUT="${OUT_DIR}/reach-dl-ext-${VERSION}.zip"
mkdir -p "$OUT_DIR"
rm -f "$OUT"

echo "==> Packaging reach-dl-ext ${VERSION}"
(cd "${SCRIPT_DIR}/ext" && zip -r "$OUT" . \
  -x "*.test.js" -x "package.json")

echo "==> Built ${OUT}"
