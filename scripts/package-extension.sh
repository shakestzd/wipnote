#!/usr/bin/env bash
# Writes wipnote-extension-<version>.zip, the archive for the Chrome Web Store.
#
# USAGE:
#   scripts/package-extension.sh <output folder>
#
# The manifest holds the version. The list below is all that the zip gets, so a
# new file that the extension needs must be added to it.
set -euo pipefail

if [ "$#" -ne 1 ]; then
  echo "usage: $0 <output folder>" >&2
  exit 2
fi

src="$(cd "$(dirname "$0")/../internal/cloudenv/extension" && pwd)"
mkdir -p "$1"
out="$(cd "$1" && pwd)"

version="$(sed -n 's/^ *"version": *"\([0-9.]*\)".*/\1/p' "$src/manifest.json")"
if [ -z "$version" ]; then
  echo "no version in $src/manifest.json" >&2
  exit 1
fi

archive="$out/wipnote-extension-$version.zip"
# zip adds to an archive that exists, so start from none.
rm -f "$archive"
cd "$src"
zip -q -X "$archive" manifest.json worker.js fill.js \
  icons/icon-16.png icons/icon-32.png icons/icon-48.png icons/icon-128.png
echo "$archive"
