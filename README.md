# Knattleikr

Offline-first golf yardage and course navigation dashboard for a Raspberry Pi 5 golf cart build, designed to be developed and tested natively on macOS/Linux before hardware arrives.

* [Hardware Spec](docs/ez-go-txt-golf-cart-pi-5-dashboard-spec.md)
* [Software Architecture Plan](docs/software-architecture-plan.md)
* [Public-Domain Texas TxGIO 6-Inch Imagery Guide](docs/txgio-imagery-guide.md)
* [Raspberry Pi 5 Deployment Guide](deploy/pi-setup/README.md)

## Quick Start (Local Development)

Requirements: Go 1.24+ and Node 20+.

```bash
# Build frontend + Go binary and start the server (simulated GPS in Austin, TX)
make run
```

Open `http://localhost:8080` in your browser:

1. Click **Find Nearby Course** (or **COURSES**) to discover and import any real golf course from OpenStreetMap (e.g., search `Onion Creek Club`).
2. Click **CACHE** on a saved course to pre-download its offline satellite tiles (zoom 14–19), or drop a local `.mbtiles` archive into `data/mbtiles/` (see [TxGIO 6-inch guide](docs/txgio-imagery-guide.md)) and switch sources under **COURSES → MAP IMAGERY SOURCE**.
3. Use **◀ / ▶** (or tap the hole badge) to step through holes, **HOLE ↑** to rotate tee-to-green, and **COURSES → Edit Hole Pins** if you ever want to fine-tune a tee box or green center.
4. Tap anywhere on the satellite map to measure a **Cart → Target / Target → Green** layup split.
5. Click **SIM MOVE** in the bottom-right controls, then click anywhere on the map to teleport the simulated cart and watch dynamic **Front / Mid / Back** yardages recalculate live.

### Useful Flags

```bash
# Run with real gpsd GNSS daemon (Raspberry Pi 5 / Linux with USB GPS receiver)
./bin/knattleikr -gps gpsd -gpsd-addr 127.0.0.1:2947

# Run cache-only offline mode (verifies cached courses + tiles work with zero network)
./bin/knattleikr -offline

# Load a local .mbtiles archive directly (e.g., Texas TxGIO 6-inch imagery)
./bin/knattleikr -mbtiles data/mbtiles/onion-creek-txgio.mbtiles -offline

# Switch to public-domain USGS National Map Imagery (z16; default is Esri World Imagery z19)
./bin/knattleikr -tile-source usgs

# Start at custom coordinates (e.g., another golf course)
./bin/knattleikr -sim-lat 30.2896 -sim-lon -97.7756

# Run tests with race detector
make test

# Cross-compile static binary for Raspberry Pi 5 (64-bit ARM)
make build-pi
```
