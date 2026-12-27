export interface CartTelemetry {
  state: "disconnected" | "scanning" | "connecting" | "connected" | "error";
  deviceName?: string;
  deviceAddress?: string;
  error?: string;
  simulated?: boolean;
  updatedAt?: string;
  speedMph: number;
  rpm: number;
  socPercent: number;
  batteryVolts: number;
  batteryAmps: number;
  motorAmps: number;
  powerKw: number;
  controllerTempC: number;
  motorTempC: number;
  gear: "P" | "R" | "N" | "D" | string;
  locked: boolean;
  odometerMiles: number;
  runtimeHours: number;
  firmwareRev?: string;
  statusMessage: string;
  faults?: string[];
}

const SVG_NS = "http://www.w3.org/2000/svg";
const START_ANGLE = -135; // bottom-left
const END_ANGLE = 135; // bottom-right
const SWEEP_DEG = END_ANGLE - START_ANGLE;

interface GaugeConfig {
  id: string;
  size: number;
  min: number;
  max: number;
  majorStep: number;
  minorStep: number;
  unit: string;
  redlineFrom?: number;
  socArc?: boolean;
}

interface GaugeHandle {
  needle: SVGLineElement;
  valueText: SVGTextElement;
  subText: SVGTextElement;
  arcEl?: SVGPathElement;
  min: number;
  max: number;
  cx: number;
  cy: number;
  rArc: number;
  socArc?: boolean;
}

function polar(cx: number, cy: number, r: number, angleDeg: number): [number, number] {
  // 0 deg = straight up (12 o'clock)
  const rad = ((angleDeg - 90) * Math.PI) / 180;
  return [cx + r * Math.cos(rad), cy + r * Math.sin(rad)];
}

function arcPath(cx: number, cy: number, r: number, fromDeg: number, toDeg: number): string {
  const [x1, y1] = polar(cx, cy, r, fromDeg);
  const [x2, y2] = polar(cx, cy, r, toDeg);
  const large = Math.abs(toDeg - fromDeg) > 180 ? 1 : 0;
  return `M ${x1.toFixed(2)} ${y1.toFixed(2)} A ${r.toFixed(2)} ${r.toFixed(2)} 0 ${large} 1 ${x2.toFixed(2)} ${y2.toFixed(2)}`;
}

function svgEl<K extends keyof SVGElementTagNameMap>(
  tag: K,
  attrs: Record<string, string | number>
): SVGElementTagNameMap[K] {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    el.setAttribute(k, String(v));
  }
  return el;
}

function mountGauge(container: HTMLElement, cfg: GaugeConfig): GaugeHandle {
  const s = cfg.size;
  const cx = s / 2;
  const cy = s / 2;
  const rOuter = s * 0.47;
  const rTickOuter = s * 0.435;
  const rTickMajor = s * 0.375;
  const rTickMinor = s * 0.402;
  const rLabel = s * 0.315;
  const rHalo = s * 0.255;
  const rInner = s * 0.205;
  const rArc = s * 0.388;

  const svg = svgEl("svg", {
    viewBox: `0 0 ${s} ${s}`,
    class: "cart-gauge-svg",
    role: "img",
    "aria-label": cfg.unit,
  });

  const defs = svgEl("defs", {});

  // Soft green halo gradient matching the Navitas dash vibe.
  const haloGrad = svgEl("radialGradient", { id: `${cfg.id}-halo`, cx: "50%", cy: "50%", r: "50%" });
  haloGrad.append(
    svgEl("stop", { offset: "62%", "stop-color": "#65c732", "stop-opacity": "0.85" }),
    svgEl("stop", { offset: "86%", "stop-color": "#439920", "stop-opacity": "0.42" }),
    svgEl("stop", { offset: "100%", "stop-color": "#265c12", "stop-opacity": "0" })
  );
  defs.appendChild(haloGrad);

  // Dial face gradient.
  const faceGrad = svgEl("radialGradient", { id: `${cfg.id}-face`, cx: "50%", cy: "32%", r: "65%" });
  faceGrad.append(
    svgEl("stop", { offset: "0%", "stop-color": "#1a2420" }),
    svgEl("stop", { offset: "100%", "stop-color": "#060908" })
  );
  defs.appendChild(faceGrad);

  if (cfg.socArc) {
    const socGrad = svgEl("linearGradient", { id: `${cfg.id}-soc-grad`, x1: "0%", y1: "100%", x2: "100%", y2: "0%" });
    socGrad.append(
      svgEl("stop", { offset: "0%", "stop-color": "#ff453a" }),
      svgEl("stop", { offset: "28%", "stop-color": "#ffd60a" }),
      svgEl("stop", { offset: "55%", "stop-color": "#65c732" }),
      svgEl("stop", { offset: "100%", "stop-color": "#32d74b" })
    );
    defs.appendChild(socGrad);
  }
  svg.appendChild(defs);

  // Outer bezel + dark face.
  svg.append(
    svgEl("circle", {
      cx,
      cy,
      r: rOuter,
      fill: `url(#${cfg.id}-face)`,
      stroke: "rgba(255,255,255,0.45)",
      "stroke-width": s * 0.012,
    }),
    svgEl("circle", {
      cx,
      cy,
      r: rOuter - s * 0.016,
      fill: "none",
      stroke: "rgba(255,255,255,0.14)",
      "stroke-width": 1.5,
    })
  );

  // Optional SOC colored value arc (updated dynamically).
  let arcEl: SVGPathElement | undefined;
  if (cfg.socArc) {
    svg.appendChild(
      svgEl("path", {
        d: arcPath(cx, cy, rArc, START_ANGLE, END_ANGLE),
        fill: "none",
        stroke: "rgba(255,255,255,0.08)",
        "stroke-width": s * 0.055,
        "stroke-linecap": "butt",
      })
    );
    arcEl = svgEl("path", {
      d: arcPath(cx, cy, rArc, START_ANGLE, START_ANGLE + 1),
      fill: "none",
      stroke: `url(#${cfg.id}-soc-grad)`,
      "stroke-width": s * 0.055,
      "stroke-linecap": "butt",
    });
    svg.appendChild(arcEl);
  }

  // Optional redline band (e.g. 30..35 MPH).
  if (cfg.redlineFrom !== undefined) {
    const fracFrom = (cfg.redlineFrom - cfg.min) / (cfg.max - cfg.min);
    const fromDeg = START_ANGLE + fracFrom * SWEEP_DEG;
    svg.appendChild(
      svgEl("path", {
        d: arcPath(cx, cy, rTickOuter - 2, fromDeg, END_ANGLE),
        fill: "none",
        stroke: "#ff453a",
        "stroke-width": s * 0.014,
      })
    );
  }

  // Green center glow + dark inner hub.
  svg.append(
    svgEl("circle", { cx, cy, r: rHalo * 1.24, fill: `url(#${cfg.id}-halo)` }),
    svgEl("circle", { cx, cy, r: rInner, fill: "#050807" })
  );

  // Ticks & scale labels.
  const span = cfg.max - cfg.min;
  const steps = Math.round(span / cfg.minorStep);
  for (let i = 0; i <= steps; i++) {
    const val = cfg.min + i * cfg.minorStep;
    const isMajor = Math.abs(val % cfg.majorStep) < 1e-6 || i === steps;
    const deg = START_ANGLE + ((val - cfg.min) / span) * SWEEP_DEG;
    const [x1, y1] = polar(cx, cy, rTickOuter, deg);
    const [x2, y2] = polar(cx, cy, isMajor ? rTickMajor : rTickMinor, deg);
    const inRed = cfg.redlineFrom !== undefined && val >= cfg.redlineFrom;
    svg.appendChild(
      svgEl("line", {
        x1: x1.toFixed(2),
        y1: y1.toFixed(2),
        x2: x2.toFixed(2),
        y2: y2.toFixed(2),
        stroke: inRed ? "#ff5c52" : isMajor ? "#ffffff" : "rgba(255,255,255,0.5)",
        "stroke-width": isMajor ? s * 0.011 : s * 0.006,
        "stroke-linecap": "round",
      })
    );

    if (isMajor) {
      const [lx, ly] = polar(cx, cy, rLabel, deg);
      const lbl = svgEl("text", {
        x: lx.toFixed(2),
        y: (ly + s * 0.018).toFixed(2),
        "text-anchor": "middle",
        fill: "#f1f5f9",
        "font-size": (s * 0.056).toFixed(1),
        "font-weight": "700",
        "font-family": "system-ui, -apple-system, sans-serif",
      });
      lbl.textContent = String(Math.round(val));
      svg.appendChild(lbl);
    }
  }

  // Animated needle (pivots around center, starts pointing straight up = 0 deg, rotated via transform).
  const needle = svgEl("line", {
    x1: cx,
    y1: (cy - rInner * 0.92).toFixed(2),
    x2: cx,
    y2: (cy - rTickOuter + 2).toFixed(2),
    stroke: "#ffffff",
    "stroke-width": (s * 0.013).toFixed(2),
    "stroke-linecap": "round",
    class: "cart-needle",
    style: `transform-origin: ${cx}px ${cy}px; transform: rotate(${START_ANGLE}deg);`,
  });
  svg.appendChild(needle);

  // Center digital readout & unit.
  const valueText = svgEl("text", {
    x: cx,
    y: (cy + s * 0.02).toFixed(2),
    "text-anchor": "middle",
    fill: "#ffffff",
    "font-size": (s * 0.165).toFixed(1),
    "font-weight": "800",
    "font-family": "system-ui, -apple-system, sans-serif",
  });
  valueText.textContent = "--";
  svg.appendChild(valueText);

  const unitText = svgEl("text", {
    x: cx,
    y: (cy + s * 0.105).toFixed(2),
    "text-anchor": "middle",
    fill: "#94a3b8",
    "font-size": (s * 0.062).toFixed(1),
    "font-weight": "700",
    "letter-spacing": "1.5",
    "font-family": "system-ui, -apple-system, sans-serif",
  });
  unitText.textContent = cfg.unit;
  svg.appendChild(unitText);

  // Bottom sub-label inside dial (e.g. "51.6 Volts", "RPM: 0", "43°F").
  const subText = svgEl("text", {
    x: cx,
    y: (cy + s * 0.39).toFixed(2),
    "text-anchor": "middle",
    fill: "#cbd5e1",
    "font-size": (s * 0.056).toFixed(1),
    "font-weight": "600",
    "font-family": "system-ui, -apple-system, sans-serif",
  });
  subText.textContent = "";
  svg.appendChild(subText);

  container.innerHTML = "";
  container.appendChild(svg);

  return { needle, valueText, subText, arcEl, min: cfg.min, max: cfg.max, cx, cy, rArc, socArc: cfg.socArc };
}

function updateGauge(g: GaugeHandle, value: number | null, displayText: string, subLabel: string) {
  g.valueText.textContent = displayText;
  g.subText.textContent = subLabel;

  const clamped = value === null ? g.min : Math.max(g.min, Math.min(g.max, value));
  const frac = (clamped - g.min) / (g.max - g.min);
  const angle = START_ANGLE + frac * SWEEP_DEG;
  g.needle.style.transform = `rotate(${angle.toFixed(1)}deg)`;

  if (g.socArc && g.arcEl) {
    const sweepEnd = Math.max(START_ANGLE + 1, angle);
    g.arcEl.setAttribute("d", arcPath(g.cx, g.cy, g.rArc, START_ANGLE, sweepEnd));
  }
}

export class CartDashboardUI {
  private screenEl: HTMLElement;
  private bleDotEl: HTMLElement;
  private bleTextEl: HTMLElement;
  private reconnectBtn: HTMLButtonElement;
  private speedGauge: GaugeHandle;
  private socGauge: GaugeHandle;
  private powerGauge: GaugeHandle;
  private metaTempEl: HTMLElement;
  private gearEls: Record<string, HTMLElement>;
  private odomEl: HTMLElement;
  private hoursEl: HTMLElement;
  private statusPillEl: HTMLElement;
  private visible = false;

  constructor(onExitToGolf: () => void, onReconnect: () => void) {
    this.screenEl = document.getElementById("cart-screen")!;
    this.bleDotEl = document.getElementById("cart-ble-dot")!;
    this.bleTextEl = document.getElementById("cart-ble-status")!;
    this.reconnectBtn = document.getElementById("btn-cart-reconnect") as HTMLButtonElement;
    this.metaTempEl = document.getElementById("cart-power-meta")!;
    this.odomEl = document.getElementById("cart-odometer")!;
    this.hoursEl = document.getElementById("cart-hours")!;
    this.statusPillEl = document.getElementById("cart-status-pill")!;

    this.gearEls = {
      P: document.getElementById("gear-p")!,
      R: document.getElementById("gear-r")!,
      N: document.getElementById("gear-n")!,
      D: document.getElementById("gear-d")!,
    };

    this.speedGauge = mountGauge(document.getElementById("gauge-speed")!, {
      id: "speed",
      size: 320,
      min: 0,
      max: 35,
      majorStep: 5,
      minorStep: 1,
      unit: "MPH",
      redlineFrom: 30,
    });
    this.socGauge = mountGauge(document.getElementById("gauge-soc")!, {
      id: "soc",
      size: 230,
      min: 0,
      max: 100,
      majorStep: 10,
      minorStep: 5,
      unit: "SOC",
      socArc: true,
    });
    this.powerGauge = mountGauge(document.getElementById("gauge-power")!, {
      id: "power",
      size: 230,
      min: 0,
      max: 20,
      majorStep: 5,
      minorStep: 1,
      unit: "KW",
    });

    document.getElementById("btn-golf-mode")!.addEventListener("click", onExitToGolf);
    this.reconnectBtn.addEventListener("click", onReconnect);
  }

  isOpen(): boolean {
    return this.visible;
  }

  setOpen(open: boolean) {
    this.visible = open;
    this.screenEl.classList.toggle("hidden", !open);
  }

  render(tel: CartTelemetry | null) {
    if (!tel) return;

    const connected = tel.state === "connected";
    const busy = tel.state === "scanning" || tel.state === "connecting";

    this.bleDotEl.className = "dot " + (connected ? "online" : busy ? "busy" : "");
    if (connected) {
      const name = tel.deviceName || "Navitas TAC2";
      this.bleTextEl.textContent = tel.firmwareRev ? `${name} · FW ${tel.firmwareRev}` : name;
      this.reconnectBtn.classList.add("hidden");
    } else if (tel.state === "scanning") {
      this.bleTextEl.textContent = "Scanning for Navitas BLE…";
      this.reconnectBtn.classList.add("hidden");
    } else if (tel.state === "connecting") {
      this.bleTextEl.textContent = `Connecting to ${tel.deviceName || "Navitas"}…`;
      this.reconnectBtn.classList.add("hidden");
    } else if (tel.state === "error") {
      this.bleTextEl.textContent = tel.error || "Bluetooth connection error";
      this.reconnectBtn.classList.remove("hidden");
    } else {
      this.bleTextEl.textContent = "Disconnected";
      this.reconnectBtn.classList.remove("hidden");
    }

    if (!connected) {
      updateGauge(this.speedGauge, null, "--", "RPM: --");
      updateGauge(this.socGauge, null, "--", "-- Volts");
      updateGauge(this.powerGauge, null, "--", "--°F");
      this.metaTempEl.textContent = "CTRL --°F · -- A";
      this.odomEl.textContent = "-- Miles";
      this.hoursEl.textContent = "-- H";
      this.setGear("");
      this.statusPillEl.textContent = tel.statusMessage || "Connecting to Navitas…";
      this.statusPillEl.classList.toggle("fault", tel.state === "error");
      return;
    }

    const mphDisplay = String(Math.round(tel.speedMph));
    updateGauge(this.speedGauge, tel.speedMph, mphDisplay, `RPM: ${tel.rpm}`);
    updateGauge(this.socGauge, tel.socPercent, String(tel.socPercent), `${tel.batteryVolts.toFixed(1)} Volts`);

    const motorF = Math.round((tel.motorTempC * 9) / 5 + 32);
    const ctrlF = Math.round((tel.controllerTempC * 9) / 5 + 32);
    const kwAbs = Math.abs(tel.powerKw);
    const kwDisplay = kwAbs < 0.05 ? "0" : tel.powerKw < 0 ? `-${kwAbs.toFixed(1)}` : kwAbs.toFixed(1);
    updateGauge(this.powerGauge, kwAbs, kwDisplay, `${motorF}°F`);
    this.metaTempEl.textContent = `CTRL ${ctrlF}°F · ${tel.batteryAmps.toFixed(0)} A`;

    this.setGear(tel.gear);
    this.odomEl.textContent = `${tel.odometerMiles.toFixed(1)} Miles`;
    this.hoursEl.textContent = `${tel.runtimeHours.toFixed(1)} H`;

    const hasFault = Boolean(tel.faults && tel.faults.length > 0);
    this.statusPillEl.textContent = tel.statusMessage || "Ready";
    this.statusPillEl.classList.toggle("fault", hasFault);
  }

  private setGear(active: string) {
    for (const [k, el] of Object.entries(this.gearEls)) {
      el.classList.toggle("active", k === active);
    }
  }
}
