#!/usr/bin/env bash
set -euo pipefail

# Convert one or more public-domain Texas TxGIO (DataHub) 6-inch GeoTIFF/JP2 orthoimagery files
# into a single, ready-to-use .mbtiles archive for Knattleikr.
#
# Requirements: GDAL (`brew install gdal` on macOS, `apt install gdal-bin` on Debian/Pi)
#
# Example (Onion Creek Club, Austin TX):
#   ./scripts/geotiff-to-mbtiles.sh \
#     --name "TxGIO Onion Creek 6in" \
#     --bbox "-97.796,30.128,-97.774,30.145" \
#     --output data/mbtiles/onion-creek-txgio.mbtiles \
#     ~/Downloads/txgio_tiles/*.tif

NAME="TxGIO 6-inch Aerial"
ATTRIBUTION="Texas Geographic Information Office (TxGIO) Public Domain"
BBOX=""
OUTPUT=""
QUALITY=85
INPUTS=()

usage() {
  cat <<EOF
Usage: $0 [options] <input1.tif|jp2> [input2.tif ...]

Options:
  --output <path.mbtiles>        Output .mbtiles path (required)
  --bbox <minLon,minLat,maxLon,maxLat>  Optional WGS84 clip bounds (recommended)
  --name <label>                 Display label in Knattleikr UI
  --attribution <text>           Attribution text stored in MBTiles metadata
  --quality <1-100>              JPEG tile quality (default: 85)
  -h, --help                     Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --output)      OUTPUT="$2"; shift 2 ;;
    --bbox)        BBOX="$2"; shift 2 ;;
    --name)        NAME="$2"; shift 2 ;;
    --attribution) ATTRIBUTION="$2"; shift 2 ;;
    --quality)     QUALITY="$2"; shift 2 ;;
    -h|--help)     usage; exit 0 ;;
    *)             INPUTS+=("$1"); shift ;;
  esac
done

if [[ -z "$OUTPUT" || ${#INPUTS[@]} -eq 0 ]]; then
  usage
  exit 1
fi

for cmd in gdalbuildvrt gdalwarp gdal_translate gdaladdo; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    echo "error: missing required tool '$cmd'. Install GDAL first (macOS: brew install gdal)." >&2
    exit 1
  fi
done

mkdir -p "$(dirname "$OUTPUT")"
TMPDIR="$(mktemp -d)"
trap 'rm -rf "$TMPDIR"' EXIT

VRT="$TMPDIR/mosaic.vrt"
WARPED="$TMPDIR/warped_3857.tif"

echo "==> Building virtual mosaic from ${#INPUTS[@]} input file(s)..."
gdalbuildvrt "$VRT" "${INPUTS[@]}"

WARP_ARGS=(-t_srs EPSG:3857 -r lanczos -dstalpha -of GTiff -co COMPRESS=DEFLATE -co TILED=YES)
if [[ -n "$BBOX" ]]; then
  IFS=',' read -r MIN_LON MIN_LAT MAX_LON MAX_LAT <<< "$BBOX"
  echo "==> Clipping and reprojecting to Web Mercator (bbox: $MIN_LON,$MIN_LAT -> $MAX_LON,$MAX_LAT)..."
  WARP_ARGS+=(-te_srs EPSG:4326 -te "$MIN_LON" "$MIN_LAT" "$MAX_LON" "$MAX_LAT")
else
  echo "==> Reprojecting mosaic to Web Mercator (EPSG:3857)..."
fi
gdalwarp "${WARP_ARGS[@]}" "$VRT" "$WARPED"

# Remove alpha band if present (JPEG tiles do not support alpha) by taking RGB bands 1,2,3.
rm -f "$OUTPUT"
echo "==> Generating MBTiles ($OUTPUT, JPEG quality=$QUALITY)..."
gdal_translate \
  -of MBTILES \
  -b 1 -b 2 -b 3 \
  -co TILE_FORMAT=JPEG \
  -co QUALITY="$QUALITY" \
  -co ZOOM_LEVEL_STRATEGY=UPPER \
  -co "NAME=$NAME" \
  -co "DESCRIPTION=$ATTRIBUTION" \
  "$WARPED" "$OUTPUT"

echo "==> Building lower-zoom overview pyramid (for smooth zoom-out)..."
gdaladdo -r average "$OUTPUT" 2 4 8 16 32 64

if command -v sqlite3 >/dev/null 2>&1; then
  sqlite3 "$OUTPUT" "INSERT OR REPLACE INTO metadata (name, value) VALUES ('attribution', '${ATTRIBUTION//\'/\'\'}');"
fi

echo "==> Done! Created $OUTPUT ($(du -h "$OUTPUT" | cut -f1))."
echo "    Restart Knattleikr and select '$NAME' in COURSES -> MAP IMAGERY (or pass -mbtiles '$OUTPUT')."
