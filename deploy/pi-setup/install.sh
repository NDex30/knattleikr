#!/usr/bin/env bash
set -euo pipefail

# Provision Knattleikr on Raspberry Pi OS (64-bit, Desktop or Lite).
# Auto-detects Desktop (Starter Kit SD card) vs. Lite so you don't need to re-flash.
# Stores live binaries under /var/lib/knattleikr/bin so OTA updates survive read-only overlayfs.
# Run on the Pi as root: sudo ./deploy/pi-setup/install.sh

if [[ "$(id -u)" -ne 0 ]]; then
  echo "error: run this script with sudo" >&2
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
SERVER_BIN="$REPO_ROOT/bin/knattleikr-linux-arm64"
POWERD_BIN="$REPO_ROOT/bin/knattleikr-powerd-linux-arm64"

if [[ ! -f "$SERVER_BIN" ]]; then
  echo "error: missing $SERVER_BIN (build on macOS with 'make build-pi' and copy repo/bin to Pi)" >&2
  exit 1
fi

IS_DESKTOP=0
if systemctl list-unit-files lightdm.service 2>/dev/null | grep -q lightdm.service; then
  IS_DESKTOP=1
fi

echo "==> Installing OS packages..."
apt-get update
PKGS=(gpsd gpsd-clients gpiod curl python3 ca-certificates)
if ! command -v chromium >/dev/null 2>&1 && ! command -v chromium-browser >/dev/null 2>&1; then
  PKGS+=(chromium)
fi
if [[ "$IS_DESKTOP" -eq 0 ]]; then
  PKGS+=(cage)
fi
apt-get install -y --no-install-recommends "${PKGS[@]}"

echo "==> Creating dedicated knattleikr user and persistent data directory..."
if ! id -u knattleikr >/dev/null 2>&1; then
  useradd --system --create-home --shell /usr/sbin/nologin --groups video,render,input knattleikr
fi
mkdir -p /var/lib/knattleikr/bin /var/lib/knattleikr/mbtiles

echo "==> Installing live binaries into /var/lib/knattleikr/bin/ (overlayfs-safe)..."
install -m 0755 "$SERVER_BIN" /var/lib/knattleikr/bin/knattleikr
if [[ -f "$POWERD_BIN" ]]; then
  install -m 0755 "$POWERD_BIN" /var/lib/knattleikr/bin/knattleikr-powerd
fi

if [[ ! -f /var/lib/knattleikr/updater.env ]]; then
  install -m 0600 "$SCRIPT_DIR/updater.env.example" /var/lib/knattleikr/updater.env
fi
chown knattleikr:knattleikr /var/lib/knattleikr
chown -R knattleikr:knattleikr /var/lib/knattleikr/mbtiles /var/lib/knattleikr/bin

echo "==> Allowing knattleikr user to run clean host poweroff and on-demand hotspot updates from the web UI..."
cat >/etc/sudoers.d/knattleikr-poweroff <<'EOF'
knattleikr ALL=(root) NOPASSWD: /usr/bin/systemctl poweroff
knattleikr ALL=(root) NOPASSWD: /usr/bin/systemctl start --no-block knattleikr-hotspot-update.service
EOF
chmod 0440 /etc/sudoers.d/knattleikr-poweroff
visudo -cf /etc/sudoers.d/knattleikr-poweroff

echo "==> Installing kiosk launcher and OTA updater helpers into /usr/local/bin/..."
install -m 0755 "$SCRIPT_DIR/kiosk-launch.sh" /usr/local/bin/knattleikr-kiosk-launch
install -m 0755 "$SCRIPT_DIR/update.sh" /usr/local/bin/knattleikr-update
install -m 0755 "$SCRIPT_DIR/hotspot-update.sh" /usr/local/bin/knattleikr-hotspot-update

echo "==> Installing systemd service and updater timer units..."
install -m 0644 "$REPO_ROOT/deploy/systemd/knattleikr-server.service" /etc/systemd/system/
install -m 0644 "$REPO_ROOT/deploy/systemd/knattleikr-powerd.service" /etc/systemd/system/
install -m 0644 "$REPO_ROOT/deploy/systemd/knattleikr-updater.service" /etc/systemd/system/
install -m 0644 "$REPO_ROOT/deploy/systemd/knattleikr-updater.timer" /etc/systemd/system/
install -m 0644 "$REPO_ROOT/deploy/systemd/knattleikr-hotspot-update.service" /etc/systemd/system/

echo "==> Configuring gpsd for automatic USB GNSS detection..."
cat >/etc/default/gpsd <<'EOF'
START_DAEMON="true"
USBAUTO="true"
DEVICES=""
GPSD_OPTIONS="-n"
EOF

systemctl daemon-reload
systemctl enable --now gpsd
systemctl enable --now knattleikr-server
systemctl enable --now knattleikr-updater.timer

if [[ "$IS_DESKTOP" -eq 1 ]]; then
  echo "==> Detected Raspberry Pi OS Desktop: installing XDG autostart kiosk..."
  mkdir -p /etc/xdg/autostart
  install -m 0644 "$SCRIPT_DIR/knattleikr-kiosk.desktop" /etc/xdg/autostart/knattleikr-kiosk.desktop
  echo "    (Make sure Desktop Auto-Login is enabled in 'sudo raspi-config' -> System Options -> Boot / Auto Login.)"
else
  echo "==> Detected Raspberry Pi OS Lite: installing cage Wayland kiosk service on tty1..."
  install -m 0644 "$REPO_ROOT/deploy/systemd/knattleikr-kiosk.service" /etc/systemd/system/
  systemctl daemon-reload
  systemctl disable getty@tty1.service || true
  systemctl enable knattleikr-kiosk
fi

echo ""
echo "==> Installation complete!"
echo "    - Server:  systemctl status knattleikr-server"
echo "    - Updater: edit /var/lib/knattleikr/updater.env (optional read-only GitHub token + home Wi-Fi SSID)"
echo "               trigger anytime with: sudo systemctl start knattleikr-updater.service"
echo "    - Web UI:  http://$(hostname).local:8080 (or http://127.0.0.1:8080 on the Pi)"
echo "    - Reboot the Pi ('sudo reboot') to test full automatic kiosk boot."
echo "    - Optional GPIO 27 shutdown daemon (enable ONLY after bench-testing with -dry-run):"
echo "        sudo /var/lib/knattleikr/bin/knattleikr-powerd -dry-run"
echo "        sudo systemctl enable --now knattleikr-powerd"
