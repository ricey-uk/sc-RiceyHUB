# SC-RiceyHUB — Unified Linux Star Citizen Cockpit Suite

**SC-RiceyHUB** is a single-binary Linux companion cockpit suite for **Star Citizen (4.10 LIVE & 5.0 PTU)** combining a live Glass-Cockpit MFD, Dual VKB Gladiator NXT EVO HOSAS Configurator, live `Game.log` Ops & Refinery Timer Tracker, UEX Corp 2.0 Commodity/Trade Route Finder, Native KDE Plasma Wayland In-Game Overlay, and Elgato Stream Deck MK.2 (StreamController 1.5+) integration.

![SC-RiceyHUB Glass-Cockpit MFD](docs/screenshots/hub-mfd.png)

---

## Highlights & Modules

| Module | What It Does |
|---|---|
| **Glass-Cockpit MFD** (`/mfd.html`) | Live Star Citizen 4.10/5.0 gRPC PFD, 4-quadrant shields, EICAS, radar, vitals, 17 auto-detecting manufacturer themes, FleetYards ship silhouettes, and touch commands. |
| **VKB HOSAS Studio** (`/joy.html`) | Dual VKB Gladiator NXT EVO SCG Premium (Left Omni Throttle + Right Stick) visual mapper, live Linux `/dev/input/event*` monitor, guided **Verify Physical Buttons** wizard, Star Citizen `layout_*_exported.xml` import/export, response curve editor, and printable Cheat Sheet. |
| **Unified `/dev/uinput` Virtual Keyboard** | A single kernel-level virtual keyboard serving **both** MFD/Stream Deck keystrokes and VKB Pinky Shift (`D1 → Right Alt`) held/toggled modifiers — works natively on Wayland and inside Wine/Proton with zero `xdotool`/`ydotool` dependencies. |
| **Ops, `Game.log` & Refinery Timers** (`/ops.html`) | Auto-discovers and live-tails Star Citizen's `Game.log` (pilot handle, shard, location, armistice zone, PvP/PvE kills, deaths, ship soft-deaths), fuses gRPC `uecBalance` into live session aUEC/hr + sparkline, tracks persistent Refinery Work-Order countdowns with `READY!` alerts, and includes a Mining & Salvage payout calculator. |
| **UEX Corp 2.0 Trade Finder** (`/ops.html`) | Live syncs 2,500+ UEX Corp 2.0 terminal quotes (with local cache + offline SC 4.x fallback) and ranks top buy→sell hauling runs by ship SCU, budget, star system (`Stanton` / `Pyro` / `All`), and optional Vice/Illegal filter. |
| **KDE Plasma Wayland Overlay** (`overlay/sc-ricey-overlay.py`) | Native GTK4 + WebKitGTK 6.0 + `Gtk4LayerShell` (`Layer.OVERLAY`) HUD floating directly above Borderless Star Citizen: **Mini-HUD** (100% click-through top bar) + **Expanded Drawer** (interactive VKB Cheat Sheet with live stick highlights, Refinery timers, Ops feed, and UEX top routes). |
| **Stream Deck MK.2 Plugin** (`streamcontroller/uk_ricey_SCRiceyHUB/`) | Zero-dependency StreamController 1.5+ plugin with live manufacturer-themed switches, telemetry gauges, **Session aUEC**, **Combat K/D**, **Refinery Countdown / READY!**, and **Toggle Overlay**, plus 3 starter 15-key pages. |

---

## Screenshots

### Ops Console, `Game.log` Feed & Refinery Countdown Timers
![SC-RiceyHUB Ops & Refinery](docs/screenshots/hub-ops.png)

### UEX Corp 2.0 Live Commodity & Hauling Route Finder
![SC-RiceyHUB UEX Trade Route Finder](docs/screenshots/hub-trade.png)

### Dual VKB Gladiator NXT EVO HOSAS Studio
![SC-RiceyHUB VKB HOSAS Studio](docs/screenshots/hub-hosas.png)

### Elgato Stream Deck MK.2 (StreamController 1.5+ Ops & Telemetry Page)
![SC-RiceyHUB Stream Deck MK.2](docs/screenshots/streamdeck-ops.png)

---

## Quick Start

### 1. Build & Run

```bash
go build -ldflags="-s -w" -o sc-riceyhub .

# Try everything without Star Citizen running (10 Hz mock telemetry + simulated Ops/Refinery):
./sc-riceyhub -mock

# Live Star Citizen mode (gRPC 127.0.0.1:2942 + Game.log tailer + VKB sticks):
./sc-riceyhub

# Live mode + auto-launch the native KDE Plasma Wayland in-game overlay:
./sc-riceyhub -overlay
```

Open **`http://127.0.0.1:8080`** locally, or **`http://<LAN-IP>:8080`** on a Chromebook/tablet.

### 2. Native KDE Plasma Wayland In-Game Overlay (Arch / CachyOS)

Install `gtk4-layer-shell` so KWin composites the transparent HUD on `Layer.OVERLAY` above Borderless Star Citizen with full click-through in Mini-HUD mode:

```bash
sudo pacman -S gtk4 webkitgtk-6.0 python-gobject gtk4-layer-shell
```

Run automatically with `./sc-riceyhub -overlay` (or separately via `python3 overlay/sc-ricey-overlay.py --url http://127.0.0.1:8080`). On multi-monitor setups, the overlay pins to your primary `(0,0)` display by default, or pass `-overlay-monitor DP-2` / `--monitor DP-2`.

Cycle **`MINI HUD` (click-through) → `DRAWER` (interactive Cheat Sheet / Refinery / UEX) → `HIDDEN`** using:
- Your **Stream Deck MK.2** (`OVERLAY` key)
- The **HUD** button in the SC-RiceyHUB top bar
- **`Esc`** while the Expanded Drawer is open

### 3. Stream Deck MK.2 (StreamController 1.5+) Setup

```bash
./streamcontroller/install.sh
```

Restart StreamController and select one of the three included 15-key pages:
- **SC-RiceyHUB Flight** — Shields, Hull, Speed, Fuel, **Toggle Overlay**, Power/Flight/Master Mode switches
- **SC-RiceyHUB Systems** — Altitude, G-Force, Vitals, MISL/HIT lamps, Lights/Doors/Countermeasures/IFCS
- **SC-RiceyHUB Ops** — **Session aUEC**, **Combat K/D**, **Refinery Countdown**, Master Annunciator, **Toggle Overlay**, and quick ship switches

### 4. Linux Permissions (`/dev/uinput` & VKB Sticks)

For live virtual keyboard keystrokes and `/dev/input/event*` VKB monitoring without `sudo`, ensure your user is in the `input` group with udev write access to `/dev/uinput`:

```bash
sudo usermod -aG input "$USER"
echo 'KERNEL=="uinput", GROUP="input", MODE="0660"' | sudo tee /etc/udev/rules.d/99-uinput.rules
sudo udevadm control --reload-rules && sudo udevadm trigger
```

---

## CLI Flags

| Flag | Default | Description |
|---|---|---|
| `-listen` | `0.0.0.0:8080` | HTTP & WebSocket server bind address |
| `-target` | `127.0.0.1:2942` | Star Citizen gRPC telemetry endpoint |
| `-mock` | `false` | Full 6-frame simulated telemetry + mock Ops/Refinery data |
| `-input` | `auto` | Unified `/dev/uinput` backend (`auto`, `uinput`, `dry-run`) |
| `-gamelog` | *(auto-detect)* | Explicit path to Star Citizen `Game.log` |
| `-profile` | `data/hosas.local.json` | Saved VKB HOSAS profile JSON |
| `-refinery` | `data/refinery.local.json` | Persistent refinery work orders JSON |
| `-uex-key` | `$UEX_API_KEY` | Optional UEX Corp 2.0 API key (can also be saved in the UI) |
| `-overlay` | `false` | Auto-launch `overlay/sc-ricey-overlay.py` |
| `-overlay-monitor` | *(primary)* | Wayland monitor connector for the overlay (e.g. `DP-1`, `DP-2`) |

## License

GPL-3.0 — see [LICENSE](LICENSE).
