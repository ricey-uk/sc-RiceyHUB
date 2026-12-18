"""StreamController 1.5 ActionCore implementations for SC-RiceyHUB Ops & Overlay."""

from __future__ import annotations

import json
import threading
import time
from typing import Any

import gi

gi.require_version("Gtk", "4.0")
gi.require_version("Adw", "1")
from gi.repository import Adw, GLib, Gtk
from loguru import logger as log

from src.backend.DeckManagement.InputIdentifier import Input
from src.backend.PluginManager.ActionCore import ActionCore
from src.backend.PluginManager.EventAssigner import EventAssigner

from .renderer import (
    OPS_TILE_CATALOG,
    THEME_CHOICES,
    render_ops_tile,
    render_overlay_button,
)


def _effective_theme_override(plugin_base: Any, action_theme: str) -> str:
    act = (action_theme or "auto").strip().lower()
    if act and act != "auto":
        return act
    if hasattr(plugin_base, "get_default_theme"):
        return plugin_base.get_default_theme()
    return "auto"


class _SCRiceyBaseAction(ActionCore):
    """Shared lifecycle, WebSocket subscription, and coalesced GLib redraw logic."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.has_configuration = True
        self._subscribed = False
        self._render_lock = threading.Lock()
        self._render_pending = False
        self._last_signature: str | None = None
        self._pressed_until: float = 0.0

    def on_ready(self):
        if not self._subscribed and hasattr(self.plugin_base, "bridge"):
            self._subscribed = True
            self.plugin_base.bridge.subscribe(self._on_bridge_update)
        self._render_if_needed(force=True)

    def on_update(self):
        self._render_if_needed(force=True)

    def on_tick(self):
        if self._pressed_until > 0 and time.monotonic() >= self._pressed_until:
            self._pressed_until = 0.0
            self._schedule_render(force=True)
        elif self._last_signature is None and self.on_ready_called:
            self._schedule_render(force=True)

    def on_remove(self):
        self._unsubscribe()

    def on_removed_from_cache(self):
        self._unsubscribe()
        super().on_removed_from_cache()

    def _unsubscribe(self):
        if self._subscribed and hasattr(self.plugin_base, "bridge"):
            self._subscribed = False
            self.plugin_base.bridge.unsubscribe(self._on_bridge_update)

    def _on_bridge_update(self, _state: dict[str, Any], _connected: bool):
        self._schedule_render(force=False)

    def _schedule_render(self, force: bool = False):
        if force:
            self._last_signature = None
        with self._render_lock:
            if self._render_pending:
                return
            self._render_pending = True
        GLib.idle_add(self._idle_render)

    def _idle_render(self):
        with self._render_lock:
            self._render_pending = False
        self._render_if_needed(force=False)
        return False

    def _is_pressed(self) -> bool:
        return self._pressed_until > time.monotonic()

    def _flash_pressed(self, duration: float = 0.18):
        self._pressed_until = time.monotonic() + duration
        self._schedule_render(force=True)
        GLib.timeout_add(int(duration * 1000) + 25, self._clear_press_flash)

    def _clear_press_flash(self):
        if self._pressed_until > 0 and time.monotonic() >= self._pressed_until:
            self._pressed_until = 0.0
            self._render_if_needed(force=True)
        return False

    def _compute_render(self, state: dict[str, Any], connected: bool) -> tuple[str, Any]:
        raise NotImplementedError

    def _render_if_needed(self, force: bool = False):
        if not getattr(self, "on_ready_called", False):
            return
        try:
            if not self.get_is_present():
                return
            state, connected = self.plugin_base.bridge.get_snapshot()
            sig, img = self._compute_render(state, connected)
            if not force and sig == self._last_signature:
                return
            self._last_signature = sig
            self.set_media(image=img, size=1.0, update=True)
        except Warning:
            pass
        except Exception as exc:
            log.debug(f"[SC-RiceyHUB] Render skipped for {self.action_id}: {exc}")

    def _build_theme_row(self, settings: dict[str, Any]) -> Adw.ComboRow:
        row = Adw.ComboRow(title="Cockpit Theme", subtitle="Match ship manufacturer or override")
        labels = [label for _, label in THEME_CHOICES]
        row.set_model(Gtk.StringList.new(labels))
        cur = str(settings.get("theme") or "auto").lower()
        idx = 0
        for i, (tid, _) in enumerate(THEME_CHOICES):
            if tid == cur:
                idx = i
                break
        row.set_selected(idx)

        def on_changed(combo, _param):
            pos = combo.get_selected()
            if 0 <= pos < len(THEME_CHOICES):
                st = self.get_settings()
                st["theme"] = THEME_CHOICES[pos][0]
                self.set_settings(st)
                self._schedule_render(force=True)

        row.connect("notify::selected", on_changed)
        return row


class OverlayToggleAction(_SCRiceyBaseAction):
    """Cycles the SC-RiceyHUB KDE Plasma Wayland HUD overlay (Mini HUD -> Drawer -> Hidden)."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.add_event_assigner(
            EventAssigner(
                id="toggle",
                ui_label="Cycle Overlay Mode",
                default_events=[Input.Key.Events.DOWN],
                callback=self._on_press,
            )
        )

    def _on_press(self, _data=None):
        self._flash_pressed()
        self.plugin_base.bridge.send_command("hub.overlay_toggle", cmd_type="command")

    def _compute_render(self, state: dict[str, Any], connected: bool):
        settings = self.get_settings()
        theme_ov = _effective_theme_override(self.plugin_base, str(settings.get("theme") or "auto"))
        custom_label = str(settings.get("custom_label") or "")
        pressed = self._is_pressed()

        btn_state = (state.get("buttons") or {}).get("hub.overlay_toggle") if isinstance(state, dict) else None
        theme_id = state.get("themeId") if isinstance(state, dict) else "aegis"
        sig_obj = {
            "c": connected,
            "t": theme_ov if theme_ov != "auto" else theme_id,
            "l": custom_label,
            "p": pressed,
            "b": btn_state,
        }
        sig = json.dumps(sig_obj, sort_keys=True)
        if sig == self._last_signature:
            return sig, None

        img = render_overlay_button(
            state=state,
            bridge_connected=connected,
            theme_override=theme_ov,
            custom_label=custom_label,
            pressed=pressed,
        )
        return sig, img

    def get_config_rows(self) -> list[Adw.PreferencesRow]:
        settings = self.get_settings()
        rows: list[Adw.PreferencesRow] = []

        label_row = Adw.EntryRow(title="Custom Label (Optional)")
        label_row.set_text(str(settings.get("custom_label") or ""))

        def on_label_changed(entry):
            st = self.get_settings()
            st["custom_label"] = entry.get_text()
            self.set_settings(st)
            self._schedule_render(force=True)

        label_row.connect("changed", on_label_changed)
        rows.append(label_row)
        rows.append(self._build_theme_row(settings))
        return rows


class OpsTileAction(_SCRiceyBaseAction):
    """Read-only live SC-RiceyHUB Ops readout (Session aUEC/hr, Combat K/D, or Refinery countdown)."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.allow_event_configuration = False

    def _compute_render(self, state: dict[str, Any], connected: bool):
        settings = self.get_settings()
        tile_id = str(settings.get("tile") or "tile.auec")
        if tile_id not in {tid for tid, _ in OPS_TILE_CATALOG}:
            tile_id = "tile.auec"
        theme_ov = _effective_theme_override(self.plugin_base, str(settings.get("theme") or "auto"))
        theme_id = state.get("themeId") if isinstance(state, dict) else "aegis"
        data_val = (state.get("tiles") or {}).get(tile_id) if isinstance(state, dict) else None

        sig_obj = {
            "c": connected,
            "id": tile_id,
            "t": theme_ov if theme_ov != "auto" else theme_id,
            "d": data_val,
        }
        sig = json.dumps(sig_obj, sort_keys=True)
        if sig == self._last_signature:
            return sig, None

        img = render_ops_tile(
            tile_id=tile_id,
            state=state,
            bridge_connected=connected,
            theme_override=theme_ov,
        )
        return sig, img

    def get_config_rows(self) -> list[Adw.PreferencesRow]:
        settings = self.get_settings()
        rows: list[Adw.PreferencesRow] = []

        tile_row = Adw.ComboRow(title="HUB Ops Readout", subtitle="Live Game.log & Refinery state from sc-riceyhub")
        labels = [label for _, label in OPS_TILE_CATALOG]
        tile_row.set_model(Gtk.StringList.new(labels))
        cur_tile = str(settings.get("tile") or "tile.auec")
        sel_idx = 0
        for i, (tid, _) in enumerate(OPS_TILE_CATALOG):
            if tid == cur_tile:
                sel_idx = i
                break
        tile_row.set_selected(sel_idx)

        def on_tile_changed(combo, _param):
            pos = combo.get_selected()
            if 0 <= pos < len(OPS_TILE_CATALOG):
                st = self.get_settings()
                st["tile"] = OPS_TILE_CATALOG[pos][0]
                self.set_settings(st)
                self._schedule_render(force=True)

        tile_row.connect("notify::selected", on_tile_changed)
        rows.append(tile_row)
        rows.append(self._build_theme_row(settings))
        return rows
