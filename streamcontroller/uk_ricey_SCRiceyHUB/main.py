"""SC-RiceyHUB unified plugin entry point for StreamController 1.5+."""

from __future__ import annotations

import os

import gi

gi.require_version("Gtk", "4.0")
gi.require_version("Adw", "1")
from gi.repository import Adw, Gtk

from src.backend.DeckManagement.InputIdentifier import Input
from src.backend.PluginManager.ActionHolder import ActionHolder
from src.backend.PluginManager.ActionInputSupport import ActionInputSupport
from src.backend.PluginManager.PluginBase import PluginBase

from .actions import MFDSwitchAction, NativeActionButton, TelemetryTileAction
from .bridge import SCRiceyBridge, normalize_server_url
from .renderer import BUTTON_CATALOG, THEME_CHOICES, TILE_CATALOG


class SCRiceyHUBPlugin(PluginBase):
    def __init__(self):
        super().__init__()
        self.has_plugin_settings = True

        settings = self.get_settings()
        server_url = normalize_server_url(settings.get("server_url", "http://127.0.0.1:8080"))
        self.bridge = SCRiceyBridge(server_url=server_url)
        self.bridge.start()

        key_support = {
            Input.Key: ActionInputSupport.SUPPORTED,
            Input.Dial: ActionInputSupport.UNTESTED,
            Input.Touchscreen: ActionInputSupport.UNSUPPORTED,
        }

        self.add_action_holder(
            ActionHolder(
                plugin_base=self,
                action_core=MFDSwitchAction,
                action_id_suffix="MFDSwitch",
                action_name="MFD / Overlay Switch",
                icon=self._make_icon(),
                action_support=key_support,
                description="Interactive Star Citizen MFD switch or KDE Wayland Overlay toggle synced live with sc-riceyhub.",
                settings_schema={
                    "action": {
                        "type": "string",
                        "default": "ship.power",
                        "values": [bid for bid, _, _ in BUTTON_CATALOG],
                        "description": "SC-RiceyHUB action ID (ship.* or hub.overlay_toggle)",
                    },
                    "custom_label": {"type": "string", "default": ""},
                    "show_keyhint": {"type": "boolean", "default": True},
                    "theme": {
                        "type": "string",
                        "default": "auto",
                        "values": [tid for tid, _ in THEME_CHOICES],
                    },
                },
            )
        )

        self.add_action_holder(
            ActionHolder(
                plugin_base=self,
                action_core=TelemetryTileAction,
                action_id_suffix="TelemetryTile",
                action_name="Telemetry / Ops Tile",
                icon=self._make_icon(),
                action_support=key_support,
                description="Live Star Citizen telemetry gauge, annunciator lamp, Session aUEC/hr, Combat K/D, or Refinery countdown alert.",
                settings_schema={
                    "tile": {
                        "type": "string",
                        "default": "tile.shields",
                        "values": [tid for tid, _ in TILE_CATALOG],
                    },
                    "theme": {
                        "type": "string",
                        "default": "auto",
                        "values": [tid for tid, _ in THEME_CHOICES],
                    },
                },
            )
        )

        self.add_action_holder(
            ActionHolder(
                plugin_base=self,
                action_core=NativeActionButton,
                action_id_suffix="NativeAction",
                action_name="SC 5.0 Native Action",
                icon=self._make_icon(),
                action_support=key_support,
                description="Trigger any Star Citizen 5.0 PTU native TriggerGameAction over gRPC via sc-riceyhub.",
                settings_schema={
                    "action_name": {"type": "string", "required": True},
                    "label": {"type": "string", "default": ""},
                    "hold_ms": {"type": "integer", "default": 0},
                    "theme": {
                        "type": "string",
                        "default": "auto",
                        "values": [tid for tid, _ in THEME_CHOICES],
                    },
                },
            )
        )

        self.register(
            plugin_name="SC-RiceyHUB",
            github_repo="https://github.com/ricey-uk/sc-RiceyHUB",
            plugin_version="1.0.0",
            app_version="1.5.0-beta.16",
        )

    def _make_icon(self) -> Gtk.Widget:
        icon_path = os.path.join(self.PATH, "assets", "icon.svg")
        if os.path.isfile(icon_path):
            return Gtk.Image.new_from_file(icon_path)
        return Gtk.Image(icon_name="applications-games-symbolic")

    def get_selector_icon(self) -> Gtk.Widget:
        return self._make_icon()

    def get_default_theme(self) -> str:
        return str(self.get_settings().get("default_theme") or "auto").lower()

    def get_settings_area(self):
        group = Adw.PreferencesGroup(
            title="SC-RiceyHUB Cockpit Bridge",
            description="Configure how StreamController connects to your running sc-riceyhub server.",
        )

        state, connected = self.bridge.get_snapshot()
        if connected:
            mode = str(state.get("mode") or "live").upper()
            ship = str(state.get("shipName") or "WAITING FOR SHIP")
            status_sub = f"Connected ({mode}) • {ship}"
        else:
            status_sub = f"Waiting for sc-riceyhub at {self.bridge.get_server_url()}"
        group.add(Adw.ActionRow(title="Bridge Status", subtitle=status_sub))

        url_row = Adw.EntryRow(title="SC-RiceyHUB Server URL")
        url_row.set_text(self.bridge.get_server_url())

        def on_url_apply(entry):
            new_url = normalize_server_url(entry.get_text())
            st = self.get_settings()
            st["server_url"] = new_url
            self.set_settings(st)
            self.bridge.set_server_url(new_url)

        url_row.set_show_apply_button(True)
        url_row.connect("apply", on_url_apply)
        group.add(url_row)

        theme_row = Adw.ComboRow(
            title="Default Cockpit Theme",
            subtitle="Used by all SC-RiceyHUB buttons set to Auto",
        )
        theme_row.set_model(Gtk.StringList.new([lbl for _, lbl in THEME_CHOICES]))
        cur_theme = self.get_default_theme()
        sel_idx = 0
        for i, (tid, _) in enumerate(THEME_CHOICES):
            if tid == cur_theme:
                sel_idx = i
                break
        theme_row.set_selected(sel_idx)

        def on_theme_changed(combo, _param):
            pos = combo.get_selected()
            if 0 <= pos < len(THEME_CHOICES):
                st = self.get_settings()
                st["default_theme"] = THEME_CHOICES[pos][0]
                self.set_settings(st)
                self.bridge._notify_subscribers()

        theme_row.connect("notify::selected", on_theme_changed)
        group.add(theme_row)
        return group

    def on_uninstall(self) -> None:
        self.bridge.stop()
        super().on_uninstall()
