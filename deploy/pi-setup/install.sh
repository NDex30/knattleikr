#!/usr/bin/env bash
set -euo pipefail

# Provision Knattleikr on Raspberry Pi OS Lite (64-bit, Debian Bookworm/Trixie).
# Run on the Pi as root (sudo ./deploy/pi-setup/install.sh) after copying binaries
# built via `make build-pi` into ./bin/.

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

echo "==> Installing OS packages (gpsd, cage, chromium, gpiod)..."
apt-get update
apt-get install -y --no-install-recommends \
  gpsd \
  gpsd-clients \
  cage \
  chromium \
  gpiod \
  ca-certificates

echo "==> Creating dedicated knattleikr user and persistent data directory..."
if ! id -u knattleikr >/dev/null 2>&1; then
  useradd --system --create-home --shell /usr/sbin/nologin --groups video,render,input knattleikr
fi
mkdir -p /var/lib/knattleikr/mbtiles
chown -R knattleikr:knattleikr /var/lib/knattleikr

echo "==> Installing binaries into /usr/local/bin/..."
install -m 0755 "$SERVER_BIN" /usr/local/bin/knattleikr
if [[ -f "$POWERD_BIN" ]]; then
  install -m 0755 "$POWERD_BIN" /usr/local/bin/knattleikr-powerd
fi

echo "==> Installing systemd service units..."
install -m 0644 "$REPO_ROOT/deploy/systemd/knattleikr-server.service" /etc/systemd/system/
install -m 0644 "$REPO_ROOT/deploy/systemd/knattleikr-kiosk.service" /etc/systemd/system/
install -m 0644 "$REPO_ROOT/deploy/systemd/knattleikr-powerd.service" /etc/systemd/system/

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
systemctl disable getty@tty1.service || true
systemctl enable knattleikr-kiosk

echo ""
echo "==> Base installation complete!"
echo "    - Server: systemctl status knattleikr-server"
echo "    - Kiosk:  starts automatically on tty1 after reboot (or run 'systemctl start knattleikr-kiosk')"
echo "    - Optional GPIO 27 shutdown daemon (enable ONLY after bench-testing with -dry-run):"
echo "        sudo /usr/local/bin/knattleikr-powerd -dry-run"
echo "        sudo systemctl enable --now knattleikr-powerd"
