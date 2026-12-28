# Project Specification: 2016 EZ-GO TXT Raspberry Pi 5 Golf Cart Dashboard

## 1. Project Overview & Goals

* **Target Vehicle:** 2016 EZ-GO TXT (48V electric pack)
* **Environment:** Austin, TX (high heat / summer canopy temperatures up to 100°F+ ambient, washdowns, cart-path vibration).
* **Goal:** Replace a heat-sensitive iPad mini with a custom, rugged **10.1-inch Raspberry Pi 5** navigation and yardage dashboard.
* **Key Requirements:**
  * No CarPlay/Android Auto emulation or speakers required.
  * **Phase 1 Wireless iPad Option (Simplest First Install):**
    * Mount the Pi 5 + HELLA `996152131` + PC817 + Apxon #1 in a compact ventilated splash-protected box **under the seat** right beside the 12V fuse block (zero long power runs, inches from the Navitas TAC2 BLE controller).
    * Mount an **iPad 9th Gen** (in a VESA tablet cradle on the reusable `RAM-B-2461U` roof mount), charged via the existing dash 12V USB port, connected wirelessly to the Pi's automatic **`Knattleikr`** fallback Wi-Fi AP (`http://knattleikr.local:8080`, fullscreen PWA).
    * Route only the waterproof **NaviSys `GR-U01U`** USB cable out from under the seat to a clear-sky spot (underside of plastic canopy, roof strut, or front dash cowl).
  * **Phase 2 Wired Roof Monitor Upgrade:** Reuse the same `RAM-B-2461U` VESA mount and run the HDMI / USB-C / 16/2 12V umbilical up the roof strut if upgrading to a sunlight-readable wired screen for summer heat.
  * Dedicated high-accuracy GPS (`gpsd`).
  * Initial data via iPhone hotspot tether + offline tile caching, with a clean internal upgrade path to **onboard cellular (PCIe-to-M.2 LTE/5G HAT+)**—no external USB dongles.
  * **Split mounting layout:** Raspberry Pi 5 and power/shutdown electronics mounted inside the **dashboard/glovebox** (cooler, protected, easy access); only the **10.1" display** (and optionally the GPS receiver) mounted up at the roof crossbar.
  * Dual-stage regulation: 48V→12V in the battery bay; 12V→5V/5A right next to the Pi 5 in the dash (**Apxon #1**) and right behind the roof monitor (**Apxon #2**) to prevent 5V voltage drop up the roof strut.
  * Key-switched automatic boot and **\~60-second delayed safe shutdown** to prevent SD card corruption.
  * Screen-agnostic web kiosk UI (**Go backend + embedded MapLibre GL JS frontend**) with fluid responsive layout sizing so future screen resolution upgrades require zero code changes.

---

## 2. Core Hardware Bill of Materials (Selected "Best Overall" Build)

| Category | Component | Key Specs / Notes |
| :--- | :--- | :--- |
| **Compute** | Raspberry Pi 5 | Bought locally (Micro Center Austin). Leave PCIe ribbon port open for future M.2 LTE HAT+. |
| **Cooling** | Raspberry Pi 5 Active Cooler | PWM blower; requires basic enclosure venting for 100°F+ Austin rounds. |
| **Display (Current)** | Waveshare 10.1-inch Capacitive Touch Display (Optical Bonding) | 1280×800 (16:10), toughened glass, \~350 nits, HDMI + USB-C 10-pt touch, pulls \~4W (\~800mA at 5V). |
| **GPS / GNSS** | NaviSys `GR-U01U` USB GNSS Receiver *(temporary test unit: Adafruit Ultimate GPS USB / CP2102N)* | u-blox M10 (4 concurrent constellations: GPS/GLONASS/Galileo/BeiDou + WAAS), **1.5 m CEP**, IP67 waterproof, -40°C to +85°C, 1.5 m USB-A cable, feeds `gpsd` independently of any future cellular modem. Mount with clear sky view (roof/underside of plastic canopy, front cowl/dash, or rear strut). |
| **Mount** | RAM C-Size (1.5" Ball) for 1" Square Strut: `RAM-247U-15` (bolt-on) or `RAP-400U` (Tough-Claw) + `RAM-201U`/`-B` Arm + `RAM-2461U` 75×75mm VESA Plate | U.S.-made heavy-duty mount (3 lb off-road rating). Fits 1" × 1" square EZ-GO roof struts. Pair `RAM-2461U` with **`RAM-HOL-UN9U`** (X-Grip 9"–11" VESA cradle) for iPad 9th Gen now, or bolt on a 75mm VESA monitor later. |
| **5V Regulation** | Apxon 2-Pack Waterproof 12V/24V to 5V 5A USB-C Buck Converter | IP68, rated to 176°F. Mount **#1** next to Pi 5 in the dash and **#2** right behind the roof monitor (fed by 12V up the strut to eliminate 5V voltage drop). |

### Future Upgrade Paths (No Rewiring Required)

* **Onboard Cellular (No USB Stick):** Waveshare PCIe to M.2 4G/5G & USB 3.2 HAT+ (plugs into Pi 5 PCIe ribbon port, internal SIM slot, add SIMCom/Quectel M.2 Key B modem + IoT roaming SIM later). Leave **\~15–20 mm extra rear depth** inside the enclosure and space for 1–2 external SMA antenna bulkheads.
* **Brighter / Weatherproof Screens (12V Direct):**
  * **Lilliput FA1019H/T:** 10.1", 1,500 nits, 1920×1200 (16:10), IP65 front, auto-dimming, 12–24V DC (≤19W), 75mm VESA.
  * **Xenarc 1029GNH:** 10.1", 1,200 nits, optically bonded, 1280×800, whole-unit IP67/IK08, 9–36V DC (\~20W), 75mm VESA.
  * **Xenarc 1029CNH:** Same as 1029GNH but IP65/IK07 without optical bonding.
  * **faytech 10.4" IP65:** 1,000+ nits, full IP65, 5-wire resistive (glove-friendly, single-point).

---

## 3. Power Delivery & Key-Switched Safe Shutdown Architecture

> **Safety Note:** Set cart Tow/Run switch to **TOW**, key OFF, and disconnect main pack negative before working on 48V wiring. Always verify key-switch terminals with a multimeter.

### Inspected Cart Electrical Baseline & Power TODO

* **Confirmed Installed Hardware:**
  * **Battery Pack:** 2023 **Eco Battery Gen 2 51.2V 105Ah LiFePO4** (`B-051105-03`, CAN bus; peak charge voltage **58.4V**—verify fuse voltage rating / consider 70V+ fuse headroom if adding a pack-side fuse).
  * **Motor Controller:** **Navitas TAC2 AC** (`TAC_0850`, `FCC ID: 2A43B-MK3431BLE`).
  * **Existing 12V System:** Potted finned 48V→12V step-down converter + **SONGLE `SLCH-48VDC-SL-A`** 48V-coil 30A relay + 12-circuit ATC/ATO 12V fuse block (plenty of spare slots).
* **Confirmed 12V Behavior (Multimeter-Verified Dec 2026):**
  * **Existing 12V Fuse Block:** Both halves drop to `0V` when Key is OFF (clean **Key-Switched +12V** on any spare slot).
  * **Existing 48V→12V Converter:** Already runs **Always-ON** (verified because the dash 12V USB port stays live with Key OFF; the SONGLE relay's input side splits Constant +12V to the dash USB and switches the 12V fuse block with the key).
* **Two Clean Under-Seat Wiring Options (Zero 48V Rewiring Needed):**
  * **Option 1 — Existing Fuse Block Only (Zero Touch of SONGLE Relay):** Plug Apxon 5V/5A straight into **1 spare 10A slot** + GND bus on the existing Key-Switched fuse block, and rely on Raspberry Pi OS **read-only `overlayfs`** (or a heat-tolerant supercapacitor/LiFePO4 Pi UPS) for safe key-offs.
  * **Option 2 — 60-Second Clean Shutdown (No 48V Rewiring, Minimal Tap):**
    * Tap **+12V Constant** from the live ~12V input spade of the SONGLE relay (via a 1/4" piggyback spade adapter + **Blue Sea `5065` 10A inline fuse**) → **HELLA `996152131` Pin 30**.
    * Tap **+12V Key-Switched** from **1 spare 2A slot** on the existing 12V fuse block → **HELLA Pin 15 + PC817 CH1 IN(+)**.
    * Tap **Ground (–)** from the existing 12V fuse block ground bus.

### Wiring Parts List (Phase 1: Under-Seat Pi 5 + Wireless iPad)

* **Under-Seat Enclosure & Mounting:**
  * **IP65 Hinged ABS/Polycarbonate Junction Box w/ Mounting Plate** (~`8" × 6" × 4"` / `200×150×100mm`, non-metallic so Wi-Fi/BLE pass cleanly; fits CanaKit Pi 5 + relay/buck/WAGOs).
  * **Nylon Waterproof Cable Glands (`PG9`/`PG11`)** on bottom face + small screened bottom breather vents (or M12 vents) for Austin summer airflow.
  * **3M Dual Lock `SJ3550`** (vibration/heat-proof mounting inside box) + stainless bolts/Nyloc nuts to high, dry under-seat tub wall.
* **Power & 60s Safe Shutdown (Inside Under-Seat Box):**
  * **Apxon Waterproof 12V/24V to 5V 5A USB-C Buck Converter** (feeds Pi 5 USB-C directly).
  * *(Option 2 only)* **1/4" Piggyback Spade Adapter** + **Blue Sea Systems `5065`** Waterproof In-Line Fuse Holder (**10A ATO**) on SONGLE Constant +12V spade.
  * *(Option 2 only)* **2A ATO Fuse** in 1 spare slot of the existing 12V fuse block (Key-Switched sense).
  * *(Option 2 only)* **HELLA `996152131`** 12V Delay-On-Release Timer Relay + **5-Pin Automotive Relay Socket Pigtail (14–16 AWG)** (both DIP switches OFF = \~0–90s dial; set to \~60s).
  * *(Option 2 only)* **PC817 4-Channel Optocoupler Isolation Module** (12V input → 3.3V logic output; meter output ≤3.3V before connecting to Pi 5 GPIO 27) + 2× female-to-female Dupont jumper wires.
  * **WAGO `221-413` / `221-415`** Lever-Nuts (GND & IGN splitters).
* **GPS Run (Out Bottom Gland to Clear Sky):**
  * **NaviSys `GR-U01U`** IP67 USB GNSS puck (5 ft built-in cable; add a **6–10 ft shielded USB-A extension** if mounting under the plastic canopy roof or on the front dash cowl).
* **Optional Phase 2 Wired Roof Monitor Upgrade (Later):**
  * Add **10 ft Micro-HDMI→HDMI**, **10 ft USB-A→USB-C**, **16/2 delayed 12V + Apxon #2** behind monitor, and **1/2" braided loom** up the 1" square roof strut (reuses `RAM-2461U` VESA plate directly).

### Wiring Schematic (Under-Seat Pi 5 — Option 2: Zero-48V-Rewire Safe Shutdown)

```text
[EXISTING UNDER-SEAT 12V HARDWARE — NO 48V WIRES TOUCHED]
  SONGLE Relay Live ~12V Spade ──[1/4" Piggyback + Blue Sea 5065 (10A ATO)]──► (1) +12V CONSTANT
  Existing 12V Fuse Block GND Bus ───────────────────────────────────────────► (2) 12V GROUND (–)
  Existing 12V Fuse Block Spare Slot (2A ATO Fuse) ──────────────────────────► (3) +12V KEY-SWITCHED

[UNDER-SEAT IP65 PLASTIC JUNCTION BOX (CanaKit Pi 5 + Power Electronics)]
  (1) +12V CONST ─────────────────────────────────► HELLA 996152131 Pin 30 (Both DIPs OFF, ~60s)
  (2) 12V GND (–) ──► WAGO GND Bus ─┬─────────────► HELLA 996152131 Pin 31
                                    ├─────────────► PC817 CH1 IN (–)
                                    └─────────────► Apxon 5V/5A BLK (–)
  (3) +12V KEY    ──► WAGO IGN ─────┬─────────────► HELLA 996152131 Pin 15 (starts 60s countdown on key-off)
                                    └─────────────► PC817 CH1 IN (+) ──[isolated ≤3.3V]──► Pi 5 Pin 13 (GPIO 27) + Pin 14 (GND)

  HELLA 996152131 Pin 87 (Delayed +12V Out; cap/tape Pin 87a)
    └──► Apxon 5V/5A RED (+) ──[USB-C 5V/5A]──► Raspberry Pi 5 (in CanaKit ABS case)
                                                  ├── USB-A ──► NaviSys GR-U01U GPS (roof / cowl)
                                                  ├── Wi-Fi ◄═► iPad 9th Gen (Knattleikr AP / DexFi)
                                                  └── BLE   ◄═► Navitas TAC_0850500045
```

*(Option 1 — Fuse Block Only Shortcut: omit HELLA, PC817, and piggyback tap; wire Existing 12V Fuse Block 10A spare slot + GND directly to Apxon 5V/5A → Pi 5, and enable read-only `overlayfs` on the Pi.)*

### Safe Shutdown Sequence (Option 2)

1. **Key ON:** `(3) +12V KEY` goes live → HELLA relay closes immediately → Apxon powers up → Pi 5 cold-boots into Knattleikr.
2. **Key OFF (`t = 0s`):** +12V Switched drops to 0V; +12V Constant stays live on RED → PC817 releases **GPIO 27** → HELLA relay starts \~60-second countdown.
3. **Debounce (`t = 4s`):** `knattleikr-powerd` verifies **GPIO 27** stays LOW for 4 seconds (ignoring brief key bumps) and calls `systemctl poweroff`.
4. **Clean Halt & Cut (`t = 10–15s` → `t = 60s`):** Pi halts cleanly with \~45 seconds to spare; HELLA relay cuts delayed 12V completely to both the dash Pi and roof monitor. *(Leave default Pi 5 EEPROM power-off settings alone rather than setting `POWER_OFF_ON_HALT=1` to avoid buck-converter overshoot reboots.)*

---

## 4. Software & OS Configuration Status

* **OS:** Raspberry Pi OS 64-bit (Debian 13 Trixie) with optional **read-only overlay filesystem** (`overlayfs`) + writable `/var/lib/knattleikr` data partition as belt-and-suspenders SD card protection.
* **GPS:** `gpsd` reading NMEA data from USB GNSS receiver (`/dev/ttyUSB0` + `USBAUTO="true"`).
* **Networking & OTA:** `NetworkManager` (`nmcli`) on home Wi-Fi (`DexFi`) for automatic GitHub Releases OTA updates (`knattleikr-updater.timer` locked to `KNATTLEIKR_ALLOWED_SSID="DexFi"`), expandable to iPhone hotspot or internal M.2 LTE via `ModemManager`.
* **Application:** Custom Go server + embedded **MapLibre GL JS** touch dashboard (`knattleikr`) with offline course/tile caching, Onion Creek 27-hole layouts, draggable aim point & green pin, live MPH, and tee-to-green fallback when GPS has no fix.
* **Safe Shutdown Daemon:** `knattleikr-powerd` (Go `gpiod` daemon + `systemd` unit) built and ready to bench-test (`-dry-run`) once GPIO 27 + PC817 + HELLA relay are wired.