"""StreamController 1.5 ActionCore implementations for SC-Ricey MFD."""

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
    BUTTON_CATALOG,
    THEME_CHOICES,
    TILE_CATALOG,
    render_native_action_button,
    render_switch_button,
    render_telemetry_tile,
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
        # Clear brief press highlight once expired, or retry render if page became active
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
            # Page or action may be mid-transition
            pass
        except Exception as exc:
            log.debug(f"[SC-Ricey] Render skipped for {self.action_id}: {exc}")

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


class MFDSwitchAction(_SCRiceyBaseAction):
    """Interactive Star Citizen MFD button synced live with sc-ricey telemetry."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.add_event_assigner(
            EventAssigner(
                id="trigger",
                ui_label="Trigger Switch",
                default_events=[Input.Key.Events.DOWN],
                callback=self._on_press,
            )
        )

    def _on_press(self, _data=None):
        settings = self.get_settings()
        action = str(settings.get("action") or "ship.power")
        self._flash_pressed()
        self.plugin_base.bridge.send_command(action, cmd_type="command")

    def _compute_render(self, state: dict[str, Any], connected: bool):
        settings = self.get_settings()
        action_id = str(settings.get("action") or "ship.power")
        theme_ov = _effective_theme_override(self.plugin_base, str(settings.get("theme") or "auto"))
        custom_label = str(settings.get("custom_label") or "")
        show_keyhint = bool(settings.get("show_keyhint", True))
        pressed = self._is_pressed()

        btn_state = (state.get("buttons") or {}).get(action_id) if isinstance(state, dict) else None
        theme_id = state.get("themeId") if isinstance(state, dict) else "aegis"
        sig_obj = {
            "c": connected,
            "a": action_id,
            "t": theme_ov if theme_ov != "auto" else theme_id,
            "l": custom_label,
            "k": show_keyhint,
            "p": pressed,
            "b": btn_state,
        }
        sig = json.dumps(sig_obj, sort_keys=True)
        if sig == self._last_signature:
            return sig, None

        img = render_switch_button(
            action_id=action_id,
            state=state,
            bridge_connected=connected,
            theme_override=theme_ov,
            custom_label=custom_label,
            show_keyhint=show_keyhint,
            pressed=pressed,
        )
        return sig, img

    def get_config_rows(self) -> list[Adw.PreferencesRow]:
        settings = self.get_settings()
        rows: list[Adw.PreferencesRow] = []

        # Button selector
        btn_row = Adw.ComboRow(title="MFD Switch", subtitle="Ship control bound via sc-ricey keymap")
        labels = [f"{title} — {desc}" for _, title, desc in BUTTON_CATALOG]
        btn_row.set_model(Gtk.StringList.new(labels))
        cur_action = str(settings.get("action") or "ship.power")
        sel_idx = 0
        for i, (aid, _, _) in enumerate(BUTTON_CATALOG):
            if aid == cur_action:
                sel_idx = i
                break
        btn_row.set_selected(sel_idx)

        def on_action_changed(combo, _param):
            pos = combo.get_selected()
            if 0 <= pos < len(BUTTON_CATALOG):
                st = self.get_settings()
                st["action"] = BUTTON_CATALOG[pos][0]
                self.set_settings(st)
                self._schedule_render(force=True)

        btn_row.connect("notify::selected", on_action_changed)
        rows.append(btn_row)

        # Custom label override
        label_row = Adw.EntryRow(title="Custom Label (Optional)")
        label_row.set_text(str(settings.get("custom_label") or ""))

        def on_label_changed(entry):
            st = self.get_settings()
            st["custom_label"] = entry.get_text()
            self.set_settings(st)
            self._schedule_render(force=True)

        label_row.connect("changed", on_label_changed)
        rows.append(label_row)

        # Show keybind hint toggle
        kh_row = Adw.SwitchRow(title="Show Keybind Badge", subtitle="Display SC keybind hint at top-right")
        kh_row.set_active(bool(settings.get("show_keyhint", True)))

        def on_kh_toggled(switch_row, _param):
            st = self.get_settings()
            st["show_keyhint"] = switch_row.get_active()
            self.set_settings(st)
            self._schedule_render(force=True)

        kh_row.connect("notify::active", on_kh_toggled)
        rows.append(kh_row)

        # Theme override
        rows.append(self._build_theme_row(settings))
        return rows


class TelemetryTileAction(_SCRiceyBaseAction):
    """Read-only live cockpit telemetry gauge or annunciator lamp."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.allow_event_configuration = False

    def _compute_render(self, state: dict[str, Any], connected: bool):
        settings = self.get_settings()
        tile_id = str(settings.get("tile") or "tile.shields")
        theme_ov = _effective_theme_override(self.plugin_base, str(settings.get("theme") or "auto"))
        theme_id = state.get("themeId") if isinstance(state, dict) else "aegis"

        if tile_id.startswith("ann."):
            data_val = (state.get("annunciators") or {}).get(tile_id[4:]) if isinstance(state, dict) else None
        else:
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

        img = render_telemetry_tile(
            tile_id=tile_id,
            state=state,
            bridge_connected=connected,
            theme_override=theme_ov,
        )
        return sig, img

    def get_config_rows(self) -> list[Adw.PreferencesRow]:
        settings = self.get_settings()
        rows: list[Adw.PreferencesRow] = []

        tile_row = Adw.ComboRow(title="Telemetry Readout", subtitle="Live gauge or annunciator lamp")
        labels = [label for _, label in TILE_CATALOG]
        tile_row.set_model(Gtk.StringList.new(labels))
        cur_tile = str(settings.get("tile") or "tile.shields")
        sel_idx = 0
        for i, (tid, _) in enumerate(TILE_CATALOG):
            if tid == cur_tile:
                sel_idx = i
                break
        tile_row.set_selected(sel_idx)

        def on_tile_changed(combo, _param):
            pos = combo.get_selected()
            if 0 <= pos < len(TILE_CATALOG):
                st = self.get_settings()
                st["tile"] = TILE_CATALOG[pos][0]
                self.set_settings(st)
                self._schedule_render(force=True)

        tile_row.connect("notify::selected", on_tile_changed)
        rows.append(tile_row)
        rows.append(self._build_theme_row(settings))
        return rows


class NativeActionButton(_SCRiceyBaseAction):
    """Triggers a Star Citizen 5.0 PTU native TriggerGameAction over gRPC."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.add_event_assigner(
            EventAssigner(
                id="trigger",
                ui_label="Trigger 5.0 Action",
                default_events=[Input.Key.Events.DOWN],
                callback=self._on_press,
            )
        )

    def _on_press(self, _data=None):
        settings = self.get_settings()
        action_name = str(settings.get("action_name") or "").strip()
        hold_ms = int(settings.get("hold_ms") or 0)
        if not action_name:
            return
        self._flash_pressed()
        self.plugin_base.bridge.send_command(action_name, cmd_type="grpc_action", hold_ms=hold_ms)

    def _compute_render(self, state: dict[str, Any], connected: bool):
        settings = self.get_settings()
        action_name = str(settings.get("action_name") or "").strip()
        label = str(settings.get("label") or "")
        hold_ms = int(settings.get("hold_ms") or 0)
        theme_ov = _effective_theme_override(self.plugin_base, str(settings.get("theme") or "auto"))
        theme_id = state.get("themeId") if isinstance(state, dict) else "aegis"
        native_ready = bool(state.get("nativeActions50")) if isinstance(state, dict) else False
        pressed = self._is_pressed()

        sig_obj = {
            "c": connected,
            "n": native_ready,
            "a": action_name,
            "l": label,
            "h": hold_ms,
            "t": theme_ov if theme_ov != "auto" else theme_id,
            "p": pressed,
        }
        sig = json.dumps(sig_obj, sort_keys=True)
        if sig == self._last_signature:
            return sig, None

        img = render_native_action_button(
            action_name=action_name,
            label=label,
            hold_ms=hold_ms,
            state=state,
            bridge_connected=connected,
            theme_override=theme_ov,
            pressed=pressed,
        )
        return sig, img

    def get_config_rows(self) -> list[Adw.PreferencesRow]:
        settings = self.get_settings()
        rows: list[Adw.PreferencesRow] = []

        act_row = Adw.EntryRow(title="5.0 Action Name (e.g. v_toggle_landing_system)")
        act_row.set_text(str(settings.get("action_name") or ""))

        def on_act_changed(entry):
            st = self.get_settings()
            st["action_name"] = entry.get_text().strip()
            self.set_settings(st)
            self._schedule_render(force=True)

        act_row.connect("changed", on_act_changed)
        rows.append(act_row)

        lbl_row = Adw.EntryRow(title="Button Label (Optional)")
        lbl_row.set_text(str(settings.get("label") or ""))

        def on_lbl_changed(entry):
            st = self.get_settings()
            st["label"] = entry.get_text()
            self.set_settings(st)
            self._schedule_render(force=True)

        lbl_row.connect("changed", on_lbl_changed)
        rows.append(lbl_row)

        hold_row = Adw.SpinRow.new_with_range(0, 2000, 50)
        hold_row.set_title("Hold Duration (ms)")
        hold_row.set_subtitle("0 for standard tap; >0 for holdable actions")
        hold_row.set_value(float(settings.get("hold_ms") or 0))

        def on_hold_changed(spin, _param):
            st = self.get_settings()
            st["hold_ms"] = int(spin.get_value())
            self.set_settings(st)
            self._schedule_render(force=True)

        hold_row.connect("notify::value", on_hold_changed)
        rows.append(hold_row)

        rows.append(self._build_theme_row(settings))
        return rows
