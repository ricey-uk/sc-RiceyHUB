//go:build linux

package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	evSyn = 0x00
	evKey = 0x01
	evAbs = 0x03

	absX        = 0x00
	absY        = 0x01
	absZ        = 0x02
	absRX       = 0x03
	absRY       = 0x04
	absRZ       = 0x05
	absThrottle = 0x06
	absRudder   = 0x07
	absHat0X    = 0x10
	absHat0Y    = 0x11

	// Linux ioctl EVIOCGABS(axis): _IOR('E', 0x40 + axis, struct input_absinfo [24 bytes])
	eviocgabsBase = 0x80184540
)

type evdevInputEvent struct {
	Sec   int64
	Usec  int64
	Type  uint16
	Code  uint16
	Value int32
}

type evdevAbsInfo struct {
	Value      int32
	Minimum    int32
	Maximum    int32
	Fuzz       int32
	Flat       int32
	Resolution int32
}

// StickEvent represents the most recent physical control activation for Press-to-Bind.
type StickEvent struct {
	Stick     string `json:"stick"`               // "left" or "right"
	Input     string `json:"input"`               // e.g. "button5", "hat1_up", "x", "rotz"
	ButtonNum int    `json:"buttonNum,omitempty"` // 1-based button number if button
	Kind      string `json:"kind"`                // "button", "hat", "axis"
	Seq       uint64 `json:"seq"`
}

// StickLiveState holds real-time Linux evdev status for one physical joystick.
type StickLiveState struct {
	Stick       string             `json:"stick"`
	Connected   bool               `json:"connected"`
	Name        string             `json:"name"`
	ProductID   string             `json:"productId,omitempty"`
	DevicePath  string             `json:"devicePath,omitempty"`
	Axes        map[string]float64 `json:"axes"`
	Buttons     []int              `json:"buttons"` // currently pressed 1-based button numbers
	HatX        int                `json:"hatX"`
	HatY        int                `json:"hatY"`
	ButtonCount int                `json:"buttonCount"`
}

// LiveMonitorSnapshot is streamed over WebSocket to the GUI.
type LiveMonitorSnapshot struct {
	Left            StickLiveState `json:"left"`
	Right           StickLiveState `json:"right"`
	ActiveModifiers []string       `json:"activeModifiers"`
	UinputBackend   string         `json:"uinputBackend"`
	LastEvent       *StickEvent    `json:"lastEvent,omitempty"`
}

// StickMonitor watches Linux /dev/input/event* for VKB Gladiator EVO L & R sticks.
type StickMonitor struct {
	mu          sync.RWMutex
	sticks      map[string]*stickRuntime
	bridge      *ModifierBridge
	onChange    func(LiveMonitorSnapshot)
	lastEvent   *StickEvent
	eventSeq    uint64
	openPaths   map[string]string // stick -> devicePath currently being read
	lastNotify  time.Time
	notifyTimer *time.Timer
}

type stickRuntime struct {
	state      StickLiveState
	pressed    map[int]bool
	absInfo    map[uint16]evdevAbsInfo
	codeToBtn  map[uint16]int
	cancelFunc context.CancelFunc
}

func NewStickMonitor(bridge *ModifierBridge, onChange func(LiveMonitorSnapshot)) *StickMonitor {
	makeRuntime := func(side string) *stickRuntime {
		return &stickRuntime{
			state: StickLiveState{
				Stick:   side,
				Axes:    map[string]float64{"x": 0, "y": 0, "z": 0, "rx": 0, "ry": 0, "rz": 0},
				Buttons: []int{},
			},
			pressed:   make(map[int]bool),
			absInfo:   make(map[uint16]evdevAbsInfo),
			codeToBtn: make(map[uint16]int),
		}
	}
	return &StickMonitor{
		sticks: map[string]*stickRuntime{
			"left":  makeRuntime("left"),
			"right": makeRuntime("right"),
		},
		bridge:    bridge,
		onChange:  onChange,
		openPaths: make(map[string]string),
	}
}

// Snapshot returns a thread-safe copy of the current live stick state.
func (m *StickMonitor) Snapshot() LiveMonitorSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	snap := LiveMonitorSnapshot{
		Left:          cloneStickState(m.sticks["left"].state),
		Right:         cloneStickState(m.sticks["right"].state),
		UinputBackend: "disabled",
	}
	if m.bridge != nil {
		snap.ActiveModifiers = m.bridge.ActiveModifiers()
		snap.UinputBackend = m.bridge.BackendName()
	}
	if m.lastEvent != nil {
		evCopy := *m.lastEvent
		snap.LastEvent = &evCopy
	}
	return snap
}

func cloneStickState(s StickLiveState) StickLiveState {
	out := s
	out.Axes = make(map[string]float64, len(s.Axes))
	for k, v := range s.Axes {
		out.Axes[k] = v
	}
	out.Buttons = append([]int(nil), s.Buttons...)
	return out
}

// Run starts hotplug scanning and live evdev reading until ctx is cancelled.
func (m *StickMonitor) Run(ctx context.Context) {
	m.scanAndAttach(ctx)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.scanAndAttach(ctx)
		}
	}
}

type detectedDevice struct {
	side      string
	path      string
	name      string
	vendor    string
	product   string
	codeToBtn map[uint16]int
}

func (m *StickMonitor) scanAndAttach(ctx context.Context) {
	found := discoverVKBDevices()
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, side := range []string{"left", "right"} {
		dev, ok := found[side]
		curPath := m.openPaths[side]
		if !ok {
			if curPath != "" {
				delete(m.openPaths, side)
				if m.sticks[side].cancelFunc != nil {
					m.sticks[side].cancelFunc()
					m.sticks[side].cancelFunc = nil
				}
				m.sticks[side].state.Connected = false
				m.sticks[side].state.DevicePath = ""
				m.scheduleNotifyLocked(true)
			}
			continue
		}

		if curPath == dev.path {
			continue
		}

		// Attach new device
		if m.sticks[side].cancelFunc != nil {
			m.sticks[side].cancelFunc()
		}
		devCtx, cancel := context.WithCancel(ctx)
		m.openPaths[side] = dev.path
		rt := m.sticks[side]
		rt.cancelFunc = cancel
		rt.codeToBtn = dev.codeToBtn
		rt.state.Connected = true
		rt.state.Name = dev.name
		rt.state.ProductID = dev.vendor + ":" + dev.product
		rt.state.DevicePath = dev.path
		rt.state.ButtonCount = len(dev.codeToBtn)
		rt.pressed = make(map[int]bool)
		rt.state.Buttons = []int{}

		log.Printf("Detected VKB %s stick: %s (%s:%s) at %s (%d buttons)",
			strings.ToUpper(side), dev.name, dev.vendor, dev.product, dev.path, len(dev.codeToBtn))

		go m.readDeviceLoop(devCtx, side, dev.path)
		m.scheduleNotifyLocked(true)
	}
}

func (m *StickMonitor) readDeviceLoop(ctx context.Context, side, devPath string) {
	f, err := os.Open(devPath)
	if err != nil {
		log.Printf("Could not open %s (%s): %v", side, devPath, err)
		m.markDisconnected(side, devPath)
		return
	}
	defer f.Close()

	// Query initial ABS min/max/value calibration directly from kernel
	absCodes := []uint16{absX, absY, absZ, absRX, absRY, absRZ, absThrottle, absRudder, absHat0X, absHat0Y}
	m.mu.Lock()
	rt := m.sticks[side]
	for _, code := range absCodes {
		var info evdevAbsInfo
		_, _, errno := syscall.Syscall(
			syscall.SYS_IOCTL,
			f.Fd(),
			uintptr(eviocgabsBase+uint32(code)),
			uintptr(unsafe.Pointer(&info)),
		)
		if errno == 0 {
			rt.absInfo[code] = info
			m.applyAbsLocked(rt, code, info.Value, false)
		}
	}
	m.scheduleNotifyLocked(true)
	m.mu.Unlock()

	go func() {
		<-ctx.Done()
		_ = f.Close()
	}()

	var ev evdevInputEvent
	for {
		if err := binary.Read(f, binary.LittleEndian, &ev); err != nil {
			if ctx.Err() == nil && err != io.EOF {
				log.Printf("evdev read error on %s (%s): %v", side, devPath, err)
			}
			m.markDisconnected(side, devPath)
			return
		}

		switch ev.Type {
		case evKey:
			m.handleKeyEvent(side, ev.Code, ev.Value)
		case evAbs:
			m.handleAbsEvent(side, ev.Code, ev.Value)
		case evSyn:
			// sync frame
		}
	}
}

func (m *StickMonitor) markDisconnected(side, devPath string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.openPaths[side] != devPath {
		return
	}
	delete(m.openPaths, side)
	rt := m.sticks[side]
	rt.state.Connected = false
	rt.state.DevicePath = ""
	rt.pressed = make(map[int]bool)
	rt.state.Buttons = []int{}
	m.scheduleNotifyLocked(true)
}

func (m *StickMonitor) handleKeyEvent(side string, code uint16, value int32) {
	pressed := value != 0
	m.mu.Lock()
	rt := m.sticks[side]
	btnNum, ok := rt.codeToBtn[code]
	if !ok {
		m.mu.Unlock()
		return
	}

	if pressed {
		rt.pressed[btnNum] = true
		m.eventSeq++
		m.lastEvent = &StickEvent{
			Stick:     side,
			Input:     fmt.Sprintf("button%d", btnNum),
			ButtonNum: btnNum,
			Kind:      "button",
			Seq:       m.eventSeq,
		}
	} else {
		delete(rt.pressed, btnNum)
	}

	btns := make([]int, 0, len(rt.pressed))
	for b := range rt.pressed {
		btns = append(btns, b)
	}
	sort.Ints(btns)
	rt.state.Buttons = btns
	bridge := m.bridge
	m.mu.Unlock()

	// Fire Linux /dev/uinput Modifier Bridge immediately outside lock for minimal latency
	if bridge != nil {
		bridge.HandleStickButton(side, btnNum, pressed)
	}

	m.mu.Lock()
	m.scheduleNotifyLocked(true)
	m.mu.Unlock()
}

func (m *StickMonitor) handleAbsEvent(side string, code uint16, value int32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rt := m.sticks[side]
	changed := m.applyAbsLocked(rt, code, value, true)
	if changed {
		m.scheduleNotifyLocked(false)
	}
}

func (m *StickMonitor) applyAbsLocked(rt *stickRuntime, code uint16, value int32, recordEvent bool) bool {
	if code == absHat0X {
		prev := rt.state.HatX
		rt.state.HatX = int(value)
		if recordEvent && value != 0 && int(value) != prev {
			dir := "hat1_right"
			if value < 0 {
				dir = "hat1_left"
			}
			m.eventSeq++
			m.lastEvent = &StickEvent{Stick: rt.state.Stick, Input: dir, Kind: "hat", Seq: m.eventSeq}
		}
		return int(value) != prev
	}
	if code == absHat0Y {
		prev := rt.state.HatY
		rt.state.HatY = int(value)
		if recordEvent && value != 0 && int(value) != prev {
			dir := "hat1_down"
			if value < 0 {
				dir = "hat1_up"
			}
			m.eventSeq++
			m.lastEvent = &StickEvent{Stick: rt.state.Stick, Input: dir, Kind: "hat", Seq: m.eventSeq}
		}
		return int(value) != prev
	}

	name, scInput := absCodeNames(code)
	if name == "" {
		return false
	}

	norm := 0.0
	if info, ok := rt.absInfo[code]; ok && info.Maximum > info.Minimum {
		norm = (float64(value-info.Minimum)/float64(info.Maximum-info.Minimum))*2.0 - 1.0
		if norm < -1 {
			norm = -1
		} else if norm > 1 {
			norm = 1
		}
	}
	// Quantize slightly to prevent micro-jitter spam over WS
	norm = math.Round(norm*1000) / 1000
	prev := rt.state.Axes[name]
	if math.Abs(norm-prev) < 0.004 {
		return false
	}
	rt.state.Axes[name] = norm

	// Record Press-to-Bind axis event when user deflects axis past 65%
	if recordEvent && math.Abs(norm) >= 0.65 && math.Abs(prev) < 0.65 {
		m.eventSeq++
		m.lastEvent = &StickEvent{Stick: rt.state.Stick, Input: scInput, Kind: "axis", Seq: m.eventSeq}
	}
	return true
}

func (m *StickMonitor) scheduleNotifyLocked(immediate bool) {
	if m.onChange == nil {
		return
	}
	now := time.Now()
	// Coalesce high-rate axis moves to ~30 Hz; buttons notify immediately
	if immediate || now.Sub(m.lastNotify) >= 33*time.Millisecond {
		m.lastNotify = now
		if m.notifyTimer != nil {
			m.notifyTimer.Stop()
			m.notifyTimer = nil
		}
		go m.emitSnapshot()
		return
	}
	if m.notifyTimer == nil {
		delay := 33*time.Millisecond - now.Sub(m.lastNotify)
		m.notifyTimer = time.AfterFunc(delay, func() {
			m.mu.Lock()
			m.lastNotify = time.Now()
			m.notifyTimer = nil
			m.mu.Unlock()
			m.emitSnapshot()
		})
	}
}

func (m *StickMonitor) emitSnapshot() {
	if m.onChange != nil {
		m.onChange(m.Snapshot())
	}
}

func absCodeNames(code uint16) (shortName, scInput string) {
	switch code {
	case absX:
		return "x", "x"
	case absY:
		return "y", "y"
	case absZ:
		return "z", "z"
	case absRX:
		return "rx", "rotx"
	case absRY:
		return "ry", "roty"
	case absRZ:
		return "rz", "rotz"
	case absThrottle:
		return "throttle", "slider1"
	case absRudder:
		return "rudder", "slider2"
	default:
		return "", ""
	}
}

// discoverVKBDevices scans /sys/class/input/event* for VKB Gladiator EVO Left & Right sticks.
func discoverVKBDevices() map[string]detectedDevice {
	entries, err := filepath.Glob("/sys/class/input/event*")
	if err != nil {
		return nil
	}
	sort.Strings(entries)

	result := make(map[string]detectedDevice)
	var fallbacks []detectedDevice

	for _, evDir := range entries {
		evName := filepath.Base(evDir)
		devDir := filepath.Join(evDir, "device")
		vendor := readTrimmed(filepath.Join(devDir, "id", "vendor"))
		product := readTrimmed(filepath.Join(devDir, "id", "product"))
		name := readTrimmed(filepath.Join(devDir, "name"))
		keyCaps := readTrimmed(filepath.Join(devDir, "capabilities", "key"))
		absCaps := readTrimmed(filepath.Join(devDir, "capabilities", "abs"))

		if absCaps == "" || keyCaps == "" {
			continue
		}
		codeToBtn := parseKeyCapabilities(keyCaps)
		if len(codeToBtn) == 0 {
			continue
		}

		dev := detectedDevice{
			path:      filepath.Join("/dev/input", evName),
			name:      name,
			vendor:    strings.ToLower(vendor),
			product:   strings.ToLower(product),
			codeToBtn: codeToBtn,
		}

		nameLow := strings.ToLower(name)
		isVKB := dev.vendor == "231d" || strings.Contains(nameLow, "vkb") || strings.Contains(nameLow, "gladiator")
		if isVKB {
			if dev.product == "0201" || strings.Contains(nameLow, "left") || strings.HasSuffix(nameLow, " l") {
				dev.side = "left"
				result["left"] = dev
			} else if dev.product == "0200" || strings.Contains(nameLow, "right") || strings.HasSuffix(nameLow, " r") {
				dev.side = "right"
				result["right"] = dev
			} else {
				fallbacks = append(fallbacks, dev)
			}
		}
	}

	for _, fb := range fallbacks {
		if _, hasL := result["left"]; !hasL {
			fb.side = "left"
			result["left"] = fb
		} else if _, hasR := result["right"]; !hasR {
			fb.side = "right"
			result["right"] = fb
		}
	}
	return result
}

// parseKeyCapabilities parses Linux sysfs capabilities/key hex words into evdevCode -> 1-based button number.
func parseKeyCapabilities(capStr string) map[uint16]int {
	words := strings.Fields(capStr)
	if len(words) == 0 {
		return nil
	}
	wordBits := int(unsafe.Sizeof(uintptr(0)) * 8)
	var codes []uint16

	// sysfs prints the most significant word first, least significant word last
	for idx, w := range words {
		val, err := strconv.ParseUint(w, 16, 64)
		if err != nil || val == 0 {
			continue
		}
		wordIndex := len(words) - 1 - idx
		baseBit := wordIndex * wordBits
		for bit := 0; bit < wordBits; bit++ {
			if (val>>uint(bit))&1 == 1 {
				code := baseBit + bit
				// Joystick buttons start at BTN_JOYSTICK (0x120 = 288)
				if code >= 0x120 && code <= 0x3ff {
					codes = append(codes, uint16(code))
				}
			}
		}
	}

	sort.Slice(codes, func(i, j int) bool { return codes[i] < codes[j] })
	out := make(map[uint16]int, len(codes))
	for i, c := range codes {
		out[c] = i + 1
	}
	return out
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
