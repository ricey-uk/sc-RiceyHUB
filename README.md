# SC-RiceyHUB — Unified Linux Star Citizen Cockpit Suite

**SC-RiceyHUB** combines a live Star Citizen Glass-Cockpit MFD, Dual VKB Gladiator NXT EVO HOSAS Configurator, live `Game.log` Ops & Refinery Timer Tracker, UEX Corp Commodity/Trade Route Finder, Native KDE Plasma Wayland In-Game Overlay, and Elgato Stream Deck MK.2 (StreamController 1.5+) integration into a **single Go binary**.

## Modules Included

| Module | What It Does |
|---|---|
| **MFD Flight & Systems** (`/mfd.html`) | Live gRPC 4.10/5.0 glass-cockpit PFD, 4-quadrant shields, EICAS, radar, vitals, 17 auto-detecting ship manufacturer themes, FleetYards silhouettes, and touch commands. |
| **VKB HOSAS Studio** (`/joy.html`) | Dual VKB Gladiator NXT EVO SCG Premium (Left Omni Throttle + Right Stick) visual mapper, live Linux `/dev/input/event*` monitor, guided **Verify Physical Buttons** wizard, Star Citizen `layout_*_exported.xml` import/export, response curve graphs, and printable Cheat Sheet. |
| **Unified `/dev/uinput` Virtual Keyboard** | A single Linux kernel virtual keyboard serving **both** MFD/Stream Deck momentary & hold keystrokes AND VKB Pinky Shift (`D1 → Right Alt`) held/toggled modifiers — works natively on Wayland and inside Wine/Proton. |
| **Ops, `Game.log` & Refinery Timers** (`/ops.html`) | Auto-discovers and live-tails Star Citizen's `Game.log` (pilot handle, shard, location, armistice zone, PvP/PvE kills, deaths, ship soft-deaths), fuses gRPC `uecBalance` into live session aUEC/hr + sparkline, tracks persistent Refinery Work-Order countdowns with `READY!` alerts, and includes a Mining & Salvage payout calculator. |
| **UEX Corp Trade Route Finder** (`/ops.html`) | Calculates top profitable Stanton & Pyro buy→sell runs for your ship's SCU and budget. Supports live UEX Corp 2.0 API sync (optional free key from `uexcorp.space/api/apps`) with local caching and a built-in SC 4.x offline fallback. |
| **KDE Plasma Wayland Overlay** (`overlay/sc-ricey-overlay.py`) | Native GTK4 + WebKitGTK 6.0 + `Gtk4LayerShell` (`Layer.OVERLAY`) HUD floating directly above fullscreen Star Citizen: **Mini-HUD** (100% click-through top bar) + **Expanded Drawer** (interactive VKB Cheat Sheet with live button highlights, Refinery timers, Ops feed, and UEX top routes). |
| **Stream Deck MK.2 Plugin** (`streamcontroller/uk_ricey_SCRiceyHUB/`) | Zero-dependency StreamController 1.5+ plugin with live manufacturer-themed switches, gauges, **Session aUEC**, **Combat K/D**, **Refinery Countdown/READY!**, and **Toggle Overlay** (`MINI` / `DRAWER` / `HIDDEN`), plus 3 ready-to-use 15-key starter pages. |

---

## Quick Start

### 1. Build & Run

```bash
go build -ldflags="-s -w" -o sc-riceyhub .

# Test everything without Star Citizen running (10 Hz mock telemetry + simulated Ops/Refinery):
./sc-riceyhub -mock

# Live Star Citizen mode (connects to gRPC 127.0.0.1:2942, tails Game.log, monitors VKB sticks):
./sc-riceyhub

# Live mode + auto-launch the KDE Plasma Wayland in-game overlay:
./sc-riceyhub -overlay
```

Open **`http://127.0.0.1:8080`** on your PC or **`http://<LAN-IP>:8080`** on a Chromebook/tablet.

### 2. Native KDE Plasma Wayland Overlay Setup (Arch / CachyOS)

Install `gtk4-layer-shell` so KWin places the overlay on `Layer.OVERLAY` above fullscreen Star Citizen with true click-through in Mini-HUD mode:

```bash
sudo pacman -S gtk4 webkitgtk-6.0 python-gobject gtk4-layer-shell
```

Run the overlay alongside `sc-riceyhub` (or pass `-overlay` to `./sc-riceyhub`):

```bash
python3 overlay/sc-ricey-overlay.py --url http://127.0.0.1:8080
```

Toggle between **Mini-HUD (click-through)** → **Expanded Drawer (interactive Cheat Sheet / Refinery / UEX)** → **Hidden** using:
- Your **Stream Deck MK.2** (`OVERLAY` button)
- The **HUD** button in the SC-RiceyHUB top bar
- **`Esc`** while the Expanded Drawer is open

### 3. Stream Deck MK.2 (StreamController 1.5+) Setup

```bash
./streamcontroller/install.sh
```

Restart StreamController and select one of the three included 15-key pages:
- **SC-RiceyHUB Flight** (Shields, Hull, Speed, Fuel, **Toggle Overlay**, Power/Flight/Master Mode switches)
- **SC-RiceyHUB Systems** (Altitude, G-Force, Vitals, MISL/HIT lamps, Lights/Doors/Countermeasures/IFCS)
- **SC-RiceyHUB Ops** (**Session aUEC**, **Combat K/D**, **Refinery Countdown**, Master Annunciator, **Toggle Overlay**, plus quick ship controls)

### 4. CLI Flags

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

## License

GPL-3.0 — see [LICENSE](LICENSE).
