# Software Architecture Plan: Knattleikr (Golf Yardage & Course Navigation)

This document outlines the full software architecture for **Knattleikr**—a rugged, offline-first golf yardage and course navigation system targeting a Raspberry Pi 5 dashboard (hardware context in [ez-go-txt-golf-cart-pi-5-dashboard-spec.md](./ez-go-txt-golf-cart-pi-5-dashboard-spec.md)).

---

## 1. Scope & Architectural Principles

### v1 Scope
* **In scope:** Live GPS golf yardage (Front / Center / Back of green), satellite course map, interactive tap-to-measure layup distances, hole navigation, offline course & satellite tile caching, and a full local dev/simulation mode (no Pi hardware required to build and test).
* **Deferred (modular seams preserved):** Scorecard & shot tracking, neighborhood/street cart navigation, battery/voltage telemetry, and onboard cellular telemetry.

### Core Principles
1. **Screen-Agnostic UI:** No hardcoded pixel dimensions or aspect-ratio assumptions. The UI fills any viewport using fluid, density-independent layouts and supports both single-touch (gloved/resistive) and multi-touch (capacitive) displays.
2. **Offline-First on the Course:** Zero network requirement during a round. Course geometry and satellite tiles are cached locally ahead of time (or opportunistically via hotspot) and served from local storage.
3. **Hardware-Decoupled Core:** All hardware-specific integrations (`gpsd`, thermal sensors, optional ignition GPIO) sit behind small interfaces so the entire application runs natively on macOS/Linux with simulated GPS before hardware arrives.
4. **Simple Deployment:** Single compiled Go binary (embedding the static frontend bundle) plus minimal OS `systemd` units—no container runtime, no heavyweight database server, no desktop environment bloat.

---

## 2. Target Operating System & Raspberry Pi 5 Platform Stack

### Operating System
* **OS:** **Raspberry Pi OS Lite (64-bit, Debian Bookworm/Trixie)**
  * Chosen over full Raspberry Pi OS Desktop to minimize boot time, background processes, RAM overhead, and SD card writes.
  * Native support for Pi 5 hardware (VideoCore VII GPU acceleration, PCIe, `gpsd`, `NetworkManager`, and `raspi-config` overlay filesystem).

### Display & Kiosk Runtime
* **Compositor:** **`cage`** (single-application Wayland kiosk compositor)—lightweight, handles dynamic display hotplug/resolution automatically without X11 config files.
* **Renderer:** **Chromium in Wayland kiosk mode** (`--kiosk --ozone-platform=wayland --enable-webgl --ignore-gpu-blocklist`) pointing at `http://127.0.0.1:8080`.
  * Hardware-accelerated WebGL for smooth 60fps satellite tile panning, rotation, and crisp vector overlays on Pi 5.
  * Browser chrome, context menus, pinch-to-zoom page scaling, and screen blanking are disabled so it behaves like a dedicated embedded instrument.

### Storage Layout & Crash Resilience
A pure read-only root overlay wipes changes on reboot, which conflicts with caching offline maps. Use a **split-partition layout**:
* **Root Partition (`/`):** Protected by **read-only `overlayfs`** (enabled once OS setup is stable) so sudden power loss cannot corrupt the OS.
* **Persistent Data Partition (`/var/lib/knattleikr`):** Dedicated writable `ext4` partition mounted `noatime`, storing SQLite databases (`WAL` mode + `PRAGMA synchronous=NORMAL`), cached map tiles, and settings.

### OS Services (`systemd`)
| Service | Role | Notes |
| :--- | :--- | :--- |
| `gpsd` | Reads NMEA sentences from USB GNSS receiver (e.g., Columbus V-800 Mark III) | Exposes JSON stream on `localhost:2947` |
| `NetworkManager` | Auto-tethers to phone Wi-Fi hotspot (later expandable via `ModemManager` for LTE) | Offline play works even when disconnected |
| `knattleikr-server` | Go backend (GPS client, yardage engine, OSM importer, offline tile proxy, HTTP/WS API) | Embeds and serves the web UI on `127.0.0.1:8080` |
| `knattleikr-kiosk` | Launches `cage` + Chromium pointed at `knattleikr-server` | Auto-restarts on crash; adapts to whatever display resolution is attached |
| `knattleikr-powerd` *(optional)* | Watches GPIO 27 ignition-sense pin for 3–5s LOW debounce, then runs `systemctl poweroff` | Derived from the HELLA 60s delay-relay design in the hardware spec; cleanly decoupled and only enabled if ignition-sense wiring is installed |

---

## 3. High-Level Application Architecture

```text
┌─────────────────────────────────────────────────────────────────────────┐
│                    Presentation Layer (Browser Kiosk)                   │
│   MapLibre GL JS (WebGL Map + Vector Overlays)  +  Responsive HUD UI    │
│   - Viewport-relative layout (any screen size / ratio / DPI)            │
│   - Tap-to-measure, F/M/B yardages, hole switcher, offline manager      │
└───────────────────────────────┬─────────────────────────────────────────┘
                                │ HTTP (REST + Tiles) & WebSocket (1–5 Hz)
┌───────────────────────────────▼─────────────────────────────────────────┐
│                    Go Backend (knattleikr-server)                       │
│                                                                         │
│  ┌──────────────────┐  ┌─────────────────────┐  ┌────────────────────┐  │
│  │ Location Service │  │ Golf Domain Engine  │  │ Tile & Course Sync │  │
│  │ - gpsd provider  │─▶│ - Course detection  │  │ - Local XYZ proxy  │  │
│  │ - Mock/GPX sim   │  │ - Hole auto-advance │  │ - Course bbox sync │  │
│  │ - Fix smoothing  │  │ - Geodesic F/M/B    │  │ - OSM Overpass     │  │
│  │                  │  │ - Tap-to-measure    │  │   importer         │  │
│  └──────────────────┘  └──────────┬──────────┘  └─────────┬──────────┘  │
│                                   │                       │             │
│  ┌──────────────────┐             ▼                       ▼             │
│  │ System Telemetry │  ┌─────────────────────────────────────────────┐  │
│  │ - GPS fix/HDOP   │  │     Persistent Storage (/var/lib/knattleikr)│  │
│  │ - Net status     │  │  - knattleikr.db (SQLite: courses, holes,   │  │
│  │ - Pi CPU temp    │  │    geometries, local overrides, settings)   │  │
│  └──────────────────┘  │  - tiles/*.mbtiles (cached satellite tiles) │  │
│                        └─────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────────────────┘
```

### Why Go Backend + MapLibre GL JS Frontend?
* **Best map rendering for the effort:** MapLibre GL JS delivers smooth hardware-accelerated satellite tiles, crisp anti-aliased vector overlays (green outlines, yardage arcs, distance callouts), arbitrary map rotation (tee-to-green orientation), and inertial touch panning—features that would require building a custom graphics engine from scratch in native Go UI toolkits (`Fyne`/`Gio`).
* **Truly screen-agnostic:** Modern CSS (`dvw`/`dvh`, `clamp()`, flex/grid, media/container queries) adapts cleanly from a 7" portrait screen to a 10.1" 16:10 display to a 4K laptop browser.
* **Efficient on Pi 5:** The Go backend uses ~20–40 MB RAM; single-tab Chromium with WebGL uses ~250–400 MB RAM (trivial on a 4 GB / 8 GB Pi 5) and offloads map compositing to the VideoCore VII GPU.
* **Instant laptop development:** Run `go run ./cmd/knattleikr` on macOS, open `localhost:8080` in any browser, resize the window to simulate different screen sizes, and drive the cart around a real golf course using the built-in GPS simulator.

---

## 4. Detailed Subsystem Design

### 4.1 Location & GPS Subsystem
Abstracted behind a small Go interface:

```go
type Fix struct {
    Timestamp   time.Time
    Lat, Lon    float64
    SpeedMps    float64
    HeadingDeg  float64
    AccuracyM   float64 // Estimated horizontal error (from gpsd epx/epy or HDOP)
    FixMode     int     // 0=none, 2=2D, 3=3D
    Satellites  int
}

type LocationProvider interface {
    Subscribe(ctx context.Context) (<-chan Fix, error)
}
```

* **`GPSDProvider`:** Connects to local `gpsd` (`?WATCH={"enable":true,"json":true}`), parses `TPV` and `SKY` reports, handles automatic reconnect if USB receiver resets.
* **`SimProvider` (Dev/Testing):** Supports (a) replaying a recorded GPX/GeoJSON cart path at 1×–10× speed, and (b) interactive position placement via a dev-only API endpoint so you can click anywhere on a course in the UI to teleport the simulated cart and test yardage math live.
* **Noise Filtering:** Light deadband/smoothing when stationary (speed < 0.5 m/s) so displayed yardages don't jitter ±1 yard while parked at the ball.

### 4.2 Golf Course Data & Satellite Imagery Strategy

#### Free Course Layout Data (OpenStreetMap)
* **Source:** OpenStreetMap via the **Overpass API** (queried by bounding box / radius when online), extracting standard golf tags:
  * `leisure=golf_course` (course boundary, name)
  * `golf=hole` (`ref` hole number, `par`, `handicap`, centerline `LineString`)
  * `golf=green` (`Polygon` — critical for accurate Front/Center/Back computation!)
  * `golf=tee` (`Point` or `Polygon`)
  * `golf=fairway`, `golf=bunker`, `golf=water_hazard`, `golf=lateral_water_hazard`
* **Handling Real-World OSM Gaps (Important Caveat):** OSM golf coverage is free and surprisingly thorough in major metro areas, *but* some courses have missing hole numbers, untagged greens, or imprecise geometries.
  * **Mitigation:** Normalize OSM data into our own internal SQLite/GeoJSON schema (`courses`, `holes`, `features`) and layer a **local overrides table** on top. If a course is missing a green polygon or hole link, the user can tap-to-place or adjust a green/tee pin directly on the satellite map and save it locally without modifying the OSM importer.

#### Satellite Imagery & Offline Caching
* **Pluggable Tile Source Config:** Standard XYZ tile URL template (`{z}/{x}/{y}`) configured via JSON/YAML so tile providers can be swapped without code changes:
  * **USGS National Map (NAIP) Imagery:** Free, public domain, high-resolution US aerial imagery with unrestricted offline caching—ideal default for US courses.
  * **Optional Alternative Providers:** Esri World Imagery, MapTiler Satellite, or Mapbox Satellite (free personal tiers via API key, subject to provider caching terms).
* **Local Tile Proxy (`/tiles/{source}/{z}/{x}/{y}`):**
  1. Checks local SQLite/MBTiles cache first (instant sub-millisecond response, works offline).
  2. If missing and online, fetches upstream tile, writes to cache, and returns it.
  3. If missing and offline, returns `204 No Content` cleanly so MapLibre gracefully overzooms the nearest cached zoom level instead of throwing errors.
* **Course Offline Pre-Fetcher:** Given a selected course's bounding box (+ ~150 m buffer), downloads zoom levels **14 through 19** (typically ~15–40 MB per 18-hole course) into a per-course `.mbtiles` file with live progress reporting. Deleting a cached course cleanly deletes its `.mbtiles` file.

### 4.3 Golf Domain & Yardage Engine
Pure Go package (`internal/golf`) with zero UI or hardware dependencies—100% unit-testable with known GPS coordinates.

* **Dynamic Front / Center / Back of Green:**
  * Rather than static tee-to-green points, Front/Back are calculated **dynamically along the player's line of play** (the ray from current GPS position through the green polygon centroid):
    * **Center:** Geodesic distance from cart to green centroid.
    * **Front:** Nearest intersection of the approach corridor / green polygon boundary to the cart.
    * **Back:** Farthest intersection of the approach corridor / green polygon boundary from the cart.
  * Fallback: if a hole only has a single green point (no polygon), display Center yardage and indicate single-point mode.
* **Tap-to-Measure (Layup Split):**
  * Tapping anywhere on the map draws two segments: **Cart → Target** (e.g., `168 yd`) and **Target → Green Center** (e.g., `112 yd`), plus optional concentric distance arcs (`100 / 150 / 200 yd`) centered on the green.
* **Auto Hole Detection & Progression:**
  * On course entry, selects the nearest hole tee/fairway.
  * Auto-advances to hole `N+1` using spatial hysteresis (e.g., cart leaves hole `N` green vicinity and remains near hole `N+1` tee/centerline for >10s) so driving past an adjacent fairway doesn't cause false switches.
  * Manual `Prev` / `Next` / hole-grid selector always overrides auto-advance for the current hole.
* **Units:** Yards by default (configurable to meters).

### 4.4 Backend API Surface

| Endpoint | Protocol | Purpose |
| :--- | :--- | :--- |
| `GET /` | HTTP | Serves embedded frontend static assets |
| `GET /tiles/{src}/{z}/{x}/{y}` | HTTP | Offline-first satellite tile proxy |
| `WS /api/v1/stream` | WebSocket | Real-time push (1–5 Hz): GPS fix, accuracy, active hole, dynamic F/M/B yardages, hazard distances, system health |
| `GET /api/v1/courses` | REST | List cached local courses + search nearby/remote OSM courses when online |
| `POST /api/v1/courses/{id}/sync` | REST | Download/refresh course OSM layout + offline satellite tiles (zoom 14–19) |
| `DELETE /api/v1/courses/{id}` | REST | Remove cached course & reclaim tile storage |
| `POST /api/v1/session/course` | REST | Set active course & optional starting hole |
| `POST /api/v1/session/hole` | REST | Manually select active hole (`1–18`) |
| `PUT /api/v1/courses/{id}/overrides` | REST | Save manual green/tee pin adjustments |
| `POST /api/v1/dev/sim-fix` | REST | *(Dev mode only)* Move simulated GPS position or start/stop GPX track playback |

---

## 5. Screen-Agnostic UI Design

### Responsive Layout Rules
* **Canvas-first:** The MapLibre satellite map always occupies `100dvw × 100dvh`.
* **Adaptive HUD Regions:**
  * **Landscape viewports (`aspect-ratio >= 1.1`):** Primary Yardage Stack (Back / **Center** / Front) docked cleanly along one edge (left or right configurable); compact Hole Selector & Map Controls along the opposite edge or corner; slim Status Pill (GPS accuracy `±2 yd`, satellite lock, offline/online indicator, Pi temp warning if hot) tucked at the top.
  * **Portrait / narrow viewports (`aspect-ratio < 1.1`):** Yardage Bar docks cleanly at top or bottom so the fairway view remains unobstructed vertically.
* **Fluid Scaling:** Typography and button hit-areas scale with `clamp()` and CSS logical pixels (`min 48px × 48px` touch targets, `≥64px` for primary hole navigation) so fingers or gloved hands hit reliably on bumpy cart paths regardless of physical display DPI.
* **Input Agnosticism:**
  * Never gate essential actions behind pinch-to-zoom or long-press.
  * Provide explicit on-screen `+` / `−` zoom buttons, `Re-center / Rotate` toggle (Tee-to-Green vs. North-Up), `Clear Pin`, and `Prev` / `Next` hole buttons alongside standard touch pan/pinch.
* **Sunlight Legibility:**
  * High-contrast dark translucent cards (`rgba(10, 14, 18, 0.85)`) with crisp white/high-visibility yellow numerals, strong text outlines on map labels, and zero low-contrast pastel elements.

---

## 6. Proposed Repository Layout

```text
knattleikr/
├── cmd/
│   ├── knattleikr/          # Main Go server (embeds web/dist)
│   └── knattleikr-powerd/   # Optional GPIO 27 ignition-sense shutdown daemon
├── internal/
│   ├── gps/                 # LocationProvider, gpsd client, mock/GPX simulator
│   ├── golf/                # Course models, geodesic math, F/M/B green & auto-hole engine
│   ├── osm/                 # Overpass API client & OSM-to-Course normalizer
│   ├── tiles/               # XYZ proxy, MBTiles store, bbox offline pre-fetcher
│   ├── store/               # SQLite persistence (courses, overrides, settings)
│   ├── system/              # Pi thermal/network health collector (stubbed on macOS)
│   └── api/                 # HTTP REST handlers + WebSocket broadcaster
├── web/                     # Minimal TypeScript + MapLibre GL JS frontend
│   ├── src/
│   │   ├── map/             # MapLibre setup, satellite source, vector overlays, tap-to-measure
│   │   ├── hud/             # Responsive yardage display, hole picker, offline sync modal
│   │   └── state/           # WebSocket client & reactive state store
│   └── package.json
├── deploy/
│   ├── systemd/             # Service units (knattleikr-server, kiosk, optional powerd)
│   ├── pi-setup/            # Scripts/docs for Pi OS Lite, cage/Chromium, overlayfs + data partition
│   └── config.example.yaml
└── docs/
    ├── ez-go-txt-golf-cart-pi-5-dashboard-spec.md
    └── software-architecture-plan.md
```

---

## 7. Phased Development Roadmap (Hardware-Free First)

Each phase produces a runnable, testable deliverable on a normal laptop before moving to Raspberry Pi hardware:

1. **Phase 1 — Core Skeleton & Live Map**
   * Go backend (`knattleikr-server`) serving embedded web frontend + WebSocket stream.
   * Local tile proxy caching USGS NAIP satellite tiles to SQLite.
   * MapLibre GL JS full-viewport map with interactive **click-to-teleport GPS simulator** so we can immediately test cart movement on any real course.
2. **Phase 2 — OSM Course Importer & Yardage Engine**
   * Overpass importer converting a real golf course into local SQLite storage.
   * Geodesic engine computing dynamic Front / Center / Back yardages against green polygons + tap-to-measure layup split + unit tests with verified coordinates.
   * Map vector overlays: green outline, hole centerline, yardage arcs (`100/150/200 yd`), and tee-to-green auto-rotation.
3. **Phase 3 — Offline Sync, Resilience & Responsive HUD**
   * Bounding-box tile pre-fetcher (zoom 14–19) with offline-mode verification (disconnect laptop Wi-Fi and verify full round playback).
   * Local `.mbtiles` tile source loader + import guide for **public-domain Texas TxGIO (DataHub) 6-inch (15 cm) GeoTIFF aerial imagery** so a single home course can run with razor-sharp, permanent offline imagery and zero external tile dependencies.
   * Manual green/tee pin override editor for courses with incomplete OSM data.
   * Responsive HUD tested across multiple simulated screen sizes/ratios (7" 16:9, 10.1" 16:10, 10.4" 4:3, portrait/landscape) and high-contrast sunlight theme.
4. **Phase 4 — Raspberry Pi 5 Provisioning & Hardware Integration**
   * Pi OS Lite provisioning playbook (`gpsd`, `NetworkManager`, `cage` + Chromium kiosk, `systemd` units, read-only root `overlayfs` + writable `/var/lib/knattleikr`).
   * Real `gpsd` validation with USB GNSS receiver + optional `knattleikr-powerd` GPIO shutdown daemon when cart wiring is installed.
