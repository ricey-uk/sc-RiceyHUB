"""Shared WebSocket + HTTP client connecting StreamController to a running sc-ricey server."""

from __future__ import annotations

import json
import threading
import time
from typing import Any, Callable
from urllib.parse import urlparse

import requests
import websocket
from loguru import logger as log


def normalize_server_url(raw_url: str) -> str:
    url = (raw_url or "").strip()
    if not url:
        return "http://127.0.0.1:8080"
    if "://" not in url:
        url = "http://" + url
    return url.rstrip("/")


def http_to_ws_url(base_url: str, path: str = "/ws/deck") -> str:
    parsed = urlparse(normalize_server_url(base_url))
    scheme = "wss" if parsed.scheme == "https" else "ws"
    netloc = parsed.netloc or "127.0.0.1:8080"
    base_path = parsed.path.rstrip("/")
    return f"{scheme}://{netloc}{base_path}{path}"


class SCRiceyBridge:
    """Maintains one persistent /ws/deck connection and fans out state updates to all keys."""

    def __init__(self, server_url: str = "http://127.0.0.1:8080"):
        self._lock = threading.RLock()
        self._server_url: str = normalize_server_url(server_url)
        self._state: dict[str, Any] = {}
        self._bridge_connected: bool = False
        self._subscribers: set[Callable[[dict[str, Any], bool], None]] = set()
        self._ws: websocket.WebSocket | None = None
        self._stop_event = threading.Event()
        self._reconnect_event = threading.Event()
        self._thread: threading.Thread | None = None

    def start(self) -> None:
        with self._lock:
            if self._thread is not None and self._thread.is_alive():
                return
            self._stop_event.clear()
            self._thread = threading.Thread(
                target=self._run_loop,
                name="sc-ricey-deck-bridge",
                daemon=True,
            )
            self._thread.start()

    def stop(self) -> None:
        self._stop_event.set()
        self._reconnect_event.set()
        with self._lock:
            ws = self._ws
            self._ws = None
        if ws is not None:
            try:
                ws.close()
            except Exception:
                pass

    def set_server_url(self, server_url: str) -> None:
        normalized = normalize_server_url(server_url)
        with self._lock:
            if normalized == self._server_url:
                return
            self._server_url = normalized
            ws = self._ws
            self._ws = None
        log.info(f"[SC-Ricey] Switching bridge target to {normalized}")
        self._reconnect_event.set()
        if ws is not None:
            try:
                ws.close()
            except Exception:
                pass

    def get_server_url(self) -> str:
        with self._lock:
            return self._server_url

    def get_snapshot(self) -> tuple[dict[str, Any], bool]:
        with self._lock:
            return self._state, self._bridge_connected

    def subscribe(self, callback: Callable[[dict[str, Any], bool], None]) -> None:
        with self._lock:
            self._subscribers.add(callback)
            state = self._state
            connected = self._bridge_connected
        try:
            callback(state, connected)
        except Exception as exc:
            log.debug(f"[SC-Ricey] Initial subscriber callback error: {exc}")

    def unsubscribe(self, callback: Callable[[dict[str, Any], bool], None]) -> None:
        with self._lock:
            self._subscribers.discard(callback)

    def send_command(self, action: str, cmd_type: str = "command", hold_ms: int = 0) -> None:
        """Dispatches a button command asynchronously via active WebSocket or HTTP POST fallback."""
        if not action:
            return
        payload: dict[str, Any] = {"type": cmd_type, "action": action}
        if hold_ms > 0:
            payload["holdMs"] = int(hold_ms)

        threading.Thread(
            target=self._dispatch_command_worker,
            args=(payload,),
            name="sc-ricey-cmd",
            daemon=True,
        ).start()

    def _dispatch_command_worker(self, payload: dict[str, Any]) -> None:
        with self._lock:
            ws = self._ws
            base_url = self._server_url

        if ws is not None:
            try:
                ws.send(json.dumps(payload))
                return
            except Exception as exc:
                log.debug(f"[SC-Ricey] WS send failed, falling back to HTTP: {exc}")

        try:
            resp = requests.post(
                f"{base_url}/api/command",
                json=payload,
                timeout=2.0,
            )
            if resp.status_code >= 400:
                log.warning(f"[SC-Ricey] Command HTTP {resp.status_code}: {resp.text.strip()}")
        except Exception as exc:
            log.warning(f"[SC-Ricey] Command dispatch failed ({payload.get('action')}): {exc}")

    def _notify_subscribers(self) -> None:
        with self._lock:
            subs = list(self._subscribers)
            state = self._state
            connected = self._bridge_connected

        for cb in subs:
            try:
                cb(state, connected)
            except Exception as exc:
                log.debug(f"[SC-Ricey] Subscriber notify error: {exc}")

    def _run_loop(self) -> None:
        backoff = 0.5
        while not self._stop_event.is_set():
            self._reconnect_event.clear()
            ws_url = http_to_ws_url(self.get_server_url(), "/ws/deck")
            ws: websocket.WebSocket | None = None
            try:
                ws = websocket.create_connection(ws_url, timeout=5.0)
                ws.settimeout(2.0)
                with self._lock:
                    self._ws = ws
                    self._bridge_connected = True
                backoff = 0.5
                log.info(f"[SC-Ricey] Connected to {ws_url}")
                self._notify_subscribers()

                while not self._stop_event.is_set() and not self._reconnect_event.is_set():
                    try:
                        raw = ws.recv()
                    except websocket.WebSocketTimeoutException:
                        continue
                    if not raw:
                        break
                    try:
                        data = json.loads(raw)
                    except ValueError:
                        continue
                    if not isinstance(data, dict) or "_cmdAck" in data:
                        continue
                    with self._lock:
                        self._state = data
                    self._notify_subscribers()

            except Exception as exc:
                log.debug(f"[SC-Ricey] Bridge connection ({ws_url}) disconnected: {exc}")
            finally:
                if ws is not None:
                    try:
                        ws.close()
                    except Exception:
                        pass
                changed = False
                with self._lock:
                    if self._ws is ws:
                        self._ws = None
                    if self._bridge_connected:
                        self._bridge_connected = False
                        changed = True
                if changed:
                    self._notify_subscribers()

            if self._stop_event.is_set():
                break
            if self._reconnect_event.is_set():
                continue

            # Interruptible backoff sleep
            deadline = time.monotonic() + backoff
            while time.monotonic() < deadline and not self._stop_event.is_set() and not self._reconnect_event.is_set():
                time.sleep(0.1)
            backoff = min(3.0, backoff * 1.5)
