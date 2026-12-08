#!/bin/sh
# Builds Rowlark.app (ad-hoc signed, for this Mac). Needs Go, Node and the
# Command Line Tools; not Xcode.
set -eu
cd "$(dirname "$0")/.."
(cd frontend && { [ -d node_modules ] || npm ci; } && npm run build)

app=Rowlark.app/Contents
rm -rf Rowlark.app
mkdir -p "$app/MacOS" "$app/Resources"
# Drawn in assets/icon.svg; see there for how to remake this.
cp assets/icon.icns "$app/Resources/icon.icns"
min=13.0
# "production" leaves out Wails's developer tools and logging.
MACOSX_DEPLOYMENT_TARGET=$min CGO_CFLAGS="-mmacosx-version-min=$min" CGO_LDFLAGS="-mmacosx-version-min=$min" \
	go build -tags production -trimpath -ldflags="-s -w" -o "$app/MacOS/rowlark" .
cat > "$app/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>rowlark</string>
<key>CFBundleIconFile</key><string>icon</string>
<key>CFBundleIdentifier</key><string>dev.rowlark.app</string>
<key>CFBundleName</key><string>Rowlark</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>LSMinimumSystemVersion</key><string>$min</string>
<key>NSHighResolutionCapable</key><true/>
</dict></plist>
PLIST
codesign --force -s - Rowlark.app
