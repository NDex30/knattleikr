import maplibregl from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
import "./styles.css";
import {
  LatLon,
  METERS_TO_YARDS,
  YARDS_TO_METERS,
  bearingDeg,
  circleRing,
  computeGreenYardage,
  destinationPoint,
  distanceYards,
} from "./geo";
import { CartDashboardUI, CartTelemetry } from "./cart-ui";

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

interface GreenYardage {
  frontYards?: number;
  centerYards: number;
  backYards?: number;
  hasFrontBack: boolean;
  frontPoint?: LatLon;
  centerPoint: LatLon;
  backPoint?: LatLon;
}

interface PlayState {
  courseId: string;
  courseName: string;
  layoutId?: string;
  layoutName?: string;
  holeNumber: number;
  physicalHole: number;
  par?: number;
  holeCount: number;
  teeToGreenBearing: number;
  yardage: GreenYardage;
}

interface StreamMessage {
  type: string;
  version?: string;
  mode: string;
  offline: boolean;
  fix: GPSFix;
  play?: PlayState;
  cart?: CartTelemetry;
}

interface TileSourceInfo {
  name: string;
  label: string;
  minZoom: number;
  maxZoom: number;
  attribution: string;
  localOnly: boolean;
}

interface ThermalStatus {
  available: boolean;
  tempC?: number;
  level?: "ok" | "warn" | "critical";
}

interface HotspotUpdateStatus {
  state: "idle" | "running" | "ok" | "error";
  message?: string;
  updatedAt?: string;
}

interface HealthResponse {
  status: string;
  version?: string;
  gpsMode: string;
  offline: boolean;
  canPowerOff?: boolean;
  canHotspotUpdate?: boolean;
  hotspotUpdate?: HotspotUpdateStatus;
  cachedTiles: number;
  tileSource: TileSourceInfo;
  tileSources: TileSourceInfo[];
  thermal?: ThermalStatus;
  fix: GPSFix;
}

interface Green {
  center: LatLon;
  polygon?: LatLon[];
}

interface Hole {
  number: number;
  par?: number;
  handicap?: number;
  tee: LatLon;
  green: Green;
  centerline?: LatLon[];
}

interface Hazard {
  kind: "bunker" | "water";
  center: LatLon;
  polygon?: LatLon[];
}

interface TeeBox {
  center: LatLon;
  polygon?: LatLon[];
}

interface CourseLayout {
  id: string;
  name: string;
  holes: number[];
}

interface Course {
  id: string;
  name: string;
  center: LatLon;
  holes: Hole[];
  layouts?: CourseLayout[];
  hazards?: Hazard[];
  teeBoxes?: TeeBox[];
}

interface CourseSummary {
  id: string;
  name: string;
  center: LatLon;
  holeCount: number;
}

interface BBox {
  minLat: number;
  minLon: number;
  maxLat: number;
  maxLon: number;
}

interface OSMCandidate {
  id: string;
  osmType: string;
  osmId: number;
  name: string;
  location?: string;
  center: LatLon;
  bbox?: BBox;
  distanceM: number;
}

interface PrefetchStatus {
  courseId: string;
  source: string;
  state: "idle" | "running" | "done" | "canceled" | "error";
  minZoom: number;
  maxZoom: number;
  total: number;
  completed: number;
  skipped: number;
  failed: number;
  error?: string;
}

const DEFAULT_TILE_SOURCE: TileSourceInfo = {
  name: "esri",
  label: "Esri World Imagery (z19)",
  minZoom: 0,
  maxZoom: 19,
  attribution: "Esri World Imagery",
  localOnly: false,
};

const LAYUP_ARCS_YARDS = [100, 150, 200];
const TILE_SOURCE_STORAGE_KEY = "knattleikr.tileSource";
const MPS_TO_MPH = 2.2369362920544;
const SPEED_DEADBAND_MPS = 0.5; // ~1.1 mph: prevents parked GPS drift flickering 0/1 mph

// DOM references
const connDot = document.getElementById("conn-dot")!;
const gpsStatusEl = document.getElementById("gps-status")!;
const tileStatusEl = document.getElementById("tile-status")!;
const badgesEl = document.getElementById("mode-badges")!;
const holeBarEl = document.getElementById("hole-bar")!;
const holeNumLabel = document.getElementById("hole-num-label")!;
const holeParLabel = document.getElementById("hole-par-label")!;
const yardageViewEl = document.getElementById("yardage-view")!;
const noCourseViewEl = document.getElementById("no-course-view")!;
const courseNameLabel = document.getElementById("course-name-label")!;
const rowBackEl = document.getElementById("row-back")!;
const rowFrontEl = document.getElementById("row-front")!;
const yardBackEl = document.getElementById("yard-back")!;
const yardMidTagEl = document.getElementById("yard-mid-tag")!;
const yardCenterEl = document.getElementById("yard-center")!;
const yardFrontEl = document.getElementById("yard-front")!;
const layupCardEl = document.getElementById("layup-card")!;
const layupToPinEl = document.getElementById("layup-to-pin")!;
const layupToGreenEl = document.getElementById("layup-to-green")!;
const accReadoutEl = document.getElementById("acc-readout")!;
const coordsReadoutEl = document.getElementById("coords-readout")!;
const speedMphEl = document.getElementById("speed-mph")!;
const noGpsHintEl = document.getElementById("no-gps-hint")!;
const simHintEl = document.getElementById("sim-hint")!;
const mapContainer = document.getElementById("map")!;

const editBarEl = document.getElementById("edit-bar")!;
const editBarTitleEl = document.getElementById("edit-bar-title")!;
const btnEditGreen = document.getElementById("btn-edit-green")!;
const btnEditTee = document.getElementById("btn-edit-tee")!;
const btnEditReset = document.getElementById("btn-edit-reset")!;
const btnEditDone = document.getElementById("btn-edit-done")!;
const btnOpenPinEditor = document.getElementById("btn-open-pin-editor")!;

const btnCourses = document.getElementById("btn-courses")!;
const btnCartMode = document.getElementById("btn-cart-mode")!;
const btnFindCourseCta = document.getElementById("btn-find-course-cta")!;
const btnHolePrev = document.getElementById("btn-hole-prev")!;
const btnHoleNext = document.getElementById("btn-hole-next")!;
const btnHolePicker = document.getElementById("btn-hole-picker")!;
const btnZoomIn = document.getElementById("btn-zoom-in")!;
const zoomReadoutEl = document.getElementById("zoom-readout")!;
const btnZoomOut = document.getElementById("btn-zoom-out")!;
const btnFrameHole = document.getElementById("btn-frame-hole")!;
const btnFollow = document.getElementById("btn-follow")!;
const btnNorth = document.getElementById("btn-north")!;
const btnClearPin = document.getElementById("btn-clear-pin")!;
const btnJumpTee = document.getElementById("btn-jump-tee")!;
const btnSimMove = document.getElementById("btn-sim-move")!;

const holeModal = document.getElementById("hole-modal")!;
const holeLayoutSection = document.getElementById("hole-layout-section")!;
const holeLayoutPills = document.getElementById("hole-layout-pills")!;
const holeGrid = document.getElementById("hole-grid")!;
const btnCloseHoleModal = document.getElementById("btn-close-hole-modal")!;

const coursesModal = document.getElementById("courses-modal")!;
const btnCloseCourses = document.getElementById("btn-close-courses")!;
const tileSourcesListEl = document.getElementById("tile-sources-list")!;
const savedCoursesList = document.getElementById("saved-courses-list")!;
const nearbyCoursesList = document.getElementById("nearby-courses-list")!;
const inputCourseQuery = document.getElementById("input-course-query") as HTMLInputElement;
const btnSearchOsm = document.getElementById("btn-search-osm")!;
const osmStatusEl = document.getElementById("osm-status")!;
const systemSectionEl = document.getElementById("system-section")!;
const btnHotspotUpdate = document.getElementById("btn-hotspot-update") as HTMLButtonElement;
const btnPowerOff = document.getElementById("btn-poweroff") as HTMLButtonElement;
const powerOffStatusEl = document.getElementById("poweroff-status")!;
const powerOffOverlayEl = document.getElementById("poweroff-overlay")!;
const updateOverlayEl = document.getElementById("update-overlay")!;
const updateOverlayTitleEl = document.getElementById("update-overlay-title")!;
const updateOverlayMsgEl = document.getElementById("update-overlay-msg")!;
const btnDismissUpdateOverlay = document.getElementById("btn-dismiss-update-overlay")!;

let map: maplibregl.Map;
let mapLoaded = false;
let followCart = true;
let simMoveEnabled = false;
let isSimMode = false;
let isOffline = false;
let canPowerOff = false;
let canHotspotUpdate = false;
let powerOffArmed = false;
let powerOffArmTimer: number | null = null;
let hotspotUpdateArmed = false;
let hotspotUpdateArmTimer: number | null = null;
let awaitingHotspotUpdate = false;
let hotspotUpdateStartAt = "";
let latestHotspotStatus: HotspotUpdateStatus | null = null;
let hasCenteredOnce = false;

let availableTileSources: TileSourceInfo[] = [DEFAULT_TILE_SOURCE];
let activeTileSource: TileSourceInfo = DEFAULT_TILE_SOURCE;
let latestThermal: ThermalStatus | null = null;
let loadedVersion: string | null = null;

let editMode = false;
let editTarget: "green" | "tee" = "green";

let latestFix: GPSFix | null = null;
let latestPlay: PlayState | null = null;
let latestCart: CartTelemetry | null = null;
let activeCourse: Course | null = null;
let renderedHoleKey: string | null = null;
let lastBadgeKey = "";
let lastFmbLabelKey = "";
let cartUI: CartDashboardUI;

// WebSocket lifecycle, stale-stream watchdog, HTTP fallback, and serialized telemetry queue
let activeWs: WebSocket | null = null;
let wsReconnectTimer: number | null = null;
let wsConnectStartedAt = 0;
let lastWsMessageAt = 0;
let lastTelemetryAt = 0;
let fallbackPollInFlight = false;
let lastFallbackPollAt = 0;
let telemetryBusy = false;
let pendingTelemetry: StreamMessage | null = null;

// Prefetch polling & course search debounce state
const prefetchTimers = new Map<string, number>();
let searchDebounceTimer: number | null = null;
let searchAbortController: AbortController | null = null;
let cachedNearbyCandidates: OSMCandidate[] = [];

// Tap-to-measure layup pin, draggable green pin & floating markers
let measurePin: LatLon | null = null;
let aimMarker: maplibregl.Marker | null = null;
let pinMarker: maplibregl.Marker | null = null;
const customPins = new Map<string, LatLon>();
let toPinMarker: maplibregl.Marker | null = null;
let toPinBadgeEl: HTMLDivElement | null = null;
let toPinAnchor: "left" | "right" | null = null;
let arcLabelMarkers: maplibregl.Marker[] = [];
let fmbLabelMarkers: maplibregl.Marker[] = [];

function emptyFC(): GeoJSON.FeatureCollection {
  return { type: "FeatureCollection", features: [] };
}

async function fetchHealth(): Promise<HealthResponse | null> {
  try {
    const resp = await fetch("/api/v1/health", { cache: "no-store" });
    if (!resp.ok) return null;
    return (await resp.json()) as HealthResponse;
  } catch {
    return null;
  }
}

async function fetchActiveCourse(): Promise<Course | null> {
  try {
    const resp = await fetch("/api/v1/courses/active", { cache: "no-store" });
    if (resp.status === 204 || !resp.ok) return null;
    return (await resp.json()) as Course;
  } catch {
    return null;
  }
}

function initMap(tileSource: TileSourceInfo, initialCenter: [number, number]) {
  activeTileSource = tileSource;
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
          minzoom: tileSource.minZoom,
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

  const canvas = map.getCanvas();
  canvas.addEventListener("webglcontextlost", (ev) => {
    ev.preventDefault();
  });
  canvas.addEventListener("webglcontextrestored", () => {
    map.resize();
    if (activeCourse) renderCourseOverlays();
    if (latestFix) updateCartMarker(latestFix);
    if (latestPlay) renderActiveHoleOverlays(latestPlay);
    updateCartToGreenLine();
    map.triggerRepaint();
  });

  const updateZoomReadout = () => {
    zoomReadoutEl.textContent = `Z${map.getZoom().toFixed(1)}`;
  };
  updateZoomReadout();
  map.on("zoom", updateZoomReadout);
  map.on("zoomend", () => {
    const y = getMapGreenYardage();
    if (y) renderFMBLabels(y, true);
  });
  map.on("rotateend", () => {
    const y = getMapGreenYardage();
    if (y) renderFMBLabels(y, true);
  });

  map.on("load", () => {
    mapLoaded = true;

    map.addSource("course-hazards", { type: "geojson", data: emptyFC() });
    map.addSource("course-tees", { type: "geojson", data: emptyFC() });
    map.addSource("hole-arcs", { type: "geojson", data: emptyFC() });
    map.addSource("hole-centerline", { type: "geojson", data: emptyFC() });
    map.addSource("active-green", { type: "geojson", data: emptyFC() });
    map.addSource("hole-tee-point", { type: "geojson", data: emptyFC() });
    map.addSource("green-fmb-points", { type: "geojson", data: emptyFC() });
    map.addSource("cart-to-green", { type: "geojson", data: emptyFC() });
    map.addSource("measure-lines", { type: "geojson", data: emptyFC() });
    map.addSource("cart-position", { type: "geojson", data: emptyFC() });

    map.addLayer({
      id: "hazards-bunker-fill",
      type: "fill",
      source: "course-hazards",
      filter: ["==", ["get", "kind"], "bunker"],
      paint: { "fill-color": "#f5d78e", "fill-opacity": 0.25 },
    });
    map.addLayer({
      id: "hazards-bunker-line",
      type: "line",
      source: "course-hazards",
      filter: ["==", ["get", "kind"], "bunker"],
      paint: { "line-color": "rgba(245, 215, 142, 0.75)", "line-width": 1.5 },
    });
    map.addLayer({
      id: "hazards-water-fill",
      type: "fill",
      source: "course-hazards",
      filter: ["==", ["get", "kind"], "water"],
      paint: { "fill-color": "#38bdf8", "fill-opacity": 0.28 },
    });
    map.addLayer({
      id: "hazards-water-line",
      type: "line",
      source: "course-hazards",
      filter: ["==", ["get", "kind"], "water"],
      paint: { "line-color": "rgba(56, 189, 248, 0.85)", "line-width": 1.5 },
    });
    map.addLayer({
      id: "course-tees-fill",
      type: "fill",
      source: "course-tees",
      paint: { "fill-color": "#a3e635", "fill-opacity": 0.22 },
    });
    map.addLayer({
      id: "course-tees-line",
      type: "line",
      source: "course-tees",
      paint: { "line-color": "rgba(190, 242, 100, 0.85)", "line-width": 1.5 },
    });

    map.addLayer({
      id: "hole-arcs-line",
      type: "line",
      source: "hole-arcs",
      paint: {
        "line-color": "rgba(255, 255, 255, 0.55)",
        "line-width": 1.5,
        "line-dasharray": [4, 4],
      },
    });

    map.addLayer({
      id: "hole-centerline-line",
      type: "line",
      source: "hole-centerline",
      paint: {
        "line-color": "rgba(255, 255, 255, 0.45)",
        "line-width": 1.8,
        "line-dasharray": [3, 3],
      },
    });

    map.addLayer({
      id: "active-green-fill",
      type: "fill",
      source: "active-green",
      paint: { "fill-color": "#32d74b", "fill-opacity": 0.28 },
    });
    map.addLayer({
      id: "active-green-outline",
      type: "line",
      source: "active-green",
      paint: { "line-color": "#ffffff", "line-width": 2.5 },
    });

    map.addLayer({
      id: "hole-tee-dot",
      type: "circle",
      source: "hole-tee-point",
      paint: {
        "circle-radius": 5.5,
        "circle-color": "#ffffff",
        "circle-stroke-color": "#0b1116",
        "circle-stroke-width": 2,
      },
    });

    map.addLayer({
      id: "green-fmb-dots",
      type: "circle",
      source: "green-fmb-points",
      paint: {
        "circle-radius": ["match", ["get", "role"], "center", 6, 4.5],
        "circle-color": [
          "match",
          ["get", "role"],
          "center",
          "#ffd60a",
          "front",
          "#32d74b",
          "#ff6b6b",
        ],
        "circle-stroke-color": "#0b1116",
        "circle-stroke-width": 2,
      },
    });

    map.addLayer({
      id: "cart-to-green-line",
      type: "line",
      source: "cart-to-green",
      paint: {
        "line-color": "#38bdf8",
        "line-width": 2.8,
        "line-opacity": 0.9,
        "line-dasharray": [4, 2.5],
      },
    });

    map.addLayer({
      id: "measure-segment-cart",
      type: "line",
      source: "measure-lines",
      filter: ["==", ["get", "leg"], "to-pin"],
      paint: { "line-color": "#ffffff", "line-width": 3 },
    });
    map.addLayer({
      id: "measure-segment-green",
      type: "line",
      source: "measure-lines",
      filter: ["==", ["get", "leg"], "to-green"],
      paint: { "line-color": "#32d74b", "line-width": 3, "line-dasharray": [3, 2] },
    });

    map.addLayer({
      id: "cart-accuracy-halo",
      type: "circle",
      source: "cart-position",
      paint: {
        "circle-radius": 20,
        "circle-color": "rgba(56, 189, 248, 0.24)",
        "circle-stroke-color": "rgba(56, 189, 248, 0.72)",
        "circle-stroke-width": 2,
      },
    });
    map.addLayer({
      id: "cart-dot",
      type: "circle",
      source: "cart-position",
      paint: {
        "circle-radius": 7.5,
        "circle-color": "#38bdf8",
        "circle-stroke-color": "#ffffff",
        "circle-stroke-width": 2.5,
      },
    });

    if (activeCourse) renderCourseOverlays();
    if (latestFix) updateCartMarker(latestFix);
    if (latestPlay) renderActiveHoleOverlays(latestPlay);
    updateCartToGreenLine();
  });

  map.on("dragstart", () => {
    if (followCart) {
      followCart = false;
      btnFollow.classList.remove("active");
    }
  });

  map.on("click", async (e) => {
    const clicked: LatLon = { lat: e.lngLat.lat, lon: e.lngLat.lng };

    // Priority 1: Pin Override Editor
    if (editMode && activeCourse && latestPlay) {
      const physHole = latestPlay.physicalHole || latestPlay.holeNumber;
      await savePinOverride(activeCourse.id, physHole, editTarget, clicked);
      return;
    }

    // Priority 2: Simulated Cart Teleport
    if (isSimMode && simMoveEnabled) {
      try {
        await fetch("/api/v1/dev/sim-fix", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(clicked),
        });
      } catch (err) {
        console.error("sim-fix request failed", err);
      }
      return;
    }

    // Default: Tap-to-measure layup pin
    measurePin = clicked;
    btnClearPin.classList.remove("hidden");
    renderMeasureOverlay();
  });
}

function switchTileSource(src: TileSourceInfo) {
  activeTileSource = src;
  try {
    window.localStorage.setItem(TILE_SOURCE_STORAGE_KEY, src.name);
  } catch {
    // Ignore storage errors in private contexts.
  }

  if (map && mapLoaded) {
    if (map.getLayer("satellite-layer")) {
      map.removeLayer("satellite-layer");
    }
    if (map.getSource("satellite")) {
      map.removeSource("satellite");
    }
    map.addSource("satellite", {
      type: "raster",
      tiles: [`/api/v1/tiles/${src.name}/{z}/{x}/{y}`],
      tileSize: 256,
      minzoom: src.minZoom,
      maxzoom: src.maxZoom,
      attribution: src.attribution,
    });
    // Insert below the lowest vector overlay layer so course overlays remain on top.
    map.addLayer(
      {
        id: "satellite-layer",
        type: "raster",
        source: "satellite",
      },
      "hazards-bunker-fill"
    );
  }

  renderTileSourcePills();
  renderBadges(isSimMode ? "sim" : "gpsd", isOffline);
}

function setEditMode(enabled: boolean) {
  editMode = enabled && Boolean(activeCourse && latestPlay);
  editBarEl.classList.toggle("hidden", !editMode);
  mapContainer.classList.toggle("edit-crosshair", editMode);
  if (editMode) {
    // Pause SIM MOVE so taps edit pins instead of moving the cart.
    if (simMoveEnabled) {
      simMoveEnabled = false;
      btnSimMove.classList.remove("sim-active");
      simHintEl.classList.add("hidden");
      mapContainer.classList.remove("sim-crosshair");
    }
    updateEditBarTitle();
  }
}

function updateEditBarTitle() {
  const holeNum = latestPlay?.holeNumber ?? 0;
  const targetName = editTarget === "green" ? "GREEN CENTER" : "TEE BOX";
  editBarTitleEl.textContent = `HOLE ${holeNum} · Tap map to move ${targetName}`;
  btnEditGreen.classList.toggle("active", editTarget === "green");
  btnEditTee.classList.toggle("active", editTarget === "tee");
}

async function savePinOverride(
  courseId: string,
  holeNumber: number,
  target: "green" | "tee",
  pt: LatLon
) {
  const payload =
    target === "green"
      ? { holeNumber, greenCenter: pt }
      : { holeNumber, tee: pt };

  try {
    const resp = await fetch(`/api/v1/courses/${encodeURIComponent(courseId)}/overrides`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    if (!resp.ok) {
      console.error("savePinOverride failed", resp.status);
      return;
    }
    activeCourse = (await resp.json()) as Course;
    renderedHoleKey = null;
    if (latestPlay) {
      renderActiveHoleOverlays(latestPlay);
    }
  } catch (err) {
    console.error("savePinOverride error", err);
  }
}

async function resetActiveHoleOverride() {
  if (!activeCourse || !latestPlay) return;
  const physHole = latestPlay.physicalHole || latestPlay.holeNumber;
  try {
    const resp = await fetch(
      `/api/v1/courses/${encodeURIComponent(activeCourse.id)}/overrides/${physHole}`,
      { method: "DELETE" }
    );
    if (!resp.ok) return;
    activeCourse = (await resp.json()) as Course;
    renderedHoleKey = null;
    renderActiveHoleOverlays(latestPlay);
  } catch (err) {
    console.error("resetActiveHoleOverride error", err);
  }
}

function getActiveHole(): Hole | null {
  if (!activeCourse || !latestPlay) return null;
  const physNum = latestPlay.physicalHole || latestPlay.holeNumber;
  return activeCourse.holes.find((h) => h.number === physNum) ?? null;
}

function activeHolePinKey(): string | null {
  if (!latestPlay) return null;
  const physNum = latestPlay.physicalHole || latestPlay.holeNumber;
  return `${latestPlay.courseId}:${physNum}`;
}

function getCustomPin(): LatLon | null {
  const key = activeHolePinKey();
  return key ? customPins.get(key) ?? null : null;
}

function syncClearButton() {
  const active = measurePin != null || getCustomPin() != null;
  btnClearPin.classList.toggle("hidden", !active);
}

/**
 * Returns live GPS coordinates when locked, or falls back to the active hole's tee box
 * so yardages remain useful when GPS hasn't locked or drops out on the course.
 */
function getEffectiveOrigin(): LatLon | null {
  if (hasGPSFix()) {
    return { lat: latestFix!.lat, lon: latestFix!.lon };
  }
  return getActiveHole()?.tee ?? null;
}

/**
 * Returns Cart (or Tee fallback when NO FIX) -> Green F/M/B yardage, honoring any dragged custom pin.
 */
function getCartGreenYardage(): GreenYardage | null {
  if (!latestPlay) return null;
  const customPin = getCustomPin();
  if (customPin) {
    const origin = getEffectiveOrigin();
    if (origin) {
      const hole = getActiveHole();
      return computeGreenYardage(origin, customPin, hole?.green.polygon);
    }
  }
  return latestPlay.yardage;
}

/**
 * Returns the Front/Mid/Back yardage to render on the green dots & badges:
 * when a tap-to-measure approach pin is placed, computes F/M/B dynamically
 * from the aim point along the approach angle to the active pin; otherwise uses live cart (or tee fallback) -> green.
 */
function getMapGreenYardage(): GreenYardage | null {
  if (!latestPlay) return null;
  const hole = getActiveHole();
  const pinTarget = getCustomPin() ?? hole?.green.center ?? latestPlay.yardage.centerPoint;
  if (measurePin) {
    return computeGreenYardage(measurePin, pinTarget, hole?.green.polygon);
  }
  return getCartGreenYardage();
}

function hasGPSFix(): boolean {
  return latestFix != null && latestFix.fixMode >= 2;
}

function updateHudYardages(yardage: GreenYardage) {
  yardMidTagEl.textContent = getCustomPin() ? "PIN" : "MID";
  noGpsHintEl.classList.toggle("hidden", hasGPSFix());

  yardCenterEl.textContent = String(yardage.centerYards);
  if (yardage.hasFrontBack) {
    rowBackEl.classList.remove("hidden");
    rowFrontEl.classList.remove("hidden");
    yardBackEl.textContent = String(yardage.backYards ?? "--");
    yardFrontEl.textContent = String(yardage.frontYards ?? "--");
  } else {
    rowBackEl.classList.add("hidden");
    rowFrontEl.classList.add("hidden");
  }
}

function ensurePinMarker(pos: LatLon) {
  if (pinMarker) {
    pinMarker.setLngLat([pos.lon, pos.lat]);
    return;
  }

  const handleEl = document.createElement("div");
  handleEl.className = "pin-handle";
  handleEl.title = "Drag to set today's pin position";
  const dotEl = document.createElement("div");
  dotEl.className = "pin-handle-dot";
  handleEl.appendChild(dotEl);

  handleEl.addEventListener("click", (ev) => ev.stopPropagation());

  pinMarker = new maplibregl.Marker({
    element: handleEl,
    anchor: "center",
    draggable: true,
  })
    .setLngLat([pos.lon, pos.lat])
    .addTo(map);

  const onPinMove = () => {
    if (!pinMarker) return;
    const key = activeHolePinKey();
    if (!key) return;
    const ll = pinMarker.getLngLat();
    customPins.set(key, { lat: ll.lat, lon: ll.lng });
    syncClearButton();

    const cartYds = getCartGreenYardage();
    if (cartYds) updateHudYardages(cartYds);

    if (measurePin) {
      renderMeasureOverlay(true, true);
    } else {
      updateGreenFMBOverlay(getMapGreenYardage(), true);
      updateCartToGreenLine();
    }
  };

  pinMarker.on("dragstart", () => handleEl.classList.add("dragging"));
  pinMarker.on("drag", onPinMove);
  pinMarker.on("dragend", () => {
    handleEl.classList.remove("dragging");
    onPinMove();
  });
}

function updateGreenFMBOverlay(yardage: GreenYardage | null, fromPinDrag = false) {
  if (!mapLoaded) return;
  const fmbSrc = map.getSource("green-fmb-points") as maplibregl.GeoJSONSource | undefined;
  if (!fmbSrc) return;

  if (!yardage) {
    fmbSrc.setData(emptyFC());
    pinMarker?.remove();
    pinMarker = null;
    clearFMBLabels();
    return;
  }

  if (!fromPinDrag) {
    ensurePinMarker(yardage.centerPoint);
  }

  // Front & Back dots stay in WebGL; yellow pin dot is rendered by the draggable pinMarker.
  const fmbFeatures: GeoJSON.Feature[] = [];
  if (yardage.hasFrontBack && yardage.frontPoint && yardage.backPoint) {
    fmbFeatures.push(
      {
        type: "Feature",
        geometry: {
          type: "Point",
          coordinates: [yardage.frontPoint.lon, yardage.frontPoint.lat],
        },
        properties: { role: "front" },
      },
      {
        type: "Feature",
        geometry: {
          type: "Point",
          coordinates: [yardage.backPoint.lon, yardage.backPoint.lat],
        },
        properties: { role: "back" },
      }
    );
  }
  fmbSrc.setData({ type: "FeatureCollection", features: fmbFeatures });
  renderFMBLabels(yardage);
}

function renderCourseOverlays() {
  if (!mapLoaded) return;
  const hazardsSrc = map.getSource("course-hazards") as maplibregl.GeoJSONSource | undefined;
  const teesSrc = map.getSource("course-tees") as maplibregl.GeoJSONSource | undefined;

  if (hazardsSrc) {
    if (!activeCourse || !activeCourse.hazards?.length) {
      hazardsSrc.setData(emptyFC());
    } else {
      const features: GeoJSON.Feature[] = [];
      for (const hz of activeCourse.hazards) {
        if (!hz.polygon || hz.polygon.length < 3) continue;
        const ring = hz.polygon.map((p) => [p.lon, p.lat]);
        ring.push([hz.polygon[0].lon, hz.polygon[0].lat]);
        features.push({
          type: "Feature",
          geometry: { type: "Polygon", coordinates: [ring] },
          properties: { kind: hz.kind },
        });
      }
      hazardsSrc.setData({ type: "FeatureCollection", features });
    }
  }

  if (teesSrc) {
    if (!activeCourse || !activeCourse.teeBoxes?.length) {
      teesSrc.setData(emptyFC());
    } else {
      const features: GeoJSON.Feature[] = [];
      for (const tb of activeCourse.teeBoxes) {
        if (!tb.polygon || tb.polygon.length < 3) continue;
        const ring = tb.polygon.map((p) => [p.lon, p.lat]);
        ring.push([tb.polygon[0].lon, tb.polygon[0].lat]);
        features.push({
          type: "Feature",
          geometry: { type: "Polygon", coordinates: [ring] },
          properties: {},
        });
      }
      teesSrc.setData({ type: "FeatureCollection", features });
    }
  }
}

function clearArcLabels() {
  for (const m of arcLabelMarkers) m.remove();
  arcLabelMarkers = [];
}

function clearFMBLabels() {
  for (const m of fmbLabelMarkers) m.remove();
  fmbLabelMarkers = [];
  lastFmbLabelKey = "";
}

function renderFMBLabels(y: GreenYardage, force = false) {
  if (!mapLoaded) return;
  const fmbKey = [
    y.centerYards,
    y.frontYards ?? "",
    y.backYards ?? "",
    y.hasFrontBack ? "1" : "0",
    y.centerPoint.lat.toFixed(6),
    y.centerPoint.lon.toFixed(6),
    y.frontPoint ? `${y.frontPoint.lat.toFixed(6)},${y.frontPoint.lon.toFixed(6)}` : "",
    y.backPoint ? `${y.backPoint.lat.toFixed(6)},${y.backPoint.lon.toFixed(6)}` : "",
    Math.round(map.getZoom() * 4),
    Math.round(map.getBearing() / 5),
  ].join("|");
  if (!force && fmbKey === lastFmbLabelKey) return;

  clearFMBLabels();
  lastFmbLabelKey = fmbKey;

  const makeBadge = (text: string, role: "front" | "center" | "back") => {
    const el = document.createElement("div");
    el.className = `map-yard-badge fmb-label fmb-${role}`;
    el.textContent = text;
    return el;
  };

  if (!y.hasFrontBack || !y.frontPoint || !y.backPoint) {
    fmbLabelMarkers.push(
      new maplibregl.Marker({
        element: makeBadge(String(y.centerYards), "center"),
        anchor: "left",
        offset: [10, 0],
      })
        .setLngLat([y.centerPoint.lon, y.centerPoint.lat])
        .addTo(map)
    );
    return;
  }

  // Project front & back dots to screen space so labels stagger cleanly without overlapping
  // regardless of map zoom or hole orientation (tee-to-green vertical vs east-west horizontal).
  const fPx = map.project([y.frontPoint.lon, y.frontPoint.lat]);
  const bPx = map.project([y.backPoint.lon, y.backPoint.lat]);
  const dx = bPx.x - fPx.x;
  const dy = bPx.y - fPx.y;
  const vertical = Math.abs(dy) >= Math.abs(dx);

  if (vertical) {
    // Center badge on RIGHT; Front & Back badges on LEFT with gentle vertical separation if dots are close.
    const yGap = Math.abs(dy);
    const nudge = yGap < 22 ? Math.ceil((22 - yGap) / 2) : 0;
    const backSign = dy <= 0 ? -1 : 1; // back is usually above front (smaller screen Y)

    fmbLabelMarkers.push(
      new maplibregl.Marker({
        element: makeBadge(String(y.centerYards), "center"),
        anchor: "left",
        offset: [10, 0],
      })
        .setLngLat([y.centerPoint.lon, y.centerPoint.lat])
        .addTo(map),
      new maplibregl.Marker({
        element: makeBadge(String(y.frontYards ?? ""), "front"),
        anchor: "right",
        offset: [-10, -backSign * nudge],
      })
        .setLngLat([y.frontPoint.lon, y.frontPoint.lat])
        .addTo(map),
      new maplibregl.Marker({
        element: makeBadge(String(y.backYards ?? ""), "back"),
        anchor: "right",
        offset: [-10, backSign * nudge],
      })
        .setLngLat([y.backPoint.lon, y.backPoint.lat])
        .addTo(map)
    );
  } else {
    // Horizontal green orientation: Center badge BELOW; Front & Back ABOVE with gentle horizontal separation.
    const xGap = Math.abs(dx);
    const nudge = xGap < 38 ? Math.ceil((38 - xGap) / 2) : 0;
    const backSign = dx >= 0 ? 1 : -1;

    fmbLabelMarkers.push(
      new maplibregl.Marker({
        element: makeBadge(String(y.centerYards), "center"),
        anchor: "top",
        offset: [0, 10],
      })
        .setLngLat([y.centerPoint.lon, y.centerPoint.lat])
        .addTo(map),
      new maplibregl.Marker({
        element: makeBadge(String(y.frontYards ?? ""), "front"),
        anchor: "bottom",
        offset: [-backSign * nudge, -10],
      })
        .setLngLat([y.frontPoint.lon, y.frontPoint.lat])
        .addTo(map),
      new maplibregl.Marker({
        element: makeBadge(String(y.backYards ?? ""), "back"),
        anchor: "bottom",
        offset: [backSign * nudge, -10],
      })
        .setLngLat([y.backPoint.lon, y.backPoint.lat])
        .addTo(map)
    );
  }
}

function renderActiveHoleOverlays(play: PlayState | null) {
  if (!mapLoaded) return;
  const greenSrc = map.getSource("active-green") as maplibregl.GeoJSONSource | undefined;
  const teeSrc = map.getSource("hole-tee-point") as maplibregl.GeoJSONSource | undefined;
  const lineSrc = map.getSource("hole-centerline") as maplibregl.GeoJSONSource | undefined;
  const arcsSrc = map.getSource("hole-arcs") as maplibregl.GeoJSONSource | undefined;
  const fmbSrc = map.getSource("green-fmb-points") as maplibregl.GeoJSONSource | undefined;
  if (!greenSrc || !teeSrc || !lineSrc || !arcsSrc || !fmbSrc) return;

  if (!play) {
    greenSrc.setData(emptyFC());
    teeSrc.setData(emptyFC());
    lineSrc.setData(emptyFC());
    arcsSrc.setData(emptyFC());
    fmbSrc.setData(emptyFC());
    pinMarker?.remove();
    pinMarker = null;
    clearArcLabels();
    clearFMBLabels();
    renderedHoleKey = null;
    updateCartToGreenLine();
    return;
  }

  updateGreenFMBOverlay(getMapGreenYardage());
  updateCartToGreenLine();

  const hole = getActiveHole();
  if (!hole) return;

  // Include physical hole + tee/green coords in cache key so layout switches & overrides redraw immediately.
  const physNum = play.physicalHole || play.holeNumber;
  const key = `${play.courseId}:${play.layoutId ?? ""}:${physNum}:${hole.tee.lat.toFixed(6)},${hole.tee.lon.toFixed(6)}:${hole.green.center.lat.toFixed(6)},${hole.green.center.lon.toFixed(6)}`;
  if (renderedHoleKey === key) return;
  renderedHoleKey = key;

  teeSrc.setData({
    type: "FeatureCollection",
    features: [
      {
        type: "Feature",
        geometry: { type: "Point", coordinates: [hole.tee.lon, hole.tee.lat] },
        properties: {},
      },
    ],
  });

  if (hole.green.polygon && hole.green.polygon.length >= 3) {
    const ring = hole.green.polygon.map((p) => [p.lon, p.lat]);
    ring.push([hole.green.polygon[0].lon, hole.green.polygon[0].lat]);
    greenSrc.setData({
      type: "FeatureCollection",
      features: [
        {
          type: "Feature",
          geometry: { type: "Polygon", coordinates: [ring] },
          properties: {},
        },
      ],
    });
  } else {
    greenSrc.setData(emptyFC());
  }

  if (hole.centerline && hole.centerline.length >= 2) {
    lineSrc.setData({
      type: "FeatureCollection",
      features: [
        {
          type: "Feature",
          geometry: {
            type: "LineString",
            coordinates: hole.centerline.map((p) => [p.lon, p.lat]),
          },
          properties: {},
        },
      ],
    });
  } else {
    lineSrc.setData({
      type: "FeatureCollection",
      features: [
        {
          type: "Feature",
          geometry: {
            type: "LineString",
            coordinates: [
              [hole.tee.lon, hole.tee.lat],
              [hole.green.center.lon, hole.green.center.lat],
            ],
          },
          properties: {},
        },
      ],
    });
  }

  const holeLengthYds = distanceYards(hole.tee, hole.green.center);
  const greenToTeeBearing = bearingDeg(hole.green.center, hole.tee);
  const arcFeatures: GeoJSON.Feature[] = [];
  clearArcLabels();

  for (const yds of LAYUP_ARCS_YARDS) {
    if (yds >= holeLengthYds + 25) continue;
    arcFeatures.push({
      type: "Feature",
      geometry: {
        type: "LineString",
        coordinates: circleRing(hole.green.center, yds),
      },
      properties: { yards: yds },
    });

    const labelPt = destinationPoint(hole.green.center, greenToTeeBearing, yds * YARDS_TO_METERS);
    const el = document.createElement("div");
    el.className = "map-yard-badge arc-label";
    el.textContent = `${yds}`;
    arcLabelMarkers.push(
      new maplibregl.Marker({ element: el, anchor: "center" })
        .setLngLat([labelPt.lon, labelPt.lat])
        .addTo(map)
    );
  }
  arcsSrc.setData({ type: "FeatureCollection", features: arcFeatures });
}

function clearMeasureOverlay(resetCustomPin = false) {
  measurePin = null;
  if (resetCustomPin) {
    const key = activeHolePinKey();
    if (key) customPins.delete(key);
  }
  syncClearButton();
  layupCardEl.classList.add("hidden");
  aimMarker?.remove();
  aimMarker = null;
  toPinMarker?.remove();
  toPinMarker = null;
  toPinBadgeEl = null;
  toPinAnchor = null;
  if (mapLoaded) {
    const src = map.getSource("measure-lines") as maplibregl.GeoJSONSource | undefined;
    src?.setData(emptyFC());
    const cartYds = getCartGreenYardage();
    if (cartYds) updateHudYardages(cartYds);
    updateGreenFMBOverlay(getMapGreenYardage());
    updateCartToGreenLine();
  }
}

function ensureAimMarker(pos: LatLon) {
  if (aimMarker) {
    aimMarker.setLngLat([pos.lon, pos.lat]);
    return;
  }

  const handleEl = document.createElement("div");
  handleEl.className = "aim-handle";
  handleEl.title = "Drag to adjust aim point";
  const dotEl = document.createElement("div");
  dotEl.className = "aim-handle-dot";
  handleEl.appendChild(dotEl);

  handleEl.addEventListener("click", (ev) => ev.stopPropagation());

  aimMarker = new maplibregl.Marker({
    element: handleEl,
    anchor: "center",
    draggable: true,
  })
    .setLngLat([pos.lon, pos.lat])
    .addTo(map);

  aimMarker.on("dragstart", () => {
    handleEl.classList.add("dragging");
  });

  aimMarker.on("drag", () => {
    if (!aimMarker) return;
    const ll = aimMarker.getLngLat();
    measurePin = { lat: ll.lat, lon: ll.lng };
    renderMeasureOverlay(true);
  });

  aimMarker.on("dragend", () => {
    handleEl.classList.remove("dragging");
    if (!aimMarker) return;
    const ll = aimMarker.getLngLat();
    measurePin = { lat: ll.lat, lon: ll.lng };
    renderMeasureOverlay(true);
  });
}

function renderMeasureOverlay(fromAimDrag = false, fromPinDrag = false) {
  if (!mapLoaded || !measurePin) return;
  const src = map.getSource("measure-lines") as maplibregl.GeoJSONSource | undefined;
  if (!src) return;
  updateCartToGreenLine();

  if (!fromAimDrag) {
    ensureAimMarker(measurePin);
  }

  // Use live GPS position when locked; otherwise fall back to the active hole's tee box.
  const origin = getEffectiveOrigin();

  const features: GeoJSON.Feature[] = [];
  const approachYardage = getMapGreenYardage();

  if (origin) {
    const toPinYds = Math.round(distanceYards(origin, measurePin));
    features.push({
      type: "Feature",
      geometry: {
        type: "LineString",
        coordinates: [
          [origin.lon, origin.lat],
          [measurePin.lon, measurePin.lat],
        ],
      },
      properties: { leg: "to-pin" },
    });

    // Place the aim-point yardage cleanly to the left or right of the dot,
    // avoiding the right edge and the aim->green line.
    const pinPx = map.project([measurePin.lon, measurePin.lat]);
    const nearRightEdge = pinPx.x > map.getContainer().clientWidth - 140;
    const greenOnRight =
      approachYardage != null &&
      map.project([approachYardage.centerPoint.lon, approachYardage.centerPoint.lat]).x > pinPx.x + 12;
    const placeLeft = nearRightEdge || greenOnRight;
    const desiredAnchor: "left" | "right" = placeLeft ? "right" : "left";

    if (!toPinMarker || !toPinBadgeEl || toPinAnchor !== desiredAnchor) {
      toPinMarker?.remove();
      toPinBadgeEl = document.createElement("div");
      toPinBadgeEl.className = "map-yard-badge to-pin";
      toPinAnchor = desiredAnchor;
      toPinMarker = new maplibregl.Marker({
        element: toPinBadgeEl,
        anchor: desiredAnchor,
        offset: placeLeft ? [-18, 0] : [18, 0],
      })
        .setLngLat([measurePin.lon, measurePin.lat])
        .addTo(map);
    } else {
      toPinMarker.setLngLat([measurePin.lon, measurePin.lat]);
    }
    toPinBadgeEl.textContent = `${toPinYds} yd`;
    layupToPinEl.textContent = `${toPinYds} yd`;
  } else {
    toPinMarker?.remove();
    toPinMarker = null;
    toPinBadgeEl = null;
    toPinAnchor = null;
    layupToPinEl.textContent = "--";
  }

  if (approachYardage) {
    const greenPt = approachYardage.centerPoint;
    features.push({
      type: "Feature",
      geometry: {
        type: "LineString",
        coordinates: [
          [measurePin.lon, measurePin.lat],
          [greenPt.lon, greenPt.lat],
        ],
      },
      properties: { leg: "to-green" },
    });

    // Re-orient and update all 3 green F/M/B dots & labels from the aim point!
    updateGreenFMBOverlay(approachYardage, fromPinDrag);

    layupToGreenEl.textContent = `${approachYardage.centerYards} yd`;
    layupCardEl.classList.remove("hidden");
  } else {
    layupToGreenEl.textContent = "--";
  }

  src.setData({ type: "FeatureCollection", features });
}

function frameActiveHole(rotateTeeToGreen = true) {
  const hole = getActiveHole();
  if (!hole || !map) return;

  const anchorA = hole.tee;
  const anchorB = hole.green.center;
  const bounds = new maplibregl.LngLatBounds();
  bounds.extend([anchorA.lon, anchorA.lat]);
  bounds.extend([anchorB.lon, anchorB.lat]);
  if (hasGPSFix() && distanceYards(latestFix!, anchorB) < 700) {
    bounds.extend([latestFix!.lon, latestFix!.lat]);
  }
  if (hole.green.polygon) {
    for (const p of hole.green.polygon) bounds.extend([p.lon, p.lat]);
  }

  const bearing = rotateTeeToGreen ? bearingDeg(anchorA, anchorB) : 0;
  followCart = false;
  btnFollow.classList.remove("active");

  map.fitBounds(bounds, {
    bearing,
    padding: { top: 80, bottom: 130, left: 110, right: 100 },
    maxZoom: 18.2,
    duration: 500,
  });
}

function updateCartToGreenLine() {
  if (!mapLoaded) return;
  const src = map.getSource("cart-to-green") as maplibregl.GeoJSONSource | undefined;
  if (!src) return;

  // Hide the direct sightline while a 2-leg tap-to-measure layup pin is active or without GPS/course.
  if (measurePin || !hasGPSFix() || !latestPlay) {
    src.setData(emptyFC());
    return;
  }

  const hole = getActiveHole();
  const target = getCustomPin() ?? hole?.green.center ?? latestPlay.yardage.centerPoint;
  const cartPos: LatLon = { lat: latestFix!.lat, lon: latestFix!.lon };
  const distYds = distanceYards(cartPos, target);
  if (!Number.isFinite(distYds) || distYds > 750 || distYds < 3) {
    src.setData(emptyFC());
    return;
  }

  src.setData({
    type: "FeatureCollection",
    features: [
      {
        type: "Feature",
        geometry: {
          type: "LineString",
          coordinates: [
            [cartPos.lon, cartPos.lat],
            [target.lon, target.lat],
          ],
        },
        properties: {},
      },
    ],
  });
}

function updateCartMarker(fix: GPSFix) {
  if (!mapLoaded) return;
  const src = map.getSource("cart-position") as maplibregl.GeoJSONSource | undefined;
  if (!src) return;
  if (fix.fixMode < 2) {
    src.setData(emptyFC());
    return;
  }
  src.setData({
    type: "FeatureCollection",
    features: [
      {
        type: "Feature",
        geometry: {
          type: "Point",
          coordinates: [fix.lon, fix.lat],
        },
        properties: { heading: fix.headingDeg },
      },
    ],
  });
}

function renderBadges(mode: string, offline: boolean) {
  const thermalKey =
    latestThermal?.available && latestThermal.tempC !== undefined
      ? `${Math.round(latestThermal.tempC)}:${latestThermal.level ?? ""}`
      : "";
  const badgeKey = `${activeTileSource.localOnly ? "1" : "0"}|${mode}|${offline ? "1" : "0"}|${thermalKey}`;
  if (badgeKey === lastBadgeKey) return;
  lastBadgeKey = badgeKey;

  badgesEl.innerHTML = "";
  if (activeTileSource.localOnly) {
    const b = document.createElement("span");
    b.className = "badge sim";
    b.textContent = "MBTILES";
    badgesEl.appendChild(b);
  }
  if (mode === "sim") {
    const b = document.createElement("span");
    b.className = "badge sim";
    b.textContent = "SIM";
    badgesEl.appendChild(b);
  }
  if (offline) {
    const b = document.createElement("span");
    b.className = "badge offline";
    b.textContent = "OFFLINE";
    badgesEl.appendChild(b);
  }
  if (latestThermal?.available && latestThermal.tempC !== undefined) {
    const b = document.createElement("span");
    const lvl = latestThermal.level === "critical" ? "offline" : latestThermal.level === "warn" ? "sim" : "";
    b.className = lvl ? `badge ${lvl}` : "badge";
    const tempF = Math.round((latestThermal.tempC * 9) / 5 + 32);
    b.textContent = `${Math.round(latestThermal.tempC)}°C / ${tempF}°F`;
    badgesEl.appendChild(b);
  }
}

async function handleTelemetry(msg: StreamMessage) {
  // Automatically reload the kiosk page when an OTA update swaps in a new server build.
  if (msg.version) {
    if (loadedVersion === null) {
      loadedVersion = msg.version;
    } else if (loadedVersion !== msg.version) {
      window.location.reload();
      return;
    }
  }

  const prevFix = latestFix;
  const prevCourseId = latestPlay?.courseId ?? null;
  const prevLayoutId = latestPlay?.layoutId ?? null;
  const prevHoleNum = latestPlay?.holeNumber ?? null;
  const prevPhysHole = latestPlay?.physicalHole ?? null;

  latestFix = msg.fix;
  latestPlay = msg.play ?? null;
  if (msg.cart) {
    latestCart = msg.cart;
    if (cartUI?.isOpen()) {
      cartUI.render(latestCart);
    }
  }
  isSimMode = msg.mode === "sim";
  isOffline = msg.offline;

  btnSimMove.classList.toggle("hidden", !isSimMode);
  btnJumpTee.classList.toggle("hidden", !(isSimMode && latestPlay));
  btnOpenPinEditor.classList.toggle("hidden", !latestPlay);
  renderBadges(msg.mode, msg.offline);

  const hasFix = msg.fix.fixMode >= 2;
  const accYds = (msg.fix.accuracyM * METERS_TO_YARDS).toFixed(1);
  const fixLabel = msg.fix.fixMode >= 3 ? "3D" : msg.fix.fixMode === 2 ? "2D" : "NO FIX";
  gpsStatusEl.textContent = hasFix ? `${fixLabel} · ±${accYds} yd` : "NO FIX · Searching…";
  accReadoutEl.textContent = hasFix ? `±${accYds} yd` : "-- yd";
  coordsReadoutEl.textContent = hasFix
    ? `${msg.fix.lat.toFixed(5)}, ${msg.fix.lon.toFixed(5)}`
    : "Waiting for GPS lock…";
  if (hasFix) {
    const speedMps = Number.isFinite(msg.fix.speedMps) ? Math.max(0, msg.fix.speedMps) : 0;
    const mph = speedMps < SPEED_DEADBAND_MPS ? 0 : Math.round(speedMps * MPS_TO_MPH);
    speedMphEl.textContent = String(mph);
  } else {
    speedMphEl.textContent = "--";
  }

  if (latestPlay && latestPlay.courseId !== activeCourse?.id) {
    activeCourse = await fetchActiveCourse();
    renderedHoleKey = null;
    renderCourseOverlays();
  } else if (!latestPlay && activeCourse) {
    activeCourse = null;
    setEditMode(false);
    renderCourseOverlays();
  }

  if (latestPlay) {
    holeBarEl.classList.remove("hidden");
    btnFrameHole.classList.remove("hidden");
    yardageViewEl.classList.remove("hidden");
    noCourseViewEl.classList.add("hidden");

    courseNameLabel.textContent = latestPlay.layoutName
      ? `${latestPlay.courseName} · ${latestPlay.layoutName}`
      : latestPlay.courseName;
    holeNumLabel.textContent = `HOLE ${latestPlay.holeNumber}`;
    holeParLabel.textContent = latestPlay.par ? `PAR ${latestPlay.par}` : "";

    const cartYds = getCartGreenYardage();
    if (cartYds) updateHudYardages(cartYds);
    syncClearButton();

    if (editMode) updateEditBarTitle();
    renderActiveHoleOverlays(latestPlay);

    if (
      prevCourseId !== latestPlay.courseId ||
      prevLayoutId !== (latestPlay.layoutId ?? null) ||
      prevHoleNum !== latestPlay.holeNumber ||
      prevPhysHole !== latestPlay.physicalHole
    ) {
      clearMeasureOverlay();
      if (activeCourse) frameActiveHole(true);
    }
  } else {
    holeBarEl.classList.add("hidden");
    btnFrameHole.classList.add("hidden");
    yardageViewEl.classList.add("hidden");
    noGpsHintEl.classList.add("hidden");
    noCourseViewEl.classList.remove("hidden");
    renderActiveHoleOverlays(null);
  }

  updateCartMarker(msg.fix);
  updateCartToGreenLine();
  if (measurePin) renderMeasureOverlay();

  const moved = !prevFix || prevFix.lat !== msg.fix.lat || prevFix.lon !== msg.fix.lon;
  if (!hasCenteredOnce) {
    hasCenteredOnce = true;
    if (latestPlay && activeCourse) {
      frameActiveHole(true);
    } else if (hasFix) {
      map.jumpTo({ center: [msg.fix.lon, msg.fix.lat], zoom: 16.5 });
    }
  } else if (followCart && hasFix && moved) {
    map.easeTo({ center: [msg.fix.lon, msg.fix.lat], duration: 300 });
  }
}

async function selectHole(holeNum: number, jumpToTee = false) {
  try {
    await fetch("/api/v1/session/hole", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ hole: holeNum, jumpToTee }),
    });
  } catch (err) {
    console.error("selectHole failed", err);
  }
}

async function selectLayout(layoutId: string, jumpToTee = false) {
  try {
    const resp = await fetch("/api/v1/session/layout", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ layoutId, jumpToTee }),
    });
    if (resp.ok) {
      latestPlay = (await resp.json()) as PlayState;
      if (!holeModal.classList.contains("hidden")) {
        renderHolePickerContents();
      }
    }
  } catch (err) {
    console.error("selectLayout failed", err);
  }
}

function stepHole(delta: number) {
  if (!latestPlay || latestPlay.holeCount <= 0) return;
  const count = latestPlay.holeCount;
  const nextNum = ((latestPlay.holeNumber - 1 + delta + count) % count) + 1;
  void selectHole(nextNum, isSimMode);
}

function renderHolePickerContents() {
  if (!activeCourse || !latestPlay) return;

  const layouts = activeCourse.layouts ?? [];
  if (layouts.length > 0) {
    holeLayoutSection.classList.remove("hidden");
    holeLayoutPills.innerHTML = "";
    for (const l of layouts) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "source-pill" + (l.id === latestPlay.layoutId ? " active" : "");
      btn.textContent = l.name;
      btn.addEventListener("click", () => void selectLayout(l.id, isSimMode));
      holeLayoutPills.appendChild(btn);
    }
  } else {
    holeLayoutSection.classList.add("hidden");
  }

  holeGrid.innerHTML = "";
  const activeLayout = layouts.find((l) => l.id === latestPlay!.layoutId);
  const holesByNum = new Map<number, Hole>();
  for (const h of activeCourse.holes) holesByNum.set(h.number, h);

  if (activeLayout) {
    activeLayout.holes.forEach((physNum, idx) => {
      const playNum = idx + 1;
      const hole = holesByNum.get(physNum);
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "hole-grid-btn" + (playNum === latestPlay!.holeNumber ? " active" : "");
      btn.innerHTML = `${playNum}<span>${hole?.par ? `PAR ${hole.par}` : "HOLE"}</span>`;
      btn.addEventListener("click", () => {
        holeModal.classList.add("hidden");
        void selectHole(playNum, isSimMode);
      });
      holeGrid.appendChild(btn);
    });
  } else {
    for (const h of activeCourse.holes) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "hole-grid-btn" + (h.number === latestPlay.holeNumber ? " active" : "");
      btn.innerHTML = `${h.number}<span>${h.par ? `PAR ${h.par}` : "HOLE"}</span>`;
      btn.addEventListener("click", () => {
        holeModal.classList.add("hidden");
        void selectHole(h.number, isSimMode);
      });
      holeGrid.appendChild(btn);
    }
  }
}

function openHolePicker() {
  if (!activeCourse || !latestPlay) return;
  renderHolePickerContents();
  holeModal.classList.remove("hidden");
}

function renderTileSourcePills() {
  tileSourcesListEl.innerHTML = "";
  for (const src of availableTileSources) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "source-pill" + (src.name === activeTileSource.name ? " active" : "");
    btn.innerHTML = `${escapeHtml(src.label)}${src.localOnly ? `<span class="source-tag">LOCAL</span>` : ""}`;
    btn.addEventListener("click", () => switchTileSource(src));
    tileSourcesListEl.appendChild(btn);
  }
}

function stopPrefetchPoll(courseId: string) {
  const timer = prefetchTimers.get(courseId);
  if (timer !== undefined) {
    window.clearInterval(timer);
    prefetchTimers.delete(courseId);
  }
}

function updatePrefetchUI(
  courseId: string,
  st: PrefetchStatus,
  progEl: HTMLElement,
  textEl: HTMLElement,
  fillEl: HTMLElement,
  btnEl: HTMLButtonElement
) {
  if (st.state === "idle") {
    progEl.classList.add("hidden");
    btnEl.textContent = "CACHE";
    btnEl.disabled = isOffline || activeTileSource.localOnly;
    return;
  }

  progEl.classList.remove("hidden");
  const pct = st.total > 0 ? Math.min(100, Math.round((st.completed / st.total) * 100)) : 0;
  fillEl.style.width = `${pct}%`;

  if (st.state === "running") {
    textEl.textContent = `Caching ${st.source} (z${st.minZoom}–${st.maxZoom}): ${st.completed} / ${st.total} (${pct}%)`;
    btnEl.textContent = "CANCEL";
    btnEl.disabled = false;
  } else if (st.state === "done") {
    stopPrefetchPoll(courseId);
    const failedNote = st.failed > 0 ? ` · ${st.failed} failed` : "";
    textEl.textContent = `Offline ready (${st.source} z${st.minZoom}–${st.maxZoom}): ${st.completed} tiles (${st.skipped} cached${failedNote})`;
    btnEl.textContent = "CACHED";
    btnEl.disabled = isOffline || activeTileSource.localOnly;
    void pollHealth();
  } else if (st.state === "canceled") {
    stopPrefetchPoll(courseId);
    textEl.textContent = `Canceled at ${st.completed} / ${st.total} tiles`;
    btnEl.textContent = "CACHE";
    btnEl.disabled = isOffline || activeTileSource.localOnly;
  } else {
    stopPrefetchPoll(courseId);
    textEl.textContent = `Sync error: ${st.error ?? "unknown"}`;
    btnEl.textContent = "RETRY";
    btnEl.disabled = isOffline || activeTileSource.localOnly;
  }
}

async function refreshSavedCourses() {
  savedCoursesList.innerHTML = `<div class="empty-note">Loading…</div>`;
  for (const id of Array.from(prefetchTimers.keys())) {
    stopPrefetchPoll(id);
  }

  try {
    const resp = await fetch("/api/v1/courses");
    if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
    const list = (await resp.json()) as CourseSummary[];
    if (list.length === 0) {
      savedCoursesList.innerHTML = `<div class="empty-note">No courses saved yet. Search OpenStreetMap below to import your home course.</div>`;
      return;
    }

    savedCoursesList.innerHTML = "";
    for (const c of list) {
      const row = document.createElement("div");
      row.className = "course-item";
      row.innerHTML = `
        <div class="course-item-row">
          <div class="course-item-info">
            <div class="course-item-name">${escapeHtml(c.name)}</div>
            <div class="course-item-meta">${c.holeCount} holes</div>
          </div>
          <div class="course-item-actions">
            <button class="item-btn" data-play type="button">${latestPlay?.courseId === c.id ? "ACTIVE" : "PLAY"}</button>
            <button class="item-btn secondary" data-cache type="button">CACHE</button>
            <button class="item-btn danger" data-del type="button">DEL</button>
          </div>
        </div>
        <div class="prefetch-progress hidden" data-prog>
          <div class="prefetch-progress-text" data-prog-text></div>
          <div class="prefetch-bar"><div class="prefetch-bar-fill" data-prog-fill style="width:0%"></div></div>
        </div>`;

      const cacheBtn = row.querySelector("[data-cache]") as HTMLButtonElement;
      const progEl = row.querySelector("[data-prog]") as HTMLElement;
      const progText = row.querySelector("[data-prog-text]") as HTMLElement;
      const progFill = row.querySelector("[data-prog-fill]") as HTMLElement;

      const pollPrefetch = async () => {
        try {
          const r = await fetch(`/api/v1/courses/${encodeURIComponent(c.id)}/prefetch`);
          if (!r.ok) return;
          const st = (await r.json()) as PrefetchStatus;
          updatePrefetchUI(c.id, st, progEl, progText, progFill, cacheBtn);
        } catch {
          // Ignore transient poll errors.
        }
      };

      const startPolling = () => {
        stopPrefetchPoll(c.id);
        prefetchTimers.set(c.id, window.setInterval(() => void pollPrefetch(), 500));
      };

      // Check existing job state when opening the modal.
      void pollPrefetch().then(() => {
        if (cacheBtn.textContent === "CANCEL") startPolling();
      });

      cacheBtn.addEventListener("click", async () => {
        if (cacheBtn.textContent === "CANCEL") {
          await fetch(`/api/v1/courses/${encodeURIComponent(c.id)}/prefetch`, { method: "DELETE" });
          await pollPrefetch();
          return;
        }
        if (activeTileSource.localOnly) {
          progEl.classList.remove("hidden");
          progText.textContent = "Local MBTiles archive is already 100% offline.";
          progFill.style.width = "100%";
          return;
        }
        const res = await fetch(`/api/v1/courses/${encodeURIComponent(c.id)}/prefetch`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            source: activeTileSource.name,
            minZoom: 14,
            maxZoom: activeTileSource.maxZoom,
          }),
        });
        if (!res.ok) {
          progEl.classList.remove("hidden");
          progText.textContent = `Cannot cache: ${await res.text()}`;
          return;
        }
        const st = (await res.json()) as PrefetchStatus;
        updatePrefetchUI(c.id, st, progEl, progText, progFill, cacheBtn);
        startPolling();
      });

      row.querySelector("[data-play]")!.addEventListener("click", async () => {
        const res = await fetch("/api/v1/session/course", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ courseId: c.id, jumpToTee: isSimMode }),
        });
        if (res.ok) {
          activeCourse = (await res.json()) as Course;
          renderedHoleKey = null;
          renderCourseOverlays();
          coursesModal.classList.add("hidden");
        }
      });

      row.querySelector("[data-del]")!.addEventListener("click", async () => {
        stopPrefetchPoll(c.id);
        await fetch(`/api/v1/courses/${encodeURIComponent(c.id)}`, { method: "DELETE" });
        await refreshSavedCourses();
      });

      savedCoursesList.appendChild(row);
    }
  } catch (err) {
    savedCoursesList.innerHTML = `<div class="empty-note">Failed to load saved courses: ${escapeHtml(String(err))}</div>`;
  }
}

function renderCandidateList(candidates: OSMCandidate[]) {
  nearbyCoursesList.innerHTML = "";
  for (const c of candidates.slice(0, 12)) {
    const miles = (c.distanceM / 1609.344).toFixed(1);
    const meta = c.location ? `${c.location} · ${miles} mi` : `${miles} mi from map center`;
    const row = document.createElement("div");
    row.className = "course-item";
    row.innerHTML = `
      <div class="course-item-row">
        <div class="course-item-info">
          <div class="course-item-name">${escapeHtml(c.name)}</div>
          <div class="course-item-meta">${escapeHtml(meta)}</div>
        </div>
        <div class="course-item-actions">
          <button class="item-btn" type="button">IMPORT</button>
        </div>
      </div>`;

    const btn = row.querySelector("button")!;
    btn.addEventListener("click", async () => {
      btn.disabled = true;
      btn.textContent = "IMPORTING…";
      osmStatusEl.textContent = `Importing ${c.name} from OpenStreetMap…`;
      try {
        const impResp = await fetch("/api/v1/courses/import", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            osmType: c.osmType,
            osmId: c.osmId,
            name: c.name,
            bbox: c.bbox,
            jumpToTee: isSimMode,
          }),
        });
        if (!impResp.ok) throw new Error(await impResp.text());
        activeCourse = (await impResp.json()) as Course;
        renderedHoleKey = null;
        renderCourseOverlays();
        closeCoursesModal();
      } catch (err) {
        btn.disabled = false;
        btn.textContent = "RETRY";
        osmStatusEl.textContent = `Import failed: ${String(err)}`;
      }
    });

    nearbyCoursesList.appendChild(row);
  }
}

async function searchNearbyOSM() {
  if (isOffline) {
    osmStatusEl.textContent = "Offline mode active — reconnect to search OpenStreetMap.";
    osmStatusEl.classList.remove("hidden");
    return;
  }

  searchAbortController?.abort();
  const controller = new AbortController();
  searchAbortController = controller;

  const center = map.getCenter();
  const q = inputCourseQuery.value.trim();
  osmStatusEl.textContent = q
    ? `Searching OpenStreetMap for "${q}"…`
    : "Searching OpenStreetMap near map center…";
  osmStatusEl.classList.remove("hidden");

  try {
    const params = new URLSearchParams({
      lat: center.lat.toFixed(5),
      lon: center.lng.toFixed(5),
      radius: "25000",
    });
    if (q) params.set("q", q);
    const resp = await fetch(`/api/v1/courses/nearby?${params.toString()}`, {
      signal: controller.signal,
    });
    if (!resp.ok) {
      const txt = await resp.text();
      throw new Error(txt || `HTTP ${resp.status}`);
    }
    const candidates = (await resp.json()) as OSMCandidate[];
    if (controller.signal.aborted) return;

    if (!q) {
      cachedNearbyCandidates = candidates;
    }

    if (candidates.length === 0) {
      nearbyCoursesList.innerHTML = "";
      osmStatusEl.textContent = q
        ? `No golf courses matching "${q}".`
        : "No golf courses found in map area. Type a course name or pan the map.";
      return;
    }

    osmStatusEl.textContent = `Found ${candidates.length} course${candidates.length === 1 ? "" : "s"}:`;
    renderCandidateList(candidates);
  } catch (err) {
    if (err instanceof DOMException && err.name === "AbortError") {
      return;
    }
    osmStatusEl.textContent = `Search failed: ${String(err)}`;
  }
}

function handleCourseQueryInput() {
  const q = inputCourseQuery.value.trim();

  // Instant client-side filter over any loaded nearby courses while remote search debounces.
  if (cachedNearbyCandidates.length > 0) {
    const lower = q.toLowerCase();
    const localMatches = lower
      ? cachedNearbyCandidates.filter(
          (c) =>
            c.name.toLowerCase().includes(lower) ||
            (c.location && c.location.toLowerCase().includes(lower))
        )
      : cachedNearbyCandidates;
    if (localMatches.length > 0) {
      renderCandidateList(localMatches);
    }
  }

  if (searchDebounceTimer !== null) {
    window.clearTimeout(searchDebounceTimer);
  }
  if (isOffline) return;

  // Avoid noisy 1-character remote searches; query immediately once cleared or >= 2 chars.
  if (q.length === 1) return;
  searchDebounceTimer = window.setTimeout(() => {
    searchDebounceTimer = null;
    void searchNearbyOSM();
  }, 250);
}

function escapeHtml(s: string): string {
  return s.replace(/[&<>"']/g, (ch) => {
    switch (ch) {
      case "&": return "&amp;";
      case "<": return "&lt;";
      case ">": return "&gt;";
      case '"': return "&quot;";
      default: return "&#39;";
    }
  });
}

// Wire controls
btnZoomIn.addEventListener("click", () => map?.zoomIn({ duration: 200 }));
btnZoomOut.addEventListener("click", () => map?.zoomOut({ duration: 200 }));
btnFrameHole.addEventListener("click", () => frameActiveHole(true));

btnFollow.addEventListener("click", () => {
  followCart = !followCart;
  btnFollow.classList.toggle("active", followCart);
  if (followCart && hasGPSFix() && map) {
    map.easeTo({ center: [latestFix!.lon, latestFix!.lat], duration: 350 });
  }
});

btnNorth.addEventListener("click", () => {
  map?.easeTo({ bearing: 0, pitch: 0, duration: 250 });
});

btnClearPin.addEventListener("click", () => clearMeasureOverlay(true));

btnJumpTee.addEventListener("click", () => {
  if (latestPlay) void selectHole(latestPlay.holeNumber, true);
});

btnSimMove.addEventListener("click", () => {
  if (editMode) setEditMode(false);
  simMoveEnabled = !simMoveEnabled;
  btnSimMove.classList.toggle("sim-active", simMoveEnabled);
  simHintEl.classList.toggle("hidden", !simMoveEnabled);
  mapContainer.classList.toggle("sim-crosshair", simMoveEnabled);
});

btnOpenPinEditor.addEventListener("click", () => {
  coursesModal.classList.add("hidden");
  editTarget = "green";
  setEditMode(true);
});

btnEditGreen.addEventListener("click", () => {
  editTarget = "green";
  updateEditBarTitle();
});
btnEditTee.addEventListener("click", () => {
  editTarget = "tee";
  updateEditBarTitle();
});
btnEditReset.addEventListener("click", () => void resetActiveHoleOverride());
btnEditDone.addEventListener("click", () => setEditMode(false));

btnHolePrev.addEventListener("click", () => stepHole(-1));
btnHoleNext.addEventListener("click", () => stepHole(1));
btnHolePicker.addEventListener("click", openHolePicker);
btnCloseHoleModal.addEventListener("click", () => holeModal.classList.add("hidden"));

function resetPowerOffButton() {
  powerOffArmed = false;
  if (powerOffArmTimer !== null) {
    window.clearTimeout(powerOffArmTimer);
    powerOffArmTimer = null;
  }
  btnPowerOff.disabled = false;
  btnPowerOff.classList.remove("confirming");
  btnPowerOff.textContent = "Shut Down Pi";
}

function resetHotspotUpdateButton() {
  hotspotUpdateArmed = false;
  if (hotspotUpdateArmTimer !== null) {
    window.clearTimeout(hotspotUpdateArmTimer);
    hotspotUpdateArmTimer = null;
  }
  btnHotspotUpdate.disabled = false;
  btnHotspotUpdate.classList.remove("confirming");
  btnHotspotUpdate.textContent = "Update via Hotspot";
}

function syncHotspotUpdateOverlay(st: HotspotUpdateStatus | null) {
  if (!st || !awaitingHotspotUpdate) return;
  const isNewer = Boolean(st.updatedAt && st.updatedAt !== hotspotUpdateStartAt);
  if (st.state === "running") {
    updateOverlayTitleEl.textContent = "Updating via Phone Hotspot…";
    if (st.message) updateOverlayMsgEl.textContent = st.message;
    return;
  }
  if (!isNewer) return;

  awaitingHotspotUpdate = false;
  if (st.state === "ok") {
    updateOverlayTitleEl.textContent = "Update Complete";
    updateOverlayMsgEl.textContent = st.message || "Knattleikr is up to date.";
    btnDismissUpdateOverlay.textContent = "Done";
  } else if (st.state === "error") {
    updateOverlayTitleEl.textContent = "Hotspot Update Failed";
    updateOverlayMsgEl.textContent = st.message || "Could not complete hotspot update.";
    btnDismissUpdateOverlay.textContent = "Close";
  }
}

const closeCoursesModal = () => {
  coursesModal.classList.add("hidden");
  resetPowerOffButton();
  resetHotspotUpdateButton();
  powerOffStatusEl.classList.add("hidden");
  searchAbortController?.abort();
  if (searchDebounceTimer !== null) {
    window.clearTimeout(searchDebounceTimer);
    searchDebounceTimer = null;
  }
  for (const id of Array.from(prefetchTimers.keys())) stopPrefetchPoll(id);
};

const openCoursesModal = () => {
  renderTileSourcePills();
  systemSectionEl.classList.toggle("hidden", !(canPowerOff || canHotspotUpdate));
  btnPowerOff.classList.toggle("hidden", !canPowerOff);
  btnHotspotUpdate.classList.toggle("hidden", !canHotspotUpdate);
  resetPowerOffButton();
  resetHotspotUpdateButton();
  if (latestHotspotStatus && latestHotspotStatus.state !== "idle" && latestHotspotStatus.message) {
    powerOffStatusEl.textContent = `Last update: ${latestHotspotStatus.message}`;
    powerOffStatusEl.classList.remove("hidden");
  } else {
    powerOffStatusEl.classList.add("hidden");
  }
  coursesModal.classList.remove("hidden");
  void refreshSavedCourses();
  if (!isOffline && cachedNearbyCandidates.length === 0 && inputCourseQuery.value.trim() === "") {
    void searchNearbyOSM();
  }
};

btnDismissUpdateOverlay.addEventListener("click", () => {
  awaitingHotspotUpdate = false;
  updateOverlayEl.classList.add("hidden");
});

btnHotspotUpdate.addEventListener("click", async () => {
  if (!canHotspotUpdate) return;
  if (!hotspotUpdateArmed) {
    hotspotUpdateArmed = true;
    btnHotspotUpdate.classList.add("confirming");
    btnHotspotUpdate.textContent = "Tap Again to Update";
    powerOffStatusEl.classList.add("hidden");
    hotspotUpdateArmTimer = window.setTimeout(resetHotspotUpdateButton, 5000);
    return;
  }

  if (hotspotUpdateArmTimer !== null) {
    window.clearTimeout(hotspotUpdateArmTimer);
    hotspotUpdateArmTimer = null;
  }
  btnHotspotUpdate.disabled = true;
  btnHotspotUpdate.textContent = "Starting Update…";
  try {
    const resp = await fetch("/api/v1/system/hotspot-update", { method: "POST" });
    if (!resp.ok) {
      const errText = (await resp.text()).trim() || `HTTP ${resp.status}`;
      resetHotspotUpdateButton();
      powerOffStatusEl.textContent = `Update failed: ${errText}`;
      powerOffStatusEl.classList.remove("hidden");
      return;
    }
    hotspotUpdateStartAt = latestHotspotStatus?.updatedAt ?? "";
    awaitingHotspotUpdate = true;
    closeCoursesModal();
    updateOverlayTitleEl.textContent = "Updating via Phone Hotspot…";
    updateOverlayMsgEl.textContent =
      "Knattleikr Wi-Fi will pause for ~20–30 seconds while your Pi checks GitHub for a new build. Keep your phone's Personal Hotspot open — this screen will reconnect automatically.";
    btnDismissUpdateOverlay.textContent = "Hide";
    updateOverlayEl.classList.remove("hidden");
  } catch (err) {
    resetHotspotUpdateButton();
    powerOffStatusEl.textContent = `Update failed: ${String(err)}`;
    powerOffStatusEl.classList.remove("hidden");
  }
});

btnPowerOff.addEventListener("click", async () => {
  if (!canPowerOff) return;
  if (!powerOffArmed) {
    powerOffArmed = true;
    btnPowerOff.classList.add("confirming");
    btnPowerOff.textContent = "Tap Again to Shut Down";
    powerOffStatusEl.classList.add("hidden");
    powerOffArmTimer = window.setTimeout(resetPowerOffButton, 5000);
    return;
  }

  if (powerOffArmTimer !== null) {
    window.clearTimeout(powerOffArmTimer);
    powerOffArmTimer = null;
  }
  btnPowerOff.disabled = true;
  btnPowerOff.textContent = "Shutting Down…";
  try {
    const resp = await fetch("/api/v1/system/poweroff", { method: "POST" });
    if (!resp.ok) {
      const errText = (await resp.text()).trim() || `HTTP ${resp.status}`;
      resetPowerOffButton();
      powerOffStatusEl.textContent = `Shutdown failed: ${errText}`;
      powerOffStatusEl.classList.remove("hidden");
      return;
    }
    closeCoursesModal();
    powerOffOverlayEl.classList.remove("hidden");
  } catch (err) {
    resetPowerOffButton();
    powerOffStatusEl.textContent = `Shutdown failed: ${String(err)}`;
    powerOffStatusEl.classList.remove("hidden");
  }
});
async function openCartMode() {
  cartUI.setOpen(true);
  if (latestCart) cartUI.render(latestCart);
  try {
    const resp = await fetch("/api/v1/cart/connect", { method: "POST" });
    const snap = (await resp.json()) as CartTelemetry;
    latestCart = snap;
    cartUI.render(snap);
  } catch (err) {
    console.error("cart connect failed", err);
  }
}

async function closeCartMode() {
  cartUI.setOpen(false);
  try {
    const resp = await fetch("/api/v1/cart/disconnect", { method: "POST" });
    if (resp.ok) {
      latestCart = (await resp.json()) as CartTelemetry;
    }
  } catch (err) {
    console.error("cart disconnect failed", err);
  }
}

cartUI = new CartDashboardUI(
  () => void closeCartMode(),
  async () => {
    try {
      await fetch("/api/v1/cart/disconnect", { method: "POST" });
    } catch {
      // Ignore disconnect errors before retrying.
    }
    await openCartMode();
  }
);
btnCartMode.addEventListener("click", () => void openCartMode());
window.addEventListener("beforeunload", () => {
  if (cartUI.isOpen()) {
    navigator.sendBeacon("/api/v1/cart/disconnect");
  }
});

btnCourses.addEventListener("click", openCoursesModal);
btnFindCourseCta.addEventListener("click", () => {
  openCoursesModal();
  if (cachedNearbyCandidates.length === 0) void searchNearbyOSM();
});
btnCloseCourses.addEventListener("click", closeCoursesModal);
btnSearchOsm.addEventListener("click", () => void searchNearbyOSM());
inputCourseQuery.addEventListener("input", handleCourseQueryInput);
inputCourseQuery.addEventListener("keydown", (e) => {
  if (e.key === "Enter") {
    e.preventDefault();
    if (searchDebounceTimer !== null) {
      window.clearTimeout(searchDebounceTimer);
      searchDebounceTimer = null;
    }
    void searchNearbyOSM();
  }
});

holeModal.addEventListener("click", (e) => {
  if (e.target === holeModal) holeModal.classList.add("hidden");
});
coursesModal.addEventListener("click", (e) => {
  if (e.target === coursesModal) closeCoursesModal();
});

function enqueueTelemetry(msg: StreamMessage) {
  lastTelemetryAt = Date.now();
  connDot.classList.add("online");
  if (telemetryBusy) {
    pendingTelemetry = msg;
    return;
  }
  telemetryBusy = true;
  void (async () => {
    let next: StreamMessage | null = msg;
    try {
      while (next) {
        const current = next;
        pendingTelemetry = null;
        try {
          await handleTelemetry(current);
        } catch (err) {
          console.error("handleTelemetry failed", err);
        }
        next = pendingTelemetry;
      }
    } finally {
      telemetryBusy = false;
    }
  })();
}

async function pollTelemetrySnapshot() {
  if (fallbackPollInFlight) return;
  fallbackPollInFlight = true;
  lastFallbackPollAt = Date.now();
  const ac = new AbortController();
  const timer = window.setTimeout(() => ac.abort(), 3500);
  try {
    const resp = await fetch("/api/v1/telemetry", { cache: "no-store", signal: ac.signal });
    if (!resp.ok) return;
    const msg = (await resp.json()) as StreamMessage;
    if (msg.type === "telemetry") {
      enqueueTelemetry(msg);
      if (awaitingHotspotUpdate) {
        void pollHealth();
      }
    }
  } catch {
    // Ignore transient network errors; watchdog will retry.
  } finally {
    window.clearTimeout(timer);
    fallbackPollInFlight = false;
  }
}

function scheduleReconnect(delayMs = 1500) {
  if (wsReconnectTimer !== null) return;
  wsReconnectTimer = window.setTimeout(() => {
    wsReconnectTimer = null;
    connectStream(true);
  }, delayMs);
}

function connectStream(forceReconnect = false) {
  if (wsReconnectTimer !== null) {
    window.clearTimeout(wsReconnectTimer);
    wsReconnectTimer = null;
  }

  if (activeWs) {
    if (
      !forceReconnect &&
      (activeWs.readyState === WebSocket.OPEN || activeWs.readyState === WebSocket.CONNECTING)
    ) {
      return;
    }
    const stale = activeWs;
    activeWs = null;
    stale.onopen = null;
    stale.onmessage = null;
    stale.onerror = null;
    stale.onclose = null;
    try {
      stale.close();
    } catch {
      // Ignore close errors on dead sockets.
    }
  }

  const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
  const ws = new WebSocket(`${proto}//${window.location.host}/api/v1/stream`);
  activeWs = ws;
  wsConnectStartedAt = Date.now();

  ws.onopen = () => {
    if (ws !== activeWs) return;
    connDot.classList.add("online");
    if (awaitingHotspotUpdate) {
      void pollHealth();
    }
  };

  ws.onmessage = (event) => {
    if (ws !== activeWs) return;
    lastWsMessageAt = Date.now();
    try {
      const msg = JSON.parse(event.data) as StreamMessage;
      if (msg.type === "telemetry") enqueueTelemetry(msg);
    } catch (err) {
      console.error("bad telemetry frame", err);
    }
  };

  ws.onerror = () => {
    if (ws !== activeWs) return;
    try {
      ws.close();
    } catch {
      // Ignore close errors.
    }
  };

  ws.onclose = () => {
    if (ws !== activeWs) return;
    activeWs = null;
    if (Date.now() - lastTelemetryAt > 5000) {
      connDot.classList.remove("online");
      gpsStatusEl.textContent = "Reconnecting…";
      speedMphEl.textContent = "--";
    }
    scheduleReconnect(1500);
  };
}

function checkStreamHealth() {
  if (document.visibilityState === "hidden") return;
  const now = Date.now();
  const ws = activeWs;
  const wsOpen = ws !== null && ws.readyState === WebSocket.OPEN;
  const wsConnecting = ws !== null && ws.readyState === WebSocket.CONNECTING;
  const wsLastActivity = Math.max(lastWsMessageAt, wsConnectStartedAt);
  const wsSilentMs = wsLastActivity > 0 ? now - wsLastActivity : Infinity;
  const wsStale = !wsOpen || wsSilentMs > 4000;

  // Whenever the WebSocket is disconnected or silently stalled (common in iPadOS
  // Safari/PWA over local Wi-Fi APs), keep the screen live via HTTP snapshots
  // and recycle the stuck socket automatically.
  if (wsStale) {
    if (now - lastFallbackPollAt >= 1500) {
      void pollTelemetrySnapshot();
    }
    if ((wsConnecting && now - wsConnectStartedAt > 5000) || (wsOpen && wsSilentMs > 6000)) {
      connectStream(true);
    } else if (!ws && wsReconnectTimer === null) {
      connectStream(true);
    }
  }

  const telemetrySilentMs = lastTelemetryAt > 0 ? now - lastTelemetryAt : now - wsConnectStartedAt;
  if (telemetrySilentMs > 8000) {
    connDot.classList.remove("online");
    gpsStatusEl.textContent = "Reconnecting…";
  }
}

function resumeLiveUpdates() {
  if (document.visibilityState === "hidden") return;
  void pollTelemetrySnapshot();
  const ws = activeWs;
  if (!ws || ws.readyState !== WebSocket.OPEN || Date.now() - lastWsMessageAt > 3000) {
    connectStream(true);
  }
  if (map) {
    map.resize();
    map.triggerRepaint();
  }
}

document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") {
    resumeLiveUpdates();
  }
});
window.addEventListener("pageshow", () => resumeLiveUpdates());
window.addEventListener("focus", () => resumeLiveUpdates());
window.addEventListener("online", () => resumeLiveUpdates());

async function pollHealth() {
  const data = await fetchHealth();
  if (!data) return;
  tileStatusEl.textContent = `Cached: ${data.cachedTiles}`;
  canPowerOff = Boolean(data.canPowerOff);
  canHotspotUpdate = Boolean(data.canHotspotUpdate);
  latestHotspotStatus = data.hotspotUpdate ?? null;
  syncHotspotUpdateOverlay(latestHotspotStatus);
  if (data.tileSources?.length) {
    availableTileSources = data.tileSources;
  }
  latestThermal = data.thermal ?? null;
  renderBadges(isSimMode ? "sim" : "gpsd", isOffline);
}

async function bootstrap() {
  const [health, existingCourse] = await Promise.all([fetchHealth(), fetchActiveCourse()]);
  if (health?.tileSources?.length) {
    availableTileSources = health.tileSources;
  }

  // Respect explicit server-selected local MBTiles first; otherwise restore user's preferred source.
  let chosen = health?.tileSource?.name ? health.tileSource : DEFAULT_TILE_SOURCE;
  if (!chosen.localOnly) {
    try {
      const savedName = window.localStorage.getItem(TILE_SOURCE_STORAGE_KEY);
      if (savedName) {
        const match = availableTileSources.find((s) => s.name === savedName);
        if (match) chosen = match;
      }
    } catch {
      // Ignore storage errors.
    }
  }

  const center: [number, number] =
    health?.fix && health.fix.fixMode >= 2
      ? [health.fix.lon, health.fix.lat]
      : existingCourse
        ? [existingCourse.center.lon, existingCourse.center.lat]
        : [-97.7756, 30.2896];
  if (health) {
    tileStatusEl.textContent = `Cached: ${health.cachedTiles}`;
    canPowerOff = Boolean(health.canPowerOff);
    canHotspotUpdate = Boolean(health.canHotspotUpdate);
    latestHotspotStatus = health.hotspotUpdate ?? null;
    if (health.version) loadedVersion = health.version;
  }
  activeCourse = existingCourse;

  initMap(chosen, center);
  void pollTelemetrySnapshot();
  connectStream();
  window.setInterval(checkStreamHealth, 1000);
  window.setInterval(pollHealth, 5000);
}

void bootstrap();
