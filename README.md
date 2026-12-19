# SC-RiceyHUB — Unified Linux Star Citizen Cockpit Suite

**SC-RiceyHUB** is a single-binary, Linux-native companion cockpit suite for **Star Citizen 5.0**. It unites a left-hand ergonomic **Glass-Cockpit MFD**, **Desktop GPWS Voice & Avionics Audio**, **Mining/Salvage RS Signature Decoder**, **Auto-SCU UEX 2.0 Trade Route Finder**, **Live `Game.log` Ops & Refinery Timers**, **Dual VKB Gladiator NXT EVO HOSAS Studio**, a **Native KDE Plasma Wayland In-Game Overlay**, and a lightweight **StreamController 1.5+ Ops & Overlay** companion plugin (designed to pair with **[SC-RiceyStreamDeck](https://github.com/ricey-uk/sc-RiceyStreamDeck)**) into one lightweight Go server.

![SC-RiceyHUB Glass-Cockpit MFD](docs/screenshots/hub-mfd.png)

---

## Key Features

### Glass-Cockpit MFD (`/mfd.html`)
- **Live Star Citizen 5.0 gRPC Telemetry & Native Actions:** Connects directly to Star Citizen 5.0's local gRPC feed (`127.0.0.1:2942`) with automatic `attributes.xml` passphrase discovery (`authorization: Bearer <passphrase>`), full 5.0 schema (`FrameHeader`, `GameFrame`, `VehicleQuantumTravel`, `ActorLocation`, `ActorOperatorMode`, `ActorContract`, `crime_stat`, `player_name`), and native **`TriggerGameAction`** dispatch for MFD cockpit switches (with `/dev/uinput` fallback for non-allowlisted binds like Cruise/Decoy/Noise).
- **Left-Hand Ergonomic Switchboard (with 1-Tap L/R Flip):** Designed for a touchscreen Chromebook/tablet behind your keyboard — Cockpit Switchboard & MFD tabs sit on the **left** above your left hand, with an unobstructed **Primary Flight Display (PFD)** and glareshield annunciators on the **right**. Includes a persistent `⇄ L-HAND / R-HAND` toggle (`?hand=left|right`).
- **Bottom-Up Reach Hierarchy:** Urgent combat & navigation switches (`DECOY`, `PING`, `SCM MODE`, `QUANTUM`) sit along the bottom edge closest to your fingertips, `FLIGHT CONTROL` (`GEAR`, `VTOL`, `COUPLED`, `CRUISE`) in the lower-mid row, `UTILITY & ACCESS` above, and critical `POWER & ARMAMENT` safely along the top edge to prevent accidental taps.
- **Multi-Ship & Multi-Vehicle Support:** Handles **1-face bubble**, **2-face Fore/Aft**, and **4-face quadrant** shield layouts; recognizes **Ground**, **Gravlev**, and **Boat** vehicles cleanly; displays real 5.0 **`VehicleQuantumTravel`** states (`OFF` → `READY` → `SPOOLED` → `JUMPING` → `COOLDOWN`) and **SCM/NAV/STLTH Master Mode** indicators; and auto-switches between **17 manufacturer themes** with cached top-down **FleetYards** ship silhouettes.
- **Auto-Page Context Switching (`AUTO`):** Automatically switches the MFD to **`VITALS & ENV`** when you exit your ship on foot or EVA, and snaps back to **`FLIGHT`** when you sit back in the pilot seat.

### Linux Desktop GPWS Voice & Avionics Audio (`audio.go`)
- **Works Directly on Your Linux Desktop:** Plays through **PipeWire (`pw-play`)**, PulseAudio (`paplay`), or ALSA (`aplay`) straight to your gaming headset — even when your Chromebook or second screen is turned off.
- **GPWS Approach & Landing Callouts:** Edge-triggered Radar AGL descent countdown (**500, 300, 200, 100, 50, 30, 20, 10 m**), **`CHECK GEAR`**, **`SINK RATE`**, **`PULL UP!`**, and **`TOUCHDOWN`** (automatically suppressed on ground/gravlev vehicles).
- **Combat, System & Ops Alerts:** State-transition callouts for **`QUANTUM SPOOLED`**, **`MISSILE ALERT`**, **`SHIELDS CRITICAL`**, **`HULL CRITICAL`**, **`HYDROGEN FUEL LOW`**, **`OXYGEN LOW`**, **`OVER G`**, **`REFINERY ORDER READY`**, and **Armistice Zone** transitions.
- **Layered Audio Backends:**
  1. Custom `.wav`/`.ogg`/`.mp3` sound pack overrides in `./sounds/`
  2. **Piper** offline neural TTS (auto-discovers `.onnx` voice models in `./voices/` or `~/.local/share/piper/`, caching synthesized clips in `audio-cache/`)
  3. **`espeak-ng` / `espeak` / `spd-say`** offline fallback
  4. **Built-in pure-Go PCM WAV synthesizer** (authentic avionics chimes, caution tones, and klaxons with zero external dependencies)
- **Live Controls & Test Bench:** Toggle categories, adjust desktop volume, enable optional local Chromebook tactile tap clicks, and preview any callout via the **`AUDIO`** popover in the MFD header.

### Mining & Salvage RS Signature Decoder + Auto-SCU Trade Sync (`scanner.go`, `ships.go`, `uex.go`)
- **Touchscreen RS Ping Decoder:** Chromebook-friendly numpad & preset chips in **OPS & TRADE → MINING & SALVAGE** (plus a quick inline decoder inside the Wayland Overlay drawer). Decodes exact multiples (1×–30×) and near-matches across:
  - **Salvage Panels** (`2000` base — RMC hull panels)
  - **ROC / Hand Gemstones** (`620` base — Hadanite/Aphorite/Dolivine/Janalite)
  - **Ores** (`3170` Quantainium, `3185` Stileron, `3200` Savrilium, `3370` Ouratite, `3385` Riccite, `3540` Beryl, `3555` Taranite, `3570` Borase, `3585` Gold, `3600` Bexalite, `3825` Laranite)
  - **Space Asteroids** (`1700`–`1900` C/S/P/M/Q/E-Type) & **Planetary Deposits** (`1730`–`1950` Shale/Felsic/Obsidian/Quartzite/Granite/Igneous)
  - Enriches every match with live **UEX Corp 2.0** sell prices, estimated cluster SCU/aUEC, and one-tap **`→ Calc`** transfer to the Payout Calculator.
- **Auto-SCU & Live Wallet Trade Sync:** Automatically resolves your currently piloted ship's cargo/ore/salvage capacity (instant built-in database + cached **FleetYards** API fallback) and syncs it to both the **UEX Trade Route Finder** and the **Wayland Overlay**, with a one-tap **`Use Wallet`** budget button and terminal demand capping.

### Ops Console, `Game.log` Tailer & Refinery Timers (`ops.go`)
- Auto-discovers and live-tails Star Citizen's `Game.log` (with inode rotation detection) to track pilot handle, server shard, location, armistice status, PvP/PvE kills, deaths, and vehicle destructions.
- Fuses live gRPC `uecBalance` into session aUEC delta, **aUEC/hr**, and an interactive sparkline.
- Tracks persistent **Refinery Work-Order countdowns** (`data/refinery.local.json`) with pulsing **`READY!`** alerts mirrored across the Hub header, Wayland Overlay, Desktop Audio, and Stream Deck MK.2.

### Dual VKB Gladiator NXT EVO HOSAS Studio & Unified `/dev/uinput` (`joy_*.go`, `input_linux.go`)
- Visual dual-stick configurator for **VKB Gladiator NXT EVO SCG Premium** (Left Omni Throttle + Right Stick) with live Linux `/dev/input/event*` button/axis monitor, guided **Verify Physical Buttons** wizard, Star Citizen `layout_*_exported.xml` import/export, response curve editor, and printable Cheat Sheet.
- **Unified Kernel `/dev/uinput` Virtual Keyboard:** Drives both MFD/Stream Deck keystrokes and VKB Pinky Shift (`D1 → Right Alt`) held/toggled modifiers with lock-separated low-latency modifier handling — works natively on Wayland and inside Wine/Proton with zero `xdotool`/`ydotool` dependencies.

### Native KDE Plasma Wayland Overlay & Stream Deck MK.2
- **KDE Plasma Wayland Overlay** (`overlay/sc-ricey-overlay.py`): Native GTK4 + WebKitGTK 6.0 + `Gtk4LayerShell` (`Layer.OVERLAY`) floating directly above Borderless Star Citizen — click-through **Mini-HUD** top bar + interactive **Expanded Drawer** (live VKB HOSAS Cheat Sheet, Refinery Timers, `Game.log` Feed, Quick RS Decoder, and Auto-SCU UEX Top Routes).
- **Stream Deck MK.2 — Ops & Overlay Companion** (`streamcontroller/uk_ricey_SCRiceyHUB/`): Zero-dependency StreamController 1.5+ plugin dedicated to HUB-only controls: **Toggle Wayland Overlay**, **Session aUEC/hr**, **Combat K/D**, and **Refinery Countdown / `READY!`** alerts.
- **Native Star Citizen Ship Instruments & Switches — [SC-RiceyStreamDeck](https://github.com/ricey-uk/sc-RiceyStreamDeck):** For full native Star Citizen gauges, annunciators, flight instruments, state toggles, and 7 auto-switching MK.2 pages, use the companion **[SC-RiceyStreamDeck](https://github.com/ricey-uk/sc-RiceyStreamDeck)** plugin (kept in its own repository to keep licenses cleanly separated). StreamController lets you mix `SC-RiceyHUB` Ops/Overlay keys directly onto any `SC-RiceyStreamDeck` page.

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

Requires **Go 1.27+** (see `go.mod`) (`sudo pacman -S go` on Arch/CachyOS).

```bash
go build -ldflags="-s -w" -o sc-riceyhub .

# Try everything without Star Citizen running (10 Hz mock telemetry + simulated Ops/Refinery):
./sc-riceyhub -mock

# Live Star Citizen mode (gRPC 127.0.0.1:2942 + Game.log tailer + VKB sticks + Desktop Audio):
./sc-riceyhub

# Live mode + auto-launch the native KDE Plasma Wayland in-game overlay on a specific monitor:
./sc-riceyhub -overlay -overlay-monitor DP-1
```

Open **`http://127.0.0.1:8080`** locally. For a Chromebook or tablet, open the `http://<LAN-IP>:8080/?token=...` URL printed at startup. The first visit stores the token in a cookie, so you only need the long URL once per device. See [Network access](#network-access).

### 2. Desktop GPWS Voice Setup (Optional)

Built-in synthesized avionics chimes and klaxons work out of the box on any PipeWire/PulseAudio desktop (`pw-play` / `paplay`). To enable **spoken GPWS voice callouts**:

- **Option A — Neural Ship-Computer Voice (Recommended):** Install `piper` / `piper-tts` and drop any Piper `.onnx` + `.onnx.json` voice model (e.g. `en_GB-alan-low.onnx` or `en_GB-alba-medium.onnx`) into `./voices/` (or pass `-voice-model /path/to/voice.onnx`).
- **Option B — Instant Offline TTS:** `sudo pacman -S espeak-ng`
- **Option C — Custom Sound Pack:** Drop `.wav` / `.ogg` / `.mp3` clips into `./sounds/` named by callout ID (e.g. `gpws_500.wav`, `check_gear.wav`, `sink_rate.wav`, `pull_up.wav`, `quantum_spooled.wav`, `missile_alert.wav`, `refinery_ready.wav`).

### 3. Native KDE Plasma Wayland In-Game Overlay (Arch / CachyOS)

```bash
sudo pacman -S gtk4 webkitgtk-6.0 python-gobject gtk4-layer-shell
```

Run automatically with `./sc-riceyhub -overlay` (or standalone via `python3 overlay/sc-ricey-overlay.py --url http://127.0.0.1:8080 --monitor DP-1`).

Cycle **`MINI HUD` (click-through) → `DRAWER` (interactive) → `HIDDEN`** via:
- Your **Stream Deck MK.2** (`OVERLAY` key)
- The **HUD** button in the SC-RiceyHUB top bar
- **`Esc`** while the Expanded Drawer is open

### 4. Stream Deck MK.2 (StreamController 1.5+) Setup

For **native Star Citizen ship gauges, flight instruments, switches, and 7 auto-switching MK.2 pages**, install the standalone companion plugin **[SC-RiceyStreamDeck](https://github.com/ricey-uk/sc-RiceyStreamDeck)**.

To add the **HUB-exclusive Ops & Wayland Overlay keys** (`OVERLAY` toggle, **Session aUEC/hr**, **Combat K/D**, and **Refinery Countdown / `READY!`**), install the lightweight companion plugin included here:

```bash
./streamcontroller/install.sh
```

Restart StreamController to load **`SC-RiceyHUB Ops & Overlay`** (`SC-RiceyHUB Ops.json`), or drag its **Wayland Overlay Toggle** and **HUB Ops Tile** actions directly onto any **`SC-RiceyStreamDeck`** page.

### 5. Linux Desktop Launcher & Shortcut Icon (Optional)

Install the bundled SC-RiceyHUB icon (`assets/icons/sc-riceyhub.{png,svg}`) and application menu launcher (with right-click actions for **Wayland Overlay**, **Demo / Mock Mode**, and **Open Web Cockpit**):

```bash
./desktop/install-desktop.sh
# Add --desktop to also create a clickable ~/Desktop/SC-RiceyHUB.desktop shortcut:
./desktop/install-desktop.sh --desktop
```

### 6. Linux Permissions (`/dev/uinput` & VKB Sticks)

For live virtual keyboard keystrokes and `/dev/input/event*` VKB monitoring without `sudo`:

```bash
sudo usermod -aG input "$USER"
echo 'KERNEL=="uinput", GROUP="input", MODE="0660"' | sudo tee /etc/udev/rules.d/99-uinput.rules
sudo udevadm control --reload-rules && sudo udevadm trigger
```

*(Log out and back in after adding yourself to the `input` group.)*

---

## CLI Flags

| Flag | Default | Description |
|---|---|---|
| `-listen` | `0.0.0.0:8080` | HTTP & WebSocket server bind address |
| `-target` | `127.0.0.1:2942` | Star Citizen 5.0 gRPC telemetry endpoint |
| `-passphrase` | `$SC_TELEMETRY_PASSPHRASE` | Star Citizen 5.0 telemetry passphrase (auto-discovered from `attributes.xml` if empty) |
| `-game-dir` | `$SC_GAME_DIR` | Optional Star Citizen install or Wine prefix directory for passphrase discovery |
| `-proto` | *(embedded)* | Optional path to a custom `sc_telemetry_v1.proto` file |
| `-reflect` | `false` | Use gRPC server reflection instead of embedded `.proto` |
| `-mock` | `false` | Full 6-frame simulated telemetry + mock Ops/Refinery data |
| `-input` | `auto` | Unified `/dev/uinput` backend (`auto`, `uinput`, `dry-run`) |
| `-audio` | `true` | Enable Linux desktop GPWS voice & cockpit audio alerts |
| `-voice-model` | *(auto-detect)* | Optional path to a Piper `.onnx` neural voice model |
| `-audio-cache` | `audio-cache` | Directory for cached synthesized tones and TTS callouts |
| `-gamelog` | *(auto-detect)* | Explicit path to Star Citizen `Game.log` |
| `-profile` | `data/hosas.local.json` | Saved VKB HOSAS profile JSON |
| `-refinery` | `data/refinery.local.json` | Persistent refinery work orders JSON |
| `-uex-key` | `$UEX_API_KEY` | Optional UEX Corp 2.0 API key (can also be saved in the UI) |
| `-token` | `$SC_HUB_TOKEN` | Shared token for non-loopback clients (default: generated) |
| `-token-file` | `data/token.local.json` | Where the generated token is stored |
| `-no-auth` | `false` | Turn the LAN token check off (Host/Origin checks stay on) |
| `-allow-host` | *(none)* | Extra `Host` names clients may use, comma-separated |
| `-keymap` | `keymap.json` | MFD touch / Stream Deck keymap |
| `-settings` | `data/settings.local.json` | Local settings (saved UEX key) |
| `-service` | `sc.game.telemetry.v1.GameTelemetryService` | gRPC service name |
| `-method` | `TelemetryStream` | gRPC server-streaming method name |
| `-cache-dir` | `ship-cache` | Cached ship silhouettes |
| `-uex-cache` | `uex-cache` | Cached UEX commodity prices |
| `-overlay` | `false` | Auto-launch `overlay/sc-ricey-overlay.py` |
| `-overlay-monitor` | *(primary)* | Wayland monitor connector for the overlay (e.g. `DP-1`, `DP-2`) |

---

## Network access

The server can press keys on your PC through `/dev/uinput`, so it does not trust every request.

- **Loopback** (`127.0.0.1`) clients are trusted. This covers the overlay, the StreamController plugin and your local browser.
- **Other machines** need the access token. It is generated on first run and saved to `data/token.local.json` (mode `0600`). Set your own with `-token` or `SC_HUB_TOKEN`. Pass it as `?token=...` (stored in a cookie), an `X-Hub-Token` header, or `Authorization: Bearer ...`.
- **Web pages on other sites** cannot drive the Hub even if you have it open: requests whose `Origin` differs from the `Host` they were sent to are refused, and so are unknown `Host` names. If you reach the Hub by a hostname rather than an IP (for example `cockpit.local`), add it with `-allow-host`.
- The token travels over plain HTTP, so only use this on a network you trust. To keep the Hub off the LAN entirely, run with `-listen 127.0.0.1:8080`.
- `-no-auth` turns the token check off. The Host and Origin checks stay on.
- The HOSAS "save XML to disk" button only writes into an existing Star Citizen `.../Controls/Mappings` folder.

## Testing & Verification

```bash
go vet ./...
go test -race -v ./...
go test -bench=BenchmarkBroadcastTelemetry -benchmem ./...
```

---

## Contributors & Acknowledgements

### Maintainer
- **[@ricey-uk](https://github.com/ricey-uk)** — Creator & primary maintainer

Contributions, bug reports, ship profile additions, and pull requests are welcome! Please open an issue or PR on [GitHub](https://github.com/ricey-uk/sc-RiceyHUB).

### Community APIs & Inspiration
- **[FleetYards.net](https://fleetyards.net/)** — Public ship silhouettes & vessel specifications API
- **[UEX Corp](https://uexcorp.space/)** — Live Star Citizen 2.0 commodity & terminal pricing API
- **[StreamController](https://github.com/StreamController/StreamController)** — Open-source Linux Elgato Stream Deck host
- **[Piper TTS](https://github.com/rhasspy/piper)** — Fast, local offline neural text-to-speech
- **Star Citizen Linux Users Group (LUG)** & community telemetry projects (such as `pinadesignjp/sc-telemetry`, `SCLogMate`, `StarLogs`, and `ScanCompanion`) for sharing ideas and ecosystem knowledge.

---

## Disclaimers

- **Unofficial Community Project:** SC-RiceyHUB is an independent, fan-made Star Citizen community tool and is **not** affiliated with, endorsed by, or sponsored by **Cloud Imperium Games (CIG)** or **Roberts Space Industries (RSI)**. *Star Citizen*, ship names, manufacturer names, and related marks are trademarks or registered trademarks of Cloud Imperium Rights LLC / Cloud Imperium Rights Ltd.
- **Anti-Cheat (EAC) Safety:** SC-RiceyHUB does **not** read, hook, patch, or inject into Star Citizen's process memory or game files. It interacts strictly through sanctioned out-of-process interfaces: Star Citizen's local gRPC telemetry stream (`127.0.0.1:2942`), read-only tailing of plaintext `Game.log`, and standard Linux `evdev`/`uinput` input events. Use of any third-party companion software remains at your own discretion.
- **No Warranty:** This software is provided **"AS IS"**, without warranty of any kind, under the terms of the GNU General Public License v3.0. Telemetry fields, ship cargo capacities, and radar signature values may change between Star Citizen Alpha/PTU patches.

---

## License

Licensed under the **GNU General Public License v3.0 (GPL-3.0)** — see [LICENSE](LICENSE) for full details.
