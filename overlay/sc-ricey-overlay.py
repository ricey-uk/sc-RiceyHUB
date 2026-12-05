#!/usr/bin/env python3
"""
SC-RiceyHUB Native KDE Plasma Wayland In-Game Overlay
=====================================================
Renders /overlay.html as a true transparent Wayland Layer.OVERLAY window
on top of Star Citizen (KDE Plasma 6 / KWin / Hyprland / Sway):

  - mini     : Slim top HUD bar (100% click-through via empty Cairo input region)
  - expanded : Interactive glass drawer (VKB HOSAS Cheat Sheet, Refinery Timers,
               Game.log Ops Feed, UEX Quick Routes) with keyboard/mouse focus
  - hidden   : Hidden cleanly with zero render overhead

Controlled live from:
  - Stream Deck MK.2 ("OVERLAY" button -> hub.overlay_toggle)
  - SC-RiceyHUB Web UI topbar ("HUD: MINI / DRAWER / HIDDEN")
  - Escape key while drawer is focused

Requirements (Arch / CachyOS):
  sudo pacman -S gtk4 webkitgtk-6.0 python-gobject gtk4-layer-shell
"""

from __future__ import annotations

import argparse
import base64
import ctypes
import hashlib
import json
import os
import signal
import socket
import struct
import sys
import threading
import time
import urllib.parse

# Gtk4LayerShell MUST be linked before libwayland-client initializes.
try:
    ctypes.CDLL("libgtk4-layer-shell.so")
except OSError:
    try:
        ctypes.CDLL("libgtk4-layer-shell.so.0")
    except OSError:
        pass

import cairo
import gi

gi.require_version("Gtk", "4.0")
gi.require_version("Gdk", "4.0")
gi.require_version("WebKit", "6.0")
from gi.repository import Gdk, GLib, Gtk, WebKit

HAS_LAYER_SHELL = False
try:
    gi.require_version("Gtk4LayerShell", "1.0")
    from gi.repository import Gtk4LayerShell

    HAS_LAYER_SHELL = Gtk4LayerShell.is_supported()
except (ValueError, ImportError):
    Gtk4LayerShell = None
    HAS_LAYER_SHELL = False


class _TinyWSClient:
    """Zero-dependency RFC 6455 WebSocket text receiver for /ws/ops?client=overlay."""

    def __init__(self, ws_url: str, on_message):
        self.ws_url = ws_url
        self.on_message = on_message
        self._stop = threading.Event()
        self._thread: threading.Thread | None = None

    def start(self):
        self._thread = threading.Thread(target=self._run, daemon=True)
        self._thread.start()

    def stop(self):
        self._stop.set()

    def _run(self):
        parsed = urllib.parse.urlparse(self.ws_url)
        host = parsed.hostname or "127.0.0.1"
        port = parsed.port or (443 if parsed.scheme == "wss" else 80)
        path = (parsed.path or "/") + (("?" + parsed.query) if parsed.query else "")

        while not self._stop.is_set():
            sock = None
            try:
                sock = socket.create_connection((host, port), timeout=5.0)
                key = base64.b64encode(os.urandom(16)).decode("ascii")
                req = (
                    f"GET {path} HTTP/1.1\r\n"
                    f"Host: {host}:{port}\r\n"
                    f"Upgrade: websocket\r\n"
                    f"Connection: Upgrade\r\n"
                    f"Sec-WebSocket-Key: {key}\r\n"
                    f"Sec-WebSocket-Version: 13\r\n\r\n"
                )
                sock.sendall(req.encode("ascii"))

                buf = b""
                while b"\r\n\r\n" not in buf:
                    chunk = sock.recv(4096)
                    if not chunk:
                        raise ConnectionError("EOF during WS handshake")
                    buf += chunk
                header_end = buf.index(b"\r\n\r\n") + 4
                headers = buf[:header_end].decode("latin1", errors="ignore")
                if "101 " not in headers.splitlines()[0]:
                    raise ConnectionError(f"Unexpected WS status: {headers.splitlines()[0]}")
                extra = buf[header_end:]

                sock.settimeout(30.0)
                stream = _BufferedSock(sock, extra)
                while not self._stop.is_set():
                    opcode, payload = self._read_frame(stream)
                    if opcode == 0x8:  # Close
                        break
                    if opcode == 0x9:  # Ping -> Pong
                        self._send_pong(sock, payload)
                    elif opcode == 0x1:  # Text
                        try:
                            data = json.loads(payload.decode("utf-8"))
                            self.on_message(data)
                        except Exception:
                            pass
            except Exception:
                time.sleep(1.5)
            finally:
                if sock is not None:
                    try:
                        sock.close()
                    except Exception:
                        pass

    @staticmethod
    def _read_frame(stream: "_BufferedSock") -> tuple[int, bytes]:
        b1, b2 = stream.read_exact(2)
        opcode = b1 & 0x0F
        masked = (b2 & 0x80) != 0
        length = b2 & 0x7F
        if length == 126:
            (length,) = struct.unpack("!H", stream.read_exact(2))
        elif length == 127:
            (length,) = struct.unpack("!Q", stream.read_exact(8))
        mask = stream.read_exact(4) if masked else b""
        payload = stream.read_exact(length)
        if masked:
            payload = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
        return opcode, payload

    @staticmethod
    def _send_pong(sock: socket.socket, payload: bytes):
        mask = os.urandom(4)
        masked = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
        hdr = bytes([0x8A, 0x80 | len(masked)]) + mask
        sock.sendall(hdr + masked)


class _BufferedSock:
    def __init__(self, sock: socket.socket, initial: bytes = b""):
        self.sock = sock
        self.buf = bytearray(initial)

    def read_exact(self, n: int) -> bytes:
        while len(self.buf) < n:
            chunk = self.sock.recv(max(4096, n - len(self.buf)))
            if not chunk:
                raise ConnectionError("WebSocket closed")
            self.buf.extend(chunk)
        out = bytes(self.buf[:n])
        del self.buf[:n]
        return out


class SCRiceyOverlayApp(Gtk.Application):
    def __init__(self, base_url: str, start_mode: str = "mini"):
        super().__init__(application_id="uk.ricey.SCRiceyHUB.Overlay")
        self.base_url = base_url.rstrip("/")
        self.mode = start_mode
        self.win: Gtk.ApplicationWindow | None = None
        self.webview: WebKit.WebView | None = None
        self.ws_client: _TinyWSClient | None = None

    def do_activate(self):
        self.win = Gtk.ApplicationWindow(application=self)
        self.win.set_title("SC-RiceyHUB Overlay")
        self.win.set_decorated(False)
        self.win.set_resizable(False)

        # Transparent GTK4 window CSS
        css = Gtk.CssProvider()
        css.load_from_data(b"window, window.background { background: transparent; background-color: transparent; }")
        Gtk.StyleContext.add_provider_for_display(
            Gdk.Display.get_default(), css, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION
        )

        if HAS_LAYER_SHELL:
            Gtk4LayerShell.init_for_window(self.win)
            Gtk4LayerShell.set_namespace(self.win, "sc-riceyhub-overlay")
            Gtk4LayerShell.set_layer(self.win, Gtk4LayerShell.Layer.OVERLAY)
            Gtk4LayerShell.set_anchor(self.win, Gtk4LayerShell.Edge.TOP, True)
            Gtk4LayerShell.set_margin(self.win, Gtk4LayerShell.Edge.TOP, 8)
            Gtk4LayerShell.set_exclusive_zone(self.win, -1)
            print("[SC-RiceyHUB Overlay] KDE/Wayland Gtk4LayerShell OVERLAY active (true click-through ready)", flush=True)
        else:
            print(
                "[SC-RiceyHUB Overlay] gtk4-layer-shell not found; running in floating GTK4 fallback mode.\n"
                "  For true Wayland always-on-top click-through above fullscreen Star Citizen, install:\n"
                "    sudo pacman -S gtk4-layer-shell",
                flush=True,
            )

        self.webview = WebKit.WebView()
        rgba = Gdk.RGBA()
        rgba.parse("rgba(0,0,0,0)")
        self.webview.set_background_color(rgba)
        settings = self.webview.get_settings()
        settings.set_enable_developer_extras(False)
        self.webview.load_uri(f"{self.base_url}/overlay.html")

        # Escape collapses expanded drawer back to click-through mini HUD
        key_ctrl = Gtk.EventControllerKey()
        key_ctrl.connect("key-pressed", self._on_key_pressed)
        self.win.add_controller(key_ctrl)

        self.win.set_child(self.webview)
        self.win.connect("realize", lambda _w: self._apply_mode(self.mode))
        self.win.present()

        ws_url = self.base_url.replace("https://", "wss://").replace("http://", "ws://") + "/ws/ops?client=overlay"
        self.ws_client = _TinyWSClient(ws_url, self._on_ws_message)
        self.ws_client.start()

    def _on_key_pressed(self, _ctrl, keyval, _keycode, _state):
        if keyval == Gdk.KEY_Escape and self.mode == "expanded":
            self._post_mode("mini")
            return True
        return False

    def _post_mode(self, mode: str):
        def _send():
            try:
                import urllib.request

                req = urllib.request.Request(
                    f"{self.base_url}/api/overlay/mode",
                    data=json.dumps({"mode": mode}).encode("utf-8"),
                    headers={"Content-Type": "application/json"},
                    method="POST",
                )
                with urllib.request.urlopen(req, timeout=2):
                    pass
            except Exception:
                pass

        threading.Thread(target=_send, daemon=True).start()

    def _on_ws_message(self, msg: dict):
        if msg.get("type") == "ops" and isinstance(msg.get("data"), dict):
            new_mode = str(msg["data"].get("overlayMode") or "mini").lower()
            if new_mode != self.mode:
                GLib.idle_add(self._apply_mode, new_mode)

    def _apply_mode(self, mode: str):
        self.mode = mode
        if self.win is None:
            return False

        if mode == "hidden":
            self.win.set_visible(False)
            return False

        self.win.set_visible(True)
        surface = self.win.get_surface()

        if mode == "expanded":
            self.win.set_default_size(1160, 680)
            self.win.set_size_request(1160, 680)
            if HAS_LAYER_SHELL:
                Gtk4LayerShell.set_keyboard_mode(self.win, Gtk4LayerShell.KeyboardMode.ON_DEMAND)
            if surface is not None:
                surface.set_input_region(None)
        else:  # mini (click-through)
            self.win.set_default_size(1240, 62)
            self.win.set_size_request(1240, 62)
            if HAS_LAYER_SHELL:
                Gtk4LayerShell.set_keyboard_mode(self.win, Gtk4LayerShell.KeyboardMode.NONE)
            if surface is not None:
                # Empty Cairo region makes every pixel 100% click-through to Star Citizen!
                surface.set_input_region(cairo.Region())
        return False

    def do_shutdown(self):
        if self.ws_client:
            self.ws_client.stop()
        Gtk.Application.do_shutdown(self)


def main():
    parser = argparse.ArgumentParser(description="SC-RiceyHUB KDE Wayland In-Game Overlay")
    parser.add_argument("--url", default="http://127.0.0.1:8080", help="Running sc-riceyhub server URL")
    parser.add_argument("--mode", default="mini", choices=["mini", "expanded", "hidden"], help="Initial overlay mode")
    args = parser.parse_args()

    signal.signal(signal.SIGINT, signal.SIG_DFL)
    app = SCRiceyOverlayApp(base_url=args.url, start_mode=args.mode)
    return app.run(None)


if __name__ == "__main__":
    sys.exit(main())
