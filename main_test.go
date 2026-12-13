package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestUnifiedInputDryRunAndModifiers(t *testing.T) {
	km := DefaultKeyMap()
	u, err := NewUnifiedInput("dry-run", true, km)
	if err != nil {
		t.Fatalf("NewUnifiedInput failed: %v", err)
	}
	defer u.Close()

	if u.BackendName() != "dry-run" {
		t.Fatalf("expected dry-run, got %s", u.BackendName())
	}

	detail, err := u.Trigger("ship.landing_gear")
	if err != nil || !strings.Contains(detail, "n") {
		t.Fatalf("Trigger ship.landing_gear failed: %q err=%v", detail, err)
	}

	u.SetRules([]ModifierRule{
		{ID: "pinky", Enabled: true, Stick: "left", ButtonNum: 5, Key: "ralt", Mode: "hold"},
		{ID: "latch", Enabled: true, Stick: "right", ButtonNum: 4, Key: "lshift", Mode: "toggle"},
	})

	u.HandleStickButton("left", 5, true)
	if got := u.ActiveModifiers(); len(got) != 1 || got[0] != "ralt" {
		t.Fatalf("expected [ralt], got %v", got)
	}
	u.HandleStickButton("left", 5, false)
	if got := u.ActiveModifiers(); len(got) != 0 {
		t.Fatalf("expected [], got %v", got)
	}

	u.HandleStickButton("right", 4, true)
	u.HandleStickButton("right", 4, false)
	if got := u.ActiveModifiers(); len(got) != 1 || got[0] != "lshift" {
		t.Fatalf("expected toggled [lshift], got %v", got)
	}
	u.HandleStickButton("right", 4, true)
	if got := u.ActiveModifiers(); len(got) != 0 {
		t.Fatalf("expected untoggled [], got %v", got)
	}
}

func TestOpsGameLogParserSC410(t *testing.T) {
	ops := NewOpsManager("", "", false, nil)

	lines := []string{
		`<2026-11-29T21:52:01.000Z> Branch: sc-alpha-4.10.0`,
		`<2026-11-29T21:52:01.000Z> FileVersion: 4.10.201.48085`,
		`<2026-11-29T21:52:11.466Z> [Notice] <AccountLoginCharacterStatus_Character> Character: createdAt 1 - updatedAt 2 - geid 204698820806 - accountId 4442620 - name Ricey_uk - state STATE_CURRENT [Team_GameServices][Login]`,
		`<2026-11-29T21:52:11.710Z> [Notice] <CreateChannel> Opening channel to endpoint pub-sc-alpha-4100-13165946.test1.cloudimperiumgames.com:443`,
		`<2026-11-29T22:06:05.594Z> [Notice] <RequestLocationInventory> Player[Ricey_uk] requested inventory for Location[Stanton3_Area18] [Team_CoreGameplayFeatures][Inventory]`,
		`<2026-11-29T22:12:09.203Z> [Notice] <SHUDEvent_OnNotification> Added notification "Entering Armistice Zone - Combat Prohibited: " [37] to queue.`,
		`<2026-11-29T22:18:10.000Z> [Notice] <Actor Death> CActor::Kill: 'PU_Human_Ninetails_Raider_99112233' [12345] in zone 'OOC_Stanton_2c_Yela' killed by 'Ricey_uk' [204698820806] using 'KLWE_LaserRepeater_S3' [Class unknown]`,
		`<2026-11-29T22:19:10.000Z> [Notice] <Actor Death> CActor::Kill: 'SpaceBandit42' [99999] in zone 'OOC_Stanton_2c_Yela' killed by 'Ricey_uk' [204698820806] using 'KLWE_LaserRepeater_S3' [Class unknown]`,
		`<2026-11-29T22:20:00.000Z> [Notice] <Vehicle Destruction> CVehicle::OnAdvanceDestroyLevel: Vehicle 'DRAK_Cutlass_Black_88776655' [555] in zone 'OOC_Stanton_2c_Yela' destroying from 0 to 1 caused by 'Ricey_uk' [204698820806] with 'Combat'`,
		`<2026-11-29T22:25:00.000Z> [Notice] <Actor Death> CActor::Kill: 'Ricey_uk' [204698820806] in zone 'OOC_Stanton_2c_Yela' killed by 'AcePirate' [88888] using 'BEHR_BallisticGatling_S4'`,
	}

	for _, l := range lines {
		ops.ParseLogLine(l)
	}

	snap := ops.Snapshot()
	if snap.PilotHandle != "Ricey_uk" {
		t.Fatalf("expected pilot Ricey_uk, got %q", snap.PilotHandle)
	}
	if snap.GameBranch != "sc-alpha-4.10.0" || snap.GameVersion != "4.10.201.48085" {
		t.Fatalf("unexpected build info: %s %s", snap.GameBranch, snap.GameVersion)
	}
	if snap.Location != "ArcCorp · Area18" {
		t.Fatalf("expected ArcCorp · Area18, got %q", snap.Location)
	}
	if !snap.Armistice {
		t.Fatalf("expected Armistice=true")
	}
	if snap.Kills != 2 || snap.PvPKills != 1 || snap.Deaths != 1 || snap.VehicleKills != 1 {
		t.Fatalf("unexpected combat stats: K=%d PvP=%d D=%d Veh=%d", snap.Kills, snap.PvPKills, snap.Deaths, snap.VehicleKills)
	}
}

func TestRefineryPersistenceAndDeckOpsTiles(t *testing.T) {
	tmp := t.TempDir()
	refPath := filepath.Join(tmp, "refinery.local.json")

	ops := NewOpsManager("", refPath, false, nil)
	ops.SyncTelemetryContext(1000000, true, "AEGS_Gladius", "aegis")
	ops.SyncTelemetryContext(1250000, true, "AEGS_Gladius", "aegis")

	// Add one active job and one already-ready job
	_, _, err := ops.AddRefineryJob(RefineryJob{
		Station:     "ARC-L1 Wide Forest",
		Ore:         "Quantainium",
		Method:      "Dinyx Solventation",
		SCU:         30,
		DurationSec: 1800,
		StartedAt:   time.Now().Add(-5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("AddRefineryJob failed: %v", err)
	}

	readyJob, snap, err := ops.AddRefineryJob(RefineryJob{
		Station:     "CRU-L1 Ambitious Dream",
		Ore:         "Taranite",
		Method:      "Ferron Exchange",
		SCU:         20,
		DurationSec: 600,
		StartedAt:   time.Now().Add(-15 * time.Minute),
	})
	if err != nil {
		t.Fatalf("AddRefineryJob ready failed: %v", err)
	}
	if snap.RefineryReadyCount != 1 || snap.RefineryActiveCount != 1 {
		t.Fatalf("expected 1 ready + 1 active, got ready=%d active=%d", snap.RefineryReadyCount, snap.RefineryActiveCount)
	}
	if snap.SessionDeltaUEC != 250000 {
		t.Fatalf("expected delta 250000, got %d", snap.SessionDeltaUEC)
	}

	// Verify persistence on reload
	reloaded := NewOpsManager("", refPath, false, nil)
	if len(reloaded.Snapshot().RefineryJobs) != 2 {
		t.Fatalf("expected 2 persisted refinery jobs, got %d", len(reloaded.Snapshot().RefineryJobs))
	}

	// Verify DeckStateTracker renders Ops & Overlay tiles
	tracker := NewDeckStateTracker("dry-run", DefaultKeyMap())
	raw, changed := tracker.UpdateOps(snap)
	if !changed || len(raw) == 0 {
		t.Fatalf("expected deck state change after UpdateOps")
	}
	var ds DeckStateSnapshot
	if err := json.Unmarshal(raw, &ds); err != nil {
		t.Fatalf("unmarshal deck snap: %v", err)
	}
	if !ds.Tiles["tile.refinery"].Flashing || ds.Tiles["tile.refinery"].Value != "READY!" {
		t.Fatalf("expected flashing READY! refinery tile, got %+v", ds.Tiles["tile.refinery"])
	}
	if ds.Tiles["tile.auec"].Value != "+250.0k" {
		t.Fatalf("expected +250.0k aUEC tile, got %+v", ds.Tiles["tile.auec"])
	}

	// Complete ready job and confirm flashing clears
	snap2, ok := ops.CompleteRefineryJob(readyJob.ID)
	if !ok || snap2.RefineryReadyCount != 0 {
		t.Fatalf("expected ready count 0 after complete, got %d", snap2.RefineryReadyCount)
	}
}

func TestUEXRouteFinderAndPayloadParse(t *testing.T) {
	uex := NewUEXClient("", "", t.TempDir())

	legalRoutes := uex.FindTradeRoutes(TradeQuery{
		SCU:            174,
		Budget:         750000,
		System:         "stanton",
		IncludeIllegal: false,
	})
	if len(legalRoutes) == 0 {
		t.Fatalf("expected built-in Stanton trade routes")
	}
	for _, r := range legalRoutes {
		if r.Illegal {
			t.Fatalf("unexpected illegal route when IncludeIllegal=false: %+v", r)
		}
		if r.InvestmentUEC > 750000 || r.UnitsSCU > 174 {
			t.Fatalf("route violated constraints: %+v", r)
		}
	}

	allRoutes := uex.FindTradeRoutes(TradeQuery{
		SCU:            96,
		Budget:         1500000,
		System:         "all",
		IncludeIllegal: true,
	})
	hasVice := false
	for _, r := range allRoutes {
		if r.Illegal {
			hasVice = true
			break
		}
	}
	if !hasVice {
		t.Fatalf("expected illegal routes when IncludeIllegal=true")
	}

	// Test UEX 2.0 JSON payload parsing
	sample := `{"status":"ok","data":[{"commodity_name":"Gold","commodity_code":"GOLD","terminal_name":"Area18 TDD","star_system_name":"Stanton","price_buy":0,"price_sell":7500,"scu_sell":400,"is_illegal":0}]}`
	parsed, err := parseUEXPricesPayload([]byte(sample))
	if err != nil || len(parsed) != 1 || parsed[0].PriceSell != 7500 {
		t.Fatalf("parseUEXPricesPayload failed: %+v err=%v", parsed, err)
	}
}

func TestUnifiedHTTPAPIAndOverlayToggle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	km := DefaultKeyMap()
	u, err := NewUnifiedInput("dry-run", true, km)
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()

	hub := NewHub(u.BackendName(), km)
	ops := NewOpsManager("", filepath.Join(t.TempDir(), "ref.json"), true, func(s OpsSnapshot) {
		hub.BroadcastOps(s)
	})
	hub.AttachOps(ops)

	store := NewProfileStore(filepath.Join(t.TempDir(), "hosas.json"), u)
	uex := NewUEXClient("", "", t.TempDir())
	mockGen := NewMockTelemetry()

	mux := newAppMux(ctx, AppDeps{
		Hub:      hub,
		MockGen:  mockGen,
		Injector: u,
		Store:    store,
		Ops:      ops,
		UEX:      uex,
		CacheDir: t.TempDir(),
	})

	// 1. Cycle overlay via Stream Deck command endpoint
	req := httptest.NewRequest(http.MethodPost, "/api/command", bytes.NewBufferString(`{"type":"command","action":"hub.overlay_toggle"}`))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("overlay toggle failed: %d %s", rr.Code, rr.Body.String())
	}
	if ops.Snapshot().OverlayMode != "expanded" {
		t.Fatalf("expected overlayMode=expanded after toggle from mini, got %s", ops.Snapshot().OverlayMode)
	}

	// 2. Check /api/deck/state includes hub.overlay_toggle & ops tiles
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, httptest.NewRequest(http.MethodGet, "/api/deck/state", nil))
	if rr2.Code != http.StatusOK {
		t.Fatalf("/api/deck/state failed: %d", rr2.Code)
	}
	var ds DeckStateSnapshot
	if err := json.Unmarshal(rr2.Body.Bytes(), &ds); err != nil {
		t.Fatal(err)
	}
	if ds.Buttons["hub.overlay_toggle"].Sub != "DRAWER" {
		t.Fatalf("expected hub.overlay_toggle Sub=DRAWER, got %+v", ds.Buttons["hub.overlay_toggle"])
	}

	// 3. Check /api/joy/bootstrap
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, httptest.NewRequest(http.MethodGet, "/api/joy/bootstrap", nil))
	if rr3.Code != http.StatusOK || !strings.Contains(rr3.Body.String(), "vkb-ota-sc4") {
		t.Fatalf("/api/joy/bootstrap failed: %d", rr3.Code)
	}

	// 4. Check /api/uex/routes
	rr4 := httptest.NewRecorder()
	mux.ServeHTTP(rr4, httptest.NewRequest(http.MethodGet, "/api/uex/routes?scu=100&budget=500000", nil))
	if rr4.Code != http.StatusOK || !strings.Contains(rr4.Body.String(), "routes") {
		t.Fatalf("/api/uex/routes failed: %d", rr4.Code)
	}
}

func TestSC410LiveFrameQuirks(t *testing.T) {
	km := DefaultKeyMap()
	hub := NewHub("dry-run", km)
	ops := NewOpsManager("", "", false, func(s OpsSnapshot) {
		hub.BroadcastOps(s)
	})
	hub.AttachOps(ops)

	// Real SC 4.10.201 frame: string int64 uecBalance, GUID ship name, missing shields object, health=0 while nominal
	liveFrame := []byte(`{
		"actor": {
			"state": { "uecBalance": "6320476" }
		},
		"vehicle": {
			"state": {
				"name": "ANVL_C8R_Pisces_932454474745",
				"className": "ANVL_C8R_Pisces",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"health": 0,
				"power": { "powerplants": true, "shieldGenerators": true, "shieldEmitters": true },
				"annunciators": { "pwr": "ANNUNCIATOR_STATE_NOMINAL", "shld": "ANNUNCIATOR_STATE_NOMINAL", "hit": "ANNUNCIATOR_STATE_NOMINAL" },
				"flight": { "state": { "isLanded": true }, "instruments": { "speed": 0.0 } }
			}
		}
	}`)

	hub.BroadcastTelemetry(liveFrame)

	osnap := ops.Snapshot()
	if !osnap.UECTracked || osnap.CurrentUEC != 6320476 {
		t.Fatalf("expected string uecBalance 6320476 tracked, got tracked=%v cur=%d", osnap.UECTracked, osnap.CurrentUEC)
	}

	var ds DeckStateSnapshot
	if err := json.Unmarshal(hub.DeckStateJSON(), &ds); err != nil {
		t.Fatal(err)
	}
	if ds.ShipName != "ANVIL C8R PISCES" {
		t.Fatalf("expected ANVIL C8R PISCES, got %q", ds.ShipName)
	}
	if ds.Tiles["tile.shields"].Value != "ON" || ds.Tiles["tile.shields"].Tone != "primary" {
		t.Fatalf("expected SC 4.10 shields fallback ON/primary, got %+v", ds.Tiles["tile.shields"])
	}
	if ds.Tiles["tile.hull"].Value != "OK" || ds.Tiles["tile.hull"].Tone != "ok" {
		t.Fatalf("expected SC 4.10 hull fallback OK/ok, got %+v", ds.Tiles["tile.hull"])
	}
}

func TestSC410HornetLiveFrameAndEdgeCases(t *testing.T) {
	km := DefaultKeyMap()
	hub := NewHub("dry-run", km)

	// Real SC 4.10 live frame from ANVL_Hornet_F7A_Mk2:
	// quantumFuel=0 while qdrv=NOMINAL, shields omitted & off, health=0, altitude/radarAltitude=-1.25 while landed,
	// doors omitted, ifcsCoupled enabled=true active=false, negative G-force test, null sibling frames.
	hornetFrame := []byte(`{
		"vehicle": {
			"state": {
				"name": "ANVL_Hornet_F7A_Mk2_939204871240",
				"className": "ANVL_Hornet_F7A_Mk2",
				"manufacturer": "",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"lightsEnabled": false,
				"annunciators": {
					"pwr": "ANNUNCIATOR_STATE_NOMINAL",
					"wpn": "ANNUNCIATOR_STATE_MINOR_ON",
					"thr": "ANNUNCIATOR_STATE_NOMINAL",
					"shld": "ANNUNCIATOR_STATE_OFF",
					"cool": "ANNUNCIATOR_STATE_OFF",
					"qdrv": "ANNUNCIATOR_STATE_NOMINAL",
					"radr": "ANNUNCIATOR_STATE_NOMINAL",
					"prox": "ANNUNCIATOR_STATE_NOMINAL",
					"hit": "ANNUNCIATOR_STATE_NOMINAL",
					"misl": "ANNUNCIATOR_STATE_NOMINAL"
				},
				"flight": {
					"state": {
						"isLanded": true,
						"gear": "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED",
						"vtol": "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED"
					},
					"settings": {
						"ifcsCoupled": { "enabled": true, "active": false },
						"ifcsCruiseMode": { "enabled": true, "active": false }
					},
					"instruments": {
						"speed": 0.0005,
						"hydrogenFuel": 0.9981292,
						"quantumFuel": 0,
						"gMeter": { "current": -4.5, "max": 8.896 },
						"boost": { "engaged": false, "output": 0, "reserves": 1, "critical": false },
						"altitude": -1.25,
						"radarAltitude": -1.25
					}
				},
				"power": {
					"powerplants": false,
					"engines": true,
					"weapons": true,
					"shieldGenerators": false,
					"shieldEmitters": false
				},
				"health": 0
			}
		},
		"events": null,
		"actor": {
			"vitals": {
				"health": { "current": 100, "max": 100 },
				"oxygen": { "current": 1, "max": 1 },
				"heartRate": 58.8
			},
			"state": {
				"locomotion": "ACTOR_LOCOMOTION_STATE_SEATED",
				"crewRole": "ACTOR_CREW_ROLE_PILOT",
				"seatName": "ANVL_Hornet_F7C_Mk2_Seat_Pilot_939204871267",
				"uecBalance": "7105547"
			}
		},
		"forceFeedback": null,
		"turret": null
	}`)

	hub.BroadcastTelemetry(hornetFrame)

	var ds DeckStateSnapshot
	if err := json.Unmarshal(hub.DeckStateJSON(), &ds); err != nil {
		t.Fatal(err)
	}
	if ds.ShipName != "ANVIL HORNET F7A MK2" {
		t.Fatalf("expected ANVIL HORNET F7A MK2, got %q", ds.ShipName)
	}
	if ds.ShipClass != "ANVIL • SPACESHIP" {
		t.Fatalf("expected clean ShipClass ANVIL • SPACESHIP, got %q", ds.ShipClass)
	}
	// Quantum fuel=0 in SC 4.10 with nominal qdrv should report N/A instead of red 0% danger
	fuel := ds.Tiles["tile.fuel"]
	if fuel.Value != "H2 100%" || fuel.Sub != "QT N/A" || fuel.Tone != "primary" || fuel.Pct2 != nil {
		t.Fatalf("unexpected SC 4.10 fuel tile: %+v", fuel)
	}
	// Landed negative AGL should be LANDED/ok, not danger
	alt := ds.Tiles["tile.altitude"]
	if alt.Value != "0 m" || alt.Sub != "LANDED" || alt.Tone != "ok" {
		t.Fatalf("unexpected landed altitude tile: %+v", alt)
	}
	// Hull=0 in SC 4.10 even with powerplants=false should still be OK when hit=nominal
	if ds.Tiles["tile.hull"].Value != "OK" || ds.Tiles["tile.hull"].Tone != "ok" {
		t.Fatalf("expected SC 4.10 hull OK even powered off, got %+v", ds.Tiles["tile.hull"])
	}
	// Negative G-force (-4.5G) should register warn tone & positive bar pct
	gf := ds.Tiles["tile.gforce"]
	if gf.Tone != "warn" || gf.Pct == nil || *gf.Pct < 45 {
		t.Fatalf("expected negative G-force warn & non-zero pct, got %+v", gf)
	}
	// Doors omitted -> N/A
	if ds.Buttons["ship.doors"].Sub != "N/A" || ds.Buttons["ship.door_locks"].Sub != "N/A" {
		t.Fatalf("expected N/A for omitted doors, got doors=%+v locks=%+v", ds.Buttons["ship.doors"], ds.Buttons["ship.door_locks"])
	}
	// IFCS Coupled enabled=true active=false -> DECOUP (not coupled!)
	if ds.Buttons["ship.coupled"].Active || ds.Buttons["ship.coupled"].Sub != "DECOUP" {
		t.Fatalf("expected DECOUP when active=false, got %+v", ds.Buttons["ship.coupled"])
	}
	// Powerplants off -> Quantum button OFF (dark), Master Mode dark keeping SCM MODE
	if ds.Buttons["ship.quantum"].Active || ds.Buttons["ship.quantum"].Sub != "OFF" {
		t.Fatalf("expected quantum OFF when powerplants=false, got %+v", ds.Buttons["ship.quantum"])
	}
	if ds.Buttons["ship.master_mode"].Active || ds.Buttons["ship.master_mode"].Title != "SCM MODE" || ds.Buttons["ship.master_mode"].Sub != "OFF" {
		t.Fatalf("expected dark SCM MODE/OFF when powerplants=false, got %+v", ds.Buttons["ship.master_mode"])
	}

	// Partial non-vehicle frame (vehicle: null) must NOT wipe ship state in Hub or Deck
	hub.BroadcastTelemetry([]byte(`{"vehicle": null, "actor": {"state": {"locomotion": "ACTOR_LOCOMOTION_STATE_SEATED"}}}`))
	if err := json.Unmarshal(hub.DeckStateJSON(), &ds); err != nil {
		t.Fatal(err)
	}
	if !ds.HasVehicle || ds.ShipName != "ANVIL HORNET F7A MK2" {
		t.Fatalf("partial frame with vehicle:null wiped ship state: %+v", ds.ShipName)
	}
	hub.mu.RLock()
	_, cachedVeh := hub.lastFrames["vehicle"]
	hub.mu.RUnlock()
	if !cachedVeh {
		t.Fatalf("expected Hub.lastFrames to retain merged vehicle frame")
	}

	// Exiting ship to ON_FOOT clears vehicle state cleanly
	hub.BroadcastTelemetry([]byte(`{"vehicle": null, "actor": {"state": {"locomotion": "ACTOR_LOCOMOTION_STATE_ON_FOOT"}}}`))
	if err := json.Unmarshal(hub.DeckStateJSON(), &ds); err != nil {
		t.Fatal(err)
	}
	if ds.HasVehicle || ds.ShipName != "NO VESSEL" {
		t.Fatalf("expected ON_FOOT to clear vehicle state, got hasVeh=%v name=%q", ds.HasVehicle, ds.ShipName)
	}
}

func TestSC410EnginesOffFuelLatchAndShipSlugNormalization(t *testing.T) {
	// 1. Engines OFF before any H2 reading -> H2 OFF (muted), NOT 0% danger
	tracker := NewDeckStateTracker("dry-run", DefaultKeyMap())
	enginesOff := []byte(`{
		"vehicle": {
			"state": {
				"name": "ANVL_Hornet_F7A_Mk2_939204871240",
				"className": "ANVL_Hornet_F7A_Mk2",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"annunciators": { "pwr": "ANNUNCIATOR_STATE_NOMINAL", "thr": "ANNUNCIATOR_STATE_OFF", "qdrv": "ANNUNCIATOR_STATE_NOMINAL", "hit": "ANNUNCIATOR_STATE_NOMINAL" },
				"power": { "powerplants": true, "engines": false },
				"flight": { "state": { "isLanded": true }, "instruments": { "hydrogenFuel": 0, "quantumFuel": 0, "gMeter": { "current": 0, "max": 0 } } }
			}
		}
	}`)
	tracker.UpdateTelemetry(enginesOff)
	var ds DeckStateSnapshot
	_ = json.Unmarshal(tracker.SnapshotJSON(), &ds)
	if ds.Tiles["tile.fuel"].Value != "H2 OFF" || ds.Tiles["tile.fuel"].Tone == "danger" {
		t.Fatalf("expected H2 OFF non-danger before engines on, got %+v", ds.Tiles["tile.fuel"])
	}

	// 2. Engines ON -> latches 100% H2 and 8.9G max
	enginesOn := []byte(`{
		"vehicle": {
			"state": {
				"name": "ANVL_Hornet_F7A_Mk2_939204871240",
				"className": "ANVL_Hornet_F7A_Mk2",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"annunciators": { "pwr": "ANNUNCIATOR_STATE_NOMINAL", "thr": "ANNUNCIATOR_STATE_NOMINAL", "qdrv": "ANNUNCIATOR_STATE_NOMINAL", "hit": "ANNUNCIATOR_STATE_NOMINAL" },
				"power": { "powerplants": true, "engines": true },
				"flight": { "state": { "isLanded": true }, "instruments": { "hydrogenFuel": 0.998, "quantumFuel": 0, "gMeter": { "current": 0, "max": 8.9 } } }
			}
		}
	}`)
	tracker.UpdateTelemetry(enginesOn)
	// 3. Engines OFF again -> preserves latched 100% H2 and MAX 9G instead of dropping to 0% danger
	tracker.UpdateTelemetry(enginesOff)
	_ = json.Unmarshal(tracker.SnapshotJSON(), &ds)
	if ds.Tiles["tile.fuel"].Value != "H2 100%" || ds.Tiles["tile.fuel"].Tone != "primary" {
		t.Fatalf("expected latched H2 100%% when engines turned off, got %+v", ds.Tiles["tile.fuel"])
	}
	if ds.Tiles["tile.gforce"].Sub != "MAX 9G" {
		t.Fatalf("expected latched MAX 9G when engines turned off, got %+v", ds.Tiles["tile.gforce"])
	}
	// SC 4.10 NAV mode inference: powerplants=true + qdrv=nominal + shields off
	// -> QUANTUM lit in secondary/READY, Master Mode dark showing NAV MODE / NO SHLD
	if !ds.Buttons["ship.quantum"].Active || ds.Buttons["ship.quantum"].Tone != "secondary" || ds.Buttons["ship.quantum"].Sub != "READY" {
		t.Fatalf("expected QUANTUM lit secondary/READY in NAV mode, got %+v", ds.Buttons["ship.quantum"])
	}
	if ds.Buttons["ship.master_mode"].Active || ds.Buttons["ship.master_mode"].Title != "NAV MODE" || ds.Buttons["ship.master_mode"].Sub != "NO SHLD" {
		t.Fatalf("expected dark NAV MODE / NO SHLD in NAV mode, got %+v", ds.Buttons["ship.master_mode"])
	}

	// 4. Power OFF while in NAV mode -> keeps last set mode (NAV MODE) dark with Sub=OFF
	powerOff := []byte(`{
		"vehicle": {
			"state": {
				"name": "ANVL_Hornet_F7A_Mk2_939204871240",
				"className": "ANVL_Hornet_F7A_Mk2",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"annunciators": { "pwr": "ANNUNCIATOR_STATE_OFF", "qdrv": "ANNUNCIATOR_STATE_OFF", "shld": "ANNUNCIATOR_STATE_OFF", "hit": "ANNUNCIATOR_STATE_NOMINAL" },
				"power": { "powerplants": false, "engines": false }
			}
		}
	}`)
	tracker.UpdateTelemetry(powerOff)
	_ = json.Unmarshal(tracker.SnapshotJSON(), &ds)
	if ds.Buttons["ship.master_mode"].Active || ds.Buttons["ship.master_mode"].Title != "NAV MODE" || ds.Buttons["ship.master_mode"].Sub != "OFF" {
		t.Fatalf("expected NAV MODE preserved when powered off, got %+v", ds.Buttons["ship.master_mode"])
	}

	// 5. Switch to SCM mode (powerplants=true, qdrv=off, shields=on) -> SCM MODE lit primary/ACTIVE, QUANTUM dark/OFF
	scmOn := []byte(`{
		"vehicle": {
			"state": {
				"name": "ANVL_Hornet_F7A_Mk2_939204871240",
				"className": "ANVL_Hornet_F7A_Mk2",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"annunciators": { "pwr": "ANNUNCIATOR_STATE_NOMINAL", "qdrv": "ANNUNCIATOR_STATE_OFF", "shld": "ANNUNCIATOR_STATE_NOMINAL", "hit": "ANNUNCIATOR_STATE_NOMINAL" },
				"power": { "powerplants": true, "engines": true, "shieldGenerators": true, "shieldEmitters": true }
			}
		}
	}`)
	tracker.UpdateTelemetry(scmOn)
	_ = json.Unmarshal(tracker.SnapshotJSON(), &ds)
	if !ds.Buttons["ship.master_mode"].Active || ds.Buttons["ship.master_mode"].Title != "SCM MODE" || ds.Buttons["ship.master_mode"].Sub != "ACTIVE" {
		t.Fatalf("expected lit SCM MODE / ACTIVE in SCM, got %+v", ds.Buttons["ship.master_mode"])
	}
	if ds.Buttons["ship.quantum"].Active || ds.Buttons["ship.quantum"].Sub != "OFF" {
		t.Fatalf("expected dark QUANTUM / OFF in SCM, got %+v", ds.Buttons["ship.quantum"])
	}

	// 6. QT Spooling (qdrv=minor_flashing) -> QUANTUM lit warn + transitioning / SPOOLED
	qtSpool := []byte(`{
		"vehicle": {
			"state": {
				"name": "ANVL_Hornet_F7A_Mk2_939204871240",
				"className": "ANVL_Hornet_F7A_Mk2",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"annunciators": { "pwr": "ANNUNCIATOR_STATE_NOMINAL", "qdrv": "ANNUNCIATOR_STATE_MINOR_FLASHING", "shld": "ANNUNCIATOR_STATE_OFF", "hit": "ANNUNCIATOR_STATE_NOMINAL" },
				"power": { "powerplants": true, "engines": true, "shieldGenerators": false, "shieldEmitters": false }
			}
		}
	}`)
	tracker.UpdateTelemetry(qtSpool)
	_ = json.Unmarshal(tracker.SnapshotJSON(), &ds)
	if !ds.Buttons["ship.quantum"].Active || !ds.Buttons["ship.quantum"].Transitioning || ds.Buttons["ship.quantum"].Tone != "warn" || ds.Buttons["ship.quantum"].Sub != "SPOOLED" {
		t.Fatalf("expected pulsing warn SPOOLED on qdrv flashing, got %+v", ds.Buttons["ship.quantum"])
	}

	// 7. FleetYards slug normalization for ANVL_Hornet_F7A_Mk2 -> includes f7a-hornet-mk-ii
	slugs, scID, terms := buildShipCandidates("ANVL_Hornet_F7A_Mk2_939204871240", "ANVL_Hornet_F7A_Mk2")
	if scID != "anvl_hornet_f7a_mk2" {
		t.Fatalf("unexpected scID: %q", scID)
	}
	foundSlug := false
	for _, s := range slugs {
		if s == "f7a-hornet-mk-ii" {
			foundSlug = true
			break
		}
	}
	if !foundSlug {
		t.Fatalf("expected f7a-hornet-mk-ii in slugs %v (terms=%v)", slugs, terms)
	}
}

func TestMultiShipShieldFacesAndGroundVehicles(t *testing.T) {
	tracker := NewDeckStateTracker("dry-run", DefaultKeyMap())

	// 1. 2-face Fore/Aft shield (e.g. Cutlass / Zeus / C1 Spirit / Freelancer)
	twoFace := []byte(`{
		"vehicle": {
			"state": {
				"name": "DRAK_Cutlass_Black_123456789012",
				"className": "DRAK_Cutlass_Black",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"health": 0.92,
				"shields": { "level": 0.68, "faces": [0.95, 0.40] },
				"masterMode": { "mode": "VEHICLE_MASTER_MODE_SCM", "spooled": false },
				"power": { "powerplants": true, "engines": true, "shieldGenerators": true }
			}
		}
	}`)
	_, changed := tracker.UpdateTelemetry(twoFace)
	if !changed {
		t.Fatalf("expected initial Cutlass frame to mark dirty")
	}
	var ds DeckStateSnapshot
	_ = json.Unmarshal(tracker.SnapshotJSON(), &ds)
	shld := ds.Tiles["tile.shields"]
	if shld.Value != "68%" || shld.Sub != "F95 A40" || len(shld.Faces) != 4 || shld.Faces[0] != 95 || shld.Faces[2] != 40 {
		t.Fatalf("expected 2-face shield F95 A40 with Faces[0]=95 Faces[2]=40, got %+v", shld)
	}
	if ds.ThemeID != "drake" {
		t.Fatalf("expected drake theme, got %q", ds.ThemeID)
	}

	// Steady-state deduplication: identical frame must report changed == false (zero JSON re-marshal)
	if msg, changed2 := tracker.UpdateTelemetry(twoFace); changed2 || msg != nil {
		t.Fatalf("expected identical steady-state frame to skip commit, got changed=%v len=%d", changed2, len(msg))
	}

	// 2. 1-face bubble shield (e.g. light fighter / Origin 300i)
	oneFace := []byte(`{
		"vehicle": {
			"state": {
				"name": "ORIG_300i_884422119900",
				"className": "ORIG_300i",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"health": 1.0,
				"shields": { "level": 0.85, "faces": [0.85] },
				"masterMode": { "mode": "VEHICLE_MASTER_MODE_SCM", "spooled": false },
				"power": { "powerplants": true, "engines": true, "shieldGenerators": true }
			}
		}
	}`)
	tracker.UpdateTelemetry(oneFace)
	_ = json.Unmarshal(tracker.SnapshotJSON(), &ds)
	shld1 := ds.Tiles["tile.shields"]
	if shld1.Value != "85%" || len(shld1.Faces) != 4 || shld1.Faces[0] != 85 || shld1.Faces[1] != 85 || shld1.Faces[2] != 85 || shld1.Faces[3] != 85 {
		t.Fatalf("expected 1-face bubble shield [85,85,85,85], got %+v", shld1)
	}

	// 3. 4-face quadrant shield (e.g. Constellation / Hammerhead / 890 Jump)
	fourFace := []byte(`{
		"vehicle": {
			"state": {
				"name": "ORIG_890Jump_998877665544",
				"className": "ORIG_890Jump",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"health": 1.0,
				"shields": { "level": 0.75, "faces": [0.90, 0.80, 0.60, 0.70] },
				"masterMode": { "mode": "VEHICLE_MASTER_MODE_SCM", "spooled": false },
				"power": { "powerplants": true, "engines": true, "shieldGenerators": true }
			}
		}
	}`)
	tracker.UpdateTelemetry(fourFace)
	_ = json.Unmarshal(tracker.SnapshotJSON(), &ds)
	shld4 := ds.Tiles["tile.shields"]
	if len(shld4.Faces) != 4 || shld4.Faces[0] != 90 || shld4.Faces[1] != 80 || shld4.Faces[2] != 60 || shld4.Faces[3] != 70 {
		t.Fatalf("expected 4-face quadrant shield [90,80,60,70], got %+v", shld4)
	}

	// 4. Ground / Gravlev vehicle (e.g. Tumbril Cyclone / Greycat ROC)
	groundVeh := []byte(`{
		"vehicle": {
			"state": {
				"name": "TMBL_Cyclone_556677889900",
				"className": "TMBL_Cyclone",
				"type": "VEHICLE_TYPE_GROUND",
				"health": 1.0,
				"power": { "powerplants": true, "engines": true },
				"flight": {
					"state": { "isLanded": false },
					"instruments": { "speed": 28.0, "altitude": 45.0, "radarAltitude": 1.0, "hydrogenFuel": 0.88, "quantumFuel": 0 }
				}
			}
		}
	}`)
	tracker.UpdateTelemetry(groundVeh)
	_ = json.Unmarshal(tracker.SnapshotJSON(), &ds)
	if ds.Tiles["tile.speed"].Extra != "GROUND" || !strings.HasPrefix(ds.Tiles["tile.speed"].Sub, "GROUND") {
		t.Fatalf("expected GROUND mode on speed tile, got %+v", ds.Tiles["tile.speed"])
	}
	if ds.Tiles["tile.altitude"].Tone == "danger" || ds.Tiles["tile.altitude"].Sub != "GROUND" {
		t.Fatalf("ground vehicle should not trigger red low-AGL crash warning, got %+v", ds.Tiles["tile.altitude"])
	}
	if ds.Tiles["tile.fuel"].Sub != "QT N/A" || ds.Buttons["ship.quantum"].Sub != "N/A" || ds.Buttons["ship.master_mode"].Sub != "N/A" {
		t.Fatalf("expected N/A quantum/master_mode on ground vehicle, got fuel=%+v qt=%+v mm=%+v",
			ds.Tiles["tile.fuel"], ds.Buttons["ship.quantum"], ds.Buttons["ship.master_mode"])
	}

	// 5. 3-digit ship model numbers must NOT be stripped as entity IDs
	slugs300, scID300, _ := buildShipCandidates("ORIG_300i_939204871240", "ORIG_300i")
	if scID300 != "orig_300i" || len(slugs300) == 0 || !strings.Contains(slugs300[0], "300i") {
		t.Fatalf("3-digit ship model ORIG_300i was corrupted: scID=%q slugs=%v", scID300, slugs300)
	}
	slugs890, scID890, _ := buildShipCandidates("ORIG_890", "ORIG_890")
	if scID890 != "orig_890" || len(slugs890) == 0 || !strings.Contains(slugs890[0], "890") {
		t.Fatalf("3-digit ship model ORIG_890 was stripped as entity ID: scID=%q slugs=%v", scID890, slugs890)
	}
}

func TestUEXTradeDemandCap(t *testing.T) {
	uex := NewUEXClient("", "", t.TempDir())
	uex.mu.Lock()
	uex.entries = []CommodityPriceEntry{
		{Commodity: "Gold", Code: "GOLD", Terminal: "SMCa-6", System: "Stanton", PriceBuy: 6000, SCUBuy: 500},
		{Commodity: "Gold", Code: "GOLD", Terminal: "Small Outpost", System: "Stanton", PriceSell: 7500, SCUSell: 40},
	}
	uex.mu.Unlock()

	routes := uex.FindTradeRoutes(TradeQuery{SCU: 200, Budget: 2000000, System: "stanton"})
	if len(routes) != 1 {
		t.Fatalf("expected 1 route, got %d", len(routes))
	}
	if routes[0].UnitsSCU != 40 {
		t.Fatalf("expected UnitsSCU capped at terminal demand 40, got %d", routes[0].UnitsSCU)
	}
}

func TestMockModeWebSocketsEndToEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	km := DefaultKeyMap()
	u, err := NewUnifiedInput("dry-run", true, km)
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()

	hub := NewHub(u.BackendName(), km)
	ops := NewOpsManager("", filepath.Join(t.TempDir(), "ref.json"), true, func(s OpsSnapshot) {
		hub.BroadcastOps(s)
	})
	hub.AttachOps(ops)
	store := NewProfileStore(filepath.Join(t.TempDir(), "hosas.json"), u)
	uex := NewUEXClient("", "", t.TempDir())
	mockGen := NewMockTelemetry()
	go mockGen.Run(ctx, hub)

	mux := newAppMux(ctx, AppDeps{
		Hub:      hub,
		MockGen:  mockGen,
		Injector: u,
		Store:    store,
		Ops:      ops,
		UEX:      uex,
		CacheDir: t.TempDir(),
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	// 1. /ws telemetry stream receives mock _meta + vehicle frame
	wsConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws", nil)
	if err != nil {
		t.Fatalf("dial /ws failed: %v", err)
	}
	defer wsConn.Close()
	_ = wsConn.SetReadDeadline(time.Now().Add(3 * time.Second))

	gotMockMeta := false
	gotVehicle := false
	for i := 0; i < 12 && !(gotMockMeta && gotVehicle); i++ {
		_, data, err := wsConn.ReadMessage()
		if err != nil {
			t.Fatalf("read /ws message %d failed: %v", i, err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("invalid JSON from /ws: %v", err)
		}
		if meta, ok := m["_meta"].(map[string]any); ok {
			if meta["mode"] == "mock" && meta["connected"] == true {
				gotMockMeta = true
			}
		}
		if _, ok := m["vehicle"].(map[string]any); ok {
			gotVehicle = true
		}
	}
	if !gotMockMeta || !gotVehicle {
		t.Fatalf("expected mock _meta and vehicle frame on /ws, got meta=%v vehicle=%v", gotMockMeta, gotVehicle)
	}

	// 2. /ws/deck receives connected mock snapshot with shipName
	deckConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/deck", nil)
	if err != nil {
		t.Fatalf("dial /ws/deck failed: %v", err)
	}
	defer deckConn.Close()
	_ = deckConn.SetReadDeadline(time.Now().Add(3 * time.Second))

	gotDeckShip := false
	for i := 0; i < 6 && !gotDeckShip; i++ {
		_, data, err := deckConn.ReadMessage()
		if err != nil {
			t.Fatalf("read /ws/deck failed: %v", err)
		}
		var ds DeckStateSnapshot
		if err := json.Unmarshal(data, &ds); err != nil {
			t.Fatalf("invalid JSON from /ws/deck: %v", err)
		}
		if ds.Mode == "mock" && ds.Connected && strings.Contains(ds.ShipName, "GLADIUS") {
			gotDeckShip = true
		}
	}
	if !gotDeckShip {
		t.Fatalf("expected mock GLADIUS snapshot on /ws/deck")
	}

	// 3. /ws/ops receives initial ops snapshot
	opsConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/ops", nil)
	if err != nil {
		t.Fatalf("dial /ws/ops failed: %v", err)
	}
	defer opsConn.Close()
	_ = opsConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, opsData, err := opsConn.ReadMessage()
	if err != nil {
		t.Fatalf("read /ws/ops failed: %v", err)
	}
	if !strings.Contains(string(opsData), `"type":"ops"`) {
		t.Fatalf("unexpected /ws/ops payload: %s", string(opsData))
	}
}

func TestRadarSignatureDecoderAndShipSpecAutoSCU(t *testing.T) {
	uex := NewUEXClient("", "", t.TempDir())

	// 1. Exact Salvage Panels (4x 2000 = 8000)
	sal := DecodeRadarSignature(8000, uex)
	if len(sal.Matches) == 0 || !sal.Matches[0].Exact || sal.Matches[0].Category != "Salvage" || sal.Matches[0].NodeCount != 4 {
		t.Fatalf("expected 4x Salvage Panels for RS 8000, got %+v", sal.Matches)
	}

	// 2. Exact ROC Gemstones (5x 620 = 3100)
	gem := DecodeRadarSignature(3100, uex)
	if len(gem.Matches) == 0 || !gem.Matches[0].Exact || gem.Matches[0].Category != "Gem" || gem.Matches[0].NodeCount != 5 {
		t.Fatalf("expected 5x ROC Gems for RS 3100, got %+v", gem.Matches)
	}

	// 3. Exact 4.x Quantainium (2x 3170 = 6340)
	q := DecodeRadarSignature(6340, uex)
	if len(q.Matches) == 0 || !q.Matches[0].Exact || q.Matches[0].Name != "Quantainium" || q.Matches[0].NodeCount != 2 {
		t.Fatalf("expected 2x Quantainium for RS 6340, got %+v", q.Matches)
	}

	// 4. Exact C-Type Asteroid (3x 1700 = 5100)
	ast := DecodeRadarSignature(5100, uex)
	if len(ast.Matches) == 0 || !ast.Matches[0].Exact || ast.Matches[0].Name != "C-Type Asteroid" || ast.Matches[0].NodeCount != 3 {
		t.Fatalf("expected 3x C-Type Asteroid for RS 5100, got %+v", ast.Matches)
	}

	// 5. Near-match fallback (6350 -> ~2x Quantainium, delta +10)
	near := DecodeRadarSignature(6350, uex)
	if len(near.Matches) == 0 || near.Matches[0].Exact || near.Matches[0].Name != "Quantainium" || near.Matches[0].Delta != 10 {
		t.Fatalf("expected near-match 2x Quantainium (+10) for RS 6350, got %+v", near.Matches)
	}

	// 6. Ship cargo/ore/salvage spec lookups + HTTP endpoints
	cache := NewShipSilhouetteCache(t.TempDir())
	cutlass := cache.LookupSpec(context.Background(), "DRAKE CUTLASS BLACK", "DRAK_Cutlass_Black_123456", "DRAK_Cutlass_Black")
	if cutlass.CargoSCU != 46 || cutlass.Source != "BUILT-IN 4.x" {
		t.Fatalf("expected Cutlass Black 46 SCU, got %+v", cutlass)
	}
	prospector := cache.LookupSpec(context.Background(), "MISC PROSPECTOR", "MISC_Prospector_998877", "MISC_Prospector")
	if prospector.OreSCU != 32 || prospector.CargoSCU != 32 {
		t.Fatalf("expected Prospector 32 SCU ore, got %+v", prospector)
	}
	hornet := cache.LookupSpec(context.Background(), "ANVIL HORNET F7A MK2", "ANVL_Hornet_F7A_Mk2_939204871240", "ANVL_Hornet_F7A_Mk2")
	if hornet.CargoSCU != 0 {
		t.Fatalf("expected Hornet 0 SCU, got %+v", hornet)
	}

	// 7. End-to-end HTTP /api/ship-spec (active vessel) & /api/ops/decode-rs
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	km := DefaultKeyMap()
	u, err := NewUnifiedInput("dry-run", true, km)
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	hub := NewHub(u.BackendName(), km)
	ops := NewOpsManager("", filepath.Join(t.TempDir(), "ref.json"), false, nil)
	hub.AttachOps(ops)
	hub.BroadcastTelemetry([]byte(`{
		"vehicle": {
			"state": {
				"name": "RSI_Constellation_Taurus_9988776655",
				"className": "RSI_Constellation_Taurus",
				"type": "VEHICLE_TYPE_SPACESHIP"
			}
		}
	}`))

	mux := newAppMux(ctx, AppDeps{
		Hub:      hub,
		Injector: u,
		Store:    NewProfileStore(filepath.Join(t.TempDir(), "hosas.json"), u),
		Ops:      ops,
		UEX:      uex,
		CacheDir: t.TempDir(),
	})

	rrSpec := httptest.NewRecorder()
	mux.ServeHTTP(rrSpec, httptest.NewRequest(http.MethodGet, "/api/ship-spec", nil))
	if rrSpec.Code != http.StatusOK {
		t.Fatalf("/api/ship-spec failed: %d %s", rrSpec.Code, rrSpec.Body.String())
	}
	var specResp ShipSpec
	if err := json.Unmarshal(rrSpec.Body.Bytes(), &specResp); err != nil {
		t.Fatal(err)
	}
	if !specResp.HasVehicle || specResp.CargoSCU != 174 {
		t.Fatalf("expected active Taurus 174 SCU from /api/ship-spec, got %+v", specResp)
	}

	rrRS := httptest.NewRecorder()
	mux.ServeHTTP(rrRS, httptest.NewRequest(http.MethodGet, "/api/ops/decode-rs?rs=6340", nil))
	if rrRS.Code != http.StatusOK || !strings.Contains(rrRS.Body.String(), "Quantainium") {
		t.Fatalf("/api/ops/decode-rs failed: %d %s", rrRS.Code, rrRS.Body.String())
	}
}

func TestCockpitAudioGPWSAndAlerts(t *testing.T) {
	// 1. Verify built-in PCM WAV synthesizer produces valid RIFF/WAVE bytes
	for _, kind := range []string{"gpws_pip", "touchdown", "caution", "warning", "quantum", "ops"} {
		wav := synthesizeAvionicsTone(kind)
		if len(wav) < 100 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
			t.Fatalf("invalid synthesized WAV for %q: len=%d", kind, len(wav))
		}
	}

	tmp := t.TempDir()
	audio := NewCockpitAudio(filepath.Join(tmp, "audio.local.json"), filepath.Join(tmp, "cache"), filepath.Join(tmp, "sounds"), "", true, true)

	makeShipFrame := func(agl, vsi float64, landed bool, gear string, qtSpooled bool, mislAnn string) map[string]any {
		return map[string]any{
			"vehicle": map[string]any{
				"state": map[string]any{
					"name":      "ANVL_Hornet_F7A_Mk2_939204871240",
					"className": "ANVL_Hornet_F7A_Mk2",
					"type":      "VEHICLE_TYPE_SPACESHIP",
					"power":     map[string]any{"powerplants": true, "engines": true, "shieldGenerators": true},
					"annunciators": map[string]any{
						"misl": mislAnn,
						"qdrv": "ANNUNCIATOR_STATE_NOMINAL",
					},
					"masterMode": map[string]any{"mode": "VEHICLE_MASTER_MODE_SCM", "spooled": qtSpooled},
					"flight": map[string]any{
						"state": map[string]any{"isLanded": landed, "gear": gear},
						"instruments": map[string]any{
							"radarAltitude":          agl,
							"verticalSpeedIndicator": vsi,
							"hydrogenFuel":           0.85,
						},
					},
				},
			},
		}
	}

	// Arm GPWS at 520m airborne -> descend across 500m -> check gpws_500 fires once
	audio.ProcessTelemetryMap(makeShipFrame(520, -5, false, "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED", false, "ANNUNCIATOR_STATE_NOMINAL"))
	audio.ProcessTelemetryMap(makeShipFrame(490, -5, false, "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED", false, "ANNUNCIATOR_STATE_NOMINAL"))
	// Descend below 120m with gear retracted -> check_gear + gpws_100
	audio.ProcessTelemetryMap(makeShipFrame(115, -4, false, "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED", false, "ANNUNCIATOR_STATE_NOMINAL"))
	audio.ProcessTelemetryMap(makeShipFrame(95, -4, false, "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED", false, "ANNUNCIATOR_STATE_NOMINAL"))
	// Extreme sink rate -> pull_up
	audio.ProcessTelemetryMap(makeShipFrame(80, -40, false, "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED", false, "ANNUNCIATOR_STATE_NOMINAL"))
	// Quantum spooled + Missile alert + Touchdown
	audio.ProcessTelemetryMap(makeShipFrame(0, 0, true, "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED", true, "ANNUNCIATOR_STATE_MAJOR_FLASHING"))

	// Refinery ready transition
	audio.ProcessOps(OpsSnapshot{RefineryReadyCount: 0})
	audio.ProcessOps(OpsSnapshot{RefineryReadyCount: 1})

	audio.mu.Lock()
	logJoined := strings.Join(audio.recentLog, "|")
	audio.mu.Unlock()

	for _, want := range []string{"gpws_500:", "check_gear:", "gpws_100:", "pull_up:", "touchdown:", "quantum_spooled:", "missile_alert:", "refinery_ready:"} {
		if !strings.Contains(logJoined, want) {
			t.Fatalf("expected callout %q in log %q", want, logJoined)
		}
	}

	// Ground vehicle must NOT trigger GPWS
	audio.mu.Lock()
	audio.recentLog = nil
	audio.mu.Unlock()
	groundFrame := map[string]any{
		"vehicle": map[string]any{
			"state": map[string]any{
				"name":  "TMBL_Cyclone_112233",
				"type":  "VEHICLE_TYPE_GROUND",
				"power": map[string]any{"powerplants": true, "engines": true},
				"flight": map[string]any{
					"state":       map[string]any{"isLanded": false},
					"instruments": map[string]any{"radarAltitude": 15.0, "verticalSpeedIndicator": -20.0},
				},
			},
		},
	}
	audio.ProcessTelemetryMap(groundFrame)
	audio.mu.Lock()
	groundLog := append([]string(nil), audio.recentLog...)
	audio.mu.Unlock()
	if len(groundLog) != 0 {
		t.Fatalf("ground vehicle triggered unexpected GPWS callouts: %v", groundLog)
	}

	// HTTP /api/audio/status, /api/audio/config, /api/audio/test
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	km := DefaultKeyMap()
	u, _ := NewUnifiedInput("dry-run", true, km)
	defer u.Close()
	hub := NewHub(u.BackendName(), km)
	ops := NewOpsManager("", filepath.Join(tmp, "ref.json"), false, nil)
	mux := newAppMux(ctx, AppDeps{
		Hub:      hub,
		Injector: u,
		Store:    NewProfileStore(filepath.Join(tmp, "hosas.json"), u),
		Ops:      ops,
		UEX:      NewUEXClient("", "", tmp),
		Audio:    audio,
		CacheDir: tmp,
	})

	rrCfg := httptest.NewRecorder()
	mux.ServeHTTP(rrCfg, httptest.NewRequest(http.MethodPost, "/api/audio/config", bytes.NewBufferString(`{"enabled":true,"volume":0.6,"gpws":true,"warnings":true,"ops":false}`)))
	if rrCfg.Code != http.StatusOK || !strings.Contains(rrCfg.Body.String(), `"volume":0.6`) {
		t.Fatalf("/api/audio/config failed: %d %s", rrCfg.Code, rrCfg.Body.String())
	}

	rrTest := httptest.NewRecorder()
	mux.ServeHTTP(rrTest, httptest.NewRequest(http.MethodPost, "/api/audio/test", bytes.NewBufferString(`{"kind":"500"}`)))
	if rrTest.Code != http.StatusOK || !strings.Contains(rrTest.Body.String(), "GPWS 500m") {
		t.Fatalf("/api/audio/test failed: %d %s", rrTest.Code, rrTest.Body.String())
	}
}

func BenchmarkBroadcastTelemetrySteadyState(b *testing.B) {
	km := DefaultKeyMap()
	hub := NewHub("dry-run", km)
	ops := NewOpsManager("", "", false, nil)
	hub.AttachOps(ops)

	frame := []byte(`{
		"actor": {
			"vitals": { "health": { "current": 100, "max": 100 }, "oxygen": { "current": 1, "max": 1 }, "heartRate": 62 },
			"state": { "locomotion": "ACTOR_LOCOMOTION_STATE_SEATED", "crewRole": "ACTOR_CREW_ROLE_PILOT", "uecBalance": "7105547" }
		},
		"vehicle": {
			"state": {
				"name": "ANVL_Hornet_F7A_Mk2_939204871240",
				"className": "ANVL_Hornet_F7A_Mk2",
				"type": "VEHICLE_TYPE_SPACESHIP",
				"annunciators": { "pwr": "ANNUNCIATOR_STATE_NOMINAL", "shld": "ANNUNCIATOR_STATE_NOMINAL", "qdrv": "ANNUNCIATOR_STATE_OFF", "hit": "ANNUNCIATOR_STATE_NOMINAL" },
				"power": { "powerplants": true, "engines": true, "weapons": true, "shieldGenerators": true, "shieldEmitters": true },
				"flight": {
					"state": { "isLanded": false, "gear": "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED" },
					"settings": { "ifcsCoupled": { "enabled": true, "active": true }, "ifcsCruiseMode": { "enabled": true, "active": false } },
					"instruments": { "speed": 215.4, "heading": 261.2, "altitude": 1420, "radarAltitude": 840, "hydrogenFuel": 0.94, "quantumFuel": 0.88, "gMeter": { "current": 1.2, "max": 8.9 }, "boost": { "reserves": 1.0 } }
				}
			}
		}
	}`)

	// Warm up steady state
	hub.BroadcastTelemetry(frame)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hub.BroadcastTelemetry(frame)
	}
}
