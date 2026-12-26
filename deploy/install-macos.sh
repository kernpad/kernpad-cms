#!/usr/bin/env bash
# Install Kernpad as a per-user launchd agent on macOS.
set -euo pipefail

BIN_SRC="${1:-./kernpad}"
PORT="${2:-8080}"
LABEL=com.kernpad.server
BIN="$HOME/.local/bin/kernpad"
DATA="$HOME/.local/share/kernpad"
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"

if [[ ! -f "$BIN_SRC" ]]; then
  echo "binary not found: $BIN_SRC" >&2
  exit 1
fi

mkdir -p "$(dirname "$BIN")" "$DATA" "$(dirname "$PLIST")"
install -m 0755 "$BIN_SRC" "$BIN"

cat >"$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$LABEL</string>
  <key>ProgramArguments</key>
  <array>
    <string>$BIN</string>
    <string>-addr</string>
    <string>127.0.0.1:$PORT</string>
  </array>
  <key>WorkingDirectory</key><string>$DATA</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>$DATA/kernpad.log</string>
  <key>StandardErrorPath</key><string>$DATA/kernpad.err.log</string>
</dict>
</plist>
EOF

launchctl unload "$PLIST" 2>/dev/null || true
launchctl load "$PLIST"
echo "installed launchd agent $LABEL; site: http://127.0.0.1:$PORT/"
