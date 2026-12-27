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
| **Mount** | RAM Tough-Claw Clamp + Medium Arm (`RAM-B-201U`) + 75×75mm VESA Plate (`RAM-B-2461U`) | U.S.-made vibration-resistant mount for the roof monitor. Measure EZ-GO crossbar OD first (*Small `RAP-B-400U`*: 0.625"–1.14"; *Medium `RAP-B-404U`*: 1"–1.875"). |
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
* **TODO — Fuse Block Is Key-Switched Only (Confirmed 0V With Key OFF):**
  * Because the existing 12V fuse block drops to `0V` immediately when the key turns OFF, there is **no Constant 12V** at the fuse block yet.
  * **Initial / short-term option:** Power the dashboard pod from a spare 10A slot on the existing fuse block and rely on Raspberry Pi OS **read-only `overlayfs`** for SD card crash safety.
  * **Future fix required for 60s delayed safe shutdown (`HELLA 996152131` + `knattleikr-powerd`):** Add a **Constant 12V** feed—either by rewiring the existing finned 48V→12V converter to constant fused pack voltage and moving the SONGLE 48V relay to switch only the 12V switched leg, or by installing a dual-output reducer (e.g., Reliance 13-030).

### Wiring Parts List

* **Battery Bay (48V → 12V & Fusing):**
  * **Path A (Reuse Existing 30A 48V→12V Reducer & SONGLE Relay):** Rewire the existing reducer to constant fused pack voltage and move the SONGLE 48V relay to switch the 12V fuse block (add an optional 60V+ disconnect switch for long-term storage).
  * **Path B (Dedicated Dual-Output Reducer):** **Reliance 13-030** (or equivalent 36V–48V to 12V 30A reducer rated to **≥60V DC input** for 58.4V LiFePO4 peak charge) providing both **12V Constant** and **12V Switched** outputs.
  * **Main Pack-Side Fuse (if adding a new pack tap):** **Littelfuse MIDI/AMI 70V-Rated Fuse Holder + 30A–40A 70V MIDI Fuse** *(prefer 70V+ DC rating over a 58V MRBF fuse since the 51.2V Eco Battery charges to **58.4V**)*.
  * **Blue Sea Systems 5065** Waterproof In-Line Fuse Holder + **10A ATO/ATC fuse** (on 12V Constant feed to dash).
  * **Inline Fuse Holders:** **1A–2A 60V+ DC fuse** (if tapping 48V key input) and **2A ATO/ATC fuse** (on 12V Switched ignition sense to dash).
* **Battery Bay → Dashboard Run (Under Floor / Center Tunnel, ~6–10 ft):**
  * **14/3 Marine Tinned Copper Cable** (or separate 14 AWG Red / Black / Yellow marine wire in split loom) carrying +12V Constant, Ground, and +12V Switched Ignition into the dash.
* **Inside Dashboard / Glovebox Enclosure (Compute, Power & Safe Shutdown):**
  * Ventilated ABS/polycarbonate box (protected from direct rain/washdowns; leave ~15–20 mm clearance for Pi 5 Active Cooler & future M.2 LTE HAT+).
  * **HELLA 996152131** 12V Delay-On-Release Timer Relay + **5-Pin Automotive Relay Socket Pigtail (14–16 AWG)** (both DIP switches OFF = \~0–90s dial range; set to \~60s).
  * **PC817 4-Channel Optocoupler Isolation Module** (12V input → 3.3V logic output; isolates noisy 12V ignition line from Pi 5's 3.3V GPIO 27; meter output polarity before connecting) + 2× female-to-female Dupont jumper wires.
  * **WAGO 221-413 / 221-415** Compact Lever-Nuts (internal 12V & GND splitters).
  * **Apxon #1** (12V→5V 5A USB-C) mounted right beside Pi 5.
* **Dashboard → Roof Monitor Umbilical (Up Roof Strut, ~10 ft — measure actual route):**
  * **10 ft Shielded High-Speed Micro-HDMI → HDMI Cable** (Pi 5 → roof monitor video).
  * **10 ft USB-A → USB-C Data Cable** (Pi 5 → roof monitor touch input).
  * **16/2 (or 14/2) Marine Tinned Copper Cable** carrying delayed **+12V & GND** up the strut to **Apxon #2** zip-tied right behind the roof monitor *(zero 5V voltage drop, and ready for direct 12V high-brightness screens later)*.
  * **Optional Quick-Disconnect:** **Pre-wired Deutsch DT 2-Pin Waterproof Pigtails (14–16 AWG)** on the roof 12V lead.
  * **Optional Roof GPS Run:** **10 ft USB-A extension** if mounting the GPS on the roof (otherwise mount GPS on top of the front cowl/dash with a short 2–3 ft cable straight into the Pi).
  * **1/2" Braided Wire Loom**, UV-resistant black zip ties, and marine adhesive-lined heat shrink.

### Wiring Schematic

```text
[BATTERY BAY — 51.2V ECO BATTERY (58.4V PEAK CHARGE)]
  Full Pack (+) ── 70V+ MIDI Fuse (30A–40A) ──┬── 48V→12V Reducer (+48V Constant In)
                                              └── Optional 60V+ Disconnect Switch (long storage)
  Key Switch (Switched 48V+ ON/RUN) ── 1A–2A 60V+ Inline Fuse ── Reducer Key In / SONGLE 48V Relay
  Full Pack (–) ──────────────────────────────────────────────── Reducer (Ground –)

[BATTERY BAY → DASHBOARD (14/3 MARINE CABLE, ~6–10 FT)]
  12V Constant (+) ── Blue Sea 5065 (10A ATO/ATC) ── RED ──┐
  Ground (–)       ───────────────────────────────── BLK ──┼─► Into Dash Enclosure
  12V Switched (+) ── Inline 2A ATO/ATC Fuse      ── YEL ──┘

[DASHBOARD / GLOVEBOX ENCLOSURE — COMPUTE & SAFE SHUTDOWN]
  RED (+12V Const) ── HELLA 996152131 Pin 30
  BLK (Ground –)   ── HELLA 996152131 Pin 31  &  PC817 IN(–)  &  WAGO GND Bus
  YEL (+12V IGN)   ──┬── HELLA 996152131 Pin 15 (starts ~60s countdown on key-off)
                     └── PC817 Optocoupler CH1 IN(+) ──[isolated 3.3V]──► Pi 5 GPIO 27 (Pin 13) + GND (Pin 14)

  HELLA 996152131 Pin 87 (Delayed +12V Out)
    └── WAGO 221 Splitter (+12V & GND)
          ├── Apxon #1 (5V/5A USB-C, short lead) ──► Raspberry Pi 5 (in dash)
          └── 16/2 Delayed 12V + GND ──────────────┐
                                                   │
[ROOF-STRUT UMBILICAL (~10 FT IN 1/2" LOOM)]       │
  Pi 5 Micro-HDMI ── 10 ft Micro-HDMI→HDMI ────────┼──► Roof Monitor HDMI
  Pi 5 USB-A      ── 10 ft USB-A→USB-C     ────────┼──► Roof Monitor Touch
  Pi 5 USB-A      ── (Optional 10 ft USB)  ────────┼──► GPS (Roof or Front Dash Cowl)
  Delayed 12V/GND ── [Optional 2-Pin Deutsch] ─────┴──► Apxon #2 (behind monitor) ──► Roof Monitor 5V USB-C
                                                        (or bypass Apxon #2 for direct 12V screen later)
```

### Safe Shutdown Sequence

1. **Key ON:** +12V Switched arrives on YEL → HELLA relay closes immediately → both Apxon converters (dash Pi 5 + roof monitor) power up → Pi 5 cold-boots into the Knattleikr kiosk.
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