#!/usr/bin/env bash
set -euo pipefail

# Wait for knattleikr-server to bind :8080 before opening Chromium so cold boot
# never lands on a "Connection Refused" page.
HEALTH_URL="http://127.0.0.1:8080/api/v1/health"
for _ in $(seq 1 40); do
  if curl -fsS --max-time 1 "$HEALTH_URL" >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done

CHROME_BIN="$(command -v chromium || command -v chromium-browser || true)"
if [[ -z "$CHROME_BIN" ]]; then
  echo "error: chromium is not installed" >&2
  exit 1
fi

ARGS=(
  --kiosk
  --password-store=basic
  --enable-webgl
  --ignore-gpu-blocklist
  --noerrdialogs
  --disable-infobars
  --disable-session-crashed-bubble
  --disable-pinch
  --overscroll-history-navigation=0
  --user-data-dir=/tmp/knattleikr-chromium
)

# Use native Wayland ozone backend whenever running under Wayland (cage, labwc, wayfire).
if [[ -n "${WAYLAND_DISPLAY:-}" || "${XDG_SESSION_TYPE:-}" == "wayland" ]]; then
  ARGS+=(--ozone-platform=wayland)
fi

exec "$CHROME_BIN" "${ARGS[@]}" http://127.0.0.1:8080
