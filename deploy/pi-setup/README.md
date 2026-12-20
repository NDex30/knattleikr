# Raspberry Pi 5 Deployment Guide (Knattleikr)

This guide sets up **Raspberry Pi OS Lite (64-bit)** as a dedicated, crash-resilient golf cart kiosk with `gpsd`, `cage` + Chromium WebGL, a persistent writable data partition, and read-only root `overlayfs`.

---

## 1. Cross-Compile Binaries on macOS

```bash
cd /Users/nicholaspoindexter/projects/knattleikr
make build-pi
```

This produces two static `linux/arm64` binaries:
* `bin/knattleikr-linux-arm64` (main server + embedded frontend)
* `bin/knattleikr-powerd-linux-arm64` (optional GPIO 27 ignition shutdown daemon)

---

## 2. Raspberry Pi OS Setup (Starter Kit Desktop *or* Fresh Lite)

### Option A: Pre-loaded Starter Kit SD Card (Raspberry Pi OS Desktop — No Re-Flash Needed)
1. Boot the Pi and connect it to your home Wi-Fi.
2. Open a terminal (or **Preferences → Raspberry Pi Configuration**) and run `sudo raspi-config`:
   * **System Options → Hostname:** set to `knattleikr` (enables `knattleikr.local` on your Wi-Fi)
   * **Interface Options → SSH:** Enable
   * **System Options → Boot / Auto Login:** Ensure **Desktop Autologin** is enabled
   * **Display Options → Screen Blanking:** Disable (keeps the golf screen awake during a round!)
3. `install.sh` automatically detects Pi OS Desktop and installs `/etc/xdg/autostart/knattleikr-kiosk.desktop` so Chromium launches Knattleikr fullscreen automatically on boot (press `Alt+F4` if you ever plug in a keyboard and want the desktop back).

### Option B: Fresh SD Card (Raspberry Pi OS Lite 64-bit)
1. Use **Raspberry Pi Imager** to write **Raspberry Pi OS Lite (64-bit)** onto a high-endurance microSD card (32 GB+).
2. In Imager OS Customization: enable **SSH**, set hostname `knattleikr`, and pre-configure Wi-Fi.
3. `install.sh` automatically detects Pi OS Lite and sets up the headless `cage` Wayland kiosk on `tty1`.

---

## 3. Recommended Split-Partition Storage (Before Enabling Read-Only Root)

To combine **read-only `overlayfs`** crash safety with **persistent offline maps and course edits**, create a small writable data partition mounted at `/var/lib/knattleikr`:

1. Shrink the root `ext4` partition slightly (or reserve ~4–8 GB at the end of the SD card) and format the 3rd partition as `ext4` labeled `KNATTLEIKR_DATA`.
2. Add an `/etc/fstab` mount using its UUID with `noatime`:
   ```text
   LABEL=KNATTLEIKR_DATA  /var/lib/knattleikr  ext4  defaults,noatime,nofail  0  2
   ```
3. Mount it (`sudo mount -a`) before running `install.sh`.

*(If you're still bench-testing before finalizing the cart install, you can skip partitioning and leave `overlayfs` disabled until everything is verified.)*

---

## 4. Install Knattleikr & System Services

Copy the repo (or `bin/` + `deploy/`) to the Pi and run the installer:

```bash
rsync -av --exclude 'web/node_modules' --exclude 'data' ./ pi@knattleikr.local:~/knattleikr/
ssh pi@knattleikr.local "cd ~/knattleikr && sudo ./deploy/pi-setup/install.sh"
```

Optionally copy your pre-cached home course (`data/knattleikr.db`), tile cache (`data/tiles.db`), and any **Texas TxGIO 6-inch `.mbtiles`** archive (`data/mbtiles/*.mbtiles`) directly into `/var/lib/knattleikr/`:

```bash
rsync -av ./data/ pi@knattleikr.local:/var/lib/knattleikr/
ssh pi@knattleikr.local "sudo chown -R knattleikr:knattleikr /var/lib/knattleikr"
```

---

## 5. Verify GNSS (`gpsd`) & Optional Phone Hotspot

* **Verify USB GNSS receiver (Columbus V-800 Mark III):**
  ```bash
  cgps -s
  ```
  *(Without physical GPS hardware—e.g. inside a Debian `arm64` OrbStack VM—you can test the real `gpsd` protocol end-to-end using `gpsfake -c 1 your_track.nmea`.)*
* **Configure iPhone hotspot auto-connect (`NetworkManager`):**
  ```bash
  sudo nmcli dev wifi connect "Your-iPhone-Hotspot" password "your-password"
  sudo nmcli connection modify "Your-iPhone-Hotspot" connection.autoconnect yes
  ```

---

## 6. Bench-Test Optional GPIO 27 Safe Shutdown (`knattleikr-powerd`)

Only after wiring the PC817 optocoupler + HELLA 60s delay relay (see [hardware spec](../../docs/ez-go-txt-golf-cart-pi-5-dashboard-spec.md)):

1. Test polarity safely without shutting off the Pi:
   ```bash
   sudo /var/lib/knattleikr/bin/knattleikr-powerd -dry-run
   ```
2. Turn cart key ON → verify log prints `ignition ON detected; armed for key-off shutdown`.
3. Turn cart key OFF → verify log prints `DRY RUN: would execute systemctl poweroff now` after 4 seconds. *(If polarity is inverted on your optocoupler board, pass `-active-high=false` in `knattleikr-powerd.service`.)*
4. Enable permanently:
   ```bash
   sudo systemctl enable --now knattleikr-powerd
   ```

---

## 7. Automatic Wi-Fi OTA Updates (GitHub Releases)

Every push to `main` automatically runs tests, cross-compiles the Pi 5 `linux/arm64` binaries via GitHub Actions (`.github/workflows/release-pi.yml`), and publishes them to the rolling **`pi-latest`** GitHub Release with SHA-256 checksums.

`install.sh` automatically enables `knattleikr-updater.timer` (checks 90s after boot and every 30 min while online). Because live binaries live in `/var/lib/knattleikr/bin/`, OTA updates survive read-only `overlayfs` reboots and the kiosk browser reloads itself automatically whenever a new build swaps in.

Configure `/var/lib/knattleikr/updater.env` on the Pi (`sudo nano /var/lib/knattleikr/updater.env`):
* **If `NDex30/knattleikr` is private:** Create a **Fine-Grained Personal Access Token** in GitHub (*Settings → Developer settings → Personal access tokens → Fine-grained tokens*) scoped **only** to `NDex30/knattleikr` with **`Contents: Read-only`**, and set `KNATTLEIKR_GITHUB_TOKEN="github_pat_..."`. *(Leave blank if the repo is public.)*
* **Home Wi-Fi guard (recommended):** Set `KNATTLEIKR_ALLOWED_SSID="YourHomeWiFi"` so the Pi only auto-updates in your garage and never restarts mid-round on a phone hotspot.
* **Manual check / view logs:**
  ```bash
  sudo systemctl start knattleikr-updater.service
  journalctl -u knattleikr-updater.service -n 30 --no-pager
  ```

---

## 8. Lock Down Root Filesystem (Final Step)

Once everything boots straight into the fullscreen golf dashboard cleanly:

```bash
sudo raspi-config
# Performance Options -> Overlay File System -> Enable overlay FS (keep /boot read-only)
```

Reboot—the OS root is now immune to sudden power cuts while `/var/lib/knattleikr` stays writable for course updates and pin overrides.
