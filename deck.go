package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
)

// DeckTheme holds sRGB hex colors matching the web MFD's 17 manufacturer palettes.
type DeckTheme struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	BgVoid    string `json:"bgVoid"`
	BgCard    string `json:"bgCard"`
	Primary   string `json:"primary"`
	Secondary string `json:"secondary"`
	Warn      string `json:"warn"`
	Danger    string `json:"danger"`
	Ok        string `json:"ok"`
	TextMain  string `json:"textMain"`
	TextMuted string `json:"textMuted"`
}

// DeckButtonState describes the current visual and logical state of one MFD switch button.
type DeckButtonState struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Sub           string `json:"sub"`
	KeyHint       string `json:"keyHint"`
	Category      string `json:"category"`
	Tone          string `json:"tone"` // primary, warn, danger, ok
	Active        bool   `json:"active"`
	Standby       bool   `json:"standby,omitempty"`
	Transitioning bool   `json:"transitioning,omitempty"`
}

// DeckTileState describes one read-only live telemetry readout tile.
type DeckTileState struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Value    string `json:"value"`
	Sub      string `json:"sub"`
	Tone     string `json:"tone"` // primary, ok, warn, danger, muted
	Pct      *int   `json:"pct,omitempty"`
	Pct2     *int   `json:"pct2,omitempty"`
	Faces    []int  `json:"faces,omitempty"`
	Flashing bool   `json:"flashing,omitempty"`
	Extra    string `json:"extra,omitempty"`
}

// DeckStateSnapshot is the canonical Stream Deck / external controller state pushed over /ws/deck and /api/deck/state.
type DeckStateSnapshot struct {
	Connected       bool                       `json:"connected"`
	Mode            string                     `json:"mode"`
	InputBackend    string                     `json:"inputBackend"`
	NativeActions50 bool                       `json:"nativeActions50"`
	HasVehicle      bool                       `json:"hasVehicle"`
	ShipName        string                     `json:"shipName"`
	ShipClass       string                     `json:"shipClass"`
	ThemeID         string                     `json:"themeId"`
	Theme           DeckTheme                  `json:"theme"`
	Buttons         map[string]DeckButtonState `json:"buttons"`
	Tiles           map[string]DeckTileState   `json:"tiles"`
	Annunciators    map[string]string          `json:"annunciators"`
	NativeActions   []TriggerableActionInfo    `json:"nativeActions,omitempty"`
}

// manufacturerThemeOrder checks Mirai before MISC, matching web/index.html.
var manufacturerThemeOrder = []string{
	"mirai", "aegis", "rsi", "anvil", "crusader", "drake", "origin",
	"misc", "argo", "cnou", "aopoa", "gatac", "banu", "esperia",
	"kruger", "tumbril", "greycat",
}

var manufacturerThemeKeys = map[string][]string{
	"aegis":    {"aegis", "aegs"},
	"rsi":      {"rsi", "roberts space"},
	"anvil":    {"anvil", "anvl"},
	"crusader": {"crusader", "crus"},
	"drake":    {"drake", "drak"},
	"origin":   {"origin", "orig"},
	"misc":     {"misc", "musashi"},
	"mirai":    {"mirai", "mira"},
	"argo":     {"argo"},
	"cnou":     {"cnou", "consolidated outland", "consolidated"},
	"aopoa":    {"aopoa", "xian", "xi'an"},
	"gatac":    {"gatac", "gama"},
	"banu":     {"banu"},
	"esperia":  {"esperia", "espr", "vanduul", "tevarin"},
	"kruger":   {"kruger", "krig"},
	"tumbril":  {"tumbril", "tmbl"},
	"greycat":  {"greycat", "grin"},
}

// ManufacturerThemes maps manufacturer IDs to sRGB palettes derived from the OKLCH themes in web/index.html.
var ManufacturerThemes = map[string]DeckTheme{
	"aegis":    {ID: "aegis", Label: "AEGIS", BgVoid: "#060b12", BgCard: "#0b1420", Primary: "#2ec4e8", Secondary: "#4b8cf5", Warn: "#ebb038", Danger: "#e84a3c", Ok: "#38d688", TextMain: "#e4eff5", TextMuted: "#7f96a8"},
	"rsi":      {ID: "rsi", Label: "RSI", BgVoid: "#050914", BgCard: "#0a1122", Primary: "#7ab3f2", Secondary: "#dde6f2", Warn: "#f0b93c", Danger: "#e6493a", Ok: "#42d4c8", TextMain: "#eaf1fa", TextMuted: "#869ab8"},
	"anvil":    {ID: "anvil", Label: "ANVIL", BgVoid: "#050e09", BgCard: "#0a1911", Primary: "#33d67d", Secondary: "#4bc0d9", Warn: "#f0b93c", Danger: "#e6493a", Ok: "#47de74", TextMain: "#e6f5ec", TextMuted: "#7fa08e"},
	"crusader": {ID: "crusader", Label: "CRUSADER", BgVoid: "#090c14", BgCard: "#121723", Primary: "#e8544d", Secondary: "#e8edf5", Warn: "#edb83b", Danger: "#e63e37", Ok: "#42cfc0", TextMain: "#f0f4fa", TextMuted: "#8c96a8"},
	"drake":    {ID: "drake", Label: "DRAKE", BgVoid: "#0d0d07", BgCard: "#16160d", Primary: "#ebb038", Secondary: "#55d15c", Warn: "#e68a2e", Danger: "#e34636", Ok: "#55d15c", TextMain: "#f0ecd6", TextMuted: "#9e9878"},
	"origin":   {ID: "origin", Label: "ORIGIN", BgVoid: "#0d111a", BgCard: "#171d2a", Primary: "#dce6f0", Secondary: "#5e94f5", Warn: "#edc14c", Danger: "#e8514a", Ok: "#42d1b2", TextMain: "#f5f8fc", TextMuted: "#99a4b8"},
	"misc":     {ID: "misc", Label: "MISC", BgVoid: "#0f0b08", BgCard: "#1a140f", Primary: "#f08535", Secondary: "#80d1e8", Warn: "#f2c63d", Danger: "#e84838", Ok: "#3cd191", TextMain: "#f5ede6", TextMuted: "#9e8e82"},
	"mirai":    {ID: "mirai", Label: "MIRAI", BgVoid: "#0c050d", BgCard: "#150a17", Primary: "#f24472", Secondary: "#45d4e6", Warn: "#f2c23d", Danger: "#ed3e47", Ok: "#42d9cf", TextMain: "#faf0f5", TextMuted: "#a3859c"},
	"argo":     {ID: "argo", Label: "ARGO", BgVoid: "#0e0b07", BgCard: "#18130c", Primary: "#f08a24", Secondary: "#f2cf3d", Warn: "#f2d23d", Danger: "#e64735", Ok: "#47cc73", TextMain: "#f7efe4", TextMuted: "#a39480"},
	"cnou":     {ID: "cnou", Label: "CNOU", BgVoid: "#060c10", BgCard: "#0c151c", Primary: "#3cc7d9", Secondary: "#ebb946", Warn: "#edb83d", Danger: "#e6493a", Ok: "#3cd1a3", TextMain: "#e6f2f5", TextMuted: "#8298a3"},
	"aopoa":    {ID: "aopoa", Label: "AOPOA", BgVoid: "#0a0612", BgCard: "#130b21", Primary: "#c475f5", Secondary: "#59c4ed", Warn: "#f0c248", Danger: "#eb4949", Ok: "#42d4c2", TextMain: "#f2eafc", TextMuted: "#9b8ab5"},
	"gatac":    {ID: "gatac", Label: "GATAC", BgVoid: "#040e0d", BgCard: "#091a18", Primary: "#2ed6ba", Secondary: "#ebb842", Warn: "#edb83d", Danger: "#e84a3c", Ok: "#38d9a3", TextMain: "#e8f7f5", TextMuted: "#80a39f"},
	"banu":     {ID: "banu", Label: "BANU", BgVoid: "#0d0a06", BgCard: "#17120c", Primary: "#ecc654", Secondary: "#54cfb0", Warn: "#ed9a3b", Danger: "#e6493a", Ok: "#4cd1a5", TextMain: "#f5f0e1", TextMuted: "#a1947c"},
	"esperia":  {ID: "esperia", Label: "ESPERIA", BgVoid: "#0d0606", BgCard: "#170b0b", Primary: "#e83f38", Secondary: "#cfd8e3", Warn: "#eb9e38", Danger: "#eb332e", Ok: "#45ccb8", TextMain: "#f5e8e8", TextMuted: "#9c8080"},
	"kruger":   {ID: "kruger", Label: "KRUGER", BgVoid: "#0b0e12", BgCard: "#141920", Primary: "#d4dde6", Secondary: "#e0c86e", Warn: "#ebbf4b", Danger: "#e64e40", Ok: "#47ccab", TextMain: "#f2f5f7", TextMuted: "#949ea8"},
	"tumbril":  {ID: "tumbril", Label: "TUMBRIL", BgVoid: "#080d06", BgCard: "#11190c", Primary: "#89d147", Secondary: "#ebad3d", Warn: "#edb13b", Danger: "#e64a38", Ok: "#7ad457", TextMain: "#edf5e6", TextMuted: "#8c9c82"},
	"greycat":  {ID: "greycat", Label: "GREYCAT", BgVoid: "#0d0d08", BgCard: "#17170f", Primary: "#f2d63b", Secondary: "#bcc4cf", Warn: "#ed9a34", Danger: "#e64836", Ok: "#47cc78", TextMain: "#f7f5e6", TextMuted: "#9e9c88"},
}

type deckButtonSpec struct {
	ID       string
	Title    string
	Category string
	Tone     string
}

var defaultDeckButtons = []deckButtonSpec{
	{ID: "ship.power", Title: "POWER", Category: "power", Tone: "primary"},
	{ID: "ship.engines", Title: "ENGINES", Category: "power", Tone: "primary"},
	{ID: "ship.shields", Title: "SHIELDS", Category: "power", Tone: "primary"},
	{ID: "ship.weapons", Title: "WEAPONS", Category: "power", Tone: "primary"},
	{ID: "ship.landing_gear", Title: "GEAR", Category: "flight", Tone: "warn"},
	{ID: "ship.vtol", Title: "VTOL", Category: "flight", Tone: "warn"},
	{ID: "ship.transform", Title: "CONFIG", Category: "flight", Tone: "primary"},
	{ID: "ship.coupled", Title: "COUPLED", Category: "flight", Tone: "primary"},
	{ID: "ship.lights", Title: "LIGHTS", Category: "flight", Tone: "primary"},
	{ID: "ship.doors", Title: "DOORS", Category: "flight", Tone: "primary"},
	{ID: "ship.door_locks", Title: "LOCKS", Category: "flight", Tone: "primary"},
	{ID: "ship.cruise", Title: "CRUISE", Category: "flight", Tone: "primary"},
	{ID: "ship.quantum", Title: "QUANTUM", Category: "flight", Tone: "secondary"},
	{ID: "ship.master_mode", Title: "SCM MODE", Category: "flight", Tone: "primary"},
	{ID: "ship.ping", Title: "PING", Category: "flight", Tone: "primary"},
	{ID: "ship.decoy", Title: "DECOY", Category: "weapons", Tone: "warn"},
	{ID: "ship.noise", Title: "NOISE", Category: "weapons", Tone: "primary"},
	{ID: "ship.esp", Title: "ESP", Category: "systems", Tone: "primary"},
	{ID: "ship.gsafe", Title: "G-SAFE", Category: "systems", Tone: "primary"},
	{ID: "ship.speed_limiter", Title: "SPD LIM", Category: "systems", Tone: "primary"},
	{ID: "ship.light_amp", Title: "LIGHT AMP", Category: "systems", Tone: "primary"},
	{ID: "ship.gimbal", Title: "GIMBALS", Category: "weapons", Tone: "primary"},
	{ID: "ship.staggered_fire", Title: "STAGGER", Category: "weapons", Tone: "primary"},
	{ID: "hub.overlay_toggle", Title: "OVERLAY", Category: "ops", Tone: "primary"},
}

// DeckStateTracker parses live telemetry frames into a normalized DeckStateSnapshot
// and deduplicates updates so Stream Deck clients only redraw when visible state changes.
type DeckStateTracker struct {
	mu             sync.RWMutex
	keymap         KeyMap
	snap           DeckStateSnapshot
	lastJSON       []byte
	dirty          bool
	lastShipKey    string
	lastShipClass  string
	lastH2Pct      *int
	lastQTPct      *int
	lastGMax       float64
	lastMasterMode string
}

func NewDeckStateTracker(inputBackend string, km KeyMap) *DeckStateTracker {
	t := &DeckStateTracker{
		keymap: km,
	}
	t.snap = t.initialSnapshot(inputBackend)
	t.lastJSON, _ = json.Marshal(t.snap)
	return t
}

func (d *DeckStateTracker) initialSnapshot(inputBackend string) DeckStateSnapshot {
	theme := ManufacturerThemes["aegis"]
	buttons := make(map[string]DeckButtonState, len(defaultDeckButtons))
	for _, spec := range defaultDeckButtons {
		sub := "--"
		if spec.ID == "ship.ping" {
			sub = "RADAR"
		} else if spec.ID == "hub.overlay_toggle" {
			sub = "MINI"
		}
		buttons[spec.ID] = DeckButtonState{
			ID:       spec.ID,
			Title:    spec.Title,
			Sub:      sub,
			KeyHint:  formatKeyHint(d.keymap, spec.ID),
			Category: spec.Category,
			Tone:     spec.Tone,
			Active:   spec.ID == "hub.overlay_toggle",
		}
	}

	annKeys := []string{"pwr", "wpn", "thr", "shld", "cool", "qdrv", "radr", "prox", "hit", "misl"}
	anns := make(map[string]string, len(annKeys))
	for _, k := range annKeys {
		anns[k] = "off"
	}

	tiles := map[string]DeckTileState{
		"tile.shields":     {ID: "tile.shields", Title: "SHIELDS", Value: "--%", Sub: "NO DATA", Tone: "muted"},
		"tile.hull":        {ID: "tile.hull", Title: "HULL", Value: "--%", Sub: "NO DATA", Tone: "muted"},
		"tile.speed":       {ID: "tile.speed", Title: "SPEED", Value: "--", Sub: "m/s", Tone: "muted"},
		"tile.altitude":    {ID: "tile.altitude", Title: "ALTITUDE", Value: "--", Sub: "AGL --", Tone: "muted"},
		"tile.fuel":        {ID: "tile.fuel", Title: "FUEL", Value: "H2 --%", Sub: "QT --%", Tone: "muted"},
		"tile.gforce":      {ID: "tile.gforce", Title: "G-FORCE", Value: "-- G", Sub: "LOAD", Tone: "muted"},
		"tile.annunciator": {ID: "tile.annunciator", Title: "STATUS", Value: "STANDBY", Sub: "NO LINK", Tone: "muted"},
		"tile.vitals":      {ID: "tile.vitals", Title: "VITALS", Value: "HP --%", Sub: "O2 --% | -- BPM", Tone: "muted"},
		"tile.auec":        {ID: "tile.auec", Title: "aUEC", Value: "+0", Sub: "0/hr", Tone: "muted"},
		"tile.combat":      {ID: "tile.combat", Title: "COMBAT", Value: "0K / 0D", Sub: "CLEAR", Tone: "ok"},
		"tile.refinery":    {ID: "tile.refinery", Title: "REFINERY", Value: "NONE", Sub: "0 JOBS", Tone: "muted"},
	}

	return DeckStateSnapshot{
		Connected:    false,
		Mode:         "live",
		InputBackend: inputBackend,
		ShipName:     "NO VESSEL",
		ShipClass:    "WAITING FOR TELEMETRY",
		ThemeID:      theme.ID,
		Theme:        theme,
		Buttons:      buttons,
		Tiles:        tiles,
		Annunciators: anns,
	}
}

// Snapshot returns a copy of the latest serialized JSON snapshot.
func (d *DeckStateTracker) SnapshotJSON() []byte {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]byte(nil), d.lastJSON...)
}

// ActiveShip returns the currently piloted vessel's metadata for cargo/spec lookup.
func (d *DeckStateTracker) ActiveShip() (hasVeh bool, displayName, rawName, className string) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.snap.HasVehicle, d.snap.ShipName, d.lastShipKey, d.lastShipClass
}

// UpdateMeta updates connection/mode metadata and returns the new JSON if changed.
func (d *DeckStateTracker) UpdateMeta(meta MetaStatus) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.snap.Connected != meta.Connected {
		d.snap.Connected = meta.Connected
		d.dirty = true
	}
	if d.snap.Mode != meta.Mode {
		d.snap.Mode = meta.Mode
		d.dirty = true
	}
	if d.snap.InputBackend != meta.InputBackend {
		d.snap.InputBackend = meta.InputBackend
		d.dirty = true
	}
	if d.snap.NativeActions50 != meta.NativeActions50 {
		d.snap.NativeActions50 = meta.NativeActions50
		d.dirty = true
	}
	if !meta.Connected && meta.Mode != "mock" {
		d.setTileLocked("tile.annunciator", DeckTileState{
			ID:    "tile.annunciator",
			Title: "STATUS",
			Value: "OFFLINE",
			Sub:   "WAIT SC",
			Tone:  "muted",
		})
	}
	return d.commitLocked()
}

// UpdateNativeActions updates discovered Star Citizen 5.0 actions and returns new JSON if changed.
func (d *DeckStateTracker) UpdateNativeActions(actions []TriggerableActionInfo) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.snap.NativeActions = append([]TriggerableActionInfo(nil), actions...)
	d.dirty = true
	return d.commitLocked()
}

// UpdateTelemetry merges a raw telemetry JSON frame and returns the new DeckStateSnapshot JSON only if it visually changed.
func (d *DeckStateTracker) UpdateTelemetry(raw []byte) ([]byte, bool) {
	var frame map[string]any
	if err := json.Unmarshal(raw, &frame); err != nil {
		return nil, false
	}
	return d.UpdateTelemetryMap(frame)
}

// UpdateTelemetryMap merges an already-decoded telemetry frame map without re-unmarshaling JSON.
func (d *DeckStateTracker) UpdateTelemetryMap(frame map[string]any) ([]byte, bool) {
	if frame == nil {
		return nil, false
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	hasVeh := false
	if vehObj, ok := frame["vehicle"].(map[string]any); ok {
		if _, hasState := vehObj["state"].(map[string]any); hasState {
			hasVeh = true
		}
		d.applyVehicleLocked(vehObj)
	}
	if wepObj, ok := frame["weapons"].(map[string]any); ok {
		d.applyWeaponsLocked(wepObj)
	}
	if actorObj, ok := frame["actor"].(map[string]any); ok {
		d.applyActorLocked(actorObj, hasVeh)
	}

	return d.commitLocked()
}

// UpdateOps merges live Game.log Ops, aUEC session tracking, Refinery timers, and Overlay mode into DeckStateSnapshot.
func (d *DeckStateTracker) UpdateOps(ops OpsSnapshot) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Overlay toggle button
	mode := strings.ToLower(strings.TrimSpace(ops.OverlayMode))
	switch mode {
	case "expanded":
		d.setButtonLocked("hub.overlay_toggle", "OVERLAY", "DRAWER", true, false, false)
	case "hidden":
		d.setButtonLocked("hub.overlay_toggle", "OVERLAY", "HIDDEN", false, false, false)
	default:
		d.setButtonLocked("hub.overlay_toggle", "OVERLAY", "MINI HUD", true, true, false)
	}

	// aUEC tile
	auecTone := "primary"
	if ops.SessionDeltaUEC > 0 {
		auecTone = "ok"
	} else if ops.SessionDeltaUEC < 0 {
		auecTone = "danger"
	} else if !ops.UECTracked {
		auecTone = "muted"
	}
	auecVal := formatCompactSignedUEC(ops.SessionDeltaUEC)
	auecSub := formatCompactUEC(ops.UECPerHour) + "/hr"
	if ops.CurrentUEC > 0 {
		auecSub = formatCompactUEC(ops.UECPerHour) + "/hr · " + formatCompactUEC(ops.CurrentUEC)
	}
	d.setTileLocked("tile.auec", DeckTileState{
		ID:    "tile.auec",
		Title: "aUEC",
		Value: auecVal,
		Sub:   auecSub,
		Tone:  auecTone,
		Extra: ops.Location,
	})

	// Combat K/D tile
	combatTone := "ok"
	if ops.Deaths > ops.Kills {
		combatTone = "danger"
	} else if ops.Kills > 0 {
		combatTone = "primary"
	}
	combatSub := fmt.Sprintf("VEH %d", ops.VehicleKills)
	if ops.LastCombat != "" {
		combatSub = ops.LastCombat
		if len(combatSub) > 18 {
			combatSub = combatSub[:18]
		}
	}
	d.setTileLocked("tile.combat", DeckTileState{
		ID:    "tile.combat",
		Title: "COMBAT",
		Value: fmt.Sprintf("%dK / %dD", ops.Kills, ops.Deaths),
		Sub:   combatSub,
		Tone:  combatTone,
	})

	// Refinery timer tile
	refTile := DeckTileState{
		ID:    "tile.refinery",
		Title: "REFINERY",
		Value: "NONE",
		Sub:   "0 JOBS",
		Tone:  "muted",
	}
	if ops.RefineryReadyCount > 0 {
		label := "READY!"
		if ops.RefineryReadyCount > 1 {
			label = fmt.Sprintf("%d READY!", ops.RefineryReadyCount)
		}
		sub := "PICK UP ORDER"
		if ops.NextRefineryLabel != "" {
			sub = ops.NextRefineryLabel
		}
		refTile = DeckTileState{
			ID:       "tile.refinery",
			Title:    "REFINERY",
			Value:    label,
			Sub:      sub,
			Tone:     "ok",
			Flashing: true,
		}
	} else if ops.RefineryActiveCount > 0 {
		pct := ops.NextRefineryPct
		refTile = DeckTileState{
			ID:    "tile.refinery",
			Title: "REFINERY",
			Value: formatShortDuration(ops.NextRefinerySec),
			Sub:   ops.NextRefineryLabel,
			Tone:  "warn",
			Pct:   &pct,
		}
	}
	d.setTileLocked("tile.refinery", refTile)

	return d.commitLocked()
}

func (d *DeckStateTracker) commitLocked() ([]byte, bool) {
	if !d.dirty {
		return nil, false
	}
	d.dirty = false
	b, err := json.Marshal(d.snap)
	if err != nil {
		return nil, false
	}
	if bytes.Equal(b, d.lastJSON) {
		return nil, false
	}
	d.lastJSON = b
	return append([]byte(nil), b...), true
}

func intPtrEqual(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func intSliceEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func tileEqual(a, b DeckTileState) bool {
	return a.ID == b.ID &&
		a.Title == b.Title &&
		a.Value == b.Value &&
		a.Sub == b.Sub &&
		a.Tone == b.Tone &&
		a.Flashing == b.Flashing &&
		a.Extra == b.Extra &&
		intPtrEqual(a.Pct, b.Pct) &&
		intPtrEqual(a.Pct2, b.Pct2) &&
		intSliceEqual(a.Faces, b.Faces)
}

func (d *DeckStateTracker) setTileLocked(id string, next DeckTileState) {
	if prev, ok := d.snap.Tiles[id]; ok && tileEqual(prev, next) {
		return
	}
	d.snap.Tiles[id] = next
	d.dirty = true
}

func (d *DeckStateTracker) setButtonLocked(id, title, sub string, active, standby, transitioning bool) {
	btn, ok := d.snap.Buttons[id]
	if !ok {
		return
	}
	next := btn
	if title != "" {
		next.Title = title
	}
	next.Sub = sub
	next.Active = active
	next.Standby = standby
	next.Transitioning = transitioning
	if next == btn {
		return
	}
	d.snap.Buttons[id] = next
	d.dirty = true
}

func (d *DeckStateTracker) setButtonToneLocked(id, tone string) {
	btn, ok := d.snap.Buttons[id]
	if !ok || btn.Tone == tone {
		return
	}
	btn.Tone = tone
	d.snap.Buttons[id] = btn
	d.dirty = true
}

func (d *DeckStateTracker) setVehicleMetaLocked(hasVeh bool, shipName, shipClass string) {
	if d.snap.HasVehicle != hasVeh {
		d.snap.HasVehicle = hasVeh
		d.dirty = true
	}
	if d.snap.ShipName != shipName {
		d.snap.ShipName = shipName
		d.dirty = true
	}
	if d.snap.ShipClass != shipClass {
		d.snap.ShipClass = shipClass
		d.dirty = true
	}
}

func (d *DeckStateTracker) applyVehicleLocked(vehFrame map[string]any) {
	vs, ok := vehFrame["state"].(map[string]any)
	if !ok || vs == nil {
		d.setVehicleMetaLocked(false, "NO VESSEL", "ON FOOT / EVA")
		return
	}

	rawName := strings.TrimSpace(asString(vs["name"]))
	mfg := strings.TrimSpace(asString(vs["manufacturer"]))
	cls := strings.TrimSpace(asString(vs["className"]))
	shipKey := rawName
	if shipKey == "" {
		shipKey = cls
	}
	if shipKey != d.lastShipKey {
		d.lastShipKey = shipKey
		d.lastH2Pct = nil
		d.lastQTPct = nil
		d.lastGMax = 0
		d.lastMasterMode = "SCM"
	}
	d.lastShipClass = cls
	if d.lastMasterMode == "" {
		d.lastMasterMode = "SCM"
	}
	shipName := formatShipDisplayName(cls, rawName)

	if themeID := DetectManufacturerTheme(mfg, rawName+" "+cls); themeID != "" {
		if theme, ok := ManufacturerThemes[themeID]; ok && d.snap.ThemeID != themeID {
			d.snap.ThemeID = themeID
			d.snap.Theme = theme
			d.dirty = true
		}
	}

	vtype := cleanEnumValue(asString(vs["type"]), "VEHICLE_TYPE_")
	isSurfaceVeh := vtype == "GROUND" || vtype == "GRAVLEV" || vtype == "BOAT"
	mfgLabel := mfg
	if mfgLabel == "" && d.snap.Theme.Label != "" {
		mfgLabel = d.snap.Theme.Label
	}
	clsDisplay := cls
	if strings.Contains(clsDisplay, "_") {
		clsDisplay = ""
	}
	var classParts []string
	for _, p := range []string{mfgLabel, clsDisplay, vtype} {
		if p != "" && p != "--" && p != "UNSPECIFIED" {
			classParts = append(classParts, p)
		}
	}
	d.setVehicleMetaLocked(true, shipName, strings.Join(classParts, " • "))

	pwr := asMap(vs["power"])
	fl := asMap(vs["flight"])
	fst := asMap(fl["state"])
	fset := asMap(fl["settings"])
	fin := asMap(fl["instruments"])
	shld := asMap(vs["shields"])
	mm := asMap(vs["masterMode"])
	doors := asMap(vs["doors"])
	isSC410 := shld == nil && mm == nil
	isLanded := asBool(fst["isLanded"])

	// Annunciators (parsed first so SC 4.10 fallbacks can reference shld/hit/qdrv)
	annRaw := asMap(vs["annunciators"])
	annKeys := []string{"pwr", "wpn", "thr", "shld", "cool", "qdrv", "radr", "prox", "hit", "misl"}
	highestSev := 0 // 0=off, 1=nominal, 2=minor, 3=minor_flash, 4=major, 5=major_flash
	highestKey := ""
	highestState := "off"

	for _, k := range annKeys {
		st := normalizeAnnunciator(asString(annRaw[k]))
		if d.snap.Annunciators[k] != st {
			d.snap.Annunciators[k] = st
			d.dirty = true
		}
		sev := annunciatorSeverity(st)
		if sev > highestSev {
			highestSev = sev
			highestKey = strings.ToUpper(k)
			highestState = st
		}
	}

	// Power buttons
	pwrOn := asBool(pwr["powerplants"])
	engOn := asBool(pwr["engines"])
	shldOn := asBool(pwr["shieldGenerators"]) || asBool(pwr["shieldEmitters"])
	wpnOn := asBool(pwr["weapons"])

	d.setButtonLocked("ship.power", "POWER", ternary(pwrOn, "ONLINE", "OFF"), pwrOn, false, false)
	d.setButtonLocked("ship.engines", "ENGINES", ternary(engOn, "ONLINE", "OFF"), engOn, false, false)
	d.setButtonLocked("ship.shields", "SHIELDS", ternary(shldOn, "ACTIVE", "OFF"), shldOn, false, false)
	d.setButtonLocked("ship.weapons", "WEAPONS", ternary(wpnOn, "ARMED", "OFF"), wpnOn, false, false)

	// Deployment switches (gear, vtol, config)
	applyDeploy := func(id, title string, raw any) {
		s := cleanEnumValue(asString(raw), "VEHICLE_COMPONENT_DEPLOYMENT_STATE_")
		active := s == "DEPLOYED"
		trans := s == "DEPLOYING" || s == "RETRACTING"
		sub := s
		if sub == "DEPLOYED" && id == "ship.landing_gear" {
			sub = "DOWN"
		} else if sub == "RETRACTED" && id == "ship.landing_gear" {
			sub = "UP"
		}
		d.setButtonLocked(id, title, sub, active, false, trans)
	}
	applyDeploy("ship.landing_gear", "GEAR", fst["gear"])
	applyDeploy("ship.vtol", "VTOL", fst["vtol"])
	applyDeploy("ship.transform", "CONFIG", fst["transformation"])

	lightsOn := asBool(vs["lightsEnabled"])
	d.setButtonLocked("ship.lights", "LIGHTS", ternary(lightsOn, "ON", "OFF"), lightsOn, false, false)

	if doors == nil {
		d.setButtonLocked("ship.doors", "DOORS", "N/A", false, false, false)
		d.setButtonLocked("ship.door_locks", "LOCKS", "N/A", false, false, false)
	} else {
		openState := asString(doors["openState"])
		lockState := asString(doors["lockState"])
		doorOpen := strings.Contains(openState, "OPENED")
		doorLocked := strings.Contains(lockState, "LOCKED") && !strings.Contains(lockState, "UNLOCKED")
		d.setButtonLocked("ship.doors", "DOORS", ternary(doorOpen, "OPEN", "CLOSED"), doorOpen, false, false)
		d.setButtonLocked("ship.door_locks", "LOCKS", ternary(doorLocked, "LOCKED", "UNLOCKED"), doorLocked, false, false)
	}

	// IFCS & Flight settings
	applyAvail := func(id, title, onLabel, offLabel string, raw any) {
		m := asMap(raw)
		active := asBool(m["active"])
		enabled := asBool(m["enabled"])
		sub := offLabel
		standby := false
		if active {
			sub = onLabel
		} else if enabled {
			sub = "STANDBY"
			standby = true
		}
		d.setButtonLocked(id, title, sub, active, standby, false)
	}
	coupledMap := asMap(fset["ifcsCoupled"])
	coupledActive := asBool(coupledMap["active"])
	d.setButtonLocked("ship.coupled", "COUPLED", ternary(coupledActive, "COUPLED", "DECOUP"), coupledActive, false, false)

	applyAvail("ship.cruise", "CRUISE", "ACTIVE", "OFF", fset["ifcsCruiseMode"])
	applyAvail("ship.esp", "ESP", "ACTIVE", "OFF", fset["ifcsEsp"])
	applyAvail("ship.gsafe", "G-SAFE", "ACTIVE", "OFF", fset["ifcsGSafe"])
	applyAvail("ship.speed_limiter", "SPD LIM", "ACTIVE", "OFF", fset["ifcsSpeedLimiter"])

	lightAmp := asBool(fset["flightLightAmplification"])
	d.setButtonLocked("ship.light_amp", "LIGHT AMP", ternary(lightAmp, "ON", "OFF"), lightAmp, false, false)

	// Master Mode & Quantum (ground/gravlev/boat vehicles have no QT/Master Mode; spaceships infer NAV/SCM on SC 4.10)
	qdrvAnn := d.snap.Annunciators["qdrv"]
	shldAnn := d.snap.Annunciators["shld"]
	var shortMode string
	var isNav bool
	if isSurfaceVeh {
		shortMode = vtype
		d.setButtonToneLocked("ship.quantum", "secondary")
		d.setButtonLocked("ship.quantum", "QUANTUM", "N/A", false, false, false)
		d.setButtonLocked("ship.master_mode", vtype, "N/A", false, false, false)
	} else {
		modeName := cleanEnumValue(asString(mm["mode"]), "VEHICLE_MASTER_MODE_")
		if mm != nil && modeName != "--" && modeName != "UNSPECIFIED" {
			if strings.Contains(modeName, "NAV") {
				d.lastMasterMode = "NAV"
			} else if strings.Contains(modeName, "STEALTH") {
				d.lastMasterMode = "STLTH"
			} else {
				d.lastMasterMode = "SCM"
			}
		} else if pwrOn {
			// In SC 4.10 Master Modes, QTM annunciator lights up while shields drop in NAV mode.
			if qdrvAnn != "off" && (!shldOn || shldAnn == "off") {
				d.lastMasterMode = "NAV"
			} else {
				d.lastMasterMode = "SCM"
			}
		}
		shortMode = d.lastMasterMode
		isNav = shortMode == "NAV"
		isScmActive := pwrOn && shortMode == "SCM"

		qtFlashing := qdrvAnn == "minor_flashing" || qdrvAnn == "major_flashing"
		qtSpooled := qtFlashing
		if mm != nil {
			qtSpooled = asBool(mm["spooled"])
		}
		qtOnline := pwrOn && (qtSpooled || qdrvAnn == "nominal" || (mm != nil && isNav))

		// 3-state Quantum button: OFF (dark), READY (secondary cyan/blue), SPOOLED (warn amber pulsing)
		d.setButtonToneLocked("ship.quantum", ternary(qtSpooled, "warn", "secondary"))
		if qtSpooled {
			d.setButtonLocked("ship.quantum", "QUANTUM", "SPOOLED", true, false, true)
		} else if qtOnline {
			d.setButtonLocked("ship.quantum", "QUANTUM", "READY", true, false, false)
		} else {
			d.setButtonLocked("ship.quantum", "QUANTUM", "OFF", false, false, false)
		}

		// Master Mode button: lit in SCM when active, dark in NAV or power-off while keeping last set mode
		masterSub := "OFF"
		if pwrOn {
			if isScmActive {
				masterSub = "ACTIVE"
			} else if isNav {
				masterSub = "NO SHLD"
			} else {
				masterSub = "ACTIVE"
			}
		}
		d.setButtonLocked("ship.master_mode", shortMode+" MODE", masterSub, isScmActive, false, false)
	}

	// Flash ping button when radar annunciator is flashing
	pingActive := d.snap.Annunciators["radr"] == "minor_flashing" || d.snap.Annunciators["radr"] == "major_flashing"
	d.setButtonLocked("ship.ping", "PING", ternary(pingActive, "PINGING", "RADAR"), pingActive, false, pingActive)

	// Master Annunciator tile
	annTile := DeckTileState{ID: "tile.annunciator", Title: "STATUS", Value: "NOMINAL", Sub: "ALL CLEAR", Tone: "ok"}
	switch highestState {
	case "major_flashing":
		annTile.Value = highestKey + " ALERT"
		annTile.Sub = "CRITICAL"
		annTile.Tone = "danger"
		annTile.Flashing = true
	case "major":
		annTile.Value = highestKey + " FAULT"
		annTile.Sub = "MAJOR"
		annTile.Tone = "danger"
	case "minor_flashing":
		annTile.Value = highestKey + " WARN"
		annTile.Sub = "CAUTION"
		annTile.Tone = "warn"
		annTile.Flashing = true
	case "minor":
		annTile.Value = highestKey + " WARN"
		annTile.Sub = "MINOR"
		annTile.Tone = "warn"
	case "off":
		annTile.Value = "STANDBY"
		annTile.Sub = "POWER OFF"
		annTile.Tone = "muted"
	}
	d.setTileLocked("tile.annunciator", annTile)

	// Shields tile (supports 1-face bubble, 2-face fore/aft, and 4-face quadrant shields; SC 4.10 fallback via power + annunciators.shld)
	if shldPct, ok := toPctInt(shld["level"]); ok {
		tone := "primary"
		if shldPct < 25 {
			tone = "danger"
		} else if shldPct < 55 {
			tone = "warn"
		}
		faces := resolveShieldFaces(shld["faces"], shldPct)
		p := shldPct
		d.setTileLocked("tile.shields", DeckTileState{
			ID:    "tile.shields",
			Title: "SHIELDS",
			Value: fmt.Sprintf("%d%%", shldPct),
			Sub:   fmt.Sprintf("F%d A%d", faces[0], faces[2]),
			Tone:  tone,
			Pct:   &p,
			Faces: faces,
		})
	} else {
		if !shldOn || shldAnn == "off" {
			p := 0
			d.setTileLocked("tile.shields", DeckTileState{
				ID: "tile.shields", Title: "SHIELDS", Value: "OFF", Sub: "STANDBY", Tone: "muted", Pct: &p, Faces: []int{0, 0, 0, 0},
			})
		} else if strings.HasPrefix(shldAnn, "major") {
			p := 15
			d.setTileLocked("tile.shields", DeckTileState{
				ID: "tile.shields", Title: "SHIELDS", Value: "LOW", Sub: "CRITICAL", Tone: "danger", Pct: &p, Faces: []int{15, 15, 15, 15},
			})
		} else if strings.HasPrefix(shldAnn, "minor") {
			p := 50
			d.setTileLocked("tile.shields", DeckTileState{
				ID: "tile.shields", Title: "SHIELDS", Value: "WARN", Sub: "DEGRADED", Tone: "warn", Pct: &p, Faces: []int{50, 50, 50, 50},
			})
		} else {
			p := 100
			d.setTileLocked("tile.shields", DeckTileState{
				ID: "tile.shields", Title: "SHIELDS", Value: "ON", Sub: "NOMINAL", Tone: "primary", Pct: &p, Faces: []int{100, 100, 100, 100},
			})
		}
	}

	// Hull tile (SC 4.10 omits 5.0 health field so proto3 marshals 0; cross-check with hit annunciator)
	if hullPct, ok := toPctInt(vs["health"]); ok {
		hitAnn := d.snap.Annunciators["hit"]
		if hullPct == 0 && (isSC410 || pwrOn) && (hitAnn == "nominal" || hitAnn == "off") {
			p := 100
			d.setTileLocked("tile.hull", DeckTileState{
				ID:    "tile.hull",
				Title: "HULL",
				Value: "OK",
				Sub:   ternary(isLanded || isSurfaceVeh, ternary(isSurfaceVeh, vtype, "LANDED"), "NOMINAL"),
				Tone:  "ok",
				Pct:   &p,
			})
		} else {
			tone := "ok"
			if hullPct < 35 {
				tone = "danger"
			} else if hullPct < 70 {
				tone = "warn"
			}
			p := hullPct
			d.setTileLocked("tile.hull", DeckTileState{
				ID:    "tile.hull",
				Title: "HULL",
				Value: fmt.Sprintf("%d%%", hullPct),
				Sub:   ternary(isSurfaceVeh, vtype, ternary(isLanded, "LANDED", "FLIGHT")),
				Tone:  tone,
				Pct:   &p,
			})
		}
	}

	// Speed / Master Mode / Boost tile
	if spd, ok := asFloat(fin["speed"]); ok && math.Abs(spd) < 1e30 {
		spdInt := int(math.Round(spd))
		boost := asMap(fin["boost"])
		boostSub := fmt.Sprintf("%s • m/s", shortMode)
		var boostPctPtr *int
		if bp, ok := toPctInt(boost["reserves"]); ok {
			boostPctPtr = &bp
			boostSub = fmt.Sprintf("%s • BST %d%%", shortMode, bp)
		}
		tone := "primary"
		if asBool(boost["engaged"]) {
			tone = "warn"
		} else if isNav {
			tone = "secondary"
		}
		d.setTileLocked("tile.speed", DeckTileState{
			ID:    "tile.speed",
			Title: "SPEED",
			Value: fmt.Sprintf("%d", spdInt),
			Sub:   boostSub,
			Tone:  tone,
			Pct:   boostPctPtr,
			Extra: shortMode,
		})
	}

	// Altitude tile
	if alt, ok := asFloat(fin["altitude"]); ok {
		if (isLanded || isSurfaceVeh) && alt < 0 && alt > -10 {
			alt = 0
		}
		altStr := formatAltitude(alt)
		aglStr := "SPACE"
		tone := "primary"
		if agl, ok := asFloat(fin["radarAltitude"]); ok && math.Abs(agl) < 1e30 {
			if isSurfaceVeh {
				if agl < 0 && agl > -10 {
					agl = 0
				}
				aglStr = vtype
				tone = "ok"
			} else if isLanded {
				if agl < 0 && agl > -10 {
					agl = 0
				}
				aglStr = "LANDED"
				tone = "ok"
			} else if agl >= 0 {
				aglStr = "AGL " + formatAltitude(agl)
				if agl < 150 {
					tone = "warn"
				}
				if agl < 50 {
					tone = "danger"
				}
			}
		}
		d.setTileLocked("tile.altitude", DeckTileState{
			ID:    "tile.altitude",
			Title: "ALTITUDE",
			Value: altStr,
			Sub:   aglStr,
			Tone:  tone,
		})
	}

	// Fuel tile (Hydrogen + Quantum; CIG zeros hydrogenFuel when engines=false, and SC 4.10 sends quantumFuel=0 while qdrv=nominal)
	h2Pct, h2Ok := toPctInt(fin["hydrogenFuel"])
	qtPct, qtOk := toPctInt(fin["quantumFuel"])
	if h2Ok && h2Pct > 0 {
		v := h2Pct
		d.lastH2Pct = &v
	}
	if qtOk && qtPct > 0 {
		v := qtPct
		d.lastQTPct = &v
	}

	h2EngOff := h2Ok && h2Pct == 0 && !engOn
	if h2EngOff {
		if d.lastH2Pct != nil {
			h2Pct = *d.lastH2Pct
		} else {
			h2Ok = false
		}
	}

	qtUnavailable := isSurfaceVeh || (qtOk && qtPct == 0 && (isSC410 || qdrvAnn == "nominal" || !engOn || !pwrOn) && !strings.HasPrefix(qdrvAnn, "major") && !strings.HasPrefix(qdrvAnn, "minor"))
	if qtUnavailable {
		if !isSurfaceVeh && d.lastQTPct != nil {
			qtPct = *d.lastQTPct
			qtUnavailable = false
		} else {
			qtOk = false
		}
	}

	if h2Ok || qtOk || h2EngOff || qtUnavailable {
		tone := "primary"
		minFuel := 100
		if h2Ok && !h2EngOff && h2Pct < minFuel {
			minFuel = h2Pct
		}
		if qtOk && qtPct < minFuel {
			minFuel = qtPct
		}
		if !h2Ok && !qtOk {
			tone = "muted"
		} else if minFuel < 15 {
			tone = "danger"
		} else if minFuel < 30 {
			tone = "warn"
		}
		var p1, p2 *int
		h2Str, qtStr := "--%", "--%"
		if h2Ok {
			v := h2Pct
			p1 = &v
			h2Str = fmt.Sprintf("%d%%", h2Pct)
		} else if h2EngOff {
			h2Str = "OFF"
		}
		if qtOk {
			v := qtPct
			p2 = &v
			qtStr = fmt.Sprintf("%d%%", qtPct)
		} else if qtUnavailable {
			qtStr = "N/A"
		}
		d.setTileLocked("tile.fuel", DeckTileState{
			ID:    "tile.fuel",
			Title: "FUEL",
			Value: "H2 " + h2Str,
			Sub:   "QT " + qtStr,
			Tone:  tone,
			Pct:   p1,
			Pct2:  p2,
		})
	}

	// G-Force tile
	if gm := asMap(fin["gMeter"]); gm != nil {
		if gCur, ok := asFloat(gm["current"]); ok && math.Abs(gCur) < 1e30 {
			gRound := math.Round(gCur*10) / 10
			gAbs := math.Abs(gRound)
			gMax := 8.0
			if mx, ok := asFloat(gm["max"]); ok && mx > 0 && mx < 1e30 {
				gMax = mx
				d.lastGMax = mx
			} else if d.lastGMax > 0 {
				gMax = d.lastGMax
			}
			pct := clampInt(int(math.Round((gAbs/gMax)*100)), 0, 100)
			tone := "primary"
			if gAbs >= 6.0 {
				tone = "danger"
			} else if gAbs >= 4.0 {
				tone = "warn"
			}
			d.setTileLocked("tile.gforce", DeckTileState{
				ID:    "tile.gforce",
				Title: "G-FORCE",
				Value: fmt.Sprintf("%.1f G", gRound),
				Sub:   fmt.Sprintf("MAX %.0fG", gMax),
				Tone:  tone,
				Pct:   &pct,
			})
		}
	}
}

func (d *DeckStateTracker) applyWeaponsLocked(wep map[string]any) {
	if cms, ok := wep["countermeasures"].([]any); ok {
		for _, item := range cms {
			m := asMap(item)
			t := strings.ToUpper(asString(m["type"]))
			amt, hasAmt := asFloat(m["amount"])
			cnt := int(math.Round(amt))
			if strings.Contains(t, "DECOY") && hasAmt {
				d.setButtonLocked("ship.decoy", "DECOY", fmt.Sprintf("REM: %d", cnt), cnt > 0, false, false)
			}
			if strings.Contains(t, "NOISE") && hasAmt {
				d.setButtonLocked("ship.noise", "NOISE", fmt.Sprintf("REM: %d", cnt), cnt > 0, false, false)
			}
		}
	}

	if ws := asMap(wep["settings"]); ws != nil {
		gimbal := asBool(ws["gimbalsLocked"])
		stagger := asBool(ws["staggeredFire"])
		d.setButtonLocked("ship.gimbal", "GIMBALS", ternary(gimbal, "LOCKED", "FREE"), gimbal, false, false)
		d.setButtonLocked("ship.staggered_fire", "STAGGER", ternary(stagger, "ON", "OFF"), stagger, false, false)
	}
}

func (d *DeckStateTracker) applyActorLocked(actor map[string]any, hasVehInFrame bool) {
	if !hasVehInFrame {
		if st := asMap(actor["state"]); st != nil {
			loco := strings.ToUpper(asString(st["locomotion"]))
			if strings.Contains(loco, "ON_FOOT") || strings.Contains(loco, "EVA") {
				d.setVehicleMetaLocked(false, "NO VESSEL", "ON FOOT / EVA")
			}
		}
	}
	vitals := asMap(actor["vitals"])
	env := asMap(actor["environment"])
	if vitals == nil {
		return
	}

	hp, hpOk := gaugePctInt(vitals["health"])
	o2, o2Ok := gaugePctInt(vitals["oxygen"])
	hr, hrOk := asFloat(vitals["heartRate"])
	breathable := true
	if env != nil {
		if b, exists := env["breathableAtmosphere"]; exists {
			breathable = asBool(b)
		}
	}

	tone := "ok"
	if (hpOk && hp < 35) || (o2Ok && o2 < 25) || !breathable {
		tone = "danger"
	} else if (hpOk && hp < 70) || (o2Ok && o2 < 50) {
		tone = "warn"
	}

	hpStr := "--%"
	var hpPtr *int
	if hpOk {
		hpStr = fmt.Sprintf("%d%%", hp)
		v := hp
		hpPtr = &v
	}
	o2Str := "--%"
	var o2Ptr *int
	if o2Ok {
		o2Str = fmt.Sprintf("%d%%", o2)
		v := o2
		o2Ptr = &v
	}
	hrStr := "--"
	if hrOk {
		hrStr = fmt.Sprintf("%d", int(math.Round(hr)))
	}

	d.setTileLocked("tile.vitals", DeckTileState{
		ID:    "tile.vitals",
		Title: "VITALS",
		Value: "HP " + hpStr,
		Sub:   fmt.Sprintf("O2 %s • %s BPM", o2Str, hrStr),
		Tone:  tone,
		Pct:   hpPtr,
		Pct2:  o2Ptr,
		Extra: ternary(breathable, "ATMO OK", "VACUUM"),
	})
}

// resolveShieldFaces normalizes Star Citizen 1-face (bubble), 2-face (fore/aft), and 4-face (F/S/A/P) shield arrays.
func resolveShieldFaces(raw any, fallback int) []int {
	rawFaces, ok := raw.([]any)
	if !ok || len(rawFaces) == 0 {
		return []int{fallback, fallback, fallback, fallback}
	}
	if len(rawFaces) >= 4 {
		faces := make([]int, 4)
		for i := 0; i < 4; i++ {
			if fp, ok := toPctInt(rawFaces[i]); ok {
				faces[i] = fp
			} else {
				faces[i] = fallback
			}
		}
		return faces
	}
	if len(rawFaces) == 2 {
		f0, ok0 := toPctInt(rawFaces[0])
		if !ok0 {
			f0 = fallback
		}
		f1, ok1 := toPctInt(rawFaces[1])
		if !ok1 {
			f1 = fallback
		}
		avg := (f0 + f1) / 2
		return []int{f0, avg, f1, avg}
	}
	f0, ok0 := toPctInt(rawFaces[0])
	if !ok0 {
		f0 = fallback
	}
	return []int{f0, f0, f0, f0}
}

// DetectManufacturerTheme resolves a Star Citizen manufacturer or ship name to one of the 17 theme IDs.
func DetectManufacturerTheme(manufacturer, shipName string) string {
	mfgRaw := strings.ToLower(strings.TrimSpace(manufacturer))
	nameRaw := strings.ToLower(strings.TrimSpace(shipName))

	if mfgRaw != "" {
		for _, id := range manufacturerThemeOrder {
			for _, k := range manufacturerThemeKeys[id] {
				if strings.Contains(mfgRaw, k) {
					return id
				}
			}
		}
	}
	if nameRaw != "" {
		prefix := nameRaw
		for _, sep := range []string{"_", " ", "-"} {
			if idx := strings.Index(prefix, sep); idx >= 0 {
				prefix = prefix[:idx]
			}
		}
		for _, id := range manufacturerThemeOrder {
			for _, k := range manufacturerThemeKeys[id] {
				if prefix == k || strings.HasPrefix(nameRaw, k+"_") {
					return id
				}
			}
		}
	}
	return ""
}

func formatShipDisplayName(className, rawName string) string {
	// Prefer className only when it carries the SC ship identifier (e.g. "ANVL_C8R_Pisces");
	// generic role strings like "Light Fighter" fall back to rawName (e.g. "AEGS_GLADIUS_2942").
	cls := strings.TrimSpace(className)
	raw := strings.TrimSpace(rawName)
	src := raw
	if strings.Contains(cls, "_") {
		src = cls
	} else if src == "" {
		src = cls
	}
	if src == "" {
		return "UNKNOWN VESSEL"
	}
	src = reTrailingDigits.ReplaceAllString(src, "")
	// Also strip short 4-digit mock/instance suffixes like "_2942"
	parts := strings.Split(strings.ReplaceAll(src, "-", "_"), "_")
	if len(parts) > 2 {
		last := parts[len(parts)-1]
		allDigits := len(last) >= 4
		for _, r := range last {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			parts = parts[:len(parts)-1]
		}
	}
	mfgMap := map[string]string{
		"AEGS": "AEGIS",
		"ANVL": "ANVIL",
		"CRUS": "CRUSADER",
		"DRAK": "DRAKE",
		"ORIG": "ORIGIN",
		"MIRA": "MIRAI",
		"ESPR": "ESPERIA",
		"KRIG": "KRUGER",
		"TMBL": "TUMBRIL",
		"GRIN": "GREYCAT",
		"GAMA": "GATAC",
		"AOPO": "AOPOA",
		"XIAN": "AOPOA",
		"VNCL": "VANDUUL",
	}
	clean := make([]string, 0, len(parts))
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		u := strings.ToUpper(p)
		if i == 0 {
			if full, ok := mfgMap[u]; ok {
				u = full
			}
		}
		clean = append(clean, u)
	}
	if len(clean) == 0 {
		return "UNKNOWN VESSEL"
	}
	return strings.Join(clean, " ")
}

func formatKeyHint(km KeyMap, action string) string {
	bind, ok := km[action]
	if !ok || len(bind.Keys) == 0 {
		return ""
	}
	parts := make([]string, 0, len(bind.Keys))
	for _, k := range bind.Keys {
		norm := strings.ToLower(strings.TrimSpace(k))
		switch norm {
		case "rightalt", "ralt", "leftalt", "lalt", "alt":
			parts = append(parts, "A")
		case "rightctrl", "rctrl", "leftctrl", "lctrl", "ctrl":
			parts = append(parts, "C")
		case "rightshift", "rshift", "leftshift", "lshift", "shift":
			parts = append(parts, "S")
		default:
			parts = append(parts, strings.ToUpper(norm))
		}
	}
	hint := strings.Join(parts, "+")
	if bind.HoldMs >= 400 {
		return "HOLD " + hint
	}
	return hint
}

func normalizeAnnunciator(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	switch {
	case strings.Contains(s, "MAJOR_FLASHING"):
		return "major_flashing"
	case strings.Contains(s, "MAJOR"):
		return "major"
	case strings.Contains(s, "MINOR_FLASHING"):
		return "minor_flashing"
	case strings.Contains(s, "MINOR"):
		return "minor"
	case strings.Contains(s, "NOMINAL"):
		return "nominal"
	default:
		return "off"
	}
}

func annunciatorSeverity(state string) int {
	switch state {
	case "major_flashing":
		return 5
	case "major":
		return 4
	case "minor_flashing":
		return 3
	case "minor":
		return 2
	case "nominal":
		return 1
	default:
		return 0
	}
}

func cleanEnumValue(s, prefix string) string {
	if strings.TrimSpace(s) == "" {
		return "--"
	}
	out := strings.TrimPrefix(s, prefix)
	return strings.ReplaceAll(out, "_", " ")
}

func formatAltitude(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e30 {
		return "SPACE"
	}
	if math.Abs(v) >= 10000 {
		return fmt.Sprintf("%.1f km", v/1000.0)
	}
	return fmt.Sprintf("%d m", int(math.Round(v)))
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asBool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func toPctInt(v any) (int, bool) {
	f, ok := asFloat(v)
	if !ok || f < 0 || math.Abs(f) > 1e30 {
		return 0, false
	}
	if f <= 1.01 {
		f *= 100.0
	}
	return clampInt(int(math.Round(f)), 0, 100), true
}

func gaugePctInt(v any) (int, bool) {
	if m := asMap(v); m != nil {
		cur, okCur := asFloat(m["current"])
		mx, okMax := asFloat(m["max"])
		if okCur && okMax && mx > 0 {
			return clampInt(int(math.Round((cur/mx)*100.0)), 0, 100), true
		}
		if okCur && okMax && cur == 0 && mx == 0 {
			return 0, false
		}
		if okCur {
			return toPctInt(cur)
		}
		return 0, false
	}
	return toPctInt(v)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func ternary[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
