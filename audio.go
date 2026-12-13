package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AudioConfig controls desktop GPWS callouts, ship warnings, and Ops audio alerts.
type AudioConfig struct {
	Enabled  bool    `json:"enabled"`
	Volume   float64 `json:"volume"` // 0.0 .. 1.0
	GPWS     bool    `json:"gpws"`
	Warnings bool    `json:"warnings"`
	Ops      bool    `json:"ops"`
}

// AudioStatus reports detected Linux desktop audio & TTS capabilities plus recent callouts.
type AudioStatus struct {
	Config        AudioConfig `json:"config"`
	Player        string      `json:"player"`      // pw-play, paplay, aplay, none
	TTSBackend    string      `json:"ttsBackend"`  // piper, espeak-ng, espeak, spd-say, tones-only
	VoiceModel    string      `json:"voiceModel"`  // piper .onnx path if detected
	CustomSounds  int         `json:"customSounds"`
	LastCallout   string      `json:"lastCallout"`
	LastCalloutAt string      `json:"lastCalloutAt"`
}

type audioJob struct {
	ID       string
	Text     string
	ToneKind string // "gpws_pip", "touchdown", "caution", "warning", "quantum", "ops", ""
	Priority int    // 0=normal, 1=high, 2=critical
	QueuedAt time.Time
}

// CockpitAudio runs Linux desktop audio playback (PipeWire/PulseAudio) for GPWS approach
// callouts, combat/system alerts, and refinery/ops notifications without requiring a browser.
type CockpitAudio struct {
	mu           sync.Mutex
	cfg          AudioConfig
	settingsPath string
	cacheDir     string
	soundsDir    string
	playerBin    string
	playerName   string
	ttsBin       string
	ttsName      string
	voiceModel   string
	dryRun       bool

	queue        chan audioJob
	toneCache    map[string][]byte
	cooldowns    map[string]time.Time
	lastCallout  string
	lastCallAt   time.Time
	recentLog    []string

	// Telemetry edge-detection state
	shipKey       string
	hasPrevAGL    bool
	prevAGL       float64
	wasAirborne   bool
	gpwsArmed     bool
	prevLanded    bool
	hasPrevLanded bool
	prevQTSpooled bool
	prevMissile   bool
	prevShldCrit  bool
	prevHullCrit  bool
	lowFuelWarned bool
	lowO2Warned   bool
	prevRefReady  int
	hasPrevOps    bool
	prevArmistice bool
}

var gpwsAltSteps = []int{500, 300, 200, 100, 50, 30, 20, 10}

func NewCockpitAudio(settingsPath, cacheDir, soundsDir, voiceModelFlag string, enabled bool, dryRun bool) *CockpitAudio {
	a := &CockpitAudio{
		cfg: AudioConfig{
			Enabled:  enabled,
			Volume:   0.85,
			GPWS:     true,
			Warnings: true,
			Ops:      true,
		},
		settingsPath: settingsPath,
		cacheDir:     cacheDir,
		soundsDir:    soundsDir,
		dryRun:       dryRun,
		queue:        make(chan audioJob, 16),
		toneCache:    make(map[string][]byte),
		cooldowns:    make(map[string]time.Time),
	}
	a.loadConfig()
	if !enabled {
		a.cfg.Enabled = false
	}
	a.detectBackends(voiceModelFlag)
	return a
}

func (a *CockpitAudio) loadConfig() {
	if a.settingsPath == "" {
		return
	}
	b, err := os.ReadFile(a.settingsPath)
	if err != nil {
		return
	}
	var saved AudioConfig
	if err := json.Unmarshal(b, &saved); err == nil {
		if saved.Volume < 0 {
			saved.Volume = 0
		}
		if saved.Volume > 1 {
			saved.Volume = 1
		}
		a.cfg = saved
	}
}

func (a *CockpitAudio) saveConfigLocked() {
	if a.settingsPath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(a.settingsPath), 0o755); err != nil {
		return
	}
	if b, err := json.MarshalIndent(a.cfg, "", "  "); err == nil {
		_ = os.WriteFile(a.settingsPath, b, 0o644)
	}
}

func (a *CockpitAudio) detectBackends(voiceModelFlag string) {
	// 1. Audio player (PipeWire native first, then PulseAudio, then ALSA)
	for _, bin := range []string{"pw-play", "paplay", "aplay"} {
		if p, err := exec.LookPath(bin); err == nil {
			a.playerBin = p
			a.playerName = bin
			break
		}
	}
	if a.playerName == "" {
		a.playerName = "none"
	}

	// 2. Discover Piper neural voice model if present
	modelPath := strings.TrimSpace(voiceModelFlag)
	if modelPath == "" {
		candidates := []string{"voices", "data/voices"}
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates,
				filepath.Join(home, ".local/share/piper"),
				filepath.Join(home, ".local/share/piper-voices"),
			)
		}
		for _, dir := range candidates {
			matches, _ := filepath.Glob(filepath.Join(dir, "*.onnx"))
			if len(matches) > 0 {
				modelPath = matches[0]
				break
			}
		}
	}
	if modelPath != "" {
		if st, err := os.Stat(modelPath); err == nil && !st.IsDir() {
			a.voiceModel = modelPath
		}
	}

	// 3. TTS backend priority: piper (with model) -> espeak-ng -> espeak -> spd-say -> tones-only
	if a.voiceModel != "" {
		for _, bin := range []string{"piper", "piper-tts"} {
			if p, err := exec.LookPath(bin); err == nil {
				a.ttsBin = p
				a.ttsName = "piper"
				return
			}
		}
	}
	for _, bin := range []string{"espeak-ng", "espeak", "spd-say"} {
		if p, err := exec.LookPath(bin); err == nil {
			a.ttsBin = p
			a.ttsName = bin
			return
		}
	}
	a.ttsName = "tones-only"
}

func (a *CockpitAudio) Status() AudioStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	customCount := 0
	if a.soundsDir != "" {
		for _, pat := range []string{"*.wav", "*.ogg", "*.mp3", "*.flac"} {
			if m, _ := filepath.Glob(filepath.Join(a.soundsDir, pat)); len(m) > 0 {
				customCount += len(m)
			}
		}
	}
	lastAt := ""
	if !a.lastCallAt.IsZero() {
		lastAt = a.lastCallAt.Format("15:04:05")
	}
	return AudioStatus{
		Config:        a.cfg,
		Player:        a.playerName,
		TTSBackend:    a.ttsName,
		VoiceModel:    a.voiceModel,
		CustomSounds:  customCount,
		LastCallout:   a.lastCallout,
		LastCalloutAt: lastAt,
	}
}

func (a *CockpitAudio) UpdateConfig(next AudioConfig) AudioStatus {
	a.mu.Lock()
	if next.Volume < 0 {
		next.Volume = 0
	}
	if next.Volume > 1 {
		next.Volume = 1
	}
	a.cfg = next
	a.saveConfigLocked()
	a.mu.Unlock()
	return a.Status()
}

// Run starts the single non-blocking desktop audio playback worker.
func (a *CockpitAudio) Run(ctx context.Context) {
	if a.dryRun {
		return
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case job := <-a.queue:
				// Drop stale queued callouts if playback fell behind
				if time.Since(job.QueuedAt) > 2500*time.Millisecond {
					continue
				}
				a.playJob(ctx, job)
			}
		}
	}()
}

// TriggerTest lets the user preview any GPWS/warning/ops callout immediately from the MFD UI.
func (a *CockpitAudio) TriggerTest(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "500", "gpws":
		a.enqueue("gpws_500", "Five hundred", "gpws_pip", 1, 0)
		return "GPWS 500m"
	case "gear", "check_gear":
		a.enqueue("check_gear", "Check gear", "caution", 2, 0)
		return "CHECK GEAR"
	case "sink", "sink_rate":
		a.enqueue("sink_rate", "Sink rate", "caution", 2, 0)
		return "SINK RATE"
	case "pull_up":
		a.enqueue("pull_up", "Pull up!", "warning", 2, 0)
		return "PULL UP"
	case "quantum", "qt":
		a.enqueue("quantum_spooled", "Quantum spooled", "quantum", 1, 0)
		return "QUANTUM SPOOLED"
	case "missile":
		a.enqueue("missile_alert", "Missile alert", "warning", 2, 0)
		return "MISSILE ALERT"
	case "refinery":
		a.enqueue("refinery_ready", "Refinery order ready for collection", "ops", 0, 0)
		return "REFINERY READY"
	default:
		a.enqueue("audio_check", "Cockpit audio systems online", "quantum", 1, 0)
		return "AUDIO CHECK"
	}
}

func (a *CockpitAudio) enqueue(id, text, toneKind string, priority int, cooldown time.Duration) bool {
	a.mu.Lock()
	if !a.cfg.Enabled {
		a.mu.Unlock()
		return false
	}
	now := time.Now()
	if cooldown > 0 {
		if until, ok := a.cooldowns[id]; ok && now.Before(until) {
			a.mu.Unlock()
			return false
		}
		a.cooldowns[id] = now.Add(cooldown)
	}
	a.lastCallout = text
	a.lastCallAt = now
	a.recentLog = append(a.recentLog, id+":"+text)
	if len(a.recentLog) > 40 {
		a.recentLog = a.recentLog[len(a.recentLog)-40:]
	}
	dry := a.dryRun
	a.mu.Unlock()

	if dry {
		return true
	}

	job := audioJob{ID: id, Text: text, ToneKind: toneKind, Priority: priority, QueuedAt: now}
	// If critical, drain lower-priority pending items so PULL UP / MISSILE plays right away
	if priority >= 2 {
	drain:
		for {
			select {
			case old := <-a.queue:
				if old.Priority >= 2 && time.Since(old.QueuedAt) < time.Second {
					// Put critical back and stop draining
					select {
					case a.queue <- old:
					default:
					}
					break drain
				}
			default:
				break drain
			}
		}
	}

	select {
	case a.queue <- job:
	default:
		// Queue full — drop lowest-urgency chatter
	}
	return true
}

// ProcessTelemetryMap evaluates a live telemetry frame for GPWS approach callouts and cockpit alerts.
func (a *CockpitAudio) ProcessTelemetryMap(frame map[string]any) {
	if frame == nil {
		return
	}

	a.mu.Lock()
	enabled := a.cfg.Enabled
	gpwsOn := a.cfg.GPWS
	warnOn := a.cfg.Warnings
	a.mu.Unlock()
	if !enabled {
		return
	}

	// Actor vitals (Oxygen low works on-foot or seated)
	if warnOn {
		if actorObj := asMap(frame["actor"]); actorObj != nil {
			if vitals := asMap(actorObj["vitals"]); vitals != nil {
				if o2, ok := gaugePctInt(vitals["oxygen"]); ok {
					a.mu.Lock()
					if o2 < 25 && !a.lowO2Warned {
						a.lowO2Warned = true
						a.mu.Unlock()
						a.enqueue("oxygen_low", "Oxygen low", "caution", 2, 15*time.Second)
					} else if o2 >= 35 && a.lowO2Warned {
						a.lowO2Warned = false
						a.mu.Unlock()
					} else {
						a.mu.Unlock()
					}
				}
			}
		}
	}

	vehObj := asMap(frame["vehicle"])
	if vehObj == nil {
		return
	}
	vs := asMap(vehObj["state"])
	if vs == nil {
		return
	}

	shipKey := strings.TrimSpace(asString(vs["name"]))
	if shipKey == "" {
		shipKey = strings.TrimSpace(asString(vs["className"]))
	}
	vtype := cleanEnumValue(asString(vs["type"]), "VEHICLE_TYPE_")
	isSurfaceVeh := vtype == "GROUND" || vtype == "GRAVLEV" || vtype == "BOAT"

	a.mu.Lock()
	if shipKey != a.shipKey {
		a.shipKey = shipKey
		a.hasPrevAGL = false
		a.wasAirborne = false
		a.gpwsArmed = false
		a.hasPrevLanded = false
		a.prevQTSpooled = false
		a.prevMissile = false
		a.prevShldCrit = false
		a.prevHullCrit = false
		a.lowFuelWarned = false
	}
	a.mu.Unlock()

	pwr := asMap(vs["power"])
	ann := asMap(vs["annunciators"])
	fl := asMap(vs["flight"])
	fst := asMap(fl["state"])
	fin := asMap(fl["instruments"])
	mm := asMap(vs["masterMode"])
	shld := asMap(vs["shields"])

	pwrOn := asBool(pwr["powerplants"])
	engOn := asBool(pwr["engines"])
	isLanded := asBool(fst["isLanded"])
	gearState := cleanEnumValue(asString(fst["gear"]), "VEHICLE_COMPONENT_DEPLOYMENT_STATE_")
	gearDown := gearState == "DEPLOYED"

	// ---- 1. GPWS Approach, Altitude Callouts, CHECK GEAR, SINK RATE & PULL UP ----
	if gpwsOn && !isSurfaceVeh && pwrOn {
		agl, hasAGL := asFloat(fin["radarAltitude"])
		if hasAGL && (math.IsNaN(agl) || math.IsInf(agl, 0) || math.Abs(agl) > 1e20) {
			hasAGL = false
		}
		vsi, _ := asFloat(fin["verticalSpeedIndicator"])
		if math.IsNaN(vsi) || math.IsInf(vsi, 0) || math.Abs(vsi) > 1e20 {
			vsi = 0
		}

		// Touchdown callout on airborne -> landed transition
		a.mu.Lock()
		hadPrevLanded := a.hasPrevLanded
		prevLanded := a.prevLanded
		wasAirborne := a.wasAirborne
		a.prevLanded = isLanded
		a.hasPrevLanded = true
		if !isLanded && hasAGL && agl > 8 {
			a.wasAirborne = true
		}
		if hasAGL && agl > 55 && !isLanded {
			a.gpwsArmed = true
		}
		armed := a.gpwsArmed
		hadPrevAGL := a.hasPrevAGL
		prevAGL := a.prevAGL
		if hasAGL {
			a.prevAGL = agl
			a.hasPrevAGL = true
		}
		if isLanded {
			a.gpwsArmed = false
		}
		a.mu.Unlock()

		if hadPrevLanded && !prevLanded && isLanded && wasAirborne {
			a.enqueue("touchdown", "Touchdown", "touchdown", 1, 5*time.Second)
		}

		if hasAGL && !isLanded && agl > 0 && agl < 600 {
			// Critical PULL UP check first
			if (agl < 150 && vsi < -35) || (agl < 45 && vsi < -18) {
				a.enqueue("pull_up", "Pull up!", "warning", 2, 4*time.Second)
			} else if (agl < 250 && vsi < -24) || (agl < 75 && vsi < -11) {
				a.enqueue("sink_rate", "Sink rate", "caution", 2, 6*time.Second)
			} else if armed && agl < 120 && vsi < -1.5 && !gearDown {
				a.enqueue("check_gear", "Check gear", "caution", 2, 12*time.Second)
			}

			// Edge-triggered downward altitude callouts (500, 300, 200, 100, 50, 30, 20, 10)
			if hadPrevAGL && vsi < -0.6 && agl < prevAGL {
				for _, step := range gpwsAltSteps {
					f := float64(step)
					if prevAGL > f && agl <= f {
						a.enqueue(
							fmt.Sprintf("gpws_%d", step),
							gpwsNumberSpeech(step),
							"gpws_pip",
							1,
							4*time.Second,
						)
						break
					}
				}
			}
		}
	}

	// ---- 2. Ship & Combat Warnings (State-Transition Only) ----
	if warnOn && pwrOn {
		qdrvAnn := normalizeAnnunciator(asString(ann["qdrv"]))
		qtSpooled := qdrvAnn == "minor_flashing" || qdrvAnn == "major_flashing"
		if mm != nil {
			qtSpooled = asBool(mm["spooled"])
		}
		mislAnn := normalizeAnnunciator(asString(ann["misl"]))
		mislAlert := mislAnn == "major_flashing" || mislAnn == "major"

		shldAnn := normalizeAnnunciator(asString(ann["shld"]))
		shldCrit := shldAnn == "major_flashing" || shldAnn == "major"
		if shldPct, ok := toPctInt(shld["level"]); ok {
			shldCrit = shldPct < 20 && asBool(pwr["shieldGenerators"])
		}

		hitAnn := normalizeAnnunciator(asString(ann["hit"]))
		hullCrit := hitAnn == "major_flashing"
		if shld != nil || mm != nil {
			if hullPct, ok := toPctInt(vs["health"]); ok && hullPct > 0 && hullPct < 30 {
				hullCrit = true
			}
		}

		a.mu.Lock()
		qtRising := !isSurfaceVeh && qtSpooled && !a.prevQTSpooled
		a.prevQTSpooled = qtSpooled

		mislRising := mislAlert && !a.prevMissile
		a.prevMissile = mislAlert

		shldRising := shldCrit && !a.prevShldCrit
		a.prevShldCrit = shldCrit

		hullRising := hullCrit && !a.prevHullCrit
		a.prevHullCrit = hullCrit
		a.mu.Unlock()

		if mislRising {
			a.enqueue("missile_alert", "Missile alert", "warning", 2, 5*time.Second)
		}
		if hullRising {
			a.enqueue("hull_critical", "Hull critical", "warning", 2, 10*time.Second)
		}
		if shldRising {
			a.enqueue("shields_critical", "Shields critical", "caution", 2, 10*time.Second)
		}
		if qtRising {
			a.enqueue("quantum_spooled", "Quantum spooled", "quantum", 1, 6*time.Second)
		}

		// Low hydrogen fuel (only while engines are online so engines-off 0 doesn't false-trigger)
		if engOn {
			if h2, ok := toPctInt(fin["hydrogenFuel"]); ok {
				a.mu.Lock()
				if h2 > 0 && h2 < 15 && !a.lowFuelWarned {
					a.lowFuelWarned = true
					a.mu.Unlock()
					a.enqueue("fuel_low", "Hydrogen fuel low", "caution", 1, 30*time.Second)
				} else if h2 >= 25 && a.lowFuelWarned {
					a.lowFuelWarned = false
					a.mu.Unlock()
				} else {
					a.mu.Unlock()
				}
			}
		}

		// High-G warning
		if gm := asMap(fin["gMeter"]); gm != nil {
			if gCur, ok := asFloat(gm["current"]); ok && !math.IsNaN(gCur) && math.Abs(gCur) < 1e20 && math.Abs(gCur) >= 7.5 {
				a.enqueue("over_g", "Over G", "caution", 2, 8*time.Second)
			}
		}
	}
}

// ProcessOps handles refinery-ready and armistice zone voice/chime callouts.
func (a *CockpitAudio) ProcessOps(snap OpsSnapshot) {
	a.mu.Lock()
	enabled := a.cfg.Enabled && a.cfg.Ops
	hasPrev := a.hasPrevOps
	prevRef := a.prevRefReady
	prevArm := a.prevArmistice
	a.prevRefReady = snap.RefineryReadyCount
	a.prevArmistice = snap.Armistice
	a.hasPrevOps = true
	a.mu.Unlock()

	if !enabled || !hasPrev {
		return
	}
	if snap.RefineryReadyCount > prevRef {
		msg := "Refinery order ready"
		if snap.RefineryReadyCount > 1 {
			msg = fmt.Sprintf("%d refinery orders ready", snap.RefineryReadyCount)
		}
		a.enqueue("refinery_ready", msg, "ops", 0, 10*time.Second)
	}
	if snap.Armistice != prevArm {
		if snap.Armistice {
			a.enqueue("armistice_enter", "Entering armistice zone", "ops", 0, 8*time.Second)
		} else {
			a.enqueue("armistice_leave", "Leaving armistice zone", "ops", 0, 8*time.Second)
		}
	}
}

func gpwsNumberSpeech(meters int) string {
	switch meters {
	case 500:
		return "Five hundred"
	case 300:
		return "Three hundred"
	case 200:
		return "Two hundred"
	case 100:
		return "One hundred"
	case 50:
		return "Fifty"
	case 30:
		return "Thirty"
	case 20:
		return "Twenty"
	case 10:
		return "Ten"
	default:
		return fmt.Sprintf("%d meters", meters)
	}
}

// ---- Playback & Pure-Go Avionics WAV Synthesizer ----

func (a *CockpitAudio) playJob(ctx context.Context, job audioJob) {
	a.mu.Lock()
	vol := a.cfg.Volume
	playerBin := a.playerBin
	playerName := a.playerName
	ttsBin := a.ttsBin
	ttsName := a.ttsName
	voiceModel := a.voiceModel
	soundsDir := a.soundsDir
	a.mu.Unlock()

	if vol <= 0.01 {
		return
	}

	// 1. Custom user sound pack override (e.g., sounds/check_gear.wav, sounds/gpws_500.ogg)
	if soundsDir != "" {
		for _, ext := range []string{".wav", ".ogg", ".mp3", ".flac"} {
			p := filepath.Join(soundsDir, job.ID+ext)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				a.playFile(ctx, playerBin, playerName, p, vol)
				return
			}
		}
	}

	// 2. Synthesized avionics chime/klaxon before voice (or standalone when TTS is unavailable)
	if job.ToneKind != "" && playerBin != "" {
		if wavPath, err := a.ensureToneWAV(job.ToneKind); err == nil {
			a.playFile(ctx, playerBin, playerName, wavPath, vol*0.75)
		}
	}

	// 3. Spoken voice callout via detected Linux TTS backend
	if job.Text == "" {
		return
	}
	switch ttsName {
	case "piper":
		if wavPath, err := a.ensurePiperWAV(ctx, ttsBin, voiceModel, job.ID, job.Text); err == nil && playerBin != "" {
			a.playFile(ctx, playerBin, playerName, wavPath, vol)
		}
	case "espeak-ng", "espeak":
		if wavPath, err := a.ensureEspeakWAV(ctx, ttsBin, job.ID, job.Text); err == nil && playerBin != "" {
			a.playFile(ctx, playerBin, playerName, wavPath, vol)
		}
	case "spd-say":
		runCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		_ = exec.CommandContext(runCtx, ttsBin, "-w", job.Text).Run()
	}
}

func (a *CockpitAudio) playFile(ctx context.Context, playerBin, playerName, path string, vol float64) {
	if playerBin == "" || path == "" {
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch playerName {
	case "pw-play":
		cmd = exec.CommandContext(runCtx, playerBin, "--volume", strconv.FormatFloat(vol, 'f', 2, 64), path)
	case "paplay":
		paVol := int(math.Round(vol * 65536))
		cmd = exec.CommandContext(runCtx, playerBin, fmt.Sprintf("--volume=%d", paVol), path)
	default:
		cmd = exec.CommandContext(runCtx, playerBin, "-q", path)
	}
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		log.Printf("Desktop audio playback (%s) error: %v", playerName, err)
	}
}

func (a *CockpitAudio) ensurePiperWAV(ctx context.Context, piperBin, model, id, text string) (string, error) {
	dir := a.cacheDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "sc-riceyhub-audio")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	safe := reNonSlugChars.ReplaceAllString(strings.ToLower(id+"_"+text), "_")
	if len(safe) > 64 {
		safe = safe[:64]
	}
	outPath := filepath.Join(dir, "piper_"+safe+".wav")
	if st, err := os.Stat(outPath); err == nil && st.Size() > 128 {
		return outPath, nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, piperBin, "--model", model, "--output_file", outPath)
	cmd.Stdin = strings.NewReader(text + "\n")
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return outPath, nil
}

func (a *CockpitAudio) ensureEspeakWAV(ctx context.Context, espeakBin, id, text string) (string, error) {
	dir := a.cacheDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "sc-riceyhub-audio")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	safe := reNonSlugChars.ReplaceAllString(strings.ToLower(id+"_"+text), "_")
	if len(safe) > 64 {
		safe = safe[:64]
	}
	outPath := filepath.Join(dir, "espeak_"+safe+".wav")
	if st, err := os.Stat(outPath); err == nil && st.Size() > 128 {
		return outPath, nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	// Crisp, calm ship-computer cadence (-s 165 wpm, -p 46 slightly deeper pitch)
	cmd := exec.CommandContext(runCtx, espeakBin, "-s", "165", "-p", "46", "-w", outPath, text)
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return outPath, nil
}

func (a *CockpitAudio) ensureToneWAV(kind string) (string, error) {
	dir := a.cacheDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "sc-riceyhub-audio")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	outPath := filepath.Join(dir, "tone_"+kind+".wav")
	if st, err := os.Stat(outPath); err == nil && st.Size() > 128 {
		return outPath, nil
	}
	wav := synthesizeAvionicsTone(kind)
	if err := os.WriteFile(outPath, wav, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

type toneSeg struct {
	freqStart float64
	freqEnd   float64
	durSec    float64
	amp       float64
}

func synthesizeAvionicsTone(kind string) []byte {
	var segs []toneSeg
	switch kind {
	case "gpws_pip":
		segs = []toneSeg{
			{freqStart: 880, freqEnd: 880, durSec: 0.065, amp: 0.32},
		}
	case "touchdown":
		segs = []toneSeg{
			{freqStart: 660, freqEnd: 660, durSec: 0.07, amp: 0.28},
			{freqStart: 0, freqEnd: 0, durSec: 0.04, amp: 0},
			{freqStart: 990, freqEnd: 990, durSec: 0.11, amp: 0.30},
		}
	case "caution":
		// Classic two-tone avionics Master Caution chime
		segs = []toneSeg{
			{freqStart: 740, freqEnd: 740, durSec: 0.10, amp: 0.38},
			{freqStart: 0, freqEnd: 0, durSec: 0.04, amp: 0},
			{freqStart: 587, freqEnd: 587, durSec: 0.14, amp: 0.36},
		}
	case "warning":
		// Urgent rising-sweep fighter GPWS / missile klaxon
		segs = []toneSeg{
			{freqStart: 520, freqEnd: 1180, durSec: 0.16, amp: 0.44},
			{freqStart: 0, freqEnd: 0, durSec: 0.05, amp: 0},
			{freqStart: 520, freqEnd: 1180, durSec: 0.16, amp: 0.44},
		}
	case "quantum":
		// Clean sci-fi ascending triad chime
		segs = []toneSeg{
			{freqStart: 523.25, freqEnd: 523.25, durSec: 0.08, amp: 0.28},
			{freqStart: 659.25, freqEnd: 659.25, durSec: 0.08, amp: 0.30},
			{freqStart: 1046.5, freqEnd: 1046.5, durSec: 0.16, amp: 0.32},
		}
	case "ops":
		segs = []toneSeg{
			{freqStart: 587.33, freqEnd: 587.33, durSec: 0.09, amp: 0.28},
			{freqStart: 0, freqEnd: 0, durSec: 0.03, amp: 0},
			{freqStart: 880.0, freqEnd: 880.0, durSec: 0.14, amp: 0.30},
		}
	default:
		segs = []toneSeg{{freqStart: 780, freqEnd: 780, durSec: 0.08, amp: 0.30}}
	}

	const sampleRate = 22050
	var samples []int16
	for _, s := range segs {
		n := int(s.durSec * sampleRate)
		phase := 0.0
		for i := 0; i < n; i++ {
			t := float64(i) / float64(n)
			env := 1.0
			if t < 0.08 {
				env = t / 0.08
			} else if t > 0.82 {
				env = (1.0 - t) / 0.18
			}
			val := 0.0
			if s.freqStart > 0 && s.amp > 0 {
				freq := s.freqStart + (s.freqEnd-s.freqStart)*t
				phase += 2 * math.Pi * freq / sampleRate
				// Blend fundamental + gentle 2nd harmonic for crisp cockpit clarity
				val = (0.82*math.Sin(phase) + 0.18*math.Sin(2*phase)) * s.amp * env
			}
			samples = append(samples, int16(math.Max(-32767, math.Min(32767, val*32767))))
		}
	}

	return encodePCM16WAV(samples, sampleRate)
}

func encodePCM16WAV(samples []int16, sampleRate int) []byte {
	dataSize := uint32(len(samples) * 2)
	var buf bytes.Buffer
	buf.Grow(44 + int(dataSize))
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // Mono
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)
	_ = binary.Write(&buf, binary.LittleEndian, samples)
	return buf.Bytes()
}
