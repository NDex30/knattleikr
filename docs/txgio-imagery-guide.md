# Public-Domain Texas TxGIO 6-Inch Aerial Imagery Guide

For a home course in Texas (such as **Onion Creek Club** in Austin), you can replace streamed web tiles with **permanent, 100% offline, public-domain 6-inch (15 cm) aerial orthoimagery** from the Texas Geographic Information Office (**TxGIO**, formerly TNRIS).

At 6-inch resolution (~2× sharper than Esri `z19`), individual bunker edges, tee markers, and green contours stay razor-sharp up to zoom 20 with zero internet dependency or caching terms.

---

## 1. Download Your Course's Imagery from TxGIO DataHub

1. Open [data.geographic.texas.gov](https://data.geographic.texas.gov/).
2. Search for **CAPCOG** or **StratMap** **6-inch** (or **0.5 ft**) **Natural Color** orthoimagery for **Travis County** (pick the most recent flight year available).
3. Use the interactive map picker to select the grid square(s) covering your course (Onion Creek Club sits near `30.1366, -97.7869`, south of Slaughter Ln / I-35). Usually 1–4 GeoTIFF/JP2 tiles cover the entire 27-hole property.
4. Download and unzip the GeoTIFF/JP2 files into a temporary folder (e.g., `~/Downloads/onion-creek-txgio/`).

---

## 2. Convert to `.mbtiles` (One-Time Step on Your Mac)

Install GDAL via Homebrew if you don't already have it:

```bash
brew install gdal
```

Run Knattleikr's conversion script, clipping tightly to Onion Creek Club's bounding box (keeps the final `.mbtiles` compact, typically ~15–35 MB):

```bash
./scripts/geotiff-to-mbtiles.sh \
  --name "TxGIO Onion Creek 6in" \
  --bbox "-97.796,30.128,-97.774,30.145" \
  --output data/mbtiles/onion-creek-txgio.mbtiles \
  ~/Downloads/onion-creek-txgio/*.tif
```

*(If your TxGIO download contains `.jp2` or `.sid` files instead of `.tif`, pass those filenames instead—GDAL handles them identically.)*

---

## 3. Use It in Knattleikr

Knattleikr automatically discovers every `*.mbtiles` file inside `<data-dir>/mbtiles/` on startup:

```bash
# Auto-discovers data/mbtiles/onion-creek-txgio.mbtiles; switch to it in COURSES -> MAP IMAGERY
./bin/knattleikr

# Or launch with it selected immediately as the default offline imagery source:
./bin/knattleikr -mbtiles data/mbtiles/onion-creek-txgio.mbtiles -offline
```

When deploying to the Raspberry Pi 5 later, copy `onion-creek-txgio.mbtiles` into `/var/lib/knattleikr/mbtiles/` alongside `knattleikr.db`—your entire 27-hole home course will run with zero cellular or Wi-Fi connection.
