#!/usr/bin/env bash
set -euo pipefail

# On-demand OTA update helper for Raspberry Pi 5 (runs inside its own systemd
# oneshot unit so restarting knattleikr-server never kills AP restoration).
#
# Behavior:
# - If wlan0 is currently broadcasting Knattleikr-AP (on the course):
#   1. Waits 1s so the HTTP 202 response reaches the iPad cleanly.
#   2. Temporarily switches wlan0 from Knattleikr-AP to the saved phone hotspot
#      profile (default "Phone-Hotspot", configured with autoconnect=no).
#   3. Runs /usr/local/bin/knattleikr-update with KNATTLEIKR_FORCE_UPDATE=1.
#   4. Always restores Knattleikr-AP via EXIT trap, even on errors.
# - If wlan0 is already on home Wi-Fi (e.g. DexFi):
#   Runs /usr/local/bin/knattleikr-update directly without touching Wi-Fi.

CONFIG_FILE="${KNATTLEIKR_UPDATER_ENV:-/var/lib/knattleikr/updater.env}"
if [[ -f "$CONFIG_FILE" ]]; then
  # shellcheck disable=SC1090
  source "$CONFIG_FILE"
fi

HOTSPOT_CON="${KNATTLEIKR_HOTSPOT_CON:-Phone-Hotspot}"
AP_CON="${KNATTLEIKR_AP_CON:-Knattleikr-AP}"
BIN_DIR="${KNATTLEIKR_BIN_DIR:-/var/lib/knattleikr/bin}"
VERSION_FILE="$BIN_DIR/version.txt"
STATUS_FILE="${KNATTLEIKR_HOTSPOT_STATUS_FILE:-/var/lib/knattleikr/hotspot-update-status.json}"

log() {
  echo "[knattleikr-hotspot-update] $*"
}

write_status() {
  local state="$1"
  local message="$2"
  local tmp="${STATUS_FILE}.tmp"
  python3 - "$state" "$message" "$tmp" <<'PY'
import datetime, json, sys
state, msg, path = sys.argv[1], sys.argv[2], sys.argv[3]
payload = {
    "state": state,
    "message": msg,
    "updatedAt": datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z"),
}
with open(path, "w", encoding="utf-8") as f:
    json.dump(payload, f)
PY
  chmod 0644 "$tmp"
  if id -u knattleikr >/dev/null 2>&1; then
    chown knattleikr:knattleikr "$tmp" || true
  fi
  mv -f "$tmp" "$STATUS_FILE"
}

SWAPPED_AP=0
cleanup() {
  if [[ "$SWAPPED_AP" -eq 1 ]]; then
    log "restoring Wi-Fi AP (${AP_CON})..."
    nmcli con down "$HOTSPOT_CON" >/dev/null 2>&1 || true
    sleep 1
    nmcli con up "$AP_CON" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

write_status "running" "Preparing hotspot update…"

# Give the HTTP 202 response a moment to reach the iPad before touching Wi-Fi.
sleep 1

PREV_CON="$(nmcli -t -f DEVICE,CONNECTION dev status 2>/dev/null | awk -F: '$1=="wlan0"{print $2; exit}' || true)"
log "current wlan0 connection: '${PREV_CON:-none}'"

if [[ -z "$PREV_CON" || "$PREV_CON" == "--" || "$PREV_CON" == "$AP_CON" ]]; then
  if ! nmcli -t -f NAME con show 2>/dev/null | grep -Fxq "$HOTSPOT_CON"; then
    log "saved hotspot profile '${HOTSPOT_CON}' not found"
    write_status "error" "Hotspot profile '${HOTSPOT_CON}' is not saved on the Pi yet."
    exit 0
  fi

  SWAPPED_AP=1
  write_status "running" "Connecting to ${HOTSPOT_CON}…"
  log "bringing down ${AP_CON} and connecting to ${HOTSPOT_CON}..."
  nmcli con down "$AP_CON" >/dev/null 2>&1 || true
  sleep 1
  nmcli dev wifi rescan ifname wlan0 >/dev/null 2>&1 || true

  CONNECTED=0
  for attempt in 1 2; do
    if nmcli --wait 20 con up "$HOTSPOT_CON" >/dev/null 2>&1; then
      CONNECTED=1
      break
    fi
    log "hotspot connect attempt ${attempt} failed; rescanning..."
    nmcli dev wifi rescan ifname wlan0 >/dev/null 2>&1 || true
    sleep 3
  done

  if [[ "$CONNECTED" -ne 1 ]]; then
    log "could not connect to ${HOTSPOT_CON}"
    write_status "error" "Could not connect to '${HOTSPOT_CON}'. Make sure Personal Hotspot is turned on and try again."
    exit 0
  fi
  log "connected to ${HOTSPOT_CON}"
else
  log "already connected to '${PREV_CON}'; running update directly without dropping Wi-Fi"
fi

write_status "running" "Checking GitHub Releases for updates…"
BEFORE_VER=""
if [[ -f "$VERSION_FILE" ]]; then
  BEFORE_VER="$(tr -d '[:space:]' < "$VERSION_FILE")"
fi

set +e
UPDATE_OUT="$(KNATTLEIKR_FORCE_UPDATE=1 /usr/local/bin/knattleikr-update 2>&1)"
UPDATE_RC=$?
set -e
echo "$UPDATE_OUT"

AFTER_VER=""
if [[ -f "$VERSION_FILE" ]]; then
  AFTER_VER="$(tr -d '[:space:]' < "$VERSION_FILE")"
fi

if [[ "$UPDATE_RC" -ne 0 ]]; then
  LAST_LINE="$(printf '%s\n' "$UPDATE_OUT" | tail -n 1)"
  write_status "error" "Update failed: ${LAST_LINE:-exit code $UPDATE_RC}"
  exit 0
fi

if [[ -n "$AFTER_VER" && "$AFTER_VER" != "$BEFORE_VER" ]]; then
  write_status "ok" "Updated to ${AFTER_VER}"
elif printf '%s\n' "$UPDATE_OUT" | grep -qi "offline or release"; then
  write_status "error" "Connected to hotspot, but GitHub Releases was unreachable."
else
  write_status "ok" "Already up to date (${AFTER_VER:-current})"
fi
