package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// OpsEvent is a structured event extracted from Star Citizen's Game.log or simulated in mock mode.
type OpsEvent struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Kind      string `json:"kind"` // kill, death, vehicle, location, zone, system, combat, uec
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	Severity  string `json:"severity"` // info, ok, warn, danger
}

// RefineryJob represents one active or completed refinery work order.
type RefineryJob struct {
	ID          string    `json:"id"`
	Station     string    `json:"station"`
	Ore         string    `json:"ore"`
	Method      string    `json:"method"`
	SCU         float64   `json:"scu"`
	EstValueUEC int64     `json:"estValueUec"`
	DurationSec int64     `json:"durationSec"`
	StartedAt   time.Time `json:"startedAt"`
	Notes       string    `json:"notes,omitempty"`
	Completed   bool      `json:"completed"`

	// Computed live fields
	RemainingSec int64 `json:"remainingSec"`
	ProgressPct  int   `json:"progressPct"`
	Ready        bool  `json:"ready"`
}

// UECPoint captures one historical balance sample for the session sparkline.
type UECPoint struct {
	Ts      int64 `json:"ts"`
	Balance int64 `json:"balance"`
	Delta   int64 `json:"delta"`
}

// OpsSnapshot is the unified live operational state streamed over /ws/ops and consumed by Web UI, Overlay, and Stream Deck.
type OpsSnapshot struct {
	Mode                string        `json:"mode"`
	LogPath             string        `json:"logPath"`
	LogFound            bool          `json:"logFound"`
	PilotHandle         string        `json:"pilotHandle"`
	GameBranch          string        `json:"gameBranch"`
	GameVersion         string        `json:"gameVersion"`
	Shard               string        `json:"shard"`
	Location            string        `json:"location"`
	Armistice           bool          `json:"armistice"`
	SessionStart        time.Time     `json:"sessionStart"`
	SessionUptimeSec    int64         `json:"sessionUptimeSec"`
	UECTracked          bool          `json:"uecTracked"`
	StartUEC            int64         `json:"startUec"`
	CurrentUEC          int64         `json:"currentUec"`
	SessionDeltaUEC     int64         `json:"sessionDeltaUec"`
	UECPerHour          int64         `json:"uecPerHour"`
	UECHistory          []UECPoint    `json:"uecHistory"`
	Kills               int           `json:"kills"`
	PvPKills            int           `json:"pvpKills"`
	Deaths              int           `json:"deaths"`
	VehicleKills        int           `json:"vehicleKills"`
	LastCombat          string        `json:"lastCombat"`
	Events              []OpsEvent    `json:"events"`
	RefineryJobs        []RefineryJob `json:"refineryJobs"`
	RefineryActiveCount int           `json:"refineryActiveCount"`
	RefineryReadyCount  int           `json:"refineryReadyCount"`
	NextRefinerySec     int64         `json:"nextRefinerySec"`
	NextRefineryPct     int           `json:"nextRefineryPct"`
	NextRefineryLabel   string        `json:"nextRefineryLabel"`
	OverlayMode         string        `json:"overlayMode"` // mini, expanded, hidden
	OverlayConnected    bool          `json:"overlayConnected"`
	ActiveThemeID       string        `json:"activeThemeId"`
	ActiveShipName      string        `json:"activeShipName"`
}

// MiningMaterial defines Star Citizen mining ore and salvage material stats.
type MiningMaterial struct {
	Name        string  `json:"name"`
	Category    string  `json:"category"` // Ore, Salvage
	Tier        string  `json:"tier"`     // S, A, B, C
	ValuePerSCU int64   `json:"valuePerScu"`
	Instability float64 `json:"instability"`
	Resistance  float64 `json:"resistance"`
	BestMethod  string  `json:"bestMethod"`
	Hotspots    string  `json:"hotspots"`
}

// RefineryMethodInfo describes Star Citizen refinery method tradeoffs.
type RefineryMethodInfo struct {
	Name      string  `json:"name"`
	YieldMult float64 `json:"yieldMult"`
	Speed     string  `json:"speed"`
	Cost      string  `json:"cost"`
	Notes     string  `json:"notes"`
}

// MiningSalvageReference returns built-in Star Citizen mining/salvage quick reference data.
func MiningSalvageReference() map[string]any {
	materials := []MiningMaterial{
		{Name: "Quantainium", Category: "Ore", Tier: "S", ValuePerSCU: 24500, Instability: 10.0, Resistance: 35, BestMethod: "Dinyx Solventation", Hotspots: "Aaron Halo, Lyria, Pyro IV"},
		{Name: "Stileron", Category: "Ore", Tier: "S", ValuePerSCU: 31800, Instability: 9.2, Resistance: 48, BestMethod: "Dinyx Solventation", Hotspots: "Pyro Clusters, Pyro V Moons"},
		{Name: "Riccite", Category: "Ore", Tier: "S", ValuePerSCU: 28900, Instability: 8.6, Resistance: 44, BestMethod: "Dinyx Solventation", Hotspots: "Pyro I, Terminus"},
		{Name: "Taranite", Category: "Ore", Tier: "A", ValuePerSCU: 9800, Instability: 6.4, Resistance: 38, BestMethod: "Ferron Exchange", Hotspots: "Aaron Halo, Aberdeen, Pyro"},
		{Name: "Bexalite", Category: "Ore", Tier: "A", ValuePerSCU: 8100, Instability: 5.8, Resistance: 34, BestMethod: "Ferron Exchange", Hotspots: "Lyria, Wala, Aaron Halo"},
		{Name: "Gold", Category: "Ore", Tier: "A", ValuePerSCU: 6450, Instability: 3.1, Resistance: 26, BestMethod: "Ferron Exchange", Hotspots: "Cellin, Daymar, Yela"},
		{Name: "Borase", Category: "Ore", Tier: "B", ValuePerSCU: 4100, Instability: 3.8, Resistance: 25, BestMethod: "Dinyx Solventation", Hotspots: "Aaron Halo, MicroTech Moons"},
		{Name: "Laranite", Category: "Ore", Tier: "B", ValuePerSCU: 3250, Instability: 3.4, Resistance: 22, BestMethod: "Cormack Method", Hotspots: "Ariel, Wala, Magda"},
		{Name: "Agricium", Category: "Ore", Tier: "B", ValuePerSCU: 2950, Instability: 2.9, Resistance: 20, BestMethod: "Cormack Method", Hotspots: "Daymar, Yela, Ita"},
		{Name: "Beryl", Category: "Ore", Tier: "B", ValuePerSCU: 2680, Instability: 2.4, Resistance: 18, BestMethod: "Ferron Exchange", Hotspots: "Yela, Cellin, Hurston"},
		{Name: "Hephaestanite", Category: "Ore", Tier: "C", ValuePerSCU: 1950, Instability: 2.2, Resistance: 16, BestMethod: "Cormack Method", Hotspots: "Euterpe, Clio, Calliope"},
		{Name: "Titanium", Category: "Ore", Tier: "C", ValuePerSCU: 1380, Instability: 1.4, Resistance: 14, BestMethod: "Pyrometric Chromalysis", Hotspots: "Widespread Stanton"},
		{Name: "RMC (Recycled Material Composite)", Category: "Salvage", Tier: "S", ValuePerSCU: 11200, Instability: 0, Resistance: 0, BestMethod: "Direct Sell (TDD)", Hotspots: "Hull Scraping · Yela Belt, Pyro"},
		{Name: "CMAT (Construction Materials)", Category: "Salvage", Tier: "B", ValuePerSCU: 2350, Instability: 0, Resistance: 0, BestMethod: "Direct Sell (Admin/TDD)", Hotspots: "Structural Salvage · Wrecks"},
	}
	methods := []RefineryMethodInfo{
		{Name: "Dinyx Solventation", YieldMult: 0.95, Speed: "Very Slow", Cost: "Low", Notes: "Highest yield & lowest cost; best for overnight Quantainium/Stileron."},
		{Name: "Ferron Exchange", YieldMult: 0.95, Speed: "Slow", Cost: "Moderate", Notes: "Same max yield as Dinyx in ~half the time."},
		{Name: "Pyrometric Chromalysis", YieldMult: 0.95, Speed: "Moderate", Cost: "High", Notes: "Fast high-yield method when aUEC cost matters less than time."},
		{Name: "Cormack Method", YieldMult: 0.80, Speed: "Very Fast", Cost: "Moderate", Notes: "Quick turnaround for mid-tier ores during an active session."},
		{Name: "Thermonatic Deposition", YieldMult: 0.85, Speed: "Moderate", Cost: "Low", Notes: "Balanced budget option."},
		{Name: "XCR Reaction", YieldMult: 0.70, Speed: "Fastest", Cost: "High", Notes: "Emergency rapid turn-around only."},
	}
	stations := []string{
		"ARC-L1 Wide Forest",
		"ARC-L2 Lively Pathway",
		"ARC-L4 Faint Glen",
		"CRU-L1 Ambitious Dream",
		"HUR-L1 Green Glade",
		"HUR-L2 Faithful Dream",
		"MIC-L1 Shallow Frontier",
		"MIC-L2 Long Forest",
		"MIC-L5 Modern Icarus",
		"Pyro · Checkmate Station",
		"Pyro · Orbituary",
		"Pyro · Ruin Station",
		"Pyro · Stanton Gateway",
	}
	return map[string]any{
		"materials": materials,
		"methods":   methods,
		"stations":  stations,
	}
}

// OpsManager coordinates live Game.log tailing, aUEC tracking, Refinery timers, and Overlay mode.
type OpsManager struct {
	mu           sync.RWMutex
	refineryPath string
	logPath      string
	mockMode     bool
	state        OpsSnapshot
	eventSeq     uint64
	onChange     func(OpsSnapshot)
}

func NewOpsManager(logPath, refineryPath string, mockMode bool, onChange func(OpsSnapshot)) *OpsManager {
	resolvedLog := strings.TrimSpace(logPath)
	if resolvedLog == "" && !mockMode {
		resolvedLog = DiscoverGameLogPath()
	}

	now := time.Now()
	m := &OpsManager{
		refineryPath: refineryPath,
		logPath:      resolvedLog,
		mockMode:     mockMode,
		onChange:     onChange,
		state: OpsSnapshot{
			Mode:           ternary(mockMode, "mock", "live"),
			LogPath:        resolvedLog,
			PilotHandle:    "Pilot",
			Location:       "Stanton System",
			SessionStart:   now,
			UECHistory:     []UECPoint{},
			Events:         []OpsEvent{},
			RefineryJobs:   []RefineryJob{},
			OverlayMode:    "mini",
			ActiveThemeID:  "aegis",
			ActiveShipName: "NO VESSEL",
		},
	}

	m.loadRefineryJobsLocked()
	if mockMode {
		m.seedMockDataLocked(now)
	}
	m.recomputeDerivedLocked(now)
	return m
}

func (m *OpsManager) seedMockDataLocked(now time.Time) {
	m.state.LogFound = true
	m.state.LogPath = "MOCK Game.log (Simulated SC 5.0 LIVE)"
	m.state.PilotHandle = "Ricey_uk"
	m.state.GameBranch = "sc-alpha-5.0.0"
	m.state.GameVersion = "5.0.0"
	m.state.Shard = "EU-W1-SHARD-042"
	m.state.Location = "Crusader · GrimHEX"
	m.state.Armistice = true
	m.state.UECTracked = true
	m.state.StartUEC = 1210800
	m.state.CurrentUEC = 1425800
	m.state.SessionStart = now.Add(-42 * time.Minute)
	m.state.Kills = 4
	m.state.PvPKills = 1
	m.state.Deaths = 1
	m.state.VehicleKills = 3
	m.state.LastCombat = "KILL: Ninetails Cutlass"
	m.state.UECHistory = []UECPoint{
		{Ts: now.Add(-40 * time.Minute).Unix(), Balance: 1210800, Delta: 0},
		{Ts: now.Add(-32 * time.Minute).Unix(), Balance: 1255800, Delta: 45000},
		{Ts: now.Add(-24 * time.Minute).Unix(), Balance: 1249300, Delta: 38500},
		{Ts: now.Add(-15 * time.Minute).Unix(), Balance: 1342800, Delta: 132000},
		{Ts: now.Add(-5 * time.Minute).Unix(), Balance: 1425800, Delta: 215000},
	}
	m.state.Events = []OpsEvent{
		{ID: "mock-5", Timestamp: now.Add(-2 * time.Minute).Format("15:04:05"), Kind: "zone", Title: "Entering Armistice Zone", Detail: "Crusader · GrimHEX — Combat Prohibited", Severity: "info"},
		{ID: "mock-4", Timestamp: now.Add(-7 * time.Minute).Format("15:04:05"), Kind: "vehicle", Title: "Soft-Death: DRAK_Cutlass_Black", Detail: "Destroyed near Yela Belt by Ricey_uk", Severity: "ok"},
		{ID: "mock-3", Timestamp: now.Add(-12 * time.Minute).Format("15:04:05"), Kind: "kill", Title: "Kill: Pirate_Ace_04", Detail: "Weapon: CF-337 Panther Repeater (Yela)", Severity: "ok"},
		{ID: "mock-2", Timestamp: now.Add(-28 * time.Minute).Format("15:04:05"), Kind: "location", Title: "Location: ArcCorp · Area18", Detail: "Requested local inventory at Stanton3_Area18", Severity: "info"},
		{ID: "mock-1", Timestamp: now.Add(-42 * time.Minute).Format("15:04:05"), Kind: "system", Title: "Pilot Login: Ricey_uk", Detail: "Branch sc-alpha-5.0.0 · EU-W1-SHARD-042", Severity: "info"},
	}
	if len(m.state.RefineryJobs) == 0 {
		m.state.RefineryJobs = []RefineryJob{
			{
				ID:          "ref-demo-1",
				Station:     "ARC-L1 Wide Forest",
				Ore:         "Quantainium",
				Method:      "Dinyx Solventation",
				SCU:         28.5,
				EstValueUEC: 698250,
				DurationSec: 3600,
				StartedAt:   now.Add(-47 * time.Minute),
				Notes:       "Aaron Halo belt run",
			},
			{
				ID:          "ref-demo-2",
				Station:     "CRU-L1 Ambitious Dream",
				Ore:         "Taranite",
				Method:      "Ferron Exchange",
				SCU:         44.0,
				EstValueUEC: 431200,
				DurationSec: 1800,
				StartedAt:   now.Add(-31 * time.Minute),
				Notes:       "Ready for C2 pickup",
			},
		}
	}
}

// DiscoverGameLogPath scans standard Linux Lutris / LUG / Wine / Steam Star Citizen install paths.
func DiscoverGameLogPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	candidates := []string{
		filepath.Join(home, "Games/star-citizen/drive_c/Program Files/Roberts Space Industries/StarCitizen/LIVE/Game.log"),
		filepath.Join(home, "Games/star-citizen/drive_c/Program Files/Roberts Space Industries/StarCitizen/PTU/Game.log"),
		filepath.Join(home, "Games/star-citizen/drive_c/Program Files/Roberts Space Industries/StarCitizen/EPTU/Game.log"),
		filepath.Join(home, "Games/star-citizen/drive_c/Program Files/Roberts Space Industries/StarCitizen/TECH-PREVIEW/Game.log"),
		filepath.Join(home, "Games/lug-helper/star-citizen/drive_c/Program Files/Roberts Space Industries/StarCitizen/LIVE/Game.log"),
		filepath.Join(home, "StarCitizen/LIVE/Game.log"),
	}
	var bestPath string
	var bestMod time.Time
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			if bestPath == "" || st.ModTime().After(bestMod) {
				bestPath = p
				bestMod = st.ModTime()
			}
		}
	}
	return bestPath
}

// Snapshot returns a safe copy of the current OpsSnapshot with live countdowns updated.
func (m *OpsManager) Snapshot() OpsSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recomputeDerivedLocked(time.Now())
	return cloneOpsSnapshot(m.state)
}

func cloneOpsSnapshot(s OpsSnapshot) OpsSnapshot {
	cp := s
	cp.Events = append([]OpsEvent{}, s.Events...)
	cp.RefineryJobs = append([]RefineryJob{}, s.RefineryJobs...)
	cp.UECHistory = append([]UECPoint{}, s.UECHistory...)
	return cp
}

func (m *OpsManager) notify(snap OpsSnapshot) {
	if m.onChange != nil {
		m.onChange(snap)
	}
}

// SetOverlayMode sets the overlay visibility mode ("mini", "expanded", "hidden").
func (m *OpsManager) SetOverlayMode(mode string) OpsSnapshot {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "mini" && mode != "expanded" && mode != "hidden" {
		mode = "mini"
	}
	m.mu.Lock()
	m.state.OverlayMode = mode
	m.recomputeDerivedLocked(time.Now())
	snap := cloneOpsSnapshot(m.state)
	m.mu.Unlock()
	m.notify(snap)
	return snap
}

// CycleOverlayMode cycles mini -> expanded -> hidden -> mini (bound to Stream Deck Toggle Overlay).
func (m *OpsManager) CycleOverlayMode() OpsSnapshot {
	m.mu.Lock()
	switch m.state.OverlayMode {
	case "mini":
		m.state.OverlayMode = "expanded"
	case "expanded":
		m.state.OverlayMode = "hidden"
	default:
		m.state.OverlayMode = "mini"
	}
	m.recomputeDerivedLocked(time.Now())
	snap := cloneOpsSnapshot(m.state)
	m.mu.Unlock()
	m.notify(snap)
	return snap
}

// SetOverlayConnected records whether the native KDE Wayland overlay client is connected.
func (m *OpsManager) SetOverlayConnected(connected bool) {
	m.mu.Lock()
	if m.state.OverlayConnected == connected {
		m.mu.Unlock()
		return
	}
	m.state.OverlayConnected = connected
	snap := cloneOpsSnapshot(m.state)
	m.mu.Unlock()
	m.notify(snap)
}

// SyncTelemetryContext fuses gRPC telemetry frames (UEC balance, active ship/theme) into Ops.
func (m *OpsManager) SyncTelemetryContext(uecBalance int64, hasUEC bool, shipName, themeID string) {
	m.mu.Lock()
	changed := false
	now := time.Now()

	if shipName != "" && m.state.ActiveShipName != shipName {
		m.state.ActiveShipName = shipName
		changed = true
	}
	if themeID != "" && m.state.ActiveThemeID != themeID {
		m.state.ActiveThemeID = themeID
		changed = true
	}

	if hasUEC && uecBalance > 0 {
		if !m.state.UECTracked {
			m.state.UECTracked = true
			m.state.StartUEC = uecBalance
			m.state.CurrentUEC = uecBalance
			m.state.UECHistory = append(m.state.UECHistory, UECPoint{
				Ts:      now.Unix(),
				Balance: uecBalance,
				Delta:   0,
			})
			changed = true
		} else if uecBalance != m.state.CurrentUEC {
			diff := uecBalance - m.state.CurrentUEC
			m.state.CurrentUEC = uecBalance
			m.state.UECHistory = append(m.state.UECHistory, UECPoint{
				Ts:      now.Unix(),
				Balance: uecBalance,
				Delta:   uecBalance - m.state.StartUEC,
			})
			if len(m.state.UECHistory) > 60 {
				m.state.UECHistory = m.state.UECHistory[len(m.state.UECHistory)-60:]
			}
			sev := "ok"
			if diff < 0 {
				sev = "warn"
			}
			m.appendEventLocked(OpsEvent{
				Timestamp: now.Format("15:04:05"),
				Kind:      "uec",
				Title:     fmt.Sprintf("Balance %s aUEC", formatCompactSignedUEC(diff)),
				Detail:    fmt.Sprintf("Wallet: %s aUEC", formatCommaInt64(uecBalance)),
				Severity:  sev,
			})
			changed = true
		}
	}

	var snap OpsSnapshot
	if changed {
		m.recomputeDerivedLocked(now)
		snap = cloneOpsSnapshot(m.state)
	}
	m.mu.Unlock()

	if changed {
		m.notify(snap)
	}
}

// SyncTelemetry50 fuses Star Citizen 5.0 gRPC actor/game metadata (player handle, location hierarchy,
// armistice status, and shard) directly into Ops state alongside Game.log.
func (m *OpsManager) SyncTelemetry50(playerName, location, shard string, hasArmistice, armistice bool) {
	m.mu.Lock()
	changed := false
	now := time.Now()

	if playerName != "" && m.state.PilotHandle != playerName {
		m.state.PilotHandle = playerName
		changed = true
	}
	if location != "" && m.state.Location != location {
		m.state.Location = location
		changed = true
	}
	if shard != "" && m.state.Shard != shard {
		m.state.Shard = shard
		changed = true
	}
	if hasArmistice && m.state.Armistice != armistice {
		m.state.Armistice = armistice
		changed = true
	}

	var snap OpsSnapshot
	if changed {
		m.recomputeDerivedLocked(now)
		snap = cloneOpsSnapshot(m.state)
	}
	m.mu.Unlock()

	if changed {
		m.notify(snap)
	}
}

// ResetSession resets combat counters and aUEC baseline to current wallet.
func (m *OpsManager) ResetSession() OpsSnapshot {
	now := time.Now()
	m.mu.Lock()
	m.state.SessionStart = now
	m.state.StartUEC = m.state.CurrentUEC
	m.state.Kills = 0
	m.state.PvPKills = 0
	m.state.Deaths = 0
	m.state.VehicleKills = 0
	m.state.LastCombat = ""
	if m.state.UECTracked {
		m.state.UECHistory = []UECPoint{{Ts: now.Unix(), Balance: m.state.CurrentUEC, Delta: 0}}
	} else {
		m.state.UECHistory = []UECPoint{}
	}
	m.appendEventLocked(OpsEvent{
		Timestamp: now.Format("15:04:05"),
		Kind:      "system",
		Title:     "Session Counters Reset",
		Detail:    "Baseline aUEC & combat counters cleared",
		Severity:  "info",
	})
	m.recomputeDerivedLocked(now)
	snap := cloneOpsSnapshot(m.state)
	m.mu.Unlock()
	m.notify(snap)
	return snap
}

// AddRefineryJob creates and persists a new refinery work order.
func (m *OpsManager) AddRefineryJob(job RefineryJob) (RefineryJob, OpsSnapshot, error) {
	now := time.Now()
	if strings.TrimSpace(job.Station) == "" {
		job.Station = "ARC-L1 Wide Forest"
	}
	if strings.TrimSpace(job.Ore) == "" {
		job.Ore = "Quantainium"
	}
	if strings.TrimSpace(job.Method) == "" {
		job.Method = "Dinyx Solventation"
	}
	if job.DurationSec <= 0 {
		job.DurationSec = 1800
	}
	if job.SCU <= 0 {
		job.SCU = 16
	}
	if job.EstValueUEC <= 0 {
		job.EstValueUEC = estimateOreValue(job.Ore, job.SCU)
	}
	if job.ID == "" {
		job.ID = fmt.Sprintf("ref-%d", now.UnixNano())
	}
	if job.StartedAt.IsZero() {
		job.StartedAt = now
	}

	m.mu.Lock()
	m.state.RefineryJobs = append([]RefineryJob{job}, m.state.RefineryJobs...)
	m.recomputeDerivedLocked(now)
	saveErr := m.saveRefineryJobsLocked()
	snap := cloneOpsSnapshot(m.state)
	// Grab computed job copy
	created := snap.RefineryJobs[0]
	m.mu.Unlock()

	m.notify(snap)
	return created, snap, saveErr
}

// CompleteRefineryJob marks a refinery job as collected/completed.
func (m *OpsManager) CompleteRefineryJob(id string) (OpsSnapshot, bool) {
	m.mu.Lock()
	found := false
	for i := range m.state.RefineryJobs {
		if m.state.RefineryJobs[i].ID == id {
			m.state.RefineryJobs[i].Completed = true
			found = true
			break
		}
	}
	if found {
		m.recomputeDerivedLocked(time.Now())
		_ = m.saveRefineryJobsLocked()
	}
	snap := cloneOpsSnapshot(m.state)
	m.mu.Unlock()
	if found {
		m.notify(snap)
	}
	return snap, found
}

// DeleteRefineryJob removes a refinery work order permanently.
func (m *OpsManager) DeleteRefineryJob(id string) (OpsSnapshot, bool) {
	m.mu.Lock()
	found := false
	out := make([]RefineryJob, 0, len(m.state.RefineryJobs))
	for _, j := range m.state.RefineryJobs {
		if j.ID == id {
			found = true
			continue
		}
		out = append(out, j)
	}
	if found {
		m.state.RefineryJobs = out
		m.recomputeDerivedLocked(time.Now())
		_ = m.saveRefineryJobsLocked()
	}
	snap := cloneOpsSnapshot(m.state)
	m.mu.Unlock()
	if found {
		m.notify(snap)
	}
	return snap, found
}

func estimateOreValue(ore string, scu float64) int64 {
	ref := MiningSalvageReference()
	if mats, ok := ref["materials"].([]MiningMaterial); ok {
		low := strings.ToLower(strings.TrimSpace(ore))
		for _, mat := range mats {
			if strings.Contains(strings.ToLower(mat.Name), low) {
				return int64(math.Round(float64(mat.ValuePerSCU) * scu))
			}
		}
	}
	return int64(math.Round(3500 * scu))
}

func (m *OpsManager) loadRefineryJobsLocked() {
	if m.refineryPath == "" {
		return
	}
	data, err := os.ReadFile(m.refineryPath)
	if err != nil {
		return
	}
	var jobs []RefineryJob
	if err := json.Unmarshal(data, &jobs); err == nil {
		m.state.RefineryJobs = jobs
	}
}

func (m *OpsManager) saveRefineryJobsLocked() error {
	if m.refineryPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(m.refineryPath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m.state.RefineryJobs, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.refineryPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.refineryPath)
}

func (m *OpsManager) recomputeDerivedLocked(now time.Time) {
	uptime := int64(now.Sub(m.state.SessionStart).Seconds())
	if uptime < 1 {
		uptime = 1
	}
	m.state.SessionUptimeSec = uptime

	if m.state.UECTracked {
		m.state.SessionDeltaUEC = m.state.CurrentUEC - m.state.StartUEC
		hours := float64(uptime) / 3600.0
		if hours < 1.0/60.0 {
			hours = 1.0 / 60.0
		}
		m.state.UECPerHour = int64(math.Round(float64(m.state.SessionDeltaUEC) / hours))
	} else {
		m.state.SessionDeltaUEC = 0
		m.state.UECPerHour = 0
	}

	activeCount := 0
	readyCount := 0
	nextSec := int64(math.MaxInt64)
	nextPct := 0
	nextLabel := ""

	for i := range m.state.RefineryJobs {
		j := &m.state.RefineryJobs[i]
		if j.Completed {
			j.RemainingSec = 0
			j.ProgressPct = 100
			j.Ready = false
			continue
		}
		elapsed := int64(now.Sub(j.StartedAt).Seconds())
		if elapsed < 0 {
			elapsed = 0
		}
		rem := j.DurationSec - elapsed
		if rem <= 0 {
			j.RemainingSec = 0
			j.ProgressPct = 100
			j.Ready = true
			readyCount++
			if nextLabel == "" || nextSec > 0 {
				nextSec = 0
				nextPct = 100
				nextLabel = fmt.Sprintf("%s · %s", j.Ore, shortStationName(j.Station))
			}
		} else {
			j.RemainingSec = rem
			pct := 0
			if j.DurationSec > 0 {
				pct = clampInt(int(math.Round((float64(elapsed)/float64(j.DurationSec))*100.0)), 0, 99)
			}
			j.ProgressPct = pct
			j.Ready = false
			activeCount++
			if readyCount == 0 && rem < nextSec {
				nextSec = rem
				nextPct = pct
				nextLabel = fmt.Sprintf("%s · %s", j.Ore, shortStationName(j.Station))
			}
		}
	}

	m.state.RefineryActiveCount = activeCount
	m.state.RefineryReadyCount = readyCount
	if nextSec == math.MaxInt64 {
		m.state.NextRefinerySec = 0
		m.state.NextRefineryPct = 0
		m.state.NextRefineryLabel = ""
	} else {
		m.state.NextRefinerySec = nextSec
		m.state.NextRefineryPct = nextPct
		m.state.NextRefineryLabel = nextLabel
	}
}

func shortStationName(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.Index(s, " "); idx > 0 && strings.Contains(s[:idx], "-") {
		return s[:idx] // e.g. "ARC-L1 Wide Forest" -> "ARC-L1"
	}
	if len(s) > 14 {
		return s[:14]
	}
	return s
}

func (m *OpsManager) appendEventLocked(ev OpsEvent) {
	m.eventSeq++
	if ev.ID == "" {
		ev.ID = fmt.Sprintf("ev-%d", m.eventSeq)
	}
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().Format("15:04:05")
	}
	m.state.Events = append([]OpsEvent{ev}, m.state.Events...)
	if len(m.state.Events) > 80 {
		m.state.Events = m.state.Events[:80]
	}
}

// Run starts background loops: 1-second refinery countdown ticker and live Game.log tailing.
func (m *OpsManager) Run(ctx context.Context) {
	go m.runRefineryTicker(ctx)
	if !m.mockMode {
		go m.runLogTailer(ctx)
	}
}

func (m *OpsManager) runRefineryTicker(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.mu.Lock()
			prevActive := m.state.RefineryActiveCount
			prevReady := m.state.RefineryReadyCount
			hasActive := false
			for _, j := range m.state.RefineryJobs {
				if !j.Completed && !j.Ready {
					hasActive = true
					break
				}
			}
			var snap OpsSnapshot
			shouldNotify := false
			if hasActive {
				m.recomputeDerivedLocked(time.Now())
				if m.state.RefineryActiveCount > 0 || m.state.RefineryActiveCount != prevActive || m.state.RefineryReadyCount != prevReady {
					snap = cloneOpsSnapshot(m.state)
					shouldNotify = true
				}
			}
			m.mu.Unlock()
			if shouldNotify {
				m.notify(snap)
			}
		}
	}
}

func (m *OpsManager) runLogTailer(ctx context.Context) {
	var offset int64
	var lastInode uint64
	var openedPath string

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	poll := func() {
		path := m.logPath
		if path == "" {
			path = DiscoverGameLogPath()
			if path != "" {
				m.mu.Lock()
				m.logPath = path
				m.state.LogPath = path
				m.mu.Unlock()
			}
		}
		if path == "" {
			return
		}

		st, err := os.Stat(path)
		if err != nil {
			m.mu.Lock()
			if m.state.LogFound {
				m.state.LogFound = false
				snap := cloneOpsSnapshot(m.state)
				m.mu.Unlock()
				m.notify(snap)
				return
			}
			m.mu.Unlock()
			return
		}

		// Detect new file, inode replacement, or truncation (game restart)
		var inode uint64
		if sys, ok := st.Sys().(*syscall.Stat_t); ok && sys != nil {
			inode = sys.Ino
		}
		if path != openedPath || (lastInode != 0 && inode != 0 && inode != lastInode) || st.Size() < offset {
			openedPath = path
			offset = 0
			lastInode = inode
			log.Printf("Ops Tracker attached to Star Citizen Game.log: %s (%d bytes)", path, st.Size())
		} else if st.Size() == offset && m.state.LogFound {
			// Fast path: nothing appended since last poll — avoid open/seek/buffer allocations
			return
		}

		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()

		// On initial attach to a large existing Game.log, scan the first 64KB (header/login) + last 256KB
		if offset == 0 && st.Size() > 512*1024 {
			m.scanChunk(f, 0, 64*1024)
			offset = st.Size() - 256*1024
		}

		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return
		}

		reader := bufio.NewReader(f)
		changed := false
		m.mu.Lock()
		if !m.state.LogFound {
			m.state.LogFound = true
			changed = true
		}
		for {
			line, readErr := reader.ReadString('\n')
			if len(line) > 0 {
				offset += int64(len(line))
				if m.parseLogLineLocked(strings.TrimRight(line, "\r\n")) {
					changed = true
				}
			}
			if readErr != nil {
				break
			}
		}
		var snap OpsSnapshot
		if changed {
			m.recomputeDerivedLocked(time.Now())
			snap = cloneOpsSnapshot(m.state)
		}
		m.mu.Unlock()

		if changed {
			m.notify(snap)
		}
	}

	poll()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll()
		}
	}
}

func (m *OpsManager) scanChunk(f *os.File, start, length int64) {
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return
	}
	sc := bufio.NewScanner(io.LimitReader(f, length))
	sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
	m.mu.Lock()
	for sc.Scan() {
		m.parseLogLineLocked(sc.Text())
	}
	m.mu.Unlock()
}

// Star Citizen Game.log regexes (branch, shard, login, combat, locations, armistice).
var (
	reLogTimestamp  = regexp.MustCompile(`^<(\d{4}-\d{2}-\d{2}T(\d{2}:\d{2}:\d{2})(?:\.\d+)?Z?)>`)
	reLogBranch     = regexp.MustCompile(`(?i)\bBranch:\s*([A-Za-z0-9._\-]+)`)
	reLogFileVer    = regexp.MustCompile(`(?i)\bFileVersion:\s*([0-9.]+)`)
	reCharLogin     = regexp.MustCompile(`<AccountLoginCharacterStatus_Character>.*?\bname\s+([A-Za-z0-9_\-]+)`)
	reLegacyLogin   = regexp.MustCompile(`<Legacy login response>.*?Handle\[([A-Za-z0-9_\-]+)\]`)
	reEndpointShard = regexp.MustCompile(`endpoint\s+([a-zA-Z0-9\-\.]+)\.cloudimperiumgames\.com`)
	reReqLocInv     = regexp.MustCompile(`(?:<RequestLocationInventory>.*?Location\[|<Show Location Inventory>.*?Request Inventory location \[)([^\]]+)\]`)
	reTransportLoc  = regexp.MustCompile(`TransportManager_([A-Za-z0-9]+)_`)
	reHudNotif      = regexp.MustCompile(`<SHUDEvent_OnNotification>\s+Added notification "([^"]+)"`)
	reActorDeath    = regexp.MustCompile(`<Actor Death>.*?CActor::Kill:\s*'([^']+)'\s*\[\d+\]\s*in zone\s*'([^']+)'\s*killed by\s*'([^']+)'\s*\[\d+\]\s*using\s*'([^']+)'`)
	reVehDestroy    = regexp.MustCompile(`<Vehicle Destruction>.*?Vehicle\s*'([^']+)'\s*\[\d+\]\s*in zone\s*'([^']+)'.*?from\s*(\d+)\s*to\s*(\d+)\s*caused by\s*'([^']+)'`)
	reJumpDrive     = regexp.MustCompile(`<Jump Drive Requesting State Change>.*?to\s+([A-Za-z0-9_]+)`)
)

// ParseLogLine parses a single Star Citizen Game.log line (exposed for unit tests).
func (m *OpsManager) ParseLogLine(line string) bool {
	m.mu.Lock()
	changed := m.parseLogLineLocked(line)
	var snap OpsSnapshot
	if changed {
		m.recomputeDerivedLocked(time.Now())
		snap = cloneOpsSnapshot(m.state)
	}
	m.mu.Unlock()
	if changed {
		m.notify(snap)
	}
	return changed
}

func (m *OpsManager) parseLogLineLocked(line string) bool {
	if len(line) < 10 {
		return false
	}
	// Fast substring pre-filters avoid running 12 regexes on every uninteresting Game.log line.
	hasBranch := strings.Contains(line, "Branch:") || strings.Contains(line, "branch:")
	hasFileVer := strings.Contains(line, "FileVersion:") || strings.Contains(line, "fileversion:")
	hasCharLogin := strings.Contains(line, "<AccountLoginCharacterStatus_Character>")
	hasLegacyLogin := strings.Contains(line, "<Legacy login response>")
	hasEndpoint := strings.Contains(line, ".cloudimperiumgames.com")
	hasDeath := strings.Contains(line, "<Actor Death>")
	hasVehDest := strings.Contains(line, "<Vehicle Destruction>")
	hasLocInv := strings.Contains(line, "Inventory")
	hasCarriage := strings.Contains(line, "Player entered carriage") || strings.Contains(line, "BuildingBlocksCallCarriage")
	hasNotif := strings.Contains(line, "<SHUDEvent_OnNotification>")
	hasJump := strings.Contains(line, "<Jump Drive Requesting State Change>")
	if !(hasBranch || hasFileVer || hasCharLogin || hasLegacyLogin || hasEndpoint || hasDeath || hasVehDest || hasLocInv || hasCarriage || hasNotif || hasJump) {
		return false
	}

	ts := time.Now().Format("15:04:05")
	if tm := reLogTimestamp.FindStringSubmatch(line); len(tm) >= 3 {
		ts = tm[2]
	}

	if hasBranch {
		if sm := reLogBranch.FindStringSubmatch(line); len(sm) >= 2 {
			if m.state.GameBranch != sm[1] {
				m.state.GameBranch = sm[1]
				return true
			}
		}
	}
	if hasFileVer {
		if sm := reLogFileVer.FindStringSubmatch(line); len(sm) >= 2 {
			if m.state.GameVersion != sm[1] {
				m.state.GameVersion = sm[1]
				return true
			}
		}
	}
	if hasCharLogin {
		if sm := reCharLogin.FindStringSubmatch(line); len(sm) >= 2 {
			handle := strings.TrimSpace(sm[1])
			if handle != "" && m.state.PilotHandle != handle {
				m.state.PilotHandle = handle
				m.appendEventLocked(OpsEvent{
					Timestamp: ts,
					Kind:      "system",
					Title:     "Pilot Active: " + handle,
					Detail:    strings.TrimSpace(m.state.GameBranch + " " + m.state.GameVersion),
					Severity:  "info",
				})
				return true
			}
		}
	}
	if hasLegacyLogin {
		if sm := reLegacyLogin.FindStringSubmatch(line); len(sm) >= 2 {
			handle := strings.TrimSpace(sm[1])
			if handle != "" && m.state.PilotHandle != handle {
				m.state.PilotHandle = handle
				m.appendEventLocked(OpsEvent{
					Timestamp: ts,
					Kind:      "system",
					Title:     "User Login: " + handle,
					Detail:    "CIG-net authenticated",
					Severity:  "info",
				})
				return true
			}
		}
	}
	if hasEndpoint {
		if sm := reEndpointShard.FindStringSubmatch(line); len(sm) >= 2 {
			shard := strings.ToUpper(sm[1])
			if shard != "" && m.state.Shard == "" {
				m.state.Shard = shard
				return true
			}
		}
	}

	// Actor Death (Kill / Death tracker)
	if hasDeath {
		if sm := reActorDeath.FindStringSubmatch(line); len(sm) >= 5 {
			rawVictim := strings.TrimSpace(sm[1])
			rawKiller := strings.TrimSpace(sm[3])
			victim := cleanEntityHandle(rawVictim)
			zone := prettifySCLocation(sm[2])
			killer := cleanEntityHandle(rawKiller)
			weapon := cleanWeaponName(sm[4])
			pilot := strings.TrimSpace(m.state.PilotHandle)

			if pilot != "" && strings.EqualFold(rawVictim, pilot) {
				m.state.Deaths++
				m.state.LastCombat = "DEATH: " + killer
				m.appendEventLocked(OpsEvent{
					Timestamp: ts,
					Kind:      "death",
					Title:     "Killed by " + killer,
					Detail:    fmt.Sprintf("Weapon: %s · %s", weapon, zone),
					Severity:  "danger",
				})
				return true
			}
			if pilot != "" && strings.EqualFold(rawKiller, pilot) {
				m.state.Kills++
				isPvP := !isLikelyNPC(rawVictim)
				if isPvP {
					m.state.PvPKills++
				}
				tag := "PvE"
				if isPvP {
					tag = "PvP"
				}
				m.state.LastCombat = fmt.Sprintf("%s KILL: %s", tag, victim)
				m.appendEventLocked(OpsEvent{
					Timestamp: ts,
					Kind:      "kill",
					Title:     fmt.Sprintf("%s Kill: %s", tag, victim),
					Detail:    fmt.Sprintf("Using %s · %s", weapon, zone),
					Severity:  "ok",
				})
				return true
			}
			// Nearby combat event
			m.appendEventLocked(OpsEvent{
				Timestamp: ts,
				Kind:      "combat",
				Title:     fmt.Sprintf("%s eliminated %s", killer, victim),
				Detail:    fmt.Sprintf("%s · %s", weapon, zone),
				Severity:  "warn",
			})
			return true
		}
	}

	// Vehicle Destruction / Soft-Death
	if hasVehDest {
		if sm := reVehDestroy.FindStringSubmatch(line); len(sm) >= 6 {
			ship := cleanEntityHandle(sm[1])
			zone := prettifySCLocation(sm[2])
			toLvl, _ := strconv.Atoi(sm[4])
			rawKiller := strings.TrimSpace(sm[5])
			killer := cleanEntityHandle(rawKiller)
			stage := "Destroyed"
			if toLvl == 1 {
				stage = "Soft-Death"
			}
			pilot := strings.TrimSpace(m.state.PilotHandle)
			sev := "warn"
			if pilot != "" && strings.EqualFold(rawKiller, pilot) {
				m.state.VehicleKills++
				m.state.LastCombat = fmt.Sprintf("%s: %s", stage, ship)
				sev = "ok"
			}
			m.appendEventLocked(OpsEvent{
				Timestamp: ts,
				Kind:      "vehicle",
				Title:     fmt.Sprintf("%s: %s", stage, ship),
				Detail:    fmt.Sprintf("By %s · %s", killer, zone),
				Severity:  sev,
			})
			return true
		}
	}

	// Location via Location Inventory Request
	if hasLocInv {
		if sm := reReqLocInv.FindStringSubmatch(line); len(sm) >= 2 {
			loc := prettifySCLocation(sm[1])
			if loc != "" && loc != m.state.Location {
				m.state.Location = loc
				m.appendEventLocked(OpsEvent{
					Timestamp: ts,
					Kind:      "location",
					Title:     "Location: " + loc,
					Detail:    "Inventory zone " + sm[1],
					Severity:  "info",
				})
				return true
			}
		}
	}

	// Location via Station Transport Manager (GrimHex, Area18, etc.)
	if hasCarriage {
		if sm := reTransportLoc.FindStringSubmatch(line); len(sm) >= 2 {
			loc := prettifySCLocation(sm[1])
			if loc != "" && loc != m.state.Location {
				m.state.Location = loc
				m.appendEventLocked(OpsEvent{
					Timestamp: ts,
					Kind:      "location",
					Title:     "Location: " + loc,
					Detail:    "Station transit detected",
					Severity:  "info",
				})
				return true
			}
		}
	}

	// HUD Notifications (Armistice, CrimeStat, Medical Bed, etc.)
	if hasNotif {
		if sm := reHudNotif.FindStringSubmatch(line); len(sm) >= 2 {
			msg := strings.TrimSpace(strings.TrimSuffix(sm[1], ":"))
			low := strings.ToLower(msg)
			switch {
			case strings.Contains(low, "entering armistice"):
				m.state.Armistice = true
				m.appendEventLocked(OpsEvent{Timestamp: ts, Kind: "zone", Title: "Entering Armistice Zone", Detail: m.state.Location, Severity: "info"})
				return true
			case strings.Contains(low, "leaving armistice"):
				m.state.Armistice = false
				m.appendEventLocked(OpsEvent{Timestamp: ts, Kind: "zone", Title: "Leaving Armistice Zone", Detail: "Weapons Free", Severity: "warn"})
				return true
			case strings.Contains(low, "crimestat") || strings.Contains(low, "trespass") || strings.Contains(low, "restricted"):
				m.appendEventLocked(OpsEvent{Timestamp: ts, Kind: "zone", Title: msg, Detail: m.state.Location, Severity: "danger"})
				return true
			case strings.Contains(low, "medical bed"):
				m.appendEventLocked(OpsEvent{Timestamp: ts, Kind: "system", Title: "Medical Bed Treatment", Detail: m.state.Location, Severity: "ok"})
				return true
			}
		}
	}

	// Jump Drive transition
	if hasJump {
		if sm := reJumpDrive.FindStringSubmatch(line); len(sm) >= 2 {
			m.appendEventLocked(OpsEvent{
				Timestamp: ts,
				Kind:      "zone",
				Title:     "Jump Drive: " + sm[1],
				Detail:    m.state.Location,
				Severity:  "info",
			})
			return true
		}
	}

	return false
}

func isLikelyNPC(raw string) bool {
	u := strings.ToUpper(raw)
	for _, pat := range []string{"PU_HUMAN", "NPC_", "AI_", "NINETAILS", "XENOTHREAT", "HEADHUNTER", "DUSK_", "CRUSADER_SEC", "HURSTON_SEC", "CIVILIAN", "PIRATE_"} {
		if strings.Contains(u, pat) {
			return true
		}
	}
	return false
}

var reTrailingDigits = regexp.MustCompile(`_\d{6,}$`)

func cleanEntityHandle(raw string) string {
	s := strings.TrimSpace(raw)
	s = reTrailingDigits.ReplaceAllString(s, "")
	s = strings.TrimPrefix(s, "PU_Human_")
	s = strings.TrimPrefix(s, "PU_Human-")
	s = strings.ReplaceAll(s, "_", " ")
	if len(s) > 36 {
		s = s[:36]
	}
	return strings.TrimSpace(s)
}

func cleanWeaponName(raw string) string {
	s := reTrailingDigits.ReplaceAllString(strings.TrimSpace(raw), "")
	s = strings.ReplaceAll(s, "_", " ")
	if len(s) > 32 {
		s = s[:32]
	}
	return s
}

func prettifySCLocation(raw string) string {
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	known := map[string]string{
		"stanton1_lorville":   "Hurston · Lorville",
		"stanton2_orison":     "Crusader · Orison",
		"stanton3_area18":     "ArcCorp · Area18",
		"stanton4_newbabbage": "microTech · New Babbage",
		"grimhex":             "Crusader · GrimHEX",
		"area18":              "ArcCorp · Area18",
		"lorville":            "Hurston · Lorville",
		"orison":              "Crusader · Orison",
		"newbabbage":          "microTech · New Babbage",
		"seraphim":            "Crusader · Seraphim Station",
		"everus":              "Hurston · Everus Harbor",
		"baijini":             "ArcCorp · Baijini Point",
		"tressler":            "microTech · Port Tressler",
		"checkmate":           "Pyro · Checkmate Station",
		"orbituary":           "Pyro · Orbituary",
		"ruin":                "Pyro · Ruin Station",
	}
	for k, v := range known {
		if strings.Contains(low, k) {
			return v
		}
	}
	s = reTrailingDigits.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "_", " ")
	return strings.TrimSpace(s)
}

func formatCompactUEC(v int64) string {
	abs := v
	if abs < 0 {
		abs = -abs
	}
	switch {
	case abs >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(v)/1_000_000.0)
	case abs >= 1_000:
		return fmt.Sprintf("%.1fk", float64(v)/1_000.0)
	default:
		return fmt.Sprintf("%d", v)
	}
}

func formatCompactSignedUEC(v int64) string {
	if v > 0 {
		return "+" + formatCompactUEC(v)
	}
	return formatCompactUEC(v)
}

func formatCommaInt64(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var out []byte
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, byte(c))
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func formatShortDuration(sec int64) string {
	if sec <= 0 {
		return "0s"
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm", h, m)
	}
	if m > 0 {
		return fmt.Sprintf("%dm %02ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

// SortedRefineryJobs returns active/ready jobs sorted by soonest completion, then completed jobs.
func SortedRefineryJobs(jobs []RefineryJob) []RefineryJob {
	out := append([]RefineryJob(nil), jobs...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Completed != out[j].Completed {
			return !out[i].Completed
		}
		if out[i].Ready != out[j].Ready {
			return out[i].Ready
		}
		return out[i].RemainingSec < out[j].RemainingSec
	})
	return out
}
