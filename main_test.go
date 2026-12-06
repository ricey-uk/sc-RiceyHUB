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
