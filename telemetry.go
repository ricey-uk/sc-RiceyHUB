package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang/protobuf/jsonpb"
	"github.com/jhump/protoreflect/desc"
	"github.com/jhump/protoreflect/desc/protoparse"
	"github.com/jhump/protoreflect/dynamic"
	"github.com/jhump/protoreflect/dynamic/grpcdynamic"
	"github.com/jhump/protoreflect/grpcreflect"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

//go:embed proto/sc_telemetry_v1.proto
var embeddedProtoFS embed.FS

// TriggerableActionInfo mirrors sc.game.telemetry.v1.TriggerableAction (new in 5.0 PTU).
type TriggerableActionInfo struct {
	ActionName string `json:"actionName"`
	Category   string `json:"category"`
	Holdable   bool   `json:"holdable"`
}

// MetaStatus describes server telemetry, schema, and input state sent to connected MFD clients.
type MetaStatus struct {
	Mode            string `json:"mode"`
	Connected       bool   `json:"connected"`
	InputBackend    string `json:"inputBackend"`
	SchemaSource    string `json:"schemaSource,omitempty"`
	Target          string `json:"target,omitempty"`
	Service         string `json:"service,omitempty"`
	Method          string `json:"method,omitempty"`
	NativeActions50 bool     `json:"nativeActions50"`
	NativeActionCnt int      `json:"nativeActionCount,omitempty"`
	UnknownFields   []string `json:"unknownFields,omitempty"`
}

// StreamConfig configures live gRPC telemetry streaming.
type StreamConfig struct {
	Target     string
	Service    string
	Method     string
	ProtoPath  string
	UseReflect bool
}

// LiveActionClient holds an active connection and descriptors for 5.0 TriggerGameAction RPCs.
type LiveActionClient struct {
	mu            sync.RWMutex
	conn          *grpc.ClientConn
	triggerMethod *desc.MethodDescriptor
	actions       []TriggerableActionInfo
}

func (l *LiveActionClient) Set(conn *grpc.ClientConn, triggerMethod *desc.MethodDescriptor, actions []TriggerableActionInfo) {
	l.mu.Lock()
	l.conn = conn
	l.triggerMethod = triggerMethod
	l.actions = append([]TriggerableActionInfo(nil), actions...)
	l.mu.Unlock()
}

func (l *LiveActionClient) Clear() {
	l.mu.Lock()
	l.conn = nil
	l.triggerMethod = nil
	l.actions = nil
	l.mu.Unlock()
}

func (l *LiveActionClient) Actions() []TriggerableActionInfo {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]TriggerableActionInfo(nil), l.actions...)
}

func (l *LiveActionClient) Trigger(ctx context.Context, actionName string, holdMs uint32) (string, error) {
	l.mu.RLock()
	conn := l.conn
	method := l.triggerMethod
	l.mu.RUnlock()

	if conn == nil || method == nil {
		return "", fmt.Errorf("5.0 native TriggerGameAction is not active on this connection")
	}

	req := dynamic.NewMessage(method.GetInputType())
	if err := req.TrySetFieldByName("action_name", actionName); err != nil {
		return "", fmt.Errorf("set action_name: %w", err)
	}
	if holdMs > 0 {
		_ = req.TrySetFieldByName("hold_ms", holdMs)
	}

	stub := grpcdynamic.NewStub(conn)
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	resp, err := stub.InvokeRpc(callCtx, method, req)
	if err != nil {
		return "", err
	}
	dynResp, ok := resp.(*dynamic.Message)
	if !ok {
		return "OK", nil
	}

	marshaler := &jsonpb.Marshaler{EmitDefaults: true}
	raw, err := dynResp.MarshalJSONPB(marshaler)
	if err != nil {
		return "OK", nil
	}
	var parsed struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return string(raw), nil
	}
	if parsed.Status != "" && parsed.Status != "TRIGGER_GAME_ACTION_STATUS_OK" {
		if parsed.Message != "" {
			return "", fmt.Errorf("%s: %s", parsed.Status, parsed.Message)
		}
		return "", fmt.Errorf("%s", parsed.Status)
	}
	if parsed.Message != "" {
		return fmt.Sprintf("gRPC 5.0 OK (%s)", parsed.Message), nil
	}
	return "gRPC 5.0 OK", nil
}

// loadServiceDescriptorFromProto parses either a custom -proto file on disk or the embedded sc_telemetry_v1.proto.
func loadServiceDescriptorFromProto(protoPath, preferredService string) (*desc.ServiceDescriptor, string, error) {
	var src string
	var label string

	if protoPath != "" {
		b, err := os.ReadFile(protoPath)
		if err != nil {
			return nil, "", fmt.Errorf("read proto file %q: %w", protoPath, err)
		}
		src = string(b)
		label = protoPath
	} else {
		b, err := embeddedProtoFS.ReadFile("proto/sc_telemetry_v1.proto")
		if err != nil {
			return nil, "", fmt.Errorf("read embedded proto: %w", err)
		}
		src = string(b)
		label = "embedded sc_telemetry_v1.proto (4.10/5.0)"
	}

	parser := protoparse.Parser{
		Accessor: protoparse.FileContentsFromMap(map[string]string{
			"sc_telemetry_v1.proto": src,
		}),
	}
	fds, err := parser.ParseFiles("sc_telemetry_v1.proto")
	if err != nil {
		return nil, "", fmt.Errorf("parse proto %s: %w", label, err)
	}

	for _, fd := range fds {
		if preferredService != "" {
			if svc := fd.FindService(preferredService); svc != nil {
				return svc, label, nil
			}
		}
		for _, svc := range fd.GetServices() {
			return svc, label, nil
		}
	}
	return nil, "", fmt.Errorf("no gRPC service defined in %s", label)
}

func resolveServiceViaReflection(
	ctx context.Context,
	conn *grpc.ClientConn,
	preferredService string,
	preferredMethod string,
	loggedDiscovery *string,
) (*desc.ServiceDescriptor, error) {
	refClient := grpcreflect.NewClientAuto(ctx, conn)
	defer refClient.Reset()

	if preferredService != "" {
		if sd, err := refClient.ResolveService(preferredService); err == nil && sd != nil {
			return sd, nil
		}
	}

	services, err := refClient.ListServices()
	if err != nil {
		return nil, fmt.Errorf("reflection ListServices: %w", err)
	}

	var candidates []string
	for _, s := range services {
		if !strings.HasPrefix(s, "grpc.reflection.") {
			candidates = append(candidates, s)
		}
	}

	sig := strings.Join(candidates, ",")
	if sig != *loggedDiscovery {
		*loggedDiscovery = sig
		log.Printf("gRPC reflection discovered services: %v", candidates)
	}

	ordered := make([]string, 0, len(candidates))
	for _, s := range candidates {
		if strings.Contains(strings.ToLower(s), "telemetry") {
			ordered = append(ordered, s)
		}
	}
	for _, s := range candidates {
		if !strings.Contains(strings.ToLower(s), "telemetry") {
			ordered = append(ordered, s)
		}
	}

	for _, s := range ordered {
		sd, rErr := refClient.ResolveService(s)
		if rErr == nil && pickStreamMethod(sd, preferredMethod) != nil {
			return sd, nil
		}
	}
	return nil, fmt.Errorf("no telemetry streaming service found via reflection")
}

func pickStreamMethod(svcDesc *desc.ServiceDescriptor, preferredMethod string) *desc.MethodDescriptor {
	if svcDesc == nil {
		return nil
	}
	if preferredMethod != "" {
		if m := svcDesc.FindMethodByName(preferredMethod); m != nil && m.IsServerStreaming() && !m.IsClientStreaming() {
			return m
		}
	}
	for _, m := range svcDesc.GetMethods() {
		if m.IsServerStreaming() && !m.IsClientStreaming() {
			return m
		}
	}
	return nil
}

func probeNativeActions50(ctx context.Context, conn *grpc.ClientConn, svcDesc *desc.ServiceDescriptor) ([]TriggerableActionInfo, *desc.MethodDescriptor) {
	listMethod := svcDesc.FindMethodByName("ListTriggerableActions")
	triggerMethod := svcDesc.FindMethodByName("TriggerGameAction")
	if listMethod == nil || triggerMethod == nil {
		return nil, nil
	}

	stub := grpcdynamic.NewStub(conn)
	req := dynamic.NewMessage(listMethod.GetInputType())

	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	resp, err := stub.InvokeRpc(probeCtx, listMethod, req)
	if err != nil {
		st, _ := status.FromError(err)
		if st.Code() == codes.Unimplemented {
			log.Println("5.0 ListTriggerableActions returned Unimplemented (expected on 4.10 LIVE); using local Linux input backend.")
		} else {
			log.Printf("5.0 ListTriggerableActions probe skipped (%v)", err)
		}
		return nil, nil
	}

	dynResp, ok := resp.(*dynamic.Message)
	if !ok {
		return nil, nil
	}
	raw, err := dynResp.MarshalJSONPB(&jsonpb.Marshaler{EmitDefaults: true})
	if err != nil {
		return nil, nil
	}

	var parsed struct {
		Actions []TriggerableActionInfo `json:"actions"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, nil
	}
	log.Printf("Star Citizen 5.0 native actions detected: %d triggerable actions available!", len(parsed.Actions))
	return parsed.Actions, triggerMethod
}

func runLiveTelemetry(ctx context.Context, cfg StreamConfig, hub *Hub, liveActions *LiveActionClient) {
	var staticSvc *desc.ServiceDescriptor
	schemaSource := "reflection"
	if !cfg.UseReflect {
		var err error
		staticSvc, schemaSource, err = loadServiceDescriptorFromProto(cfg.ProtoPath, cfg.Service)
		if err != nil {
			log.Fatalf("Failed to load telemetry protobuf schema: %v", err)
		}
		log.Printf("Loaded Star Citizen telemetry schema from %s (service: %s)", schemaSource, staticSvc.GetFullyQualifiedName())
	}

	marshaler := &jsonpb.Marshaler{
		EmitDefaults: true,
	}
	var lastWaitMsg string
	var loggedDiscovery string

	for {
		if ctx.Err() != nil {
			return
		}

		conn, err := grpc.NewClient(cfg.Target, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			log.Printf("gRPC client init failed for %s: %v", cfg.Target, err)
			sleepCtx(ctx, 3*time.Second)
			continue
		}

		svcDesc := staticSvc
		if svcDesc == nil {
			resolveCtx, cancelResolve := context.WithTimeout(ctx, 5*time.Second)
			svcDesc, err = resolveServiceViaReflection(resolveCtx, conn, cfg.Service, cfg.Method, &loggedDiscovery)
			cancelResolve()
			if err != nil {
				msg := fmt.Sprintf("Waiting for Star Citizen telemetry reflection on %s (%v)", cfg.Target, err)
				if msg != lastWaitMsg {
					log.Println(msg)
					lastWaitMsg = msg
				}
				hub.SetMeta(MetaStatus{
					Mode:         "live",
					Connected:    false,
					InputBackend: hub.InputBackend(),
					SchemaSource: schemaSource,
					Target:       cfg.Target,
				})
				conn.Close()
				sleepCtx(ctx, 3*time.Second)
				continue
			}
		}

		methodDesc := pickStreamMethod(svcDesc, cfg.Method)
		if methodDesc == nil {
			log.Printf("Service %q has no usable server-streaming method (preferred %q)", svcDesc.GetFullyQualifiedName(), cfg.Method)
			conn.Close()
			sleepCtx(ctx, 3*time.Second)
			continue
		}

		stub := grpcdynamic.NewStub(conn)
		req := dynamic.NewMessage(methodDesc.GetInputType())

		stream, err := stub.InvokeRpcServerStream(ctx, methodDesc, req)
		if err != nil {
			msg := fmt.Sprintf("Waiting for Star Citizen telemetry on %s (%v)", cfg.Target, err)
			if msg != lastWaitMsg {
				log.Println(msg)
				lastWaitMsg = msg
			}
			hub.SetMeta(MetaStatus{
				Mode:         "live",
				Connected:    false,
				InputBackend: hub.InputBackend(),
				SchemaSource: schemaSource,
				Target:       cfg.Target,
			})
			conn.Close()
			sleepCtx(ctx, 3*time.Second)
			continue
		}

		// Wait for the first frame so we don't mark "SC LIVE" while the socket is still connecting/refused.
		firstResp, err := stream.RecvMsg()
		if err != nil {
			msg := fmt.Sprintf("Waiting for Star Citizen telemetry on %s (spawn in-game to start frames; %v)", cfg.Target, err)
			if msg != lastWaitMsg {
				log.Println(msg)
				lastWaitMsg = msg
			}
			hub.SetMeta(MetaStatus{
				Mode:         "live",
				Connected:    false,
				InputBackend: hub.InputBackend(),
				SchemaSource: schemaSource,
				Target:       cfg.Target,
			})
			conn.Close()
			sleepCtx(ctx, 3*time.Second)
			continue
		}

		lastWaitMsg = ""
		resolvedSvc := svcDesc.GetFullyQualifiedName()
		resolvedMethod := methodDesc.GetName()
		log.Printf("Connected to Star Citizen telemetry stream: %s/%s (%s)", resolvedSvc, resolvedMethod, schemaSource)

		// Probe 5.0 native actions in the background/short timeout.
		actions, triggerMethod := probeNativeActions50(ctx, conn, svcDesc)
		if len(actions) > 0 && triggerMethod != nil {
			liveActions.Set(conn, triggerMethod, actions)
			hub.SetNativeActions(actions)
		} else {
			liveActions.Clear()
			hub.SetNativeActions(nil)
		}

		meta := MetaStatus{
			Mode:            "live",
			Connected:       true,
			InputBackend:    hub.InputBackend(),
			SchemaSource:    schemaSource,
			Target:          cfg.Target,
			Service:         resolvedSvc,
			Method:          resolvedMethod,
			NativeActions50: len(actions) > 0,
			NativeActionCnt: len(actions),
		}
		seenUnknown := map[string]bool{}
		recordUnknown := func(dm *dynamic.Message) {
			if dm == nil {
				return
			}
			added := collectUnknownFields(dm, "", seenUnknown)
			if len(added) > 0 {
				log.Printf("Unmapped protobuf fields detected on SC wire: %v", added)
				var all []string
				for k := range seenUnknown {
					all = append(all, k)
				}
				meta.UnknownFields = all
				hub.SetMeta(meta)
			}
		}

		var frameCount uint64

		hub.SetMeta(meta)

		if dynMsg, ok := firstResp.(*dynamic.Message); ok {
			frameCount++
			recordUnknown(dynMsg)
			if jsonBytes, mErr := dynMsg.MarshalJSONPB(marshaler); mErr == nil {
				hub.BroadcastTelemetry(jsonBytes)
			}
		}

		for {
			resp, err := stream.RecvMsg()
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("Telemetry stream disconnected (%v), retrying...", err)
				}
				break
			}
			dynMsg, ok := resp.(*dynamic.Message)
			if !ok {
				continue
			}
			frameCount++
			if frameCount <= 15 || frameCount%100 == 0 {
				recordUnknown(dynMsg)
			}
			jsonBytes, err := dynMsg.MarshalJSONPB(marshaler)
			if err == nil {
				hub.BroadcastTelemetry(jsonBytes)
			}
		}

		liveActions.Clear()
		hub.SetNativeActions(nil)
		hub.SetMeta(MetaStatus{
			Mode:         "live",
			Connected:    false,
			InputBackend: hub.InputBackend(),
			SchemaSource: schemaSource,
			Target:       cfg.Target,
		})
		conn.Close()
		sleepCtx(ctx, 2*time.Second)
	}
}

// MockTelemetry simulates the full sc.game.telemetry.v1.TelemetryStreamResponse structure
// (all 6 frames: vehicle, weapons, events, actor, forceFeedback, turret) so every display
// and switch in the MFD UI can be verified without Star Citizen running.
type MockTelemetry struct {
	mu sync.Mutex

	shipName     string
	className    string
	manufacturer string
	hullHealth   float64
	speed        float64
	hydrogenFuel float64
	quantumFuel  float64
	shieldLevel  float64
	shieldFaces  [4]float64
	boostReserve float64
	altitude     float64
	radarAlt     float64
	heading      float64

	powerplants       bool
	engines           bool
	weapons           bool
	coolers           bool
	lifeSupport       bool
	gravityGenerators bool
	sensors           bool
	shieldGenerators  bool
	shieldEmitters    bool

	lightsEnabled bool
	doorsOpen     bool
	doorsLocked   bool
	isLanded      bool
	gearState     string
	vtolState     string
	transform     string
	masterMode    string
	qtSpooled     bool

	coupled      bool
	esp          bool
	gsafe        bool
	cruise       bool
	speedLimiter bool
	lightAmp     bool

	gimbalsLocked bool
	staggeredFire bool
	decoyCount    uint32
	noiseCount    uint32

	pingFlashUntil time.Time
	pendingEvents  []string
}

func NewMockTelemetry() *MockTelemetry {
	return &MockTelemetry{
		shipName:          "AEGS_Gladius_2942",
		className:         "Light Fighter",
		manufacturer:      "AEGIS",
		hullHealth:        0.97,
		speed:             215,
		hydrogenFuel:      0.84,
		quantumFuel:       0.92,
		shieldLevel:       0.96,
		shieldFaces:       [4]float64{0.98, 0.95, 0.94, 0.97},
		boostReserve:      0.88,
		altitude:          4820,
		radarAlt:          1240,
		heading:           142,
		powerplants:       true,
		engines:           true,
		weapons:           true,
		coolers:           true,
		lifeSupport:       true,
		gravityGenerators: true,
		sensors:           true,
		shieldGenerators:  true,
		shieldEmitters:    true,
		lightsEnabled:     true,
		doorsOpen:         false,
		doorsLocked:       true,
		isLanded:          false,
		gearState:         "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED",
		vtolState:         "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED",
		transform:         "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED",
		masterMode:        "VEHICLE_MASTER_MODE_SCM",
		qtSpooled:         false,
		coupled:           true,
		esp:               true,
		gsafe:             true,
		cruise:            false,
		speedLimiter:      true,
		lightAmp:          false,
		gimbalsLocked:     false,
		staggeredFire:     false,
		decoyCount:        24,
		noiseCount:        5,
		pendingEvents:     []string{"GAME_EVENT_TYPE_ACTOR_ENTER_SEAT"},
	}
}

// HandleCommand updates simulated ship state when touch buttons are pressed in mock mode.
func (m *MockTelemetry) HandleCommand(action string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	switch action {
	case "ship.power":
		m.powerplants = !m.powerplants
		if !m.powerplants {
			m.engines = false
			m.weapons = false
			m.shieldGenerators = false
			m.shieldEmitters = false
			m.coolers = false
			m.sensors = false
			m.lightsEnabled = false
			m.qtSpooled = false
		} else {
			m.engines = true
			m.weapons = true
			m.coolers = true
			m.lifeSupport = true
			m.sensors = true
			if m.masterMode == "VEHICLE_MASTER_MODE_SCM" {
				m.shieldGenerators = true
				m.shieldEmitters = true
			}
		}
	case "ship.engines":
		if m.powerplants {
			m.engines = !m.engines
		}
	case "ship.shields":
		if m.powerplants {
			next := !m.shieldGenerators
			m.shieldGenerators = next
			m.shieldEmitters = next
		}
	case "ship.weapons":
		if m.powerplants {
			m.weapons = !m.weapons
		}
	case "ship.landing_gear":
		if m.gearState == "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED" {
			m.gearState = "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED"
			m.isLanded = false
		} else {
			m.gearState = "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED"
		}
	case "ship.vtol":
		if m.vtolState == "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED" {
			m.vtolState = "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED"
		} else {
			m.vtolState = "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED"
		}
	case "ship.transform":
		if m.transform == "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED" {
			m.transform = "VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED"
		} else {
			m.transform = "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED"
		}
	case "ship.doors":
		m.doorsOpen = !m.doorsOpen
	case "ship.door_locks":
		m.doorsLocked = !m.doorsLocked
	case "ship.lights":
		if m.powerplants {
			m.lightsEnabled = !m.lightsEnabled
		}
	case "ship.coupled":
		m.coupled = !m.coupled
	case "ship.cruise":
		m.cruise = !m.cruise
	case "ship.speed_limiter":
		m.speedLimiter = !m.speedLimiter
	case "ship.esp":
		m.esp = !m.esp
	case "ship.gsafe":
		m.gsafe = !m.gsafe
	case "ship.light_amp":
		m.lightAmp = !m.lightAmp
	case "ship.quantum":
		if m.powerplants {
			m.qtSpooled = !m.qtSpooled
			if m.qtSpooled {
				m.masterMode = "VEHICLE_MASTER_MODE_NAVIGATION"
				m.shieldGenerators = false
				m.shieldEmitters = false
			}
		}
	case "ship.master_mode":
		if m.masterMode == "VEHICLE_MASTER_MODE_SCM" {
			m.masterMode = "VEHICLE_MASTER_MODE_NAVIGATION"
			m.shieldGenerators = false
			m.shieldEmitters = false
			m.weapons = false
		} else {
			m.masterMode = "VEHICLE_MASTER_MODE_SCM"
			m.qtSpooled = false
			if m.powerplants {
				m.shieldGenerators = true
				m.shieldEmitters = true
				m.weapons = true
			}
		}
	case "ship.ping":
		m.pingFlashUntil = time.Now().Add(2 * time.Second)
	case "ship.decoy":
		if m.decoyCount > 0 {
			m.decoyCount--
		} else {
			m.decoyCount = 24
		}
	case "ship.noise":
		if m.noiseCount > 0 {
			m.noiseCount--
		} else {
			m.noiseCount = 5
		}
	case "ship.gimbal":
		m.gimbalsLocked = !m.gimbalsLocked
	case "ship.staggered_fire":
		m.staggeredFire = !m.staggeredFire
	}
}

func (m *MockTelemetry) Run(ctx context.Context, hub *Hub) {
	hub.SetMeta(MetaStatus{
		Mode:            "mock",
		Connected:       true,
		InputBackend:    hub.InputBackend(),
		SchemaSource:    "mock sc_telemetry_v1.proto (all 6 frames)",
		Service:         "sc.game.telemetry.v1.GameTelemetryService",
		Method:          "TelemetryStream",
		NativeActions50: false,
	})

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	start := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			t := now.Sub(start).Seconds()
			payload := m.step(t)
			if b, err := json.Marshal(payload); err == nil {
				hub.BroadcastTelemetry(b)
			}
		}
	}
}

func (m *MockTelemetry) step(t float64) map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()

	gearDown := m.gearState == "VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED"
	isNav := m.masterMode == "VEHICLE_MASTER_MODE_NAVIGATION"

	targetSpeed := 0.0
	if m.powerplants && m.engines {
		if gearDown {
			targetSpeed = 32 + 8*math.Sin(t*0.7)
		} else if isNav {
			targetSpeed = 980 + 140*math.Sin(t*0.35)
		} else if m.cruise {
			targetSpeed = 310
		} else {
			targetSpeed = 225 + 75*math.Sin(t*0.6)
		}
	}
	m.speed += (targetSpeed - m.speed) * 0.12

	if m.powerplants && m.engines && m.speed > 5 {
		m.hydrogenFuel -= 0.00015
		if m.hydrogenFuel < 0.15 {
			m.hydrogenFuel = 1.0
		}
	}
	if m.qtSpooled {
		m.quantumFuel -= 0.0005
		if m.quantumFuel < 0.10 {
			m.quantumFuel = 1.0
		}
	}

	if m.powerplants && m.shieldGenerators && m.shieldEmitters {
		m.shieldLevel = math.Min(1.0, m.shieldLevel+0.015)
		for i := range m.shieldFaces {
			m.shieldFaces[i] = math.Min(1.0, m.shieldLevel-0.02*float64(i%2))
		}
	} else {
		m.shieldLevel = math.Max(0.0, m.shieldLevel-0.03)
		for i := range m.shieldFaces {
			m.shieldFaces[i] = m.shieldLevel
		}
	}

	boostEngaged := m.powerplants && m.engines && math.Sin(t*0.45) > 0.72
	if boostEngaged {
		m.boostReserve = math.Max(0.12, m.boostReserve-0.012)
	} else {
		m.boostReserve = math.Min(1.0, m.boostReserve+0.008)
	}

	vsi := 18.5 * math.Cos(t*0.35)
	if !m.engines || !m.powerplants {
		vsi = 0
	}
	m.altitude = math.Max(120, m.altitude+vsi*0.1)
	m.radarAlt = math.Max(12, m.altitude-3580)
	m.heading = math.Mod(142+t*4.5, 360)

	gCurrent := 1.0 + math.Abs(2.4*math.Sin(t*0.6))
	if m.speed < 10 {
		gCurrent = 0.38
	}

	doorOpenStr := "DOOR_OPEN_STATE_CLOSED"
	if m.doorsOpen {
		doorOpenStr = "DOOR_OPEN_STATE_OPENED"
	}
	doorLockStr := "DOOR_LOCK_STATE_UNLOCKED"
	if m.doorsLocked {
		doorLockStr = "DOOR_LOCK_STATE_LOCKED"
	}

	annState := func(on bool, warnIfOff bool) string {
		if on {
			return "ANNUNCIATOR_STATE_NOMINAL"
		}
		if warnIfOff {
			return "ANNUNCIATOR_STATE_MAJOR_ON"
		}
		return "ANNUNCIATOR_STATE_OFF"
	}

	radrAnn := annState(m.sensors, false)
	if time.Now().Before(m.pingFlashUntil) {
		radrAnn = "ANNUNCIATOR_STATE_MINOR_FLASHING"
	}
	proxAnn := "ANNUNCIATOR_STATE_OFF"
	if gearDown || m.radarAlt < 150 {
		proxAnn = "ANNUNCIATOR_STATE_MINOR_FLASHING"
	}
	qdrvAnn := "ANNUNCIATOR_STATE_OFF"
	if isNav {
		qdrvAnn = "ANNUNCIATOR_STATE_NOMINAL"
		if m.qtSpooled {
			qdrvAnn = "ANNUNCIATOR_STATE_MINOR_FLASHING"
		}
	}

	var eventsList []map[string]any
	if len(m.pendingEvents) > 0 {
		for _, ev := range m.pendingEvents {
			eventsList = append(eventsList, map[string]any{"type": ev})
		}
		m.pendingEvents = nil
	}

	avail := func(enabled, active bool) map[string]any {
		return map[string]any{"enabled": enabled, "active": active}
	}

	heartRate := 68 + 10*math.Sin(t*0.4) + (m.speed / 50.0)

	return map[string]any{
		"vehicle": map[string]any{
			"state": map[string]any{
				"name":          m.shipName,
				"className":     m.className,
				"manufacturer":  m.manufacturer,
				"type":          "VEHICLE_TYPE_SPACESHIP",
				"lightsEnabled": m.lightsEnabled,
				"health":        math.Round(m.hullHealth*1000) / 1000,
				"doors": map[string]any{
					"openState": doorOpenStr,
					"lockState": doorLockStr,
				},
				"annunciators": map[string]any{
					"pwr":  annState(m.powerplants, true),
					"wpn":  annState(m.weapons, false),
					"thr":  annState(m.engines, m.powerplants),
					"shld": annState(m.shieldGenerators && m.shieldLevel > 0.25, m.powerplants && !isNav),
					"cool": annState(m.coolers, m.powerplants),
					"qdrv": qdrvAnn,
					"radr": radrAnn,
					"prox": proxAnn,
					"hit":  "ANNUNCIATOR_STATE_OFF",
					"misl": "ANNUNCIATOR_STATE_OFF",
				},
				"shields": map[string]any{
					"level": math.Round(m.shieldLevel*1000) / 1000,
					"faces": []float64{
						math.Round(m.shieldFaces[0]*1000) / 1000,
						math.Round(m.shieldFaces[1]*1000) / 1000,
						math.Round(m.shieldFaces[2]*1000) / 1000,
						math.Round(m.shieldFaces[3]*1000) / 1000,
					},
				},
				"masterMode": map[string]any{
					"mode":    m.masterMode,
					"spooled": m.qtSpooled,
				},
				"power": map[string]any{
					"powerplants":       m.powerplants,
					"engines":           m.engines,
					"weapons":           m.weapons,
					"coolers":           m.coolers,
					"lifeSupport":       m.lifeSupport,
					"gravityGenerators": m.gravityGenerators,
					"sensors":           m.sensors,
					"shieldGenerators":  m.shieldGenerators,
					"shieldEmitters":    m.shieldEmitters,
				},
				"flight": map[string]any{
					"state": map[string]any{
						"isLanded":       m.isLanded,
						"gear":           m.gearState,
						"vtol":           m.vtolState,
						"transformation": m.transform,
					},
					"settings": map[string]any{
						"ifcsCoupled":                avail(m.coupled, m.coupled),
						"ifcsEsp":                    avail(m.esp, m.esp && !isNav),
						"ifcsGravityCompensation":    avail(true, true),
						"ifcsGSafe":                  avail(m.gsafe, m.gsafe && !boostEngaged),
						"ifcsCruiseMode":             avail(m.cruise, m.cruise),
						"ifcsSpacebreakEnablesBoost": true,
						"ifcsSpeedLimiter":           avail(m.speedLimiter, m.speedLimiter),
						"ifcsProximityAssist":        avail(true, gearDown),
						"ifcsProximityAssistLanding": avail(true, gearDown),
						"ifcsStability":              avail(true, true),
						"ifcsCore":                   avail(m.powerplants, m.powerplants),
						"advancedHudEnabledScm":      true,
						"advancedHudEnabledNav":      true,
						"advancedHudLabels":          true,
						"coursePrediction":           true,
						"ifcsWindCompensation":       avail(true, true),
						"ifcsGSafeDisabledByBoost":   boostEngaged,
						"ifcsCommandBehaviour":       avail(true, true),
						"flightLightAmplification":   m.lightAmp,
					},
					"instruments": map[string]any{
						"speed":                  math.Round(m.speed*10) / 10,
						"hydrogenFuel":           math.Round(m.hydrogenFuel*1000) / 1000,
						"quantumFuel":            math.Round(m.quantumFuel*1000) / 1000,
						"gMeter":                 map[string]any{"current": math.Round(gCurrent*100) / 100, "max": 8.0},
						"boost":                  map[string]any{"engaged": boostEngaged, "output": boolToFloat(boostEngaged, 0.82), "reserves": math.Round(m.boostReserve*1000) / 1000, "critical": m.boostReserve < 0.2},
						"altitude":               math.Round(m.altitude),
						"radarAltitude":          math.Round(m.radarAlt),
						"verticalSpeedIndicator": math.Round(vsi*10) / 10,
						"atmosphericDensity":     0.42,
						"heading":                math.Round(m.heading*10) / 10,
					},
				},
			},
		},
		"weapons": map[string]any{
			"settings": map[string]any{
				"fallbackConvergenceDistance": false,
				"magnifiedUi":                 false,
				"precisionLines":              true,
				"staggeredFire":               m.staggeredFire,
				"useLagPips":                  false,
				"useSinglePips":               true,
				"useFadingPips":               true,
				"gimbalsLocked":               m.gimbalsLocked,
			},
			"presetIndex": 0,
			"presetName":  "PRIMARY",
			"weapons": []map[string]any{
				{"name": "CF-337 Panther Repeater (Nose)", "isPowered": m.weapons, "readyToFire": m.weapons && !isNav, "containedInPreset": true},
				{"name": "CF-337 Panther Repeater (Port)", "isPowered": m.weapons, "readyToFire": m.weapons && !isNav, "containedInPreset": true},
				{"name": "CF-337 Panther Repeater (Stbd)", "isPowered": m.weapons, "readyToFire": m.weapons && !isNav, "containedInPreset": true},
			},
			"countermeasures": []map[string]any{
				{"type": "COUNTERMEASURE_TYPE_DECOY", "amount": m.decoyCount},
				{"type": "COUNTERMEASURE_TYPE_NOISE", "amount": m.noiseCount},
			},
		},
		"events": map[string]any{
			"events": eventsList,
		},
		"actor": map[string]any{
			"vitals": map[string]any{
				"health":            map[string]any{"current": 100, "max": 100},
				"oxygen":            map[string]any{"current": 98, "max": 100},
				"hunger":            map[string]any{"current": 86, "max": 100},
				"thirst":            map[string]any{"current": 79, "max": 100},
				"bodyTemperature":   map[string]any{"current": 37.1, "max": 42.0},
				"heartRate":         math.Round(heartRate),
				"gravity":           0.38,
				"pressure":          1.0,
				"intoxicationLevel": 0,
			},
			"state": map[string]any{
				"locomotion": "ACTOR_LOCOMOTION_STATE_SEATED",
				"crewRole":   "ACTOR_CREW_ROLE_PILOT",
				"seatName":   "Pilot Seat",
				"uecBalance": 1425800,
			},
			"environment": map[string]any{
				"externalTemperature":  -118.4,
				"ambientRadiationRate": 0.02,
				"breathableAtmosphere": true,
			},
		},
		"forceFeedback": map[string]any{
			"angular":     map[string]any{"x": map[string]any{"resistance": 0.18, "damping": 0.12}, "y": map[string]any{"resistance": 0.24, "damping": 0.15}, "z": map[string]any{"resistance": 0.11, "damping": 0.09}},
			"linear":      map[string]any{"x": map[string]any{"resistance": 0.08, "damping": 0.05}, "y": map[string]any{"resistance": 0.31, "damping": 0.18}, "z": map[string]any{"resistance": 0.14, "damping": 0.10}},
			"gunfire":     0.0,
			"stickShaker": boolToFloat(gCurrent > 3.0, 0.35),
		},
		"turret": map[string]any{
			"lightAmplification": m.lightAmp,
		},
	}
}

func boolToFloat(b bool, v float64) float64 {
	if b {
		return v
	}
	return 0
}

func collectUnknownFields(msg *dynamic.Message, prefix string, seen map[string]bool) []string {
	if msg == nil {
		return nil
	}
	var added []string
	for _, tag := range msg.GetUnknownFields() {
		key := fmt.Sprintf("%s#%d", prefix, tag)
		if prefix == "" {
			key = fmt.Sprintf("root#%d", tag)
		}
		if !seen[key] {
			seen[key] = true
			added = append(added, key)
		}
	}
	for _, fd := range msg.GetKnownFields() {
		if !msg.HasField(fd) {
			continue
		}
		if fd.GetMessageType() == nil {
			continue
		}
		nextPrefix := fd.GetName()
		if prefix != "" {
			nextPrefix = prefix + "." + nextPrefix
		}
		if fd.IsRepeated() {
			n := msg.FieldLength(fd)
			for i := 0; i < n; i++ {
				if sub, ok := msg.GetRepeatedField(fd, i).(*dynamic.Message); ok {
					added = append(added, collectUnknownFields(sub, nextPrefix, seen)...)
				}
			}
		} else if sub, ok := msg.GetField(fd).(*dynamic.Message); ok {
			added = append(added, collectUnknownFields(sub, nextPrefix, seen)...)
		}
	}
	return added
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
