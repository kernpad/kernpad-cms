#!/usr/bin/env bash
# Install Kernpad as a systemd service. Run as root for a system service or as
# a normal user for a per-user service (systemctl --user).
set -euo pipefail

BIN_SRC="${1:-./kernpad}"
PORT="${2:-8080}"
NAME=kernpad

if [[ ! -f "$BIN_SRC" ]]; then
  echo "binary not found: $BIN_SRC" >&2
  exit 1
fi

if [[ $(id -u) -eq 0 ]]; then
  BIN=/usr/local/bin/$NAME
  DATA=/var/lib/$NAME
  UNIT=/etc/systemd/system/$NAME.service
  install -m 0755 "$BIN_SRC" "$BIN"
  mkdir -p "$DATA"
  cat >"$UNIT" <<EOF
[Unit]
Description=Kernpad content system
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=$DATA
ExecStart=$BIN -addr 127.0.0.1:$PORT
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=$DATA

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable --now $NAME
  echo "installed system service; site: http://127.0.0.1:$PORT/"
else
  BIN="$HOME/.local/bin/$NAME"
  DATA="$HOME/.local/share/$NAME"
  UNIT="$HOME/.config/systemd/user/$NAME.service"
  mkdir -p "$(dirname "$BIN")" "$DATA" "$(dirname "$UNIT")"
  install -m 0755 "$BIN_SRC" "$BIN"
  cat >"$UNIT" <<EOF
[Unit]
Description=Kernpad content system

[Service]
Type=simple
WorkingDirectory=$DATA
ExecStart=$BIN -addr 127.0.0.1:$PORT
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
EOF
  systemctl --user daemon-reload
  systemctl --user enable --now $NAME
  echo "installed user service; site: http://127.0.0.1:$PORT/"
  echo "enable lingering for boot start: loginctl enable-linger $USER"
fi
