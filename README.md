# Knattleikr

Offline-first golf yardage and course navigation dashboard for a Raspberry Pi 5 golf cart build, designed to be developed and tested natively on macOS/Linux before hardware arrives.

* [Hardware Spec](docs/ez-go-txt-golf-cart-pi-5-dashboard-spec.md)
* [Software Architecture Plan](docs/software-architecture-plan.md)

## Quick Start (Local Development)

Requirements: Go 1.24+ and Node 20+.

```bash
# Build frontend + Go binary and start the server (simulated GPS in Austin, TX)
make run
```

Open `http://localhost:8080` in your browser:

1. Click **Find Nearby Course** (or **COURSES → Search Map Area**) to discover and import any real golf course from OpenStreetMap (pan the map anywhere first to find your home course).
2. Use **◀ / ▶** (or tap the hole badge) to step through holes, and **HOLE ↑** to rotate the map tee-to-green.
3. Tap anywhere on the satellite map to measure a **Cart → Target / Target → Green** layup split.
4. Click **SIM MOVE** in the bottom-right controls, then click anywhere on the map to teleport the simulated cart and watch dynamic **Front / Mid / Back** yardages recalculate live.

### Useful Flags

```bash
# Run cache-only offline mode (verifies previously viewed tiles still load with zero network)
./bin/knattleikr -offline

# Switch to public-domain USGS National Map Imagery (z16; default is Esri World Imagery z19)
./bin/knattleikr -tile-source usgs

# Start at custom coordinates (e.g., another golf course)
./bin/knattleikr -sim-lat 30.2896 -sim-lon -97.7756

# Run tests with race detector
make test

# Cross-compile static binary for Raspberry Pi 5 (64-bit ARM)
make build-pi
```
