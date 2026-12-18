import maplibregl from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
import "./styles.css";

interface GPSFix {
  timestamp: string;
  lat: number;
  lon: number;
  speedMps: number;
  headingDeg: number;
  accuracyM: number;
  fixMode: number;
  satellites: number;
  simulated: boolean;
}

interface StreamMessage {
  type: string;
  mode: string;
  offline: boolean;
  fix: GPSFix;
}

interface TileSourceInfo {
  name: string;
  maxZoom: number;
  attribution: string;
}

interface HealthResponse {
  status: string;
  gpsMode: string;
  offline: boolean;
  cachedTiles: number;
  tileSource: TileSourceInfo;
  fix: GPSFix;
}

const METERS_TO_YARDS = 1.0936133;

const connDot = document.getElementById("conn-dot")!;
const gpsStatusEl = document.getElementById("gps-status")!;
const tileStatusEl = document.getElementById("tile-status")!;
const badgesEl = document.getElementById("mode-badges")!;
const accReadoutEl = document.getElementById("acc-readout")!;
const coordsReadoutEl = document.getElementById("coords-readout")!;
const headingReadoutEl = document.getElementById("heading-readout")!;
const satsReadoutEl = document.getElementById("sats-readout")!;
const simHintEl = document.getElementById("sim-hint")!;
const mapContainer = document.getElementById("map")!;

const btnZoomIn = document.getElementById("btn-zoom-in")!;
const btnZoomOut = document.getElementById("btn-zoom-out")!;
const btnFollow = document.getElementById("btn-follow")!;
const btnNorth = document.getElementById("btn-north")!;
const btnSimMove = document.getElementById("btn-sim-move")!;

let followCart = true;
let simMoveEnabled = false;
let isSimMode = false;
let hasCenteredOnce = false;
let latestFix: GPSFix | null = null;
let mapLoaded = false;

const DEFAULT_TILE_SOURCE: TileSourceInfo = {
  name: "esri",
  maxZoom: 19,
  attribution: "Esri World Imagery",
};

let map: maplibregl.Map;

async function fetchHealth(): Promise<HealthResponse | null> {
  try {
    const resp = await fetch("/api/v1/health");
    if (!resp.ok) return null;
    return (await resp.json()) as HealthResponse;
  } catch {
    return null;
  }
}

function initMap(tileSource: TileSourceInfo, initialCenter: [number, number]) {
  map = new maplibregl.Map({
    container: "map",
    center: initialCenter,
    zoom: 16.5,
    maxZoom: 20,
    minZoom: 4,
    attributionControl: { compact: true },
    style: {
      version: 8,
      sources: {
        satellite: {
          type: "raster",
          tiles: [`/api/v1/tiles/${tileSource.name}/{z}/{x}/{y}`],
          tileSize: 256,
          maxzoom: tileSource.maxZoom,
          attribution: tileSource.attribution,
        },
      },
      layers: [
        {
          id: "satellite-layer",
          type: "raster",
          source: "satellite",
        },
      ],
    },
  });

  map.on("load", () => {
    mapLoaded = true;
    map.addSource("cart-position", {
      type: "geojson",
      data: emptyFeatureCollection(),
    });

    map.addLayer({
      id: "cart-accuracy-halo",
      type: "circle",
      source: "cart-position",
      paint: {
        "circle-radius": 22,
        "circle-color": "rgba(56, 189, 248, 0.25)",
        "circle-stroke-color": "rgba(56, 189, 248, 0.7)",
        "circle-stroke-width": 2,
      },
    });

    map.addLayer({
      id: "cart-dot",
      type: "circle",
      source: "cart-position",
      paint: {
        "circle-radius": 8,
        "circle-color": "#38bdf8",
        "circle-stroke-color": "#ffffff",
        "circle-stroke-width": 3,
      },
    });

    if (latestFix) {
      updateCartMarker(latestFix);
    }
  });

  // Pause auto-follow if the user drags the map manually.
  map.on("dragstart", () => {
    if (followCart) {
      followCart = false;
      btnFollow.classList.remove("active");
    }
  });

  // Interactive click-to-teleport GPS simulator.
  map.on("click", async (e) => {
    if (!isSimMode || !simMoveEnabled) return;
    try {
      const resp = await fetch("/api/v1/dev/sim-fix", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          lat: e.lngLat.lat,
          lon: e.lngLat.lng,
        }),
      });
      if (!resp.ok) {
        console.error("sim-fix rejected", resp.status);
      }
    } catch (err) {
      console.error("sim-fix request failed", err);
    }
  });
}

btnZoomIn.addEventListener("click", () => map?.zoomIn({ duration: 200 }));
btnZoomOut.addEventListener("click", () => map?.zoomOut({ duration: 200 }));

btnFollow.addEventListener("click", () => {
  followCart = !followCart;
  btnFollow.classList.toggle("active", followCart);
  if (followCart && latestFix && map) {
    map.easeTo({ center: [latestFix.lon, latestFix.lat], duration: 350 });
  }
});

btnNorth.addEventListener("click", () => {
  map?.easeTo({ bearing: 0, pitch: 0, duration: 250 });
});

btnSimMove.addEventListener("click", () => {
  simMoveEnabled = !simMoveEnabled;
  btnSimMove.classList.toggle("sim-active", simMoveEnabled);
  simHintEl.classList.toggle("hidden", !simMoveEnabled);
  mapContainer.classList.toggle("sim-crosshair", simMoveEnabled);
});

function emptyFeatureCollection(): GeoJSON.FeatureCollection {
  return { type: "FeatureCollection", features: [] };
}

function updateCartMarker(fix: GPSFix) {
  if (!mapLoaded) return;
  const src = map.getSource("cart-position") as maplibregl.GeoJSONSource | undefined;
  if (!src) return;
  src.setData({
    type: "FeatureCollection",
    features: [
      {
        type: "Feature",
        geometry: {
          type: "Point",
          coordinates: [fix.lon, fix.lat],
        },
        properties: {
          heading: fix.headingDeg,
        },
      },
    ],
  });
}

function renderBadges(mode: string, offline: boolean) {
  badgesEl.innerHTML = "";
  if (mode === "sim") {
    const b = document.createElement("span");
    b.className = "badge sim";
    b.textContent = "SIM GPS";
    badgesEl.appendChild(b);
  }
  if (offline) {
    const b = document.createElement("span");
    b.className = "badge offline";
    b.textContent = "OFFLINE";
    badgesEl.appendChild(b);
  }
}

function handleTelemetry(msg: StreamMessage) {
  const prev = latestFix;
  latestFix = msg.fix;
  isSimMode = msg.mode === "sim";

  btnSimMove.classList.toggle("hidden", !isSimMode);
  renderBadges(msg.mode, msg.offline);

  const accYds = (msg.fix.accuracyM * METERS_TO_YARDS).toFixed(1);
  const fixLabel = msg.fix.fixMode >= 3 ? "3D FIX" : msg.fix.fixMode === 2 ? "2D FIX" : "NO FIX";

  gpsStatusEl.textContent = `${fixLabel} · ±${accYds} yd`;
  accReadoutEl.textContent = `±${accYds} yd`;
  coordsReadoutEl.textContent = `${msg.fix.lat.toFixed(5)}, ${msg.fix.lon.toFixed(5)}`;
  headingReadoutEl.textContent = `${Math.round(msg.fix.headingDeg)}°`;
  satsReadoutEl.textContent = String(msg.fix.satellites);

  updateCartMarker(msg.fix);

  const moved = !prev || prev.lat !== msg.fix.lat || prev.lon !== msg.fix.lon;
  if (!hasCenteredOnce) {
    hasCenteredOnce = true;
    map.jumpTo({ center: [msg.fix.lon, msg.fix.lat], zoom: 16.5 });
  } else if (followCart && moved) {
    map.easeTo({ center: [msg.fix.lon, msg.fix.lat], duration: 300 });
  }
}

function connectStream() {
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
  const ws = new WebSocket(`${proto}//${window.location.host}/api/v1/stream`);

  ws.addEventListener("open", () => {
    connDot.classList.add("online");
  });

  ws.addEventListener("message", (event) => {
    try {
      const msg = JSON.parse(event.data) as StreamMessage;
      if (msg.type === "telemetry") {
        handleTelemetry(msg);
      }
    } catch (err) {
      console.error("bad telemetry frame", err);
    }
  });

  ws.addEventListener("close", () => {
    connDot.classList.remove("online");
    gpsStatusEl.textContent = "Reconnecting…";
    window.setTimeout(connectStream, 1500);
  });
}

async function pollHealth() {
  const data = await fetchHealth();
  if (!data) return;
  tileStatusEl.textContent = `Cached: ${data.cachedTiles}`;
}

async function bootstrap() {
  const health = await fetchHealth();
  const tileSource = health?.tileSource?.name ? health.tileSource : DEFAULT_TILE_SOURCE;
  const center: [number, number] = health?.fix
    ? [health.fix.lon, health.fix.lat]
    : [-97.7756, 30.2896];
  if (health) {
    tileStatusEl.textContent = `Cached: ${health.cachedTiles}`;
  }

  initMap(tileSource, center);
  connectStream();
  window.setInterval(pollHealth, 5000);
}

void bootstrap();
