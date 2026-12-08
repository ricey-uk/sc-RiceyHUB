"""Glass-cockpit 144x144 Pillow button & telemetry tile renderer for StreamController."""

from __future__ import annotations

import os
from functools import lru_cache
from typing import Any

from PIL import Image, ImageDraw, ImageFont

# Canonical 17 Star Citizen manufacturer themes matching deck.go & web/index.html.
THEMES: dict[str, dict[str, str]] = {
    "aegis":    {"id": "aegis",    "label": "AEGIS",    "bgVoid": "#060b12", "bgCard": "#0b1420", "primary": "#2ec4e8", "secondary": "#4b8cf5", "warn": "#ebb038", "danger": "#e84a3c", "ok": "#38d688", "textMain": "#e4eff5", "textMuted": "#7f96a8"},
    "rsi":      {"id": "rsi",      "label": "RSI",      "bgVoid": "#050914", "bgCard": "#0a1122", "primary": "#7ab3f2", "secondary": "#dde6f2", "warn": "#f0b93c", "danger": "#e6493a", "ok": "#42d4c8", "textMain": "#eaf1fa", "textMuted": "#869ab8"},
    "anvil":    {"id": "anvil",    "label": "ANVIL",    "bgVoid": "#050e09", "bgCard": "#0a1911", "primary": "#33d67d", "secondary": "#4bc0d9", "warn": "#f0b93c", "danger": "#e6493a", "ok": "#47de74", "textMain": "#e6f5ec", "textMuted": "#7fa08e"},
    "crusader": {"id": "crusader", "label": "CRUSADER", "bgVoid": "#090c14", "bgCard": "#121723", "primary": "#e8544d", "secondary": "#e8edf5", "warn": "#edb83b", "danger": "#e63e37", "ok": "#42cfc0", "textMain": "#f0f4fa", "textMuted": "#8c96a8"},
    "drake":    {"id": "drake",    "label": "DRAKE",    "bgVoid": "#0d0d07", "bgCard": "#16160d", "primary": "#ebb038", "secondary": "#55d15c", "warn": "#e68a2e", "danger": "#e34636", "ok": "#55d15c", "textMain": "#f0ecd6", "textMuted": "#9e9878"},
    "origin":   {"id": "origin",   "label": "ORIGIN",   "bgVoid": "#0d111a", "bgCard": "#171d2a", "primary": "#dce6f0", "secondary": "#5e94f5", "warn": "#edc14c", "danger": "#e8514a", "ok": "#42d1b2", "textMain": "#f5f8fc", "textMuted": "#99a4b8"},
    "misc":     {"id": "misc",     "label": "MISC",     "bgVoid": "#0f0b08", "bgCard": "#1a140f", "primary": "#f08535", "secondary": "#80d1e8", "warn": "#f2c63d", "danger": "#e84838", "ok": "#3cd191", "textMain": "#f5ede6", "textMuted": "#9e8e82"},
    "mirai":    {"id": "mirai",    "label": "MIRAI",    "bgVoid": "#0c050d", "bgCard": "#150a17", "primary": "#f24472", "secondary": "#45d4e6", "warn": "#f2c23d", "danger": "#ed3e47", "ok": "#42d9cf", "textMain": "#faf0f5", "textMuted": "#a3859c"},
    "argo":     {"id": "argo",     "label": "ARGO",     "bgVoid": "#0e0b07", "bgCard": "#18130c", "primary": "#f08a24", "secondary": "#f2cf3d", "warn": "#f2d23d", "danger": "#e64735", "ok": "#47cc73", "textMain": "#f7efe4", "textMuted": "#a39480"},
    "cnou":     {"id": "cnou",     "label": "CNOU",     "bgVoid": "#060c10", "bgCard": "#0c151c", "primary": "#3cc7d9", "secondary": "#ebb946", "warn": "#edb83d", "danger": "#e6493a", "ok": "#3cd1a3", "textMain": "#e6f2f5", "textMuted": "#8298a3"},
    "aopoa":    {"id": "aopoa",    "label": "AOPOA",    "bgVoid": "#0a0612", "bgCard": "#130b21", "primary": "#c475f5", "secondary": "#59c4ed", "warn": "#f0c248", "danger": "#eb4949", "ok": "#42d4c2", "textMain": "#f2eafc", "textMuted": "#9b8ab5"},
    "gatac":    {"id": "gatac",    "label": "GATAC",    "bgVoid": "#040e0d", "bgCard": "#091a18", "primary": "#2ed6ba", "secondary": "#ebb842", "warn": "#edb83d", "danger": "#e84a3c", "ok": "#38d9a3", "textMain": "#e8f7f5", "textMuted": "#80a39f"},
    "banu":     {"id": "banu",     "label": "BANU",     "bgVoid": "#0d0a06", "bgCard": "#17120c", "primary": "#ecc654", "secondary": "#54cfb0", "warn": "#ed9a3b", "danger": "#e6493a", "ok": "#4cd1a5", "textMain": "#f5f0e1", "textMuted": "#a1947c"},
    "esperia":  {"id": "esperia",  "label": "ESPERIA",  "bgVoid": "#0d0606", "bgCard": "#170b0b", "primary": "#e83f38", "secondary": "#cfd8e3", "warn": "#eb9e38", "danger": "#eb332e", "ok": "#45ccb8", "textMain": "#f5e8e8", "textMuted": "#9c8080"},
    "kruger":   {"id": "kruger",   "label": "KRUGER",   "bgVoid": "#0b0e12", "bgCard": "#141920", "primary": "#d4dde6", "secondary": "#e0c86e", "warn": "#ebbf4b", "danger": "#e64e40", "ok": "#47ccab", "textMain": "#f2f5f7", "textMuted": "#949ea8"},
    "tumbril":  {"id": "tumbril",  "label": "TUMBRIL",  "bgVoid": "#080d06", "bgCard": "#11190c", "primary": "#89d147", "secondary": "#ebad3d", "warn": "#edb13b", "danger": "#e64a38", "ok": "#7ad457", "textMain": "#edf5e6", "textMuted": "#8c9c82"},
    "greycat":  {"id": "greycat",  "label": "GREYCAT",  "bgVoid": "#0d0d08", "bgCard": "#17170f", "primary": "#f2d63b", "secondary": "#bcc4cf", "warn": "#ed9a34", "danger": "#e64836", "ok": "#47cc78", "textMain": "#f7f5e6", "textMuted": "#9e9c88"},
}

THEME_CHOICES: list[tuple[str, str]] = [("auto", "Auto (Match Ship)")] + [
    (tid, t["label"]) for tid, t in THEMES.items()
]

BUTTON_CATALOG: list[tuple[str, str, str]] = [
    ("ship.power",          "POWER",         "Powerplants"),
    ("ship.engines",        "ENGINES",       "Main Thrusters"),
    ("ship.shields",        "SHIELDS",       "Shield Generators"),
    ("ship.weapons",        "WEAPONS",       "Weapons Bus"),
    ("ship.master_mode",    "SCM / NAV",     "Master Mode"),
    ("ship.landing_gear",   "GEAR",          "Landing Gear"),
    ("ship.vtol",           "VTOL",          "VTOL Thrusters"),
    ("ship.coupled",        "COUPLED",       "IFCS Coupled"),
    ("ship.cruise",         "CRUISE",        "Cruise Control"),
    ("ship.quantum",        "QUANTUM",       "Quantum Drive"),
    ("ship.lights",         "LIGHTS",        "Headlights"),
    ("ship.doors",          "DOORS",         "Exterior Doors"),
    ("ship.door_locks",     "LOCKS",         "Door Locks"),
    ("ship.transform",      "CONFIG",        "Wing / Hull Config"),
    ("ship.ping",           "PING",          "Radar Ping"),
    ("ship.decoy",          "DECOY",         "Countermeasure Decoy"),
    ("ship.noise",          "NOISE",         "Countermeasure Noise"),
    ("ship.esp",            "ESP",           "IFCS ESP"),
    ("ship.gsafe",          "G-SAFE",        "IFCS G-Safe"),
    ("ship.speed_limiter",  "SPD LIM",       "Speed Limiter"),
    ("ship.light_amp",      "LIGHT AMP",     "Night Vision / NVG"),
    ("ship.gimbal",         "GIMBALS",       "Gimbal Lock"),
    ("ship.staggered_fire", "STAGGER",       "Staggered Fire"),
    ("hub.overlay_toggle",  "OVERLAY",       "Toggle Wayland HUD (Mini/Drawer/Hide)"),
]

TILE_CATALOG: list[tuple[str, str]] = [
    ("tile.shields",     "Shields (4-Quadrant)"),
    ("tile.hull",        "Hull Integrity"),
    ("tile.speed",       "Speed / Mode / Boost"),
    ("tile.altitude",    "Altitude & Radar AGL"),
    ("tile.fuel",        "Fuel (H2 & Quantum)"),
    ("tile.gforce",      "G-Force Load"),
    ("tile.annunciator", "Master Annunciator"),
    ("tile.vitals",      "Pilot Vitals (HP/O2/BPM)"),
    ("tile.auec",        "Ops: Session aUEC & /hr"),
    ("tile.combat",      "Ops: Combat K/D & Ships"),
    ("tile.refinery",    "Ops: Refinery Countdown"),
    ("ann.pwr",          "Lamp: PWR"),
    ("ann.wpn",          "Lamp: WPN"),
    ("ann.thr",          "Lamp: THR"),
    ("ann.shld",         "Lamp: SHLD"),
    ("ann.cool",         "Lamp: COOL"),
    ("ann.qdrv",         "Lamp: QDRV"),
    ("ann.radr",         "Lamp: RADR"),
    ("ann.prox",         "Lamp: PROX"),
    ("ann.hit",          "Lamp: HIT"),
    ("ann.misl",         "Lamp: MISL"),
]

SIZE = 144


def hex_to_rgb(h: str, fallback: tuple[int, int, int] = (46, 196, 232)) -> tuple[int, int, int]:
    s = (h or "").strip().lstrip("#")
    if len(s) != 6:
        return fallback
    try:
        return int(s[0:2], 16), int(s[2:4], 16), int(s[4:6], 16)
    except ValueError:
        return fallback


def blend(c1: tuple[int, int, int], c2: tuple[int, int, int], alpha: float) -> tuple[int, int, int]:
    a = max(0.0, min(1.0, alpha))
    return (
        int(c1[0] * (1.0 - a) + c2[0] * a),
        int(c1[1] * (1.0 - a) + c2[1] * a),
        int(c1[2] * (1.0 - a) + c2[2] * a),
    )


def resolve_theme(state: dict[str, Any], override: str = "auto") -> dict[str, str]:
    ov = (override or "auto").lower().strip()
    if ov != "auto" and ov in THEMES:
        return THEMES[ov]
    if isinstance(state.get("theme"), dict) and state["theme"].get("primary"):
        return state["theme"]
    tid = str(state.get("themeId") or "aegis").lower()
    return THEMES.get(tid, THEMES["aegis"])


def _candidate_font_paths(bold: bool) -> list[str]:
    paths: list[str] = []
    # Check common system & Flatpak/matplotlib font directories without importing matplotlib
    fname = "DejaVuSans-Bold.ttf" if bold else "DejaVuSans.ttf"
    for sp in ("/app/lib", "/var/lib/flatpak/app/com.core447.StreamController/current/active/files/lib"):
        if os.path.isdir(sp):
            try:
                for entry in os.listdir(sp):
                    if entry.startswith("python"):
                        cand = os.path.join(sp, entry, "site-packages", "matplotlib", "mpl-data", "fonts", "ttf", fname)
                        if os.path.isfile(cand):
                            paths.append(cand)
            except OSError:
                pass

    if bold:
        paths.extend([
            "/usr/share/fonts/TTF/DejaVuSans-Bold.ttf",
            "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
            "/usr/share/fonts/noto/NotoSans-Bold.ttf",
            "/usr/share/fonts/liberation/LiberationSans-Bold.ttf",
            "/usr/share/fonts/TTF/Roboto-Bold.ttf",
            "/app/bin/StreamController/Assets/Fonts/Roboto-Regular.ttf",
            "/var/lib/flatpak/app/com.core447.StreamController/current/active/files/bin/StreamController/Assets/Fonts/Roboto-Regular.ttf",
        ])
    else:
        paths.extend([
            "/usr/share/fonts/TTF/DejaVuSans.ttf",
            "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
            "/usr/share/fonts/noto/NotoSans-Regular.ttf",
            "/usr/share/fonts/liberation/LiberationSans-Regular.ttf",
            "/app/bin/StreamController/Assets/Fonts/Roboto-Regular.ttf",
            "/var/lib/flatpak/app/com.core447.StreamController/current/active/files/bin/StreamController/Assets/Fonts/Roboto-Regular.ttf",
        ])
    return paths


@lru_cache(maxsize=64)
def get_font(size: int, bold: bool = True) -> ImageFont.FreeTypeFont | ImageFont.ImageFont:
    for p in _candidate_font_paths(bold):
        if os.path.isfile(p):
            try:
                return ImageFont.truetype(p, size)
            except Exception:
                continue
    try:
        return ImageFont.load_default(size=size)
    except TypeError:
        return ImageFont.load_default()


def _text_size(draw: ImageDraw.ImageDraw, text: str, font: Any) -> tuple[int, int]:
    bbox = draw.textbbox((0, 0), text, font=font)
    return bbox[2] - bbox[0], bbox[3] - bbox[1]


def _fit_font(draw: ImageDraw.ImageDraw, text: str, max_w: int, start_size: int, min_size: int = 12, bold: bool = True) -> Any:
    for sz in range(start_size, min_size - 1, -1):
        f = get_font(sz, bold=bold)
        w, _ = _text_size(draw, text, f)
        if w <= max_w:
            return f
    return get_font(min_size, bold=bold)


def _draw_centered(draw: ImageDraw.ImageDraw, text: str, cx: int, cy: int, font: Any, fill: tuple[int, int, int]) -> None:
    draw.text((cx, cy), text, font=font, fill=fill, anchor="mm")


def _draw_cockpit_frame(
    theme: dict[str, str],
    accent: tuple[int, int, int],
    active: bool,
    pressed: bool = False,
    danger_wash: bool = False,
    dimmed: bool = False,
) -> tuple[Image.Image, ImageDraw.ImageDraw]:
    bg_void = hex_to_rgb(theme.get("bgVoid", "#060b12"), (6, 11, 18))
    bg_card = hex_to_rgb(theme.get("bgCard", "#0b1420"), (11, 20, 32))

    if pressed:
        card_fill = blend(bg_card, accent, 0.34)
        border_col = (255, 255, 255)
        border_w = 4
    elif active:
        card_fill = blend(bg_card, accent, 0.22 if danger_wash else 0.16)
        border_col = accent
        border_w = 3
    elif dimmed:
        card_fill = blend(bg_void, bg_card, 0.5)
        border_col = blend(bg_card, (110, 125, 140), 0.28)
        border_w = 2
    else:
        card_fill = bg_card
        border_col = blend(bg_card, accent, 0.32)
        border_w = 2

    img = Image.new("RGB", (SIZE, SIZE), bg_void)
    draw = ImageDraw.Draw(img)

    # Rounded glass-cockpit bezel
    draw.rounded_rectangle((6, 6, SIZE - 7, SIZE - 7), radius=16, fill=card_fill, outline=border_col, width=border_w)

    # Subtle cockpit corner ticks when illuminated
    if active or pressed:
        tick = blend(accent, (255, 255, 255), 0.35)
        m, tlen = 13, 9
        # Top-left, top-right, bottom-left, bottom-right L-brackets
        draw.line([(m, m + tlen), (m, m), (m + tlen, m)], fill=tick, width=2)
        draw.line([(SIZE - 1 - m - tlen, m), (SIZE - 1 - m, m), (SIZE - 1 - m, m + tlen)], fill=tick, width=2)
        draw.line([(m, SIZE - 1 - m - tlen), (m, SIZE - 1 - m), (m + tlen, SIZE - 1 - m)], fill=tick, width=2)
        draw.line([(SIZE - 1 - m - tlen, SIZE - 1 - m), (SIZE - 1 - m, SIZE - 1 - m), (SIZE - 1 - m, SIZE - 1 - m - tlen)], fill=tick, width=2)

    return img, draw


def _tone_color(theme: dict[str, str], tone: str) -> tuple[int, int, int]:
    t = (tone or "primary").lower()
    if t == "secondary":
        return hex_to_rgb(theme.get("secondary", "#4b8cf5"))
    if t == "warn":
        return hex_to_rgb(theme.get("warn", "#ebb038"))
    if t == "danger":
        return hex_to_rgb(theme.get("danger", "#e84a3c"))
    if t == "ok":
        return hex_to_rgb(theme.get("ok", "#38d688"))
    if t == "muted":
        return hex_to_rgb(theme.get("textMuted", "#7f96a8"))
    return hex_to_rgb(theme.get("primary", "#2ec4e8"))


def render_switch_button(
    action_id: str,
    state: dict[str, Any],
    bridge_connected: bool,
    theme_override: str = "auto",
    custom_label: str = "",
    show_keyhint: bool = True,
    pressed: bool = False,
) -> Image.Image:
    theme = resolve_theme(state, theme_override)
    text_main = hex_to_rgb(theme.get("textMain", "#e4eff5"))
    text_muted = hex_to_rgb(theme.get("textMuted", "#7f96a8"))
    bg_void = hex_to_rgb(theme.get("bgVoid", "#060b12"))

    buttons = state.get("buttons") if isinstance(state, dict) else None
    btn = buttons.get(action_id) if isinstance(buttons, dict) else None

    default_title = action_id.replace("ship.", "").replace("_", " ").upper()
    for bid, btitle, _ in BUTTON_CATALOG:
        if bid == action_id:
            default_title = btitle
            break

    title = (custom_label or "").strip().upper() or (str(btn.get("title") or default_title) if isinstance(btn, dict) else default_title)
    sub = str(btn.get("sub") or "--") if isinstance(btn, dict) else "--"
    keyhint = str(btn.get("keyHint") or "") if isinstance(btn, dict) else ""
    tone = str(btn.get("tone") or "primary") if isinstance(btn, dict) else "primary"
    active = bool(btn.get("active")) if isinstance(btn, dict) else False
    standby = bool(btn.get("standby")) if isinstance(btn, dict) else False
    transitioning = bool(btn.get("transitioning")) if isinstance(btn, dict) else False

    if not bridge_connected:
        active = False
        standby = False
        transitioning = False
        sub = "NO LINK"

    if transitioning:
        accent = _tone_color(theme, "warn")
    elif standby:
        accent = hex_to_rgb(theme.get("secondary", "#4b8cf5"))
    else:
        accent = _tone_color(theme, tone)

    img, draw = _draw_cockpit_frame(
        theme=theme,
        accent=accent,
        active=active or transitioning,
        pressed=pressed,
        danger_wash=(tone == "danger" and active),
        dimmed=(not bridge_connected),
    )

    # Top row: LED status bar (left) + optional keyhint pill (right)
    if active or transitioning:
        led_col = accent
    elif standby:
        led_col = blend(accent, bg_void, 0.3)
    else:
        led_col = blend(bg_void, text_muted, 0.35)

    draw.rounded_rectangle((18, 19, 62, 29), radius=5, fill=led_col)
    if active or transitioning:
        # Bright inner core on active LED
        draw.rounded_rectangle((22, 21, 58, 27), radius=3, fill=blend(led_col, (255, 255, 255), 0.45))

    if show_keyhint and keyhint:
        kh_font = _fit_font(draw, keyhint, 58, 14, min_size=10, bold=True)
        kw, kh = _text_size(draw, keyhint, kh_font)
        pill_x1 = SIZE - 17
        pill_x0 = max(68, pill_x1 - kw - 12)
        draw.rounded_rectangle(
            (pill_x0, 15, pill_x1, 33),
            radius=6,
            fill=blend(bg_void, accent, 0.14 if active else 0.06),
            outline=blend(bg_void, text_muted, 0.45),
            width=1,
        )
        _draw_centered(draw, keyhint, (pill_x0 + pill_x1) // 2, 24, kh_font, text_main if active else text_muted)

    # Center title (wrap 2-word labels if wide so letters stay big on 72x72 LCD)
    title_col = (255, 255, 255) if (active or pressed) else (text_main if bridge_connected else text_muted)
    words = title.split()
    if len(words) == 2 and len(title) >= 8:
        line1, line2 = words[0], words[1]
        f1 = _fit_font(draw, line1, 114, 24, min_size=15, bold=True)
        f2 = _fit_font(draw, line2, 114, 24, min_size=15, bold=True)
        sz = min(getattr(f1, "size", 20), getattr(f2, "size", 20))
        font_use = get_font(sz, bold=True)
        _draw_centered(draw, line1, SIZE // 2, 57, font_use, title_col)
        _draw_centered(draw, line2, SIZE // 2, 81, font_use, title_col)
    else:
        t_font = _fit_font(draw, title, 116, 26, min_size=15, bold=True)
        _draw_centered(draw, title, SIZE // 2, 68, t_font, title_col)

    # Bottom status pill
    pill_box = (16, 99, SIZE - 17, 126)
    if active or transitioning:
        if tone in ("warn", "danger") or transitioning:
            pill_fill = accent
            sub_col = (12, 14, 18)
        else:
            pill_fill = blend(bg_void, accent, 0.26)
            sub_col = blend(accent, (255, 255, 255), 0.35)
        draw.rounded_rectangle(pill_box, radius=7, fill=pill_fill, outline=accent, width=1)
    elif standby:
        pill_fill = blend(bg_void, accent, 0.18)
        sub_col = accent
        draw.rounded_rectangle(pill_box, radius=7, fill=pill_fill, outline=blend(bg_void, accent, 0.55), width=1)
    else:
        pill_fill = blend(bg_void, text_muted, 0.12)
        sub_col = text_muted if bridge_connected else _tone_color(theme, "danger")
        draw.rounded_rectangle(pill_box, radius=7, fill=pill_fill, outline=blend(bg_void, text_muted, 0.3), width=1)

    sub_font = _fit_font(draw, sub, 104, 17, min_size=11, bold=True)
    _draw_centered(draw, sub, SIZE // 2, 112, sub_font, sub_col)

    return img


def render_telemetry_tile(
    tile_id: str,
    state: dict[str, Any],
    bridge_connected: bool,
    theme_override: str = "auto",
) -> Image.Image:
    theme = resolve_theme(state, theme_override)
    text_main = hex_to_rgb(theme.get("textMain", "#e4eff5"))
    text_muted = hex_to_rgb(theme.get("textMuted", "#7f96a8"))
    bg_void = hex_to_rgb(theme.get("bgVoid", "#060b12"))

    # Individual glare-shield annunciator lamp (ann.pwr .. ann.misl)
    if tile_id.startswith("ann."):
        return _render_annunciator_lamp(tile_id[4:], state, bridge_connected, theme)

    tiles = state.get("tiles") if isinstance(state, dict) else None
    tile = tiles.get(tile_id) if isinstance(tiles, dict) else None

    if not bridge_connected or not isinstance(tile, dict):
        title = tile_id.replace("tile.", "").upper()
        img, draw = _draw_cockpit_frame(theme, text_muted, active=False, dimmed=True)
        _draw_centered(draw, title, SIZE // 2, 30, get_font(15, bold=True), text_muted)
        _draw_centered(draw, "--", SIZE // 2, 72, get_font(34, bold=True), text_muted)
        _draw_centered(draw, "NO LINK" if not bridge_connected else "STANDBY", SIZE // 2, 112, get_font(15, bold=True), _tone_color(theme, "danger") if not bridge_connected else text_muted)
        return img

    tone = str(tile.get("tone") or "primary")
    accent = _tone_color(theme, tone)
    value = str(tile.get("value") or "--")
    sub = str(tile.get("sub") or "")
    title = str(tile.get("title") or tile_id.replace("tile.", "").upper())

    # Special rich renderers for key cockpit gauges
    if tile_id == "tile.shields":
        return _render_shields_tile(tile, theme, accent, text_main, text_muted, bg_void)
    if tile_id == "tile.fuel":
        h2_off = "OFF" in str(tile.get("value") or "")
        qt_na = "N/A" in str(tile.get("sub") or "")
        return _render_dual_bar_tile(
            "FUEL", "H2", tile.get("pct"), "QT", tile.get("pct2"),
            theme, accent, text_main, text_muted, bg_void,
            fallback1="OFF" if h2_off else "--%",
            fallback2="N/A" if qt_na else "--%",
        )
    if tile_id == "tile.vitals":
        extra = str(tile.get("extra") or "")
        return _render_vitals_tile(tile, extra, theme, accent, text_main, text_muted, bg_void)
    if tile_id == "tile.annunciator":
        return _render_master_annunciator(tile, theme, accent, text_main, text_muted, bg_void)
    if tile_id == "tile.speed":
        return _render_speed_tile(tile, theme, accent, text_main, text_muted, bg_void)
    if tile_id == "tile.refinery":
        return _render_refinery_tile(tile, theme, accent, text_main, text_muted, bg_void)
    if tile_id == "tile.auec":
        return _render_auec_tile(tile, theme, accent, text_main, text_muted, bg_void)
    if tile_id == "tile.combat":
        return _render_combat_tile(tile, theme, accent, text_main, text_muted, bg_void)

    # Standard gauge tile (hull, altitude, gforce)
    is_alert = tone in ("warn", "danger")
    img, draw = _draw_cockpit_frame(theme, accent, active=True, danger_wash=(tone == "danger"))

    _draw_centered(draw, title, SIZE // 2, 26, get_font(15, bold=True), text_muted)
    v_font = _fit_font(draw, value, 116, 36, min_size=18, bold=True)
    _draw_centered(draw, value, SIZE // 2, 66, v_font, accent if is_alert else text_main)

    pct = tile.get("pct")
    if isinstance(pct, (int, float)):
        _draw_bar(draw, 18, 92, SIZE - 19, 102, int(pct), accent, bg_void)
        s_font = _fit_font(draw, sub, 114, 15, min_size=11, bold=True)
        _draw_centered(draw, sub, SIZE // 2, 118, s_font, text_muted)
    else:
        pill_fill = blend(bg_void, accent, 0.25 if is_alert else 0.15)
        draw.rounded_rectangle((16, 98, SIZE - 17, 125), radius=7, fill=pill_fill, outline=accent, width=1)
        s_font = _fit_font(draw, sub, 104, 16, min_size=11, bold=True)
        _draw_centered(draw, sub, SIZE // 2, 111, s_font, accent if is_alert else text_main)

    return img


def _draw_bar(draw: ImageDraw.ImageDraw, x0: int, y0: int, x1: int, y1: int, pct: int, fill: tuple[int, int, int], bg_void: tuple[int, int, int]) -> None:
    p = max(0, min(100, int(pct)))
    draw.rounded_rectangle((x0, y0, x1, y1), radius=4, fill=blend(bg_void, fill, 0.14), outline=blend(bg_void, fill, 0.35), width=1)
    if p > 0:
        w = max(6, int((x1 - x0 - 2) * (p / 100.0)))
        draw.rounded_rectangle((x0 + 1, y0 + 1, min(x1 - 1, x0 + 1 + w), y1 - 1), radius=3, fill=fill)


def _render_shields_tile(
    tile: dict[str, Any],
    theme: dict[str, str],
    accent: tuple[int, int, int],
    text_main: tuple[int, int, int],
    text_muted: tuple[int, int, int],
    bg_void: tuple[int, int, int],
) -> Image.Image:
    img, draw = _draw_cockpit_frame(theme, accent, active=True, danger_wash=(tile.get("tone") == "danger"))

    faces = tile.get("faces")
    if not isinstance(faces, list) or len(faces) < 4:
        pct = int(tile.get("pct") or 0)
        faces = [pct, pct, pct, pct]

    # 4-quadrant shield arcs around center (Fore=top, Stbd=right, Aft=bottom, Port=left)
    arc_box = (20, 20, SIZE - 21, SIZE - 21)
    # Pillow arc angles: 0=3 o'clock, clockwise
    quads = [
        (230, 310, int(faces[0])),  # Fore (top)
        (320, 40,  int(faces[1])),  # Starboard (right)
        (50,  130, int(faces[2])),  # Aft (bottom)
        (140, 220, int(faces[3])),  # Port (left)
    ]
    for start_deg, end_deg, fp in quads:
        draw.arc(arc_box, start=start_deg, end=end_deg, fill=blend(bg_void, text_muted, 0.25), width=9)
        if fp > 0:
            col = _tone_color(theme, "danger" if fp < 25 else ("warn" if fp < 55 else "primary"))
            span = (end_deg - start_deg) % 360
            active_span = max(4, int(span * (max(0, min(100, fp)) / 100.0)))
            mid = (start_deg + span / 2.0) % 360
            a0 = (mid - active_span / 2.0) % 360
            a1 = (mid + active_span / 2.0) % 360
            draw.arc(arc_box, start=a0, end=a1, fill=col, width=9)

    _draw_centered(draw, "SHLD", SIZE // 2, 52, get_font(14, bold=True), text_muted)
    val = str(tile.get("value") or "--%")
    _draw_centered(draw, val, SIZE // 2, 78, _fit_font(draw, val, 74, 28, min_size=16, bold=True), text_main)
    return img


def _render_speed_tile(
    tile: dict[str, Any],
    theme: dict[str, str],
    accent: tuple[int, int, int],
    text_main: tuple[int, int, int],
    text_muted: tuple[int, int, int],
    bg_void: tuple[int, int, int],
) -> Image.Image:
    mode = str(tile.get("extra") or "SCM")
    img, draw = _draw_cockpit_frame(theme, accent, active=True, danger_wash=False)

    draw.text((18, 24), "SPD", font=get_font(14, bold=True), fill=text_muted, anchor="lm")
    # Mode badge top right
    badge_col = _tone_color(theme, "secondary" if mode == "NAV" else ("warn" if mode == "STLTH" else "primary"))
    draw.rounded_rectangle((74, 15, SIZE - 17, 34), radius=6, fill=badge_col)
    _draw_centered(draw, mode, 100, 24, get_font(13, bold=True), (12, 14, 18))

    val = str(tile.get("value") or "--")
    _draw_centered(draw, val, SIZE // 2, 62, _fit_font(draw, val, 114, 38, min_size=22, bold=True), text_main)
    _draw_centered(draw, "m/s", SIZE // 2, 87, get_font(13, bold=True), text_muted)

    pct = tile.get("pct")
    if isinstance(pct, (int, float)):
        bst_col = _tone_color(theme, "warn" if pct < 25 else "primary")
        _draw_bar(draw, 18, 100, SIZE - 19, 111, int(pct), bst_col, bg_void)
        _draw_centered(draw, f"BST {int(pct)}%", SIZE // 2, 123, get_font(12, bold=True), text_muted)
    return img


def _render_dual_bar_tile(
    title: str,
    lbl1: str,
    pct1: Any,
    lbl2: str,
    pct2: Any,
    theme: dict[str, str],
    accent: tuple[int, int, int],
    text_main: tuple[int, int, int],
    text_muted: tuple[int, int, int],
    bg_void: tuple[int, int, int],
    fallback1: str = "--%",
    fallback2: str = "--%",
) -> Image.Image:
    img, draw = _draw_cockpit_frame(theme, accent, active=True)
    _draw_centered(draw, title, SIZE // 2, 24, get_font(15, bold=True), text_muted)

    c1 = _tone_color(theme, "danger" if isinstance(pct1, (int, float)) and pct1 < 15 else ("warn" if isinstance(pct1, (int, float)) and pct1 < 30 else "primary"))
    c2 = hex_to_rgb(theme.get("secondary", "#4b8cf5"))
    if isinstance(pct2, (int, float)) and pct2 < 15:
        c2 = _tone_color(theme, "danger")
    elif isinstance(pct2, (int, float)) and pct2 < 30:
        c2 = _tone_color(theme, "warn")

    p1_txt = f"{int(pct1)}%" if isinstance(pct1, (int, float)) else fallback1
    p2_txt = f"{int(pct2)}%" if isinstance(pct2, (int, float)) else fallback2

    draw.text((18, 46), lbl1, font=get_font(15, bold=True), fill=text_muted, anchor="lm")
    draw.text((SIZE - 18, 46), p1_txt, font=get_font(17, bold=True), fill=text_main, anchor="rm")
    _draw_bar(draw, 18, 58, SIZE - 19, 72, int(pct1 or 0), c1, bg_void)

    draw.text((18, 92), lbl2, font=get_font(15, bold=True), fill=text_muted, anchor="lm")
    draw.text((SIZE - 18, 92), p2_txt, font=get_font(17, bold=True), fill=text_main, anchor="rm")
    _draw_bar(draw, 18, 104, SIZE - 19, 118, int(pct2 or 0), c2, bg_void)

    return img


def _render_vitals_tile(
    tile: dict[str, Any],
    atmo: str,
    theme: dict[str, str],
    accent: tuple[int, int, int],
    text_main: tuple[int, int, int],
    text_muted: tuple[int, int, int],
    bg_void: tuple[int, int, int],
) -> Image.Image:
    hp = tile.get("pct")
    o2 = tile.get("pct2")
    hazard = atmo == "VACUUM" or tile.get("tone") == "danger"
    img, draw = _draw_cockpit_frame(theme, accent, active=True, danger_wash=hazard)

    draw.text((18, 24), "VITALS", font=get_font(14, bold=True), fill=text_muted, anchor="lm")
    atmo_col = _tone_color(theme, "danger" if atmo == "VACUUM" else "ok")
    draw.rounded_rectangle((82, 15, SIZE - 16, 33), radius=6, fill=blend(bg_void, atmo_col, 0.25), outline=atmo_col, width=1)
    _draw_centered(draw, "VAC" if atmo == "VACUUM" else "O2 OK", 105, 24, get_font(11, bold=True), atmo_col)

    hp_col = _tone_color(theme, "danger" if isinstance(hp, (int, float)) and hp < 35 else ("warn" if isinstance(hp, (int, float)) and hp < 70 else "ok"))
    o2_col = _tone_color(theme, "danger" if isinstance(o2, (int, float)) and o2 < 25 else "primary")

    draw.text((18, 48), "HP", font=get_font(14, bold=True), fill=text_muted, anchor="lm")
    draw.text((SIZE - 18, 48), f"{int(hp)}%" if isinstance(hp, (int, float)) else "--%", font=get_font(16, bold=True), fill=text_main, anchor="rm")
    _draw_bar(draw, 18, 59, SIZE - 19, 70, int(hp or 0), hp_col, bg_void)

    draw.text((18, 86), "O2", font=get_font(14, bold=True), fill=text_muted, anchor="lm")
    draw.text((SIZE - 18, 86), f"{int(o2)}%" if isinstance(o2, (int, float)) else "--%", font=get_font(16, bold=True), fill=text_main, anchor="rm")
    _draw_bar(draw, 18, 97, SIZE - 19, 108, int(o2 or 0), o2_col, bg_void)

    sub = str(tile.get("sub") or "")
    bpm = sub.split("•")[-1].strip() if "•" in sub else sub
    _draw_centered(draw, bpm, SIZE // 2, 123, get_font(14, bold=True), text_main)
    return img


def _render_master_annunciator(
    tile: dict[str, Any],
    theme: dict[str, str],
    accent: tuple[int, int, int],
    text_main: tuple[int, int, int],
    text_muted: tuple[int, int, int],
    bg_void: tuple[int, int, int],
) -> Image.Image:
    tone = str(tile.get("tone") or "muted")
    is_critical = tone == "danger"
    is_warn = tone == "warn"
    img, draw = _draw_cockpit_frame(theme, accent, active=(tone != "muted"), danger_wash=is_critical)

    if is_critical or is_warn:
        draw.rounded_rectangle((11, 11, SIZE - 12, SIZE - 12), radius=12, outline=accent, width=3)

    _draw_centered(draw, "MASTER", SIZE // 2, 28, get_font(14, bold=True), text_muted)

    val = str(tile.get("value") or "STANDBY")
    v_font = _fit_font(draw, val, 110, 24, min_size=14, bold=True)
    _draw_centered(draw, val, SIZE // 2, 68, v_font, accent if (is_critical or is_warn or tone == "ok") else text_muted)

    sub = str(tile.get("sub") or "")
    pill_fill = accent if (is_critical or is_warn) else blend(bg_void, accent, 0.2)
    pill_text = (12, 14, 18) if (is_critical or is_warn) else accent
    draw.rounded_rectangle((18, 98, SIZE - 19, 124), radius=7, fill=pill_fill, outline=accent, width=1)
    _draw_centered(draw, sub, SIZE // 2, 111, _fit_font(draw, sub, 98, 15, min_size=11, bold=True), pill_text)
    return img


def _render_auec_tile(
    tile: dict[str, Any],
    theme: dict[str, str],
    accent: tuple[int, int, int],
    text_main: tuple[int, int, int],
    text_muted: tuple[int, int, int],
    bg_void: tuple[int, int, int],
) -> Image.Image:
    img, draw = _draw_cockpit_frame(theme, accent, active=True)
    _draw_centered(draw, "SESSION aUEC", SIZE // 2, 24, get_font(12, bold=True), text_muted)
    val = str(tile.get("value") or "+0")
    _draw_centered(draw, val, SIZE // 2, 64, _fit_font(draw, val, 118, 34, min_size=18, bold=True), accent)
    sub = str(tile.get("sub") or "0/hr")
    pill_fill = blend(bg_void, accent, 0.16)
    draw.rounded_rectangle((14, 96, SIZE - 15, 124), radius=7, fill=pill_fill, outline=accent, width=1)
    _draw_centered(draw, sub, SIZE // 2, 110, _fit_font(draw, sub, 108, 13, min_size=10, bold=True), text_main)
    return img


def _render_combat_tile(
    tile: dict[str, Any],
    theme: dict[str, str],
    accent: tuple[int, int, int],
    text_main: tuple[int, int, int],
    text_muted: tuple[int, int, int],
    bg_void: tuple[int, int, int],
) -> Image.Image:
    tone = str(tile.get("tone") or "ok")
    img, draw = _draw_cockpit_frame(theme, accent, active=True, danger_wash=(tone == "danger"))
    _draw_centered(draw, "COMBAT K/D", SIZE // 2, 24, get_font(12, bold=True), text_muted)
    val = str(tile.get("value") or "0K / 0D")
    _draw_centered(draw, val, SIZE // 2, 64, _fit_font(draw, val, 118, 30, min_size=16, bold=True), text_main)
    sub = str(tile.get("sub") or "CLEAR")
    pill_fill = blend(bg_void, accent, 0.22)
    draw.rounded_rectangle((14, 96, SIZE - 15, 124), radius=7, fill=pill_fill, outline=accent, width=1)
    _draw_centered(draw, sub, SIZE // 2, 110, _fit_font(draw, sub, 108, 13, min_size=10, bold=True), accent)
    return img


def _render_refinery_tile(
    tile: dict[str, Any],
    theme: dict[str, str],
    accent: tuple[int, int, int],
    text_main: tuple[int, int, int],
    text_muted: tuple[int, int, int],
    bg_void: tuple[int, int, int],
) -> Image.Image:
    flashing = bool(tile.get("flashing"))
    img, draw = _draw_cockpit_frame(theme, accent, active=(tile.get("tone") != "muted"))
    if flashing:
        draw.rounded_rectangle((11, 11, SIZE - 12, SIZE - 12), radius=12, fill=blend(bg_void, accent, 0.25), outline=accent, width=4)
    _draw_centered(draw, "REFINERY", SIZE // 2, 24, get_font(13, bold=True), text_muted if not flashing else accent)
    val = str(tile.get("value") or "NONE")
    _draw_centered(draw, val, SIZE // 2, 62, _fit_font(draw, val, 116, 28, min_size=16, bold=True), accent if flashing else text_main)
    pct = tile.get("pct")
    sub = str(tile.get("sub") or "0 JOBS")
    if isinstance(pct, (int, float)) and not flashing:
        _draw_bar(draw, 16, 88, SIZE - 17, 100, int(pct), accent, bg_void)
        _draw_centered(draw, sub, SIZE // 2, 116, _fit_font(draw, sub, 114, 13, min_size=10, bold=True), text_muted)
    else:
        pill_fill = accent if flashing else blend(bg_void, accent, 0.16)
        pill_fg = (10, 14, 18) if flashing else text_muted
        draw.rounded_rectangle((14, 96, SIZE - 15, 124), radius=7, fill=pill_fill, outline=accent, width=1)
        _draw_centered(draw, sub, SIZE // 2, 110, _fit_font(draw, sub, 108, 13, min_size=10, bold=True), pill_fg)
    return img


def _render_annunciator_lamp(
    lamp_key: str,
    state: dict[str, Any],
    bridge_connected: bool,
    theme: dict[str, str],
) -> Image.Image:
    anns = state.get("annunciators") if isinstance(state, dict) else None
    lamp_state = str(anns.get(lamp_key, "off")) if (bridge_connected and isinstance(anns, dict)) else "off"
    label = lamp_key.upper()
    text_muted = hex_to_rgb(theme.get("textMuted", "#7f96a8"))
    bg_void = hex_to_rgb(theme.get("bgVoid", "#060b12"))

    if not bridge_connected:
        img, draw = _draw_cockpit_frame(theme, text_muted, active=False, dimmed=True)
        _draw_centered(draw, label, SIZE // 2, 62, get_font(30, bold=True), text_muted)
        _draw_centered(draw, "NO LINK", SIZE // 2, 108, get_font(14, bold=True), _tone_color(theme, "danger"))
        return img

    if "major" in lamp_state:
        col = _tone_color(theme, "danger")
        status_txt = "ALERT" if "flashing" in lamp_state else "FAULT"
        img, draw = _draw_cockpit_frame(theme, col, active=True, danger_wash=True)
        draw.rounded_rectangle((12, 12, SIZE - 13, SIZE - 13), radius=12, fill=blend(bg_void, col, 0.35), outline=col, width=4)
        _draw_centered(draw, label, SIZE // 2, 58, get_font(34, bold=True), (255, 255, 255))
        draw.rounded_rectangle((22, 96, SIZE - 23, 124), radius=7, fill=col)
        _draw_centered(draw, status_txt, SIZE // 2, 110, get_font(16, bold=True), (12, 14, 18))
        return img

    if "minor" in lamp_state:
        col = _tone_color(theme, "warn")
        status_txt = "WARN!" if "flashing" in lamp_state else "WARN"
        img, draw = _draw_cockpit_frame(theme, col, active=True)
        draw.rounded_rectangle((12, 12, SIZE - 13, SIZE - 13), radius=12, outline=col, width=3)
        _draw_centered(draw, label, SIZE // 2, 58, get_font(34, bold=True), col)
        draw.rounded_rectangle((22, 96, SIZE - 23, 124), radius=7, fill=col)
        _draw_centered(draw, status_txt, SIZE // 2, 110, get_font(16, bold=True), (12, 14, 18))
        return img

    if lamp_state == "nominal":
        col = _tone_color(theme, "ok")
        img, draw = _draw_cockpit_frame(theme, col, active=True)
        _draw_centered(draw, label, SIZE // 2, 58, get_font(34, bold=True), col)
        draw.rounded_rectangle((22, 96, SIZE - 23, 124), radius=7, fill=blend(bg_void, col, 0.2), outline=col, width=1)
        _draw_centered(draw, "NOMINAL", SIZE // 2, 110, get_font(15, bold=True), col)
        return img

    img, draw = _draw_cockpit_frame(theme, text_muted, active=False)
    _draw_centered(draw, label, SIZE // 2, 62, get_font(32, bold=True), text_muted)
    _draw_centered(draw, "OFF", SIZE // 2, 108, get_font(15, bold=True), blend(bg_void, text_muted, 0.6))
    return img


def render_native_action_button(
    action_name: str,
    label: str,
    hold_ms: int,
    state: dict[str, Any],
    bridge_connected: bool,
    theme_override: str = "auto",
    pressed: bool = False,
) -> Image.Image:
    theme = resolve_theme(state, theme_override)
    accent = _tone_color(theme, "primary")
    ok_col = _tone_color(theme, "ok")
    text_main = hex_to_rgb(theme.get("textMain", "#e4eff5"))
    text_muted = hex_to_rgb(theme.get("textMuted", "#7f96a8"))
    bg_void = hex_to_rgb(theme.get("bgVoid", "#060b12"))

    native_ready = bool(bridge_connected and state.get("nativeActions50"))
    img, draw = _draw_cockpit_frame(theme, accent, active=native_ready, pressed=pressed, dimmed=(not bridge_connected))

    # Top badges: "5.0" pill left + availability dot right
    draw.rounded_rectangle((17, 16, 60, 34), radius=6, fill=blend(bg_void, accent, 0.24), outline=accent, width=1)
    _draw_centered(draw, "5.0", 38, 25, get_font(13, bold=True), accent)

    dot_col = ok_col if native_ready else (text_muted if bridge_connected else _tone_color(theme, "danger"))
    draw.ellipse((SIZE - 30, 19, SIZE - 18, 31), fill=dot_col)

    display_title = (label or "").strip().upper() or (action_name.replace("v_", "").replace("_", " ").upper() if action_name else "SC 5.0")
    words = display_title.split()
    if len(words) >= 2 and len(display_title) >= 9:
        mid = len(words) // 2
        l1, l2 = " ".join(words[:mid]), " ".join(words[mid:])
        f1 = _fit_font(draw, l1, 114, 22, min_size=13, bold=True)
        f2 = _fit_font(draw, l2, 114, 22, min_size=13, bold=True)
        sz = min(getattr(f1, "size", 18), getattr(f2, "size", 18))
        font_use = get_font(sz, bold=True)
        _draw_centered(draw, l1, SIZE // 2, 57, font_use, text_main if bridge_connected else text_muted)
        _draw_centered(draw, l2, SIZE // 2, 81, font_use, text_main if bridge_connected else text_muted)
    else:
        _draw_centered(draw, display_title, SIZE // 2, 68, _fit_font(draw, display_title, 114, 24, min_size=13, bold=True), text_main if bridge_connected else text_muted)

    if not bridge_connected:
        sub = "NO LINK"
        sub_col = _tone_color(theme, "danger")
    elif not action_name:
        sub = "SET ACTION"
        sub_col = _tone_color(theme, "warn")
    elif native_ready:
        sub = f"HOLD {hold_ms}ms" if hold_ms > 0 else "READY"
        sub_col = ok_col
    else:
        sub = "5.0 ONLY"
        sub_col = text_muted

    draw.rounded_rectangle((16, 99, SIZE - 17, 126), radius=7, fill=blend(bg_void, sub_col, 0.16), outline=blend(bg_void, sub_col, 0.55), width=1)
    _draw_centered(draw, sub, SIZE // 2, 112, _fit_font(draw, sub, 102, 15, min_size=11, bold=True), sub_col)
    return img
