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
	{ID: "ship.quantum", Title: "QUANTUM", Category: "flight", Tone: "warn"},
	{ID: "ship.master_mode", Title: "SCM / NAV", Category: "flight", Tone: "danger"},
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
	mu       sync.RWMutex
	keymap   KeyMap
	snap     DeckStateSnapshot
	lastJSON []byte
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

// UpdateMeta updates connection/mode metadata and returns the new JSON if changed.
func (d *DeckStateTracker) UpdateMeta(meta MetaStatus) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.snap.Connected = meta.Connected
	d.snap.Mode = meta.Mode
	d.snap.InputBackend = meta.InputBackend
	d.snap.NativeActions50 = meta.NativeActions50
	if !meta.Connected && meta.Mode != "mock" {
		d.snap.Tiles["tile.annunciator"] = DeckTileState{
			ID:    "tile.annunciator",
			Title: "STATUS",
			Value: "OFFLINE",
			Sub:   "WAIT SC",
			Tone:  "muted",
		}
	}
	return d.commitLocked()
}

// UpdateNativeActions updates discovered Star Citizen 5.0 actions and returns new JSON if changed.
func (d *DeckStateTracker) UpdateNativeActions(actions []TriggerableActionInfo) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.snap.NativeActions = append([]TriggerableActionInfo(nil), actions...)
	return d.commitLocked()
}

// UpdateTelemetry merges a raw telemetry JSON frame and returns the new DeckStateSnapshot JSON only if it visually changed.
func (d *DeckStateTracker) UpdateTelemetry(raw []byte) ([]byte, bool) {
	var frame map[string]any
	if err := json.Unmarshal(raw, &frame); err != nil {
		return nil, false
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if vehObj, ok := frame["vehicle"].(map[string]any); ok {
		d.applyVehicleLocked(vehObj)
	}
	if wepObj, ok := frame["weapons"].(map[string]any); ok {
		d.applyWeaponsLocked(wepObj)
	}
	if actorObj, ok := frame["actor"].(map[string]any); ok {
		d.applyActorLocked(actorObj)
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
	d.snap.Tiles["tile.auec"] = DeckTileState{
		ID:    "tile.auec",
		Title: "aUEC",
		Value: auecVal,
		Sub:   auecSub,
		Tone:  auecTone,
		Extra: ops.Location,
	}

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
	d.snap.Tiles["tile.combat"] = DeckTileState{
		ID:    "tile.combat",
		Title: "COMBAT",
		Value: fmt.Sprintf("%dK / %dD", ops.Kills, ops.Deaths),
		Sub:   combatSub,
		Tone:  combatTone,
	}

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
	d.snap.Tiles["tile.refinery"] = refTile

	return d.commitLocked()
}

func (d *DeckStateTracker) commitLocked() ([]byte, bool) {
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

func (d *DeckStateTracker) setButtonLocked(id, title, sub string, active, standby, transitioning bool) {
	btn, ok := d.snap.Buttons[id]
	if !ok {
		return
	}
	if title != "" {
		btn.Title = title
	}
	btn.Sub = sub
	btn.Active = active
	btn.Standby = standby
	btn.Transitioning = transitioning
	d.snap.Buttons[id] = btn
}

func (d *DeckStateTracker) applyVehicleLocked(vehFrame map[string]any) {
	vs, ok := vehFrame["state"].(map[string]any)
	if !ok || vs == nil {
		d.snap.HasVehicle = false
		d.snap.ShipName = "NO VESSEL"
		d.snap.ShipClass = "ON FOOT / EVA"
		return
	}

	d.snap.HasVehicle = true
	rawName := strings.TrimSpace(asString(vs["name"]))
	mfg := strings.TrimSpace(asString(vs["manufacturer"]))
	cls := strings.TrimSpace(asString(vs["className"]))
	shipName := formatShipDisplayName(cls, rawName)
	d.snap.ShipName = shipName

	vtype := cleanEnumValue(asString(vs["type"]), "VEHICLE_TYPE_")
	var classParts []string
	for _, p := range []string{mfg, cls, vtype} {
		if p != "" && p != "--" && p != "UNSPECIFIED" {
			classParts = append(classParts, p)
		}
	}
	d.snap.ShipClass = strings.Join(classParts, " • ")

	if themeID := DetectManufacturerTheme(mfg, rawName+" "+cls); themeID != "" {
		if theme, ok := ManufacturerThemes[themeID]; ok {
			d.snap.ThemeID = themeID
			d.snap.Theme = theme
		}
	}

	pwr := asMap(vs["power"])
	fl := asMap(vs["flight"])
	fst := asMap(fl["state"])
	fset := asMap(fl["settings"])
	fin := asMap(fl["instruments"])
	shld := asMap(vs["shields"])
	mm := asMap(vs["masterMode"])
	doors := asMap(vs["doors"])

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

	openState := asString(doors["openState"])
	lockState := asString(doors["lockState"])
	doorOpen := strings.Contains(openState, "OPENED")
	doorLocked := strings.Contains(lockState, "LOCKED") && !strings.Contains(lockState, "UNLOCKED")
	d.setButtonLocked("ship.doors", "DOORS", ternary(doorOpen, "OPEN", "CLOSED"), doorOpen, false, false)
	d.setButtonLocked("ship.door_locks", "LOCKS", ternary(doorLocked, "LOCKED", "UNLOCKED"), doorLocked, false, false)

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
	coupledOn := asBool(coupledMap["active"]) || asBool(coupledMap["enabled"])
	d.setButtonLocked("ship.coupled", "COUPLED", ternary(coupledOn, "COUPLED", "DECOUP"), coupledOn, false, false)

	applyAvail("ship.cruise", "CRUISE", "ACTIVE", "OFF", fset["ifcsCruiseMode"])
	applyAvail("ship.esp", "ESP", "ACTIVE", "OFF", fset["ifcsEsp"])
	applyAvail("ship.gsafe", "G-SAFE", "ACTIVE", "OFF", fset["ifcsGSafe"])
	applyAvail("ship.speed_limiter", "SPD LIM", "ACTIVE", "OFF", fset["ifcsSpeedLimiter"])

	lightAmp := asBool(fset["flightLightAmplification"])
	d.setButtonLocked("ship.light_amp", "LIGHT AMP", ternary(lightAmp, "ON", "OFF"), lightAmp, false, false)

	// Master Mode & Quantum
	modeName := cleanEnumValue(asString(mm["mode"]), "VEHICLE_MASTER_MODE_")
	isNav := strings.Contains(modeName, "NAV")
	shortMode := "SCM"
	if isNav {
		shortMode = "NAV"
	} else if strings.Contains(modeName, "STEALTH") {
		shortMode = "STLTH"
	}
	qtSpooled := asBool(mm["spooled"])
	d.setButtonLocked("ship.quantum", "QUANTUM", ternary(qtSpooled, "SPOOLED", "IDLE"), qtSpooled, false, false)
	d.setButtonLocked("ship.master_mode", ternary(isNav, "NAV MODE", "SCM MODE"), shortMode, isNav, false, false)

	// Annunciators
	annRaw := asMap(vs["annunciators"])
	annKeys := []string{"pwr", "wpn", "thr", "shld", "cool", "qdrv", "radr", "prox", "hit", "misl"}
	highestSev := 0 // 0=off, 1=nominal, 2=minor, 3=minor_flash, 4=major, 5=major_flash
	highestKey := ""
	highestState := "off"

	for _, k := range annKeys {
		st := normalizeAnnunciator(asString(annRaw[k]))
		d.snap.Annunciators[k] = st
		sev := annunciatorSeverity(st)
		if sev > highestSev {
			highestSev = sev
			highestKey = strings.ToUpper(k)
			highestState = st
		}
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
	d.snap.Tiles["tile.annunciator"] = annTile

	// Shields tile (live percentage when provided; SC 4.10 fallback via power + annunciators.shld)
	if shldPct, ok := toPctInt(shld["level"]); ok {
		tone := "primary"
		if shldPct < 25 {
			tone = "danger"
		} else if shldPct < 55 {
			tone = "warn"
		}
		var faces []int
		if rawFaces, ok := shld["faces"].([]any); ok && len(rawFaces) >= 4 {
			faces = make([]int, 4)
			for i := 0; i < 4; i++ {
				if fp, ok := toPctInt(rawFaces[i]); ok {
					faces[i] = fp
				} else {
					faces[i] = shldPct
				}
			}
		} else {
			faces = []int{shldPct, shldPct, shldPct, shldPct}
		}
		p := shldPct
		d.snap.Tiles["tile.shields"] = DeckTileState{
			ID:    "tile.shields",
			Title: "SHIELDS",
			Value: fmt.Sprintf("%d%%", shldPct),
			Sub:   fmt.Sprintf("F%d A%d", faces[0], faces[2]),
			Tone:  tone,
			Pct:   &p,
			Faces: faces,
		}
	} else {
		shldAnn := d.snap.Annunciators["shld"]
		if !shldOn || shldAnn == "off" {
			p := 0
			d.snap.Tiles["tile.shields"] = DeckTileState{
				ID: "tile.shields", Title: "SHIELDS", Value: "OFF", Sub: "STANDBY", Tone: "muted", Pct: &p, Faces: []int{0, 0, 0, 0},
			}
		} else if strings.HasPrefix(shldAnn, "major") {
			p := 15
			d.snap.Tiles["tile.shields"] = DeckTileState{
				ID: "tile.shields", Title: "SHIELDS", Value: "LOW", Sub: "CRITICAL", Tone: "danger", Pct: &p, Faces: []int{15, 15, 15, 15},
			}
		} else if strings.HasPrefix(shldAnn, "minor") {
			p := 50
			d.snap.Tiles["tile.shields"] = DeckTileState{
				ID: "tile.shields", Title: "SHIELDS", Value: "WARN", Sub: "DEGRADED", Tone: "warn", Pct: &p, Faces: []int{50, 50, 50, 50},
			}
		} else {
			p := 100
			d.snap.Tiles["tile.shields"] = DeckTileState{
				ID: "tile.shields", Title: "SHIELDS", Value: "ON", Sub: "NOMINAL", Tone: "primary", Pct: &p, Faces: []int{100, 100, 100, 100},
			}
		}
	}

	// Hull tile (SC 4.10 sends health=0 on some intact landed ships; cross-check with power + hit annunciator)
	if hullPct, ok := toPctInt(vs["health"]); ok {
		hitAnn := d.snap.Annunciators["hit"]
		if hullPct == 0 && pwrOn && (hitAnn == "nominal" || hitAnn == "off") {
			p := 100
			d.snap.Tiles["tile.hull"] = DeckTileState{
				ID:    "tile.hull",
				Title: "HULL",
				Value: "OK",
				Sub:   ternary(asBool(fst["isLanded"]), "LANDED", "NOMINAL"),
				Tone:  "ok",
				Pct:   &p,
			}
		} else {
			tone := "ok"
			if hullPct < 35 {
				tone = "danger"
			} else if hullPct < 70 {
				tone = "warn"
			}
			p := hullPct
			d.snap.Tiles["tile.hull"] = DeckTileState{
				ID:    "tile.hull",
				Title: "HULL",
				Value: fmt.Sprintf("%d%%", hullPct),
				Sub:   ternary(asBool(fst["isLanded"]), "LANDED", "FLIGHT"),
				Tone:  tone,
				Pct:   &p,
			}
		}
	}

	// Speed / Master Mode / Boost tile
	if spd, ok := asFloat(fin["speed"]); ok {
		spdInt := int(math.Round(spd))
		boost := asMap(fin["boost"])
		boostSub := fmt.Sprintf("%s • m/s", shortMode)
		var boostPctPtr *int
		if bp, ok := toPctInt(boost["reserves"]); ok {
			boostPctPtr = &bp
			boostSub = fmt.Sprintf("%s • BST %d%%", shortMode, bp)
		}
		tone := "primary"
		if isNav {
			tone = "danger"
		} else if asBool(boost["engaged"]) {
			tone = "warn"
		}
		d.snap.Tiles["tile.speed"] = DeckTileState{
			ID:    "tile.speed",
			Title: "SPEED",
			Value: fmt.Sprintf("%d", spdInt),
			Sub:   boostSub,
			Tone:  tone,
			Pct:   boostPctPtr,
			Extra: shortMode,
		}
	}

	// Altitude tile
	if alt, ok := asFloat(fin["altitude"]); ok {
		altStr := formatAltitude(alt)
		aglStr := "SPACE"
		tone := "primary"
		if agl, ok := asFloat(fin["radarAltitude"]); ok && math.Abs(agl) < 1e30 {
			aglStr = "AGL " + formatAltitude(agl)
			if agl < 150 {
				tone = "warn"
			}
			if agl < 50 {
				tone = "danger"
			}
		}
		d.snap.Tiles["tile.altitude"] = DeckTileState{
			ID:    "tile.altitude",
			Title: "ALTITUDE",
			Value: altStr,
			Sub:   aglStr,
			Tone:  tone,
		}
	}

	// Fuel tile (Hydrogen + Quantum)
	h2Pct, h2Ok := toPctInt(fin["hydrogenFuel"])
	qtPct, qtOk := toPctInt(fin["quantumFuel"])
	if h2Ok || qtOk {
		tone := "primary"
		minFuel := 100
		if h2Ok && h2Pct < minFuel {
			minFuel = h2Pct
		}
		if qtOk && qtPct < minFuel {
			minFuel = qtPct
		}
		if minFuel < 15 {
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
		}
		if qtOk {
			v := qtPct
			p2 = &v
			qtStr = fmt.Sprintf("%d%%", qtPct)
		}
		d.snap.Tiles["tile.fuel"] = DeckTileState{
			ID:    "tile.fuel",
			Title: "FUEL",
			Value: "H2 " + h2Str,
			Sub:   "QT " + qtStr,
			Tone:  tone,
			Pct:   p1,
			Pct2:  p2,
		}
	}

	// G-Force tile
	if gm := asMap(fin["gMeter"]); gm != nil {
		if gCur, ok := asFloat(gm["current"]); ok {
			gRound := math.Round(gCur*10) / 10
			gMax := 8.0
			if mx, ok := asFloat(gm["max"]); ok && mx > 0 {
				gMax = mx
			}
			pct := clampInt(int(math.Round((gRound/gMax)*100)), 0, 100)
			tone := "primary"
			if gRound >= 6.0 {
				tone = "danger"
			} else if gRound >= 4.0 {
				tone = "warn"
			}
			d.snap.Tiles["tile.gforce"] = DeckTileState{
				ID:    "tile.gforce",
				Title: "G-FORCE",
				Value: fmt.Sprintf("%.1f G", gRound),
				Sub:   fmt.Sprintf("MAX %.0fG", gMax),
				Tone:  tone,
				Pct:   &pct,
			}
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

func (d *DeckStateTracker) applyActorLocked(actor map[string]any) {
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

	d.snap.Tiles["tile.vitals"] = DeckTileState{
		ID:    "tile.vitals",
		Title: "VITALS",
		Value: "HP " + hpStr,
		Sub:   fmt.Sprintf("O2 %s • %s BPM", o2Str, hrStr),
		Tone:  tone,
		Pct:   hpPtr,
		Pct2:  o2Ptr,
		Extra: ternary(breathable, "ATMO OK", "VACUUM"),
	}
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
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func toPctInt(v any) (int, bool) {
	f, ok := asFloat(v)
	if !ok {
		return 0, false
	}
	if f <= 1.0001 {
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
