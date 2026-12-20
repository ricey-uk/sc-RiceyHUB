package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed web/*
var webFiles embed.FS

type wsClient struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (c *wsClient) writeText(msg []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	return c.conn.WriteMessage(websocket.TextMessage, msg)
}

func (c *wsClient) writeJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	return c.conn.WriteJSON(v)
}

// Hub manages WebSocket clients across MFD, Stream Deck, VKB HOSAS, and Ops/Overlay channels.
type Hub struct {
	mu             sync.RWMutex
	clients        map[*wsClient]bool
	deckClients    map[*wsClient]bool
	joyClients     map[*wsClient]bool
	opsClients     map[*wsClient]bool
	overlayClients map[*wsClient]bool
	deck           *DeckStateTracker
	ops            *OpsManager
	audio          *CockpitAudio
	meta           MetaStatus
	lastFrames     map[string]any
	lastJoySnap    LiveMonitorSnapshot
	recentEvents   []map[string]any
	nativeActions  []TriggerableActionInfo
	keymap         KeyMap
	inputBackend   string
}

func NewHub(inputBackend string, km KeyMap) *Hub {
	return &Hub{
		clients:        make(map[*wsClient]bool),
		deckClients:    make(map[*wsClient]bool),
		joyClients:     make(map[*wsClient]bool),
		opsClients:     make(map[*wsClient]bool),
		overlayClients: make(map[*wsClient]bool),
		lastFrames:     make(map[string]any),
		deck:           NewDeckStateTracker(inputBackend, km),
		inputBackend:   inputBackend,
		keymap:         km,
		meta: MetaStatus{
			Mode:         "live",
			Connected:    false,
			InputBackend: inputBackend,
		},
	}
}

func (h *Hub) AttachOps(ops *OpsManager) {
	h.mu.Lock()
	h.ops = ops
	h.mu.Unlock()
	if ops != nil {
		snap := ops.Snapshot()
		if deckMsg, changed := h.deck.UpdateOps(snap); changed {
			h.broadcastDeck(deckMsg)
		}
	}
}

func (h *Hub) AttachAudio(a *CockpitAudio) {
	h.mu.Lock()
	h.audio = a
	h.mu.Unlock()
}

func (h *Hub) InputBackend() string {
	return h.inputBackend
}

func (h *Hub) Add(c *wsClient) {
	h.mu.Lock()
	h.clients[c] = true
	meta := h.meta
	var merged []byte
	if len(h.lastFrames) > 0 {
		merged, _ = json.Marshal(h.lastFrames)
	}
	events := append([]map[string]any(nil), h.recentEvents...)
	actions := append([]TriggerableActionInfo(nil), h.nativeActions...)
	km := h.keymap
	h.mu.Unlock()

	if b, err := json.Marshal(map[string]any{"_meta": meta}); err == nil {
		_ = c.writeText(b)
	}
	if b, err := json.Marshal(map[string]any{"_keymap": km, "_nativeActions": actions}); err == nil {
		_ = c.writeText(b)
	}
	if len(events) > 0 {
		if b, err := json.Marshal(map[string]any{"events": map[string]any{"events": events}}); err == nil {
			_ = c.writeText(b)
		}
	}
	if len(merged) > 0 {
		_ = c.writeText(merged)
	}
}

func (h *Hub) Remove(c *wsClient) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
	_ = c.conn.Close()
}

func (h *Hub) AddDeck(c *wsClient) {
	h.mu.Lock()
	h.deckClients[c] = true
	h.mu.Unlock()

	if snap := h.deck.SnapshotJSON(); len(snap) > 0 {
		_ = c.writeText(snap)
	}
}

func (h *Hub) RemoveDeck(c *wsClient) {
	h.mu.Lock()
	delete(h.deckClients, c)
	h.mu.Unlock()
	_ = c.conn.Close()
}

func (h *Hub) AddJoy(c *wsClient) {
	h.mu.Lock()
	h.joyClients[c] = true
	last := h.lastJoySnap
	h.mu.Unlock()
	_ = c.writeJSON(map[string]any{"type": "live", "data": last})
}

func (h *Hub) RemoveJoy(c *wsClient) {
	h.mu.Lock()
	delete(h.joyClients, c)
	h.mu.Unlock()
	_ = c.conn.Close()
}

func (h *Hub) AddOps(c *wsClient, isOverlay bool) {
	h.mu.Lock()
	h.opsClients[c] = true
	if isOverlay {
		h.overlayClients[c] = true
	}
	ovCount := len(h.overlayClients)
	ops := h.ops
	h.mu.Unlock()

	if ops != nil {
		if isOverlay && ovCount == 1 {
			ops.SetOverlayConnected(true)
		}
		_ = c.writeJSON(map[string]any{"type": "ops", "data": ops.Snapshot()})
	}
}

func (h *Hub) RemoveOps(c *wsClient) {
	h.mu.Lock()
	delete(h.opsClients, c)
	wasOverlay := h.overlayClients[c]
	delete(h.overlayClients, c)
	ovCount := len(h.overlayClients)
	ops := h.ops
	h.mu.Unlock()

	_ = c.conn.Close()
	if wasOverlay && ovCount == 0 && ops != nil {
		ops.SetOverlayConnected(false)
	}
}

func (h *Hub) DeckStateJSON() []byte {
	return h.deck.SnapshotJSON()
}

func (h *Hub) SetMeta(meta MetaStatus) {
	h.mu.Lock()
	h.meta = meta
	h.mu.Unlock()

	if b, err := json.Marshal(map[string]any{"_meta": meta}); err == nil {
		h.broadcast(b)
	}
	if deckMsg, changed := h.deck.UpdateMeta(meta); changed {
		h.broadcastDeck(deckMsg)
	}
}

func (h *Hub) SetNativeActions(actions []TriggerableActionInfo) {
	h.mu.Lock()
	h.nativeActions = append([]TriggerableActionInfo(nil), actions...)
	km := h.keymap
	h.mu.Unlock()

	if b, err := json.Marshal(map[string]any{"_keymap": km, "_nativeActions": actions}); err == nil {
		h.broadcast(b)
	}
	if deckMsg, changed := h.deck.UpdateNativeActions(actions); changed {
		h.broadcastDeck(deckMsg)
	}
}

func parseFlexibleInt64Any(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
		if f, err := n.Float64(); err == nil {
			return int64(f), true
		}
		return 0, false
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false
		}
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return i, true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int64(f), true
		}
		return 0, false
	default:
		return 0, false
	}
}

func (h *Hub) BroadcastTelemetry(msg []byte) {
	// Single JSON decode per telemetry frame: shared across merged cache, DeckStateTracker, and Ops/Events extraction.
	var frame map[string]any
	_ = json.Unmarshal(msg, &frame)

	var evList []map[string]any
	if evObj := asMap(frame["events"]); evObj != nil {
		if arr, ok := evObj["events"].([]any); ok && len(arr) > 0 {
			evList = make([]map[string]any, 0, len(arr))
			for _, item := range arr {
				if m := asMap(item); m != nil {
					evList = append(evList, m)
				}
			}
		}
	}

	var uec int64
	hasUEC := false
	var loco string
	var playerName string
	var locationLabel string
	var hasArmistice bool
	var armistice bool
	var shardName string
	if actorObj := asMap(frame["actor"]); actorObj != nil {
		if st := asMap(actorObj["state"]); st != nil {
			loco = strings.ToUpper(asString(st["locomotion"]))
			uec, hasUEC = parseFlexibleInt64Any(st["uecBalance"])
			playerName = strings.TrimSpace(asString(st["playerName"]))
			if locObj := asMap(st["location"]); locObj != nil {
				hasArmistice = true
				armistice = asBool(locObj["armisticeZone"])
				if hier, ok := locObj["hierarchy"].([]any); ok && len(hier) > 0 {
					var parts []string
					for _, item := range hier {
						if lm := asMap(item); lm != nil {
							name := strings.TrimSpace(asString(lm["displayName"]))
							if name == "" {
								name = strings.TrimSpace(asString(lm["id"]))
							}
							if name != "" {
								parts = append(parts, name)
							}
						}
					}
					if len(parts) > 0 {
						locationLabel = parts[len(parts)-1]
					}
				}
			}
		}
	}
	if gameObj := asMap(frame["game"]); gameObj != nil {
		if dbg := asMap(gameObj["debug"]); dbg != nil {
			shardName = strings.TrimSpace(asString(dbg["shardName"]))
		}
	}

	h.mu.Lock()
	hasVehicleNow := false
	for k, v := range frame {
		if v == nil || k == "events" {
			continue
		}
		if k == "vehicle" {
			hasVehicleNow = true
		}
		h.lastFrames[k] = v
	}
	if !hasVehicleNow && (strings.Contains(loco, "ON_FOOT") || strings.Contains(loco, "EVA")) {
		delete(h.lastFrames, "vehicle")
		delete(h.lastFrames, "weapons")
		delete(h.lastFrames, "turret")
	}
	if len(evList) > 0 {
		h.recentEvents = append(h.recentEvents, evList...)
		if len(h.recentEvents) > 15 {
			h.recentEvents = h.recentEvents[len(h.recentEvents)-15:]
		}
	}
	ops := h.ops
	audio := h.audio
	h.mu.Unlock()
	h.broadcast(msg)

	if deckMsg, changed := h.deck.UpdateTelemetryMap(frame); changed {
		h.broadcastDeck(deckMsg)
	}

	if audio != nil {
		audio.ProcessTelemetryMap(frame)
	}

	if ops != nil {
		h.deck.mu.RLock()
		shipName := h.deck.snap.ShipName
		themeID := h.deck.snap.ThemeID
		h.deck.mu.RUnlock()
		ops.SyncTelemetryContext(uec, hasUEC, shipName, themeID)
		if playerName != "" || locationLabel != "" || shardName != "" || hasArmistice {
			ops.SyncTelemetry50(playerName, locationLabel, shardName, hasArmistice, armistice)
		}
	}
}

func (h *Hub) BroadcastJoyLive(snap LiveMonitorSnapshot) {
	h.mu.Lock()
	h.lastJoySnap = snap
	if len(h.joyClients) == 0 {
		h.mu.Unlock()
		return
	}
	targets := make([]*wsClient, 0, len(h.joyClients))
	for c := range h.joyClients {
		targets = append(targets, c)
	}
	h.mu.Unlock()

	msg := map[string]any{"type": "live", "data": snap}
	for _, c := range targets {
		if err := c.writeJSON(msg); err != nil {
			h.RemoveJoy(c)
		}
	}
}

func (h *Hub) BroadcastJoyProfile(p *Profile) {
	h.mu.RLock()
	targets := make([]*wsClient, 0, len(h.joyClients))
	for c := range h.joyClients {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	msg := map[string]any{
		"type":      "profile",
		"profile":   p,
		"conflicts": DetectConflicts(p),
	}
	for _, c := range targets {
		if err := c.writeJSON(msg); err != nil {
			h.RemoveJoy(c)
		}
	}
}

func (h *Hub) BroadcastOps(snap OpsSnapshot) {
	if deckMsg, changed := h.deck.UpdateOps(snap); changed {
		h.broadcastDeck(deckMsg)
	}

	h.mu.RLock()
	audio := h.audio
	targets := make([]*wsClient, 0, len(h.opsClients))
	for c := range h.opsClients {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	if audio != nil {
		audio.ProcessOps(snap)
	}

	if len(targets) == 0 {
		return
	}
	msg := map[string]any{"type": "ops", "data": snap}
	for _, c := range targets {
		if err := c.writeJSON(msg); err != nil {
			h.RemoveOps(c)
		}
	}
}

func (h *Hub) broadcast(msg []byte) {
	h.mu.RLock()
	if len(h.clients) == 0 {
		h.mu.RUnlock()
		return
	}
	targets := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		if err := c.writeText(msg); err != nil {
			h.Remove(c)
		}
	}
}

func (h *Hub) broadcastDeck(msg []byte) {
	h.mu.RLock()
	if len(h.deckClients) == 0 {
		h.mu.RUnlock()
		return
	}
	targets := make([]*wsClient, 0, len(h.deckClients))
	for c := range h.deckClients {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		if err := c.writeText(msg); err != nil {
			h.RemoveDeck(c)
		}
	}
}

type clientCommand struct {
	Type   string `json:"type"`
	Action string `json:"action"`
	HoldMs uint32 `json:"holdMs,omitempty"`
}

func detectLANIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok {
				if v4 := ipNet.IP.To4(); v4 != nil {
					ips = append(ips, v4.String())
				}
			}
		}
	}
	return ips
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func dispatchClientCommand(
	ctx context.Context,
	cmd clientCommand,
	mockGen *MockTelemetry,
	injector InputInjector,
	liveActions *LiveActionClient,
	ops *OpsManager,
) (string, error) {
	// Native SC-RiceyHUB commands (Overlay toggle, session reset, etc.)
	switch cmd.Action {
	case "hub.overlay_toggle":
		if ops == nil {
			return "", fmt.Errorf("ops manager unavailable")
		}
		snap := ops.CycleOverlayMode()
		return fmt.Sprintf("overlay -> %s", strings.ToUpper(snap.OverlayMode)), nil
	case "hub.overlay_mini":
		if ops == nil {
			return "", fmt.Errorf("ops manager unavailable")
		}
		ops.SetOverlayMode("mini")
		return "overlay -> MINI", nil
	case "hub.overlay_expanded":
		if ops == nil {
			return "", fmt.Errorf("ops manager unavailable")
		}
		ops.SetOverlayMode("expanded")
		return "overlay -> DRAWER", nil
	case "hub.overlay_hidden":
		if ops == nil {
			return "", fmt.Errorf("ops manager unavailable")
		}
		ops.SetOverlayMode("hidden")
		return "overlay -> HIDDEN", nil
	}

	switch cmd.Type {
	case "grpc_action":
		if mockGen != nil {
			mockGen.HandleCommand(cmd.Action)
			return fmt.Sprintf("mock gRPC 5.0 OK (%s)", cmd.Action), nil
		}
		if liveActions == nil {
			return "", fmt.Errorf("SC 5.0 TriggerGameAction is not active")
		}
		detail, trigErr := liveActions.Trigger(ctx, cmd.Action, cmd.HoldMs)
		if trigErr != nil {
			log.Printf("gRPC 5.0 Action ERR (%s): %v", cmd.Action, trigErr)
		} else {
			log.Printf("gRPC 5.0 Action TX (%s): %s", cmd.Action, detail)
		}
		return detail, trigErr
	case "command", "":
		if mockGen != nil {
			mockGen.HandleCommand(cmd.Action)
		}
		// Prefer Star Citizen 5.0 native TriggerGameAction over /dev/uinput whenever the action is in SC 5.0's allowlist.
		if liveActions != nil {
			if native, ok := ResolveNativeAction(cmd.Action); ok {
				if _, allowed := liveActions.HasAction(native.ActionName); allowed {
					holdMs := cmd.HoldMs
					if holdMs == 0 {
						holdMs = native.HoldMs
					}
					detail, trigErr := liveActions.Trigger(ctx, native.ActionName, holdMs)
					if trigErr != nil {
						log.Printf("gRPC 5.0 Switch ERR (%s -> %s): %v", cmd.Action, native.ActionName, trigErr)
					} else {
						log.Printf("gRPC 5.0 Switch TX (%s -> %s): %s", cmd.Action, native.ActionName, detail)
					}
					return detail, trigErr
				}
			}
		}
		detail, trigErr := injector.Trigger(cmd.Action)
		if trigErr != nil {
			log.Printf("Touch Command ERR (%s): %v", cmd.Action, trigErr)
		}
		return detail, trigErr
	default:
		return "", fmt.Errorf("unknown command type %q", cmd.Type)
	}
}

// AppDeps bundles all server subsystems for clean wiring and unit testing.
type AppDeps struct {
	Hub         *Hub
	MockGen     *MockTelemetry
	Injector    InputInjector
	LiveActions *LiveActionClient
	Store       *ProfileStore
	Monitor     *StickMonitor
	Ops         *OpsManager
	UEX         *UEXClient
	Audio       *CockpitAudio
	CacheDir    string
}

func newAppMux(ctx context.Context, deps AppDeps) *http.ServeMux {
	upgrader := websocket.Upgrader{
		CheckOrigin: originAllowed,
	}

	mux := http.NewServeMux()
	subFS, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Fatalf("Embed web FS error: %v", err)
	}
	mux.Handle("/", http.FileServer(http.FS(subFS)))
	shipCache := NewShipSilhouetteCache(deps.CacheDir)
	mux.Handle("/api/ship-image", shipCache)
	mux.HandleFunc("/api/ship-spec", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rawName := strings.TrimSpace(r.URL.Query().Get("name"))
		rawClass := strings.TrimSpace(r.URL.Query().Get("class"))
		rawMfg := strings.TrimSpace(r.URL.Query().Get("mfg"))
		displayName := ""
		if rawName == "" && rawClass == "" {
			hasVeh, disp, activeRaw, activeCls, activeMfg := deps.Hub.deck.ActiveShip()
			if !hasVeh {
				writeJSON(w, http.StatusOK, ShipSpec{HasVehicle: false, DisplayName: "NO VESSEL", Source: "NONE"})
				return
			}
			displayName = disp
			rawName = activeRaw
			rawClass = activeCls
			rawMfg = activeMfg
		} else {
			displayName = formatShipDisplayName(rawClass, rawName)
		}
		writeJSON(w, http.StatusOK, shipCache.LookupSpecWithManufacturer(r.Context(), displayName, rawName, rawClass, rawMfg))
	})

	// ---- Stream Deck / MFD APIs ----
	mux.HandleFunc("/api/deck/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(deps.Hub.DeckStateJSON())
	})

	mux.HandleFunc("/api/deck/themes", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, ManufacturerThemes)
	})

	mux.HandleFunc("/api/command", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var cmd clientCommand
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&cmd); err != nil || cmd.Action == "" {
			http.Error(w, "invalid command JSON (action required)", http.StatusBadRequest)
			return
		}
		detail, trigErr := dispatchClientCommand(ctx, cmd, deps.MockGen, deps.Injector, deps.LiveActions, deps.Ops)
		ack := map[string]any{"action": cmd.Action, "detail": detail}
		if trigErr != nil {
			ack["error"] = trigErr.Error()
			writeJSON(w, http.StatusBadRequest, ack)
			return
		}
		writeJSON(w, http.StatusOK, ack)
	})

	// ---- VKB HOSAS Configurator APIs (/api/joy/*) ----
	mux.HandleFunc("/api/joy/bootstrap", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := deps.Store.Get()
		var live LiveMonitorSnapshot
		if deps.Monitor != nil {
			live = deps.Monitor.Snapshot()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"profile":   p,
			"controls":  VKBGladiatorEVOPremiumControls(),
			"catalog":   StarCitizenActionCatalog(),
			"presets":   BuiltinPresets(),
			"conflicts": DetectConflicts(p),
			"live":      live,
		})
	})

	mux.HandleFunc("/api/joy/profile", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			p := deps.Store.Get()
			writeJSON(w, http.StatusOK, map[string]any{
				"profile":   p,
				"conflicts": DetectConflicts(p),
			})
		case http.MethodPut, http.MethodPost:
			var incoming Profile
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&incoming); err != nil {
				http.Error(w, "invalid profile JSON: "+err.Error(), http.StatusBadRequest)
				return
			}
			saved, err := deps.Store.Set(&incoming)
			if err != nil {
				log.Printf("Warning: could not persist HOSAS profile: %v", err)
			}
			deps.Hub.BroadcastJoyProfile(saved)
			writeJSON(w, http.StatusOK, map[string]any{
				"profile":   saved,
				"conflicts": DetectConflicts(saved),
			})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/joy/preset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.ID == "" {
			http.Error(w, "preset id required", http.StatusBadRequest)
			return
		}
		next := BuildPreset(req.ID)
		prev := deps.Store.Get()
		if len(prev.HardwareMap) > 0 {
			next.HardwareMap = prev.HardwareMap
		}
		p, err := deps.Store.Set(next)
		if err != nil {
			log.Printf("Warning: could not persist preset: %v", err)
		}
		deps.Hub.BroadcastJoyProfile(p)
		writeJSON(w, http.StatusOK, map[string]any{
			"profile":   p,
			"conflicts": DetectConflicts(p),
		})
	})

	mux.HandleFunc("/api/joy/swap-sticks", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p, err := deps.Store.SwapSticks()
		if err != nil {
			log.Printf("Warning: could not persist swapped profile: %v", err)
		}
		deps.Hub.BroadcastJoyProfile(p)
		writeJSON(w, http.StatusOK, map[string]any{
			"profile":   p,
			"conflicts": DetectConflicts(p),
		})
	})

	mux.HandleFunc("/api/joy/import-xml", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil || len(raw) == 0 {
			http.Error(w, "empty XML body", http.StatusBadRequest)
			return
		}
		imported, err := ImportSCXML(raw)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		prev := deps.Store.Get()
		if len(prev.Modifiers) > 0 {
			usedMods := map[string]bool{}
			directBound := map[string]bool{}
			for _, b := range imported.Bindings {
				if b.Modifier != "" {
					usedMods[strings.ToLower(b.Modifier)] = true
				} else {
					directBound[b.Stick+":"+b.Input] = true
				}
			}
			mods := append([]ModifierRule(nil), prev.Modifiers...)
			for i := range mods {
				slot := fmt.Sprintf("%s:button%d", mods[i].Stick, mods[i].ButtonNum)
				if mods[i].Enabled && directBound[slot] && !usedMods[strings.ToLower(mods[i].Key)] {
					mods[i].Enabled = false
				}
			}
			imported.Modifiers = mods
		}
		if len(prev.HardwareMap) > 0 {
			imported.HardwareMap = prev.HardwareMap
		}
		saved, saveErr := deps.Store.Set(imported)
		if saveErr != nil {
			log.Printf("Warning: could not persist imported XML profile: %v", saveErr)
		}
		deps.Hub.BroadcastJoyProfile(saved)
		writeJSON(w, http.StatusOK, map[string]any{
			"profile":       saved,
			"conflicts":     DetectConflicts(saved),
			"importedCount": len(saved.Bindings),
		})
	})

	mux.HandleFunc("/api/joy/export-xml", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := deps.Store.Get()
		xmlBytes, err := ExportSCXML(p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		fname := SCExportFilename(p.Name)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		if r.URL.Query().Get("download") == "1" {
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
		}
		_, _ = w.Write(xmlBytes)
	})

	mux.HandleFunc("/api/joy/export-xml-file", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Dir string `json:"dir"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.Dir) == "" {
			http.Error(w, "target directory required", http.StatusBadRequest)
			return
		}
		dir, err := resolveExportDir(req.Dir)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p := deps.Store.Get()
		xmlBytes, err := ExportSCXML(p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		fullPath := filepath.Join(dir, SCExportFilename(p.Name))
		if err := os.WriteFile(fullPath, xmlBytes, 0o644); err != nil {
			http.Error(w, "write XML failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"path":     fullPath,
			"filename": filepath.Base(fullPath),
			"bytes":    len(xmlBytes),
		})
	})

	// ---- Ops, Game.log, Refinery, Mining/Salvage & Overlay APIs ----
	mux.HandleFunc("/api/ops/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, deps.Ops.Snapshot())
	})

	mux.HandleFunc("/api/ops/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, deps.Ops.ResetSession())
	})

	mux.HandleFunc("/api/ops/mining", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ref := MiningSalvageReference()
		ref["rsSignatures"] = GetRSSignatureTable(deps.UEX)
		writeJSON(w, http.StatusOK, ref)
	})

	mux.HandleFunc("/api/ops/decode-rs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rsVal, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("rs")))
		writeJSON(w, http.StatusOK, DecodeRadarSignature(rsVal, deps.UEX))
	})

	// ---- Desktop GPWS Voice & Avionics Audio APIs ----
	mux.HandleFunc("/api/audio/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if deps.Audio == nil {
			writeJSON(w, http.StatusOK, AudioStatus{Player: "none", TTSBackend: "disabled"})
			return
		}
		writeJSON(w, http.StatusOK, deps.Audio.Status())
	})

	mux.HandleFunc("/api/audio/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if deps.Audio == nil {
			http.Error(w, "audio engine unavailable", http.StatusServiceUnavailable)
			return
		}
		var cfg AudioConfig
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&cfg); err != nil {
			http.Error(w, "invalid audio config JSON", http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, deps.Audio.UpdateConfig(cfg))
	})

	mux.HandleFunc("/api/audio/test", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if deps.Audio == nil {
			http.Error(w, "audio engine unavailable", http.StatusServiceUnavailable)
			return
		}
		var req struct {
			Kind string `json:"kind"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req)
		label := deps.Audio.TriggerTest(req.Kind)
		writeJSON(w, http.StatusOK, map[string]any{
			"triggered": label,
			"status":    deps.Audio.Status(),
		})
	})

	mux.HandleFunc("/api/refinery", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			snap := deps.Ops.Snapshot()
			writeJSON(w, http.StatusOK, map[string]any{
				"jobs": SortedRefineryJobs(snap.RefineryJobs),
			})
		case http.MethodPost:
			var req struct {
				Station     string  `json:"station"`
				Ore         string  `json:"ore"`
				Method      string  `json:"method"`
				SCU         float64 `json:"scu"`
				DurationMin float64 `json:"durationMin"`
				DurationSec int64   `json:"durationSec"`
				Notes       string  `json:"notes"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&req); err != nil {
				http.Error(w, "invalid refinery job JSON", http.StatusBadRequest)
				return
			}
			durSec := req.DurationSec
			if durSec <= 0 && req.DurationMin > 0 {
				durSec = int64(req.DurationMin * 60)
			}
			job, snap, err := deps.Ops.AddRefineryJob(RefineryJob{
				Station:     req.Station,
				Ore:         req.Ore,
				Method:      req.Method,
				SCU:         req.SCU,
				DurationSec: durSec,
				Notes:       req.Notes,
			})
			if err != nil {
				log.Printf("Warning: failed saving refinery jobs: %v", err)
			}
			writeJSON(w, http.StatusCreated, map[string]any{
				"job":  job,
				"ops":  snap,
				"jobs": SortedRefineryJobs(snap.RefineryJobs),
			})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/refinery/complete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.ID == "" {
			http.Error(w, "job id required", http.StatusBadRequest)
			return
		}
		snap, ok := deps.Ops.CompleteRefineryJob(req.ID)
		if !ok {
			http.Error(w, "job not found", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ops": snap, "jobs": SortedRefineryJobs(snap.RefineryJobs)})
	})

	mux.HandleFunc("/api/refinery/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.ID == "" {
			http.Error(w, "job id required", http.StatusBadRequest)
			return
		}
		snap, ok := deps.Ops.DeleteRefineryJob(req.ID)
		if !ok {
			http.Error(w, "job not found", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ops": snap, "jobs": SortedRefineryJobs(snap.RefineryJobs)})
	})

	mux.HandleFunc("/api/overlay/mode", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			snap := deps.Ops.Snapshot()
			writeJSON(w, http.StatusOK, map[string]any{
				"mode":      snap.OverlayMode,
				"connected": snap.OverlayConnected,
			})
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			http.Error(w, "invalid mode JSON", http.StatusBadRequest)
			return
		}
		var snap OpsSnapshot
		if strings.EqualFold(req.Mode, "cycle") || req.Mode == "" {
			snap = deps.Ops.CycleOverlayMode()
		} else {
			snap = deps.Ops.SetOverlayMode(req.Mode)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"mode":      snap.OverlayMode,
			"connected": snap.OverlayConnected,
		})
	})

	// ---- UEX Corp Trade & Commodity APIs ----
	mux.HandleFunc("/api/uex/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, deps.UEX.Status())
	})

	mux.HandleFunc("/api/uex/prices", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		writeJSON(w, http.StatusOK, map[string]any{
			"status":  deps.UEX.Status(),
			"entries": deps.UEX.Entries(q.Get("commodity"), q.Get("system")),
		})
	})

	mux.HandleFunc("/api/uex/routes", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		scu, _ := strconv.Atoi(q.Get("scu"))
		budget, _ := strconv.ParseInt(q.Get("budget"), 10, 64)
		maxRes, _ := strconv.Atoi(q.Get("max"))
		illegal := q.Get("illegal") == "1" || strings.EqualFold(q.Get("illegal"), "true")
		routes := deps.UEX.FindTradeRoutes(TradeQuery{
			SCU:            scu,
			Budget:         budget,
			System:         q.Get("system"),
			Commodity:      q.Get("commodity"),
			IncludeIllegal: illegal,
			MaxResults:     maxRes,
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"status": deps.UEX.Status(),
			"routes": routes,
		})
	})

	mux.HandleFunc("/api/uex/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		st, err := deps.UEX.Refresh(r.Context())
		resp := map[string]any{"status": st}
		if err != nil {
			resp["warning"] = err.Error()
		}
		writeJSON(w, http.StatusOK, resp)
	})

	mux.HandleFunc("/api/uex/key", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Key string `json:"key"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			http.Error(w, "invalid key JSON", http.StatusBadRequest)
			return
		}
		if err := deps.UEX.SetAPIKey(req.Key); err != nil {
			http.Error(w, "save key failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, deps.UEX.Status())
	})

	// ---- WebSocket Channels ----
	mux.HandleFunc("/ws/deck", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(wsReadLimit)
		client := &wsClient{conn: conn}
		deps.Hub.AddDeck(client)
		defer deps.Hub.RemoveDeck(client)

		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				break
			}
			var cmd clientCommand
			if err := json.Unmarshal(raw, &cmd); err != nil || cmd.Action == "" {
				continue
			}
			detail, trigErr := dispatchClientCommand(ctx, cmd, deps.MockGen, deps.Injector, deps.LiveActions, deps.Ops)
			ack := map[string]any{"action": cmd.Action, "detail": detail}
			if trigErr != nil {
				ack["error"] = trigErr.Error()
			}
			if b, err := json.Marshal(map[string]any{"_cmdAck": ack}); err == nil {
				_ = client.writeText(b)
			}
		}
	})

	mux.HandleFunc("/ws/joy", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(wsReadLimit)
		client := &wsClient{conn: conn}
		deps.Hub.AddJoy(client)
		defer deps.Hub.RemoveJoy(client)

		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				break
			}
		}
	})

	mux.HandleFunc("/ws/ops", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		isOverlay := strings.EqualFold(r.URL.Query().Get("client"), "overlay")
		conn.SetReadLimit(wsReadLimit)
		client := &wsClient{conn: conn}
		deps.Hub.AddOps(client, isOverlay)
		defer deps.Hub.RemoveOps(client)

		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				break
			}
			var msg struct {
				Type string `json:"type"`
				Mode string `json:"mode"`
			}
			if json.Unmarshal(raw, &msg) == nil && msg.Type == "overlay_mode" && deps.Ops != nil {
				if msg.Mode == "cycle" {
					deps.Ops.CycleOverlayMode()
				} else {
					deps.Ops.SetOverlayMode(msg.Mode)
				}
			}
		}
	})

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(wsReadLimit)
		client := &wsClient{conn: conn}
		deps.Hub.Add(client)
		defer deps.Hub.Remove(client)

		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				break
			}
			var cmd clientCommand
			if err := json.Unmarshal(raw, &cmd); err != nil || cmd.Action == "" {
				log.Printf("Touch Command RX (raw): %s", string(raw))
				continue
			}
			detail, trigErr := dispatchClientCommand(ctx, cmd, deps.MockGen, deps.Injector, deps.LiveActions, deps.Ops)
			ack := map[string]any{"action": cmd.Action, "detail": detail}
			if trigErr != nil {
				ack["error"] = trigErr.Error()
			}
			if b, err := json.Marshal(map[string]any{"_cmdAck": ack}); err == nil {
				_ = client.writeText(b)
			}
		}
	})

	return mux
}

func main() {
	listenAddr := flag.String("listen", "0.0.0.0:8080", "HTTP/WebSocket listen address")
	targetAddr := flag.String("target", "127.0.0.1:2942", "Star Citizen 5.0 gRPC telemetry host:port")
	passphraseFlag := flag.String("passphrase", os.Getenv("SC_TELEMETRY_PASSPHRASE"), "Star Citizen 5.0 telemetry passphrase (auto-discovered from attributes.xml if empty)")
	gameDirFlag := flag.String("game-dir", os.Getenv("SC_GAME_DIR"), "Optional Star Citizen install or Wine prefix path for passphrase discovery")
	serviceName := flag.String("service", "sc.game.telemetry.v1.GameTelemetryService", "gRPC service name")
	methodName := flag.String("method", "TelemetryStream", "gRPC server-streaming method name")
	protoPath := flag.String("proto", "", "Optional path to a custom sc_telemetry_v1.proto file")
	useReflect := flag.Bool("reflect", false, "Use gRPC server reflection instead of embedded .proto")
	mockMode := flag.Bool("mock", false, "Run simulated telemetry & ops stream for testing without Star Citizen")
	keymapPath := flag.String("keymap", "keymap.json", "Path to MFD touch/Stream Deck keymap JSON")
	inputMode := flag.String("input", "auto", "Unified Linux /dev/uinput mode: auto, uinput, or dry-run")
	profilePath := flag.String("profile", "data/hosas.local.json", "Path to saved VKB HOSAS profile JSON")
	gameLogPath := flag.String("gamelog", "", "Optional path to Star Citizen Game.log (auto-discovered if empty)")
	refineryPath := flag.String("refinery", "data/refinery.local.json", "Path to persistent refinery work-order timers JSON")
	settingsPath := flag.String("settings", "data/settings.local.json", "Path to local settings JSON (optional UEX API key)")
	uexKey := flag.String("uex-key", os.Getenv("UEX_API_KEY"), "Optional UEX Corp 2.0 API key")
	cacheDir := flag.String("cache-dir", "ship-cache", "Directory for cached top-down ship silhouettes")
	uexCacheDir := flag.String("uex-cache", "uex-cache", "Directory for cached UEX Corp commodity prices")
	audioEnabled := flag.Bool("audio", true, "Enable Linux desktop GPWS voice & cockpit audio alerts (PipeWire/PulseAudio)")
	audioCacheDir := flag.String("audio-cache", "audio-cache", "Directory for cached synthesized tones and TTS callouts")
	voiceModel := flag.String("voice-model", "", "Optional path to a Piper .onnx voice model for neural ship-computer voice")
	tokenFlag := flag.String("token", os.Getenv("SC_HUB_TOKEN"), "Shared token for non-loopback clients (default: generated and saved to -token-file)")
	tokenPath := flag.String("token-file", "data/token.local.json", "Where the generated LAN access token is stored")
	noAuth := flag.Bool("no-auth", false, "Disable the LAN token check (Host/Origin checks stay on)")
	allowHosts := flag.String("allow-host", "", "Comma-separated extra Host names clients may use (for example a mDNS name)")
	launchOverlay := flag.Bool("overlay", false, "Auto-launch the native KDE Plasma Wayland overlay runner")
	overlayMonitor := flag.String("overlay-monitor", "", "Optional Wayland monitor connector for the overlay (e.g. DP-1, DP-2)")
	flag.Parse()

	lanToken := strings.TrimSpace(*tokenFlag)
	switch {
	case *noAuth:
		lanToken = ""
		log.Println("WARNING: -no-auth set; anyone who can reach the listen address can send keystrokes")
	case lanToken == "":
		t, err := loadOrCreateToken(*tokenPath)
		if err != nil {
			log.Fatalf("Failed to prepare LAN access token: %v", err)
		}
		lanToken = t
	}
	guard := newAccessGuard(lanToken, *allowHosts)

	km, loadedFromFile, err := LoadKeyMap(*keymapPath)
	if err != nil {
		log.Fatalf("Failed to load keymap: %v", err)
	}
	if loadedFromFile {
		log.Printf("Loaded %d touch keybindings from %s", len(km), *keymapPath)
	} else {
		log.Printf("Keymap file %s not found; using %d built-in defaults", *keymapPath, len(km))
	}

	unifiedInput, err := NewUnifiedInput(*inputMode, *mockMode, km)
	if err != nil {
		log.Fatalf("Failed to initialize unified input backend: %v", err)
	}
	defer func() {
		if err := unifiedInput.Close(); err != nil {
			log.Printf("Error closing input backend: %v", err)
		}
	}()
	log.Printf("Unified Cockpit Input Ready: %s (MFD Touch + VKB Modifier Bridge)", unifiedInput.BackendName())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	hub := NewHub(unifiedInput.BackendName(), km)
	liveActions := &LiveActionClient{}

	// HOSAS Store & Live Dual VKB Evdev Monitor
	store := NewProfileStore(*profilePath, unifiedInput)
	monitor := NewStickMonitor(unifiedInput, func(snap LiveMonitorSnapshot) {
		hub.BroadcastJoyLive(snap)
	})
	unifiedInput.onModChanged = func(_ []string) {
		hub.BroadcastJoyLive(monitor.Snapshot())
	}
	go monitor.Run(ctx)

	// Desktop GPWS Voice & Avionics Audio Engine (PipeWire/PulseAudio)
	audioEngine := NewCockpitAudio("data/audio.local.json", *audioCacheDir, "sounds", *voiceModel, *audioEnabled, false)
	hub.AttachAudio(audioEngine)
	audioEngine.Run(ctx)
	audioSt := audioEngine.Status()
	log.Printf("Desktop Cockpit Audio Ready: enabled=%v player=%s tts=%s (drop custom WAVs in sounds/ or install espeak-ng/piper for voice)",
		audioSt.Config.Enabled, audioSt.Player, audioSt.TTSBackend)

	// Ops Manager (Game.log tailer + Session aUEC + Refinery timers + Overlay mode)
	ops := NewOpsManager(*gameLogPath, *refineryPath, *mockMode, func(snap OpsSnapshot) {
		hub.BroadcastOps(snap)
	})
	hub.AttachOps(ops)
	ops.Run(ctx)

	// UEX Corp Trade & Commodity Client
	uex := NewUEXClient(*uexKey, *settingsPath, *uexCacheDir)
	if !*mockMode {
		go func() {
			syncCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			_, _ = uex.Refresh(syncCtx)
		}()
	}

	var mockGen *MockTelemetry
	if *mockMode {
		log.Println("Starting in MOCK mode (full SC 5.0 telemetry @ 10 Hz + simulated Ops/Refinery)")
		mockGen = NewMockTelemetry()
		go mockGen.Run(ctx, hub)
	} else {
		go runLiveTelemetry(ctx, StreamConfig{
			Target:     *targetAddr,
			Service:    *serviceName,
			Method:     *methodName,
			ProtoPath:  *protoPath,
			UseReflect: *useReflect,
			Passphrase: *passphraseFlag,
			GameDir:    *gameDirFlag,
		}, hub, liveActions)
	}

	mux := newAppMux(ctx, AppDeps{
		Hub:         hub,
		MockGen:     mockGen,
		Injector:    unifiedInput,
		LiveActions: liveActions,
		Store:       store,
		Monitor:     monitor,
		Ops:         ops,
		UEX:         uex,
		Audio:       audioEngine,
		CacheDir:    *cacheDir,
	})

	srv := &http.Server{
		Addr:              *listenAddr,
		Handler:           guard.Wrap(mux),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	_, port, _ := net.SplitHostPort(*listenAddr)
	if port == "" {
		port = "8080"
	}

	fmt.Printf("SC-RiceyHUB Unified Cockpit Suite listening on http://127.0.0.1:%s\n", port)
	fmt.Printf("  HUD Overlay Page: http://127.0.0.1:%s/overlay.html\n", port)
	for _, ip := range detectLANIPs() {
		if lanToken != "" {
			fmt.Printf("  Second-Screen / Chromebook: http://%s:%s/?token=%s\n", ip, port, lanToken)
		} else {
			fmt.Printf("  Second-Screen / Chromebook: http://%s:%s/\n", ip, port)
		}
	}

	// Optional native KDE Wayland overlay auto-launch
	if *launchOverlay {
		go func() {
			time.Sleep(400 * time.Millisecond)
			script := filepath.Join("overlay", "sc-ricey-overlay.py")
			if _, err := os.Stat(script); err != nil {
				log.Printf("Overlay script not found at %s", script)
				return
			}
			args := []string{script, "--url", fmt.Sprintf("http://127.0.0.1:%s", port)}
			if strings.TrimSpace(*overlayMonitor) != "" {
				args = append(args, "--monitor", strings.TrimSpace(*overlayMonitor))
			}
			cmd := exec.CommandContext(ctx, "python3", args...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil && ctx.Err() == nil {
				log.Printf("Overlay runner exited: %v", err)
			}
		}()
	}

	go func() {
		<-ctx.Done()
		log.Println("Shutting down SC-RiceyHUB...")
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("HTTP server error: %v", err)
	}
}
