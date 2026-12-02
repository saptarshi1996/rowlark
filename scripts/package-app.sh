#!/bin/sh
# Builds Rowlark.app (ad-hoc signed, for this Mac). Needs only the Command Line Tools.
set -eu
cd "$(dirname "$0")/.."
app=Rowlark.app/Contents
mkdir -p "$app/MacOS"
go build -ldflags="-s -w" -o "$app/MacOS/rowlark" .
cat > "$app/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>rowlark</string>
<key>CFBundleIdentifier</key><string>dev.rowlark.app</string>
<key>CFBundleName</key><string>Rowlark</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>NSHighResolutionCapable</key><true/>
</dict></plist>
PLIST
codesign --force -s - Rowlark.app
