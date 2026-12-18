"""Glass-cockpit 144x144 Pillow renderer for SC-RiceyHUB Ops & Overlay StreamController keys."""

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

OPS_TILE_CATALOG: list[tuple[str, str]] = [
    ("tile.auec",     "Session aUEC & /hr"),
    ("tile.combat",   "Combat K/D & Ships"),
    ("tile.refinery", "Refinery Countdown / READY!"),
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
    draw.rounded_rectangle((6, 6, SIZE - 7, SIZE - 7), radius=16, fill=card_fill, outline=border_col, width=border_w)

    if active or pressed:
        tick = blend(accent, (255, 255, 255), 0.35)
        m, tlen = 13, 9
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


def _draw_bar(draw: ImageDraw.ImageDraw, x0: int, y0: int, x1: int, y1: int, pct: int, fill: tuple[int, int, int], bg_void: tuple[int, int, int]) -> None:
    p = max(0, min(100, int(pct)))
    draw.rounded_rectangle((x0, y0, x1, y1), radius=4, fill=blend(bg_void, fill, 0.14), outline=blend(bg_void, fill, 0.35), width=1)
    if p > 0:
        w = max(6, int((x1 - x0 - 2) * (p / 100.0)))
        draw.rounded_rectangle((x0 + 1, y0 + 1, min(x1 - 1, x0 + 1 + w), y1 - 1), radius=3, fill=fill)


def render_overlay_button(
    state: dict[str, Any],
    bridge_connected: bool,
    theme_override: str = "auto",
    custom_label: str = "",
    pressed: bool = False,
) -> Image.Image:
    theme = resolve_theme(state, theme_override)
    text_main = hex_to_rgb(theme.get("textMain", "#e4eff5"))
    text_muted = hex_to_rgb(theme.get("textMuted", "#7f96a8"))
    bg_void = hex_to_rgb(theme.get("bgVoid", "#060b12"))

    buttons = state.get("buttons") if isinstance(state, dict) else None
    btn = buttons.get("hub.overlay_toggle") if isinstance(buttons, dict) else None

    title = (custom_label or "").strip().upper() or "OVERLAY"
    sub = str(btn.get("sub") or "MINI HUD") if isinstance(btn, dict) else "MINI HUD"
    active = bool(btn.get("active")) if isinstance(btn, dict) else False
    standby = bool(btn.get("standby")) if isinstance(btn, dict) else False

    if not bridge_connected:
        active = False
        standby = False
        sub = "NO LINK"

    accent = hex_to_rgb(theme.get("secondary", "#4b8cf5")) if standby else _tone_color(theme, "primary")

    img, draw = _draw_cockpit_frame(
        theme=theme,
        accent=accent,
        active=active,
        pressed=pressed,
        dimmed=(not bridge_connected),
    )

    # Top row: LED status bar + HUB pill
    if active:
        led_col = accent
    elif standby:
        led_col = blend(accent, bg_void, 0.3)
    else:
        led_col = blend(bg_void, text_muted, 0.35)

    draw.rounded_rectangle((18, 19, 62, 29), radius=5, fill=led_col)
    if active:
        draw.rounded_rectangle((22, 21, 58, 27), radius=3, fill=blend(led_col, (255, 255, 255), 0.45))

    draw.rounded_rectangle(
        (SIZE - 60, 15, SIZE - 17, 33),
        radius=6,
        fill=blend(bg_void, accent, 0.14 if active else 0.06),
        outline=blend(bg_void, text_muted, 0.45),
        width=1,
    )
    _draw_centered(draw, "HUD", SIZE - 38, 24, get_font(12, bold=True), text_main if active else text_muted)

    # Center title
    title_col = (255, 255, 255) if (active or pressed) else (text_main if bridge_connected else text_muted)
    _draw_centered(draw, title, SIZE // 2, 68, _fit_font(draw, title, 116, 26, min_size=15, bold=True), title_col)

    # Bottom status pill
    pill_box = (16, 99, SIZE - 17, 126)
    if active:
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

    _draw_centered(draw, sub, SIZE // 2, 112, _fit_font(draw, sub, 104, 17, min_size=11, bold=True), sub_col)
    return img


def render_ops_tile(
    tile_id: str,
    state: dict[str, Any],
    bridge_connected: bool,
    theme_override: str = "auto",
) -> Image.Image:
    theme = resolve_theme(state, theme_override)
    text_main = hex_to_rgb(theme.get("textMain", "#e4eff5"))
    text_muted = hex_to_rgb(theme.get("textMuted", "#7f96a8"))
    bg_void = hex_to_rgb(theme.get("bgVoid", "#060b12"))

    tiles = state.get("tiles") if isinstance(state, dict) else None
    tile = tiles.get(tile_id) if isinstance(tiles, dict) else None

    if not bridge_connected or not isinstance(tile, dict):
        title = tile_id.replace("tile.", "").upper()
        img, draw = _draw_cockpit_frame(theme, text_muted, active=False, dimmed=True)
        _draw_centered(draw, title, SIZE // 2, 30, get_font(15, bold=True), text_muted)
        _draw_centered(draw, "--", SIZE // 2, 72, get_font(34, bold=True), text_muted)
        _draw_centered(
            draw,
            "NO LINK" if not bridge_connected else "STANDBY",
            SIZE // 2,
            112,
            get_font(15, bold=True),
            _tone_color(theme, "danger") if not bridge_connected else text_muted,
        )
        return img

    tone = str(tile.get("tone") or "primary")
    accent = _tone_color(theme, tone)

    if tile_id == "tile.refinery":
        return _render_refinery_tile(tile, theme, accent, text_main, text_muted, bg_void)
    if tile_id == "tile.combat":
        return _render_combat_tile(tile, theme, accent, text_main, text_muted, bg_void)
    return _render_auec_tile(tile, theme, accent, text_main, text_muted, bg_void)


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
