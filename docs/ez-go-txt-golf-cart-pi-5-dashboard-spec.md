# Project Specification: 2016 EZ-GO TXT Raspberry Pi 5 Golf Cart Dashboard

## 1. Project Overview & Goals

* **Target Vehicle:** 2016 EZ-GO TXT (48V electric pack)
* **Environment:** Austin, TX (high heat / summer canopy temperatures up to 100°F+ ambient, washdowns, cart-path vibration).
* **Goal:** Replace a heat-sensitive iPad mini with a custom, rugged **10.1-inch Raspberry Pi 5** navigation and yardage dashboard.
* **Key Requirements:**
  * No CarPlay/Android Auto emulation or speakers required.
  * Dedicated high-accuracy GPS (`gpsd`).
  * Initial data via iPhone hotspot tether + offline tile caching, with a clean internal upgrade path to **onboard cellular (PCIe-to-M.2 LTE/5G HAT+)**—no external USB dongles.
  * Single-cable 12V power run up the roof strut with dual-stage regulation (48V→12V in battery bay, 12V→5V/5A inside display box).
  * Key-switched automatic boot and **\~60-second delayed safe shutdown** to prevent SD card corruption.
  * Custom UI planned in **Go (`Fyne` or `Gio`)** with DPI-scaled/relative layouts so future screen resolution upgrades require minimal code changes.

---

## 2. Core Hardware Bill of Materials (Selected "Best Overall" Build)

| Category | Component | Key Specs / Notes |
| :--- | :--- | :--- |
| **Compute** | Raspberry Pi 5 | Bought locally (Micro Center Austin). Leave PCIe ribbon port open for future M.2 LTE HAT+. |
| **Cooling** | Raspberry Pi 5 Active Cooler | PWM blower; requires basic enclosure venting for 100°F+ Austin rounds. |
| **Display (Current)** | Waveshare 10.1-inch Capacitive Touch Display (Optical Bonding) | 1280×800 (16:10), toughened glass, \~350 nits, HDMI + USB-C 10-pt touch, pulls \~4W (\~800mA at 5V). |
| **GPS / GNSS** | Columbus V-800 (Mark III) USB GNSS Receiver | 1–10Hz refresh rate, \~2.0m horizontal accuracy, feeds `gpsd` independently of any future cellular modem. |
| **Mount** | RAM Tough-Claw Small Clamp w/ 75×75mm VESA Plate | U.S.-made vibration-resistant mount. Fits 0.625"–1.14" OD rails (measure EZ-GO crossbar before ordering). |
| **5V Regulation** | Apxon 2-Pack Waterproof 12V/24V to 5V 5A USB-C Buck Converter | IP68, rated to 176°F. Use **#1** for Pi 5 and **#2** for Waveshare screen to keep Pi power rail clean. |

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

* **Battery Bay (48V → 12V):**
  * **Reliance 13-030** (36V–48V to 12V 30A Voltage Reducer) — provides both **12V Constant** and **12V Switched** outputs from a single 48V key-switch input. *(Skip if cart's existing 12V board already provides constant + switched 12V with \~4A spare capacity).*
  * **Blue Sea Systems 5191** MRBF Terminal Fuse Block + **Eaton MRBF-030** 30A 58V DC Fuse (matches full-pack voltage; verify peak charge voltage ≤58V).
  * **Blue Sea Systems 5065** Waterproof In-Line Fuse Holder + **10A ATO/ATC fuse** (on 12V Constant output).
  * **Inline 1A–2A Fuse** (60V+ on 48V key input; standard ATO/ATC on 12V switched output).
  * *Optional Backup:* **CIT Relay A11CSQ48VDC1.2D** (48V coil, 30A SPDT) — only needed if using an existing 12V board that lacks a switched key output.
* **Single Roof-Strut Run:**
  * **Ancor 14/3 Marine Tinned Copper Triplex Cable** (25 ft; tag Black→RED, Green→BLK, White→YEL with heat-shrink).
  * **Deutsch DT 3-Pin Waterproof Connector Kit** (allows unplugging the entire display pod at the roof crossbar).
* **Inside Dashboard Enclosure:**
  * **HELLA 996152131** 12V Delay-On-Release Timer Relay (both DIP switches OFF = \~0–90s dial range; set to \~60s).
  * **PC817 4-Channel Optocoupler Isolation Module** (isolates noisy 12V ignition line from Pi 5's 3.3V GPIO 27; meter output polarity before connecting).
  * **WAGO 221-413** Compact 3-Conductor Lever-Nuts (internal splitters for easy screen upgrades).

### Wiring Schematic

```text
[BATTERY BAY — 48V FULL PACK]
  Full Pack (+) ── Blue Sea 5191 + 30A 58V MRBF ──┬── Reliance 13-030 (48V+ Constant In)
                                                  └── Optional Manual Disconnect Switch (long storage)
  Key Switch (Switched 48V+ ON/RUN) ── 1A–2A 60V+ Inline Fuse ── Reliance 13-030 (48V+ Key In)
  Full Pack (–) ──────────────────────────────────── Reliance 13-030 (Ground –)

[BATTERY BAY — 12V OUTPUTS FROM RELIANCE 13-030]
  12V Constant (+) ── Blue Sea 5065 (10A ATO/ATC) ── Pin 1: Black (tag RED)  ──┐
  Ground (–)       ───────────────────────────────── Pin 2: Green (tag BLK) ──┼─ Ancor 14/3
  12V Switched (+) ── Inline 1A–2A ATO/ATC Fuse   ── Pin 3: White (tag YEL) ──┘  (up roof strut)
                                                                                       │
                                                                          Deutsch DT 3-Pin Plug
                                                                                       │
[DASHBOARD BOX — POWER & SAFE SHUTDOWN]                                                ▼
  Pin 1 (+12V Const) ── HELLA 996152131 Pin 30
  Pin 2 (Ground –)   ── HELLA 996152131 Pin 31  &  PC817 IN(–)  &  Wago GND
  Pin 3 (+12V IGN)   ──┬── HELLA 996152131 Pin 15 (starts ~60s countdown on key-off)
                       └── PC817 Optocoupler CH1 IN(+)  ──[isolated 3.3V]──► Pi 5 GPIO 27 (Pin 13) + GND (Pin 14)

  HELLA 996152131 Pin 87 (Delayed +12V Out)
    └── WAGO 221-413 Splitter
          ├── Apxon #1 (5V/5A USB-C) ──► Raspberry Pi 5
          └── Apxon #2 (5V/5A USB-C) ──► Waveshare 10.1" (or direct 12V screen later)
```

### Safe Shutdown Sequence

1. **Key ON:** Reliance 13-030 outputs +12V Switched on Pin 3 → HELLA relay closes immediately → both Apxon converters power up → Pi 5 cold-boots into the Go dashboard.
2. **Key OFF (`t = 0s`):** +12V Switched drops to 0V; +12V Constant stays live on Pin 1 → PC817 releases **GPIO 27** → HELLA relay starts \~60-second countdown.
3. **Debounce (`t = 3–5s`):** Software daemon verifies **GPIO 27** stays LOW for 3–5 seconds (ignoring brief key bumps) and calls `systemctl poweroff`.
4. **Clean Halt & Cut (`t = 10–15s` → `t = 60s`):** Pi halts cleanly with \~45 seconds to spare; HELLA relay cuts 12V completely to Pi and screen. *(Leave default Pi 5 EEPROM power-off settings alone rather than setting `POWER_OFF_ON_HALT=1` to avoid buck-converter overshoot reboots.)*

---

## 4. Software & OS Configuration Plan

* **OS:** Raspberry Pi OS with **read-only overlay filesystem** enabled in `raspi-config` for belt-and-suspenders SD card protection.
* **GPS:** `gpsd` reading NMEA data from the Columbus V-800 Mark III USB receiver.
* **Networking:** `NetworkManager` (`nmcli`) auto-tethering to iPhone 17 Pro Max hotspot; later expandable to M.2 LTE via `ModemManager`.
* **Application:** Custom touch UI in **Go (`Fyne` or `Gio`)** using relative/DPI-scaled layout sizing (16:10 aspect ratio: 1280×800 now, 1920×1200 later) + offline course/tile caching.
* **Next Step (Ready to Build):** Lightweight Go daemon + `systemd` unit that monitors and debounces **GPIO 27** (Pin 13) for 3–5 seconds and triggers `systemctl poweroff`.