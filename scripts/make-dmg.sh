#!/bin/sh
# Builds Rowlark-<version>-arm64.dmg, to give to testers. The app is not signed
# with an Apple developer certificate, so they have to allow it once, in System
# Settings → Privacy & Security.
set -eu
cd "$(dirname "$0")/.."
scripts/package-app.sh

version=$(sed -n 's/^[[:space:]]*Version[[:space:]]*= "\(.*\)"$/\1/p' app/service.go)
[ -n "$version" ] || { echo "no version in app/service.go" >&2; exit 1; }
dmg="Rowlark-$version-arm64.dmg"

# What the opened image shows: the app, and where to drag it.
folder=$(mktemp -d)
trap 'rm -rf "$folder"' EXIT
cp -R Rowlark.app "$folder/"
ln -s /Applications "$folder/Applications"
hdiutil create -quiet -ov -volname Rowlark -srcfolder "$folder" -format UDZO "$dmg"
echo "$dmg"
