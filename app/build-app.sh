#!/usr/bin/env bash
# Assembles TatuBar.app from the SPM build: binary + Info.plist (LSUIElement,
# no Dock icon) + ad-hoc signature. Real distribution requires a Developer ID +
# notarization — see app/README.md.
set -euo pipefail

cd "$(dirname "$0")/TatuBar"
swift build -c release 2>&1 | tail -1

APP="app/TatuBar.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS"
cp .build/release/TatuBar "$APP/Contents/MacOS/TatuBar"

cat > "$APP/Contents/Info.plist" <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key><string>TatuBar</string>
    <key>CFBundleIdentifier</key><string>dev.cadu.tatubar</string>
    <key>CFBundleExecutable</key><string>TatuBar</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleShortVersionString</key><string>0.1.0</string>
    <key>LSUIElement</key><true/>
    <key>LSMinimumSystemVersion</key><string>14.0</string>
    <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
EOF

codesign --force --sign - "$APP" >/dev/null 2>&1 || echo "⚠  ad-hoc codesign unavailable — app is unsigned"

say() { printf '%s\n' "$*"; }
say "→ $(cd "$APP" && pwd)"
say "  open with: open app/TatuBar.app   (quit from the menu → Quit tatu)"
