#!/usr/bin/env bash
set -euo pipefail

# Knattleikr Over-The-Air (OTA) updater for Raspberry Pi 5.
# Checks the rolling `pi-latest` GitHub Release, verifies SHA-256 checksums,
# atomically swaps binaries in /var/lib/knattleikr/bin (overlayfs-safe), and
# restarts knattleikr-server so the kiosk auto-reloads cleanly.

CONFIG_FILE="${KNATTLEIKR_UPDATER_ENV:-/var/lib/knattleikr/updater.env}"
if [[ -f "$CONFIG_FILE" ]]; then
  # shellcheck disable=SC1090
  source "$CONFIG_FILE"
fi

REPO="${KNATTLEIKR_REPO:-NDex30/knattleikr}"
TAG="${KNATTLEIKR_RELEASE_TAG:-pi-latest}"
TOKEN="${KNATTLEIKR_GITHUB_TOKEN:-}"
ALLOWED_SSID="${KNATTLEIKR_ALLOWED_SSID:-}"
BIN_DIR="${KNATTLEIKR_BIN_DIR:-/var/lib/knattleikr/bin}"
VERSION_FILE="$BIN_DIR/version.txt"

log() {
  echo "[knattleikr-updater] $*"
}

# Optional home-Wi-Fi-only guard so the Pi never restarts mid-round on a hotspot.
# Manual on-demand runs (e.g. knattleikr-hotspot-update) set KNATTLEIKR_FORCE_UPDATE=1 to bypass.
if [[ -n "$ALLOWED_SSID" && "${KNATTLEIKR_FORCE_UPDATE:-0}" != "1" ]]; then
  CURRENT_SSID=""
  if command -v iwgetid >/dev/null 2>&1; then
    CURRENT_SSID="$(iwgetid -r 2>/dev/null || true)"
  fi
  if [[ -z "$CURRENT_SSID" ]] && command -v nmcli >/dev/null 2>&1; then
    CURRENT_SSID="$(nmcli -t -f ACTIVE,SSID dev wifi 2>/dev/null | awk -F: '$1=="yes"{print $2; exit}' || true)"
  fi
  if [[ "$CURRENT_SSID" != "$ALLOWED_SSID" ]]; then
    log "skipping update: connected SSID '${CURRENT_SSID:-none}' != allowed '${ALLOWED_SSID}'"
    exit 0
  fi
fi

API_HEADERS=(
  -H "Accept: application/vnd.github+json"
  -H "X-GitHub-Api-Version: 2022-11-28"
  -H "User-Agent: knattleikr-updater"
)
ASSET_HEADERS=(
  -H "Accept: application/octet-stream"
  -H "User-Agent: knattleikr-updater"
)
if [[ -n "$TOKEN" ]]; then
  API_HEADERS+=(-H "Authorization: Bearer $TOKEN")
  ASSET_HEADERS+=(-H "Authorization: Bearer $TOKEN")
fi

TMPDIR="$(mktemp -d /tmp/knattleikr-update.XXXXXX)"
trap 'rm -rf "$TMPDIR"' EXIT

RELEASE_JSON="$TMPDIR/release.json"
if ! curl -fsSL --max-time 15 "${API_HEADERS[@]}" \
  "https://api.github.com/repos/${REPO}/releases/tags/${TAG}" \
  -o "$RELEASE_JSON"; then
  log "offline or release '${TAG}' unavailable; leaving current install untouched"
  exit 0
fi

asset_url() {
  local want="$1"
  python3 - "$RELEASE_JSON" "$want" <<'PY'
import json, sys
with open(sys.argv[1], "r", encoding="utf-8") as f:
    data = json.load(f)
want = sys.argv[2]
for asset in data.get("assets", []):
    if asset.get("name") == want:
        print(asset.get("url", ""))
        break
PY
}

download_asset() {
  local name="$1"
  local dest="$2"
  local url
  url="$(asset_url "$name")"
  if [[ -z "$url" ]]; then
    return 1
  fi
  curl -fsSL --max-time 60 "${ASSET_HEADERS[@]}" "$url" -o "$dest"
}

if ! download_asset "version.txt" "$TMPDIR/version.txt"; then
  log "release missing version.txt; aborting"
  exit 0
fi

REMOTE_VER="$(tr -d '[:space:]' < "$TMPDIR/version.txt")"
LOCAL_VER=""
if [[ -f "$VERSION_FILE" ]]; then
  LOCAL_VER="$(tr -d '[:space:]' < "$VERSION_FILE")"
fi

if [[ -z "$REMOTE_VER" ]]; then
  log "empty remote version; aborting"
  exit 0
fi

if [[ "$REMOTE_VER" == "$LOCAL_VER" ]]; then
  log "already up to date (${LOCAL_VER})"
  exit 0
fi

log "new build available: ${LOCAL_VER:-none} -> ${REMOTE_VER}; downloading..."
download_asset "checksums.txt" "$TMPDIR/checksums.txt"
download_asset "knattleikr-linux-arm64" "$TMPDIR/knattleikr-linux-arm64"
download_asset "knattleikr-powerd-linux-arm64" "$TMPDIR/knattleikr-powerd-linux-arm64"

log "verifying SHA-256 checksums..."
(cd "$TMPDIR" && sha256sum -c checksums.txt)

mkdir -p "$BIN_DIR"
install -m 0755 "$TMPDIR/knattleikr-linux-arm64" "$BIN_DIR/knattleikr.new"
mv -f "$BIN_DIR/knattleikr.new" "$BIN_DIR/knattleikr"

install -m 0755 "$TMPDIR/knattleikr-powerd-linux-arm64" "$BIN_DIR/knattleikr-powerd.new"
mv -f "$BIN_DIR/knattleikr-powerd.new" "$BIN_DIR/knattleikr-powerd"

printf '%s\n' "$REMOTE_VER" > "$VERSION_FILE.new"
mv -f "$VERSION_FILE.new" "$VERSION_FILE"

if id -u knattleikr >/dev/null 2>&1; then
  chown -R knattleikr:knattleikr "$BIN_DIR"
fi

log "installed ${REMOTE_VER}; restarting knattleikr-server..."
systemctl restart knattleikr-server.service
if systemctl is-active --quiet knattleikr-powerd.service; then
  log "restarting active knattleikr-powerd..."
  systemctl restart knattleikr-powerd.service
fi
log "update complete (${REMOTE_VER})"
