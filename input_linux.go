//go:build linux

package main

import (
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	uinputEvSyn uint16 = 0x00
	uinputEvKey uint16 = 0x01
	uinputSyn   uint16 = 0x00
	busUSB      uint16 = 0x03

	uiDevCreate  uintptr = 0x5501     // _IO('U', 1)
	uiDevDestroy uintptr = 0x5502     // _IO('U', 2)
	uiDevSetup   uintptr = 0x405c5503 // _IOW('U', 3, struct uinput_setup)
	uiSetEvBit   uintptr = 0x40045564 // _IOW('U', 100, int)
	uiSetKeyBit  uintptr = 0x40045565 // _IOW('U', 101, int)
)

type inputID struct {
	BusType uint16
	Vendor  uint16
	Product uint16
	Version uint16
}

type uinputSetup struct {
	ID           inputID
	Name         [80]byte
	FFEffectsMax uint32
}

// InputInjector executes MFD / Stream Deck touch commands on the host desktop.
type InputInjector interface {
	BackendName() string
	Trigger(action string) (string, error)
	Close() error
}

// UnifiedInput combines a single Linux /dev/uinput virtual keyboard for BOTH
// momentary/held MFD & Stream Deck keystrokes and VKB HOSAS Pinky Shift modifiers.
// When /dev/uinput is unavailable or -input=dry-run is active, it degrades cleanly
// to dry-run mode while keeping full modifier state tracking.
type UnifiedInput struct {
	mu           sync.Mutex // guards file writes, heldKeys, rules, toggleState (never held across sleep)
	triggerMu    sync.Mutex // serializes momentary/held Trigger() combos without blocking stick modifiers
	file         *os.File
	backendName  string
	km           KeyMap
	rules        []ModifierRule
	heldKeys     map[string]bool
	toggleState  map[string]bool
	onModChanged func([]string)
}

// ModifierBridge is an alias for UnifiedInput so ported HOSAS modules share the exact
// same virtual keyboard device with zero duplicate /dev/uinput handles.
type ModifierBridge = UnifiedInput

func NewUnifiedInput(mode string, mockMode bool, km KeyMap) (*UnifiedInput, error) {
	u := &UnifiedInput{
		backendName: "dry-run",
		km:          km,
		heldKeys:    make(map[string]bool),
		toggleState: make(map[string]bool),
	}

	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "dry-run", "dryrun", "none", "off":
		return u, nil
	case "uinput":
		f, err := openUnifiedUinputKeyboard()
		if err != nil {
			return nil, err
		}
		u.file = f
		u.backendName = "uinput"
		return u, nil
	case "auto", "":
		if mockMode {
			log.Println("Mock mode active with -input=auto: using dry-run input (pass -input=uinput for real keystrokes).")
			return u, nil
		}
		f, err := openUnifiedUinputKeyboard()
		if err != nil {
			log.Printf("WARNING: /dev/uinput unavailable (%v); running in dry-run input mode.", err)
			return u, nil
		}
		u.file = f
		u.backendName = "uinput"
		return u, nil
	default:
		return nil, fmt.Errorf("invalid -input mode %q (expected auto, uinput, or dry-run)", mode)
	}
}

func openUnifiedUinputKeyboard() (*os.File, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/uinput: %w", err)
	}

	fd := f.Fd()
	if err := uinputIoctl(fd, uiSetEvBit, uintptr(uinputEvSyn)); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("UI_SET_EVBIT(EV_SYN): %w", err)
	}
	if err := uinputIoctl(fd, uiSetEvBit, uintptr(uinputEvKey)); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("UI_SET_EVBIT(EV_KEY): %w", err)
	}

	for _, code := range AllRegisteredKeyCodes() {
		if err := uinputIoctl(fd, uiSetKeyBit, uintptr(code)); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("UI_SET_KEYBIT(%d): %w", code, err)
		}
	}

	var setup uinputSetup
	setup.ID = inputID{
		BusType: busUSB,
		Vendor:  0x1209,
		Product: 0x5C02,
		Version: 1,
	}
	copy(setup.Name[:], "SC-RiceyHUB Virtual Cockpit Keyboard")

	if err := uinputIoctl(fd, uiDevSetup, uintptr(unsafe.Pointer(&setup))); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("UI_DEV_SETUP: %w", err)
	}
	if err := uinputIoctl(fd, uiDevCreate, 0); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("UI_DEV_CREATE: %w", err)
	}

	time.Sleep(150 * time.Millisecond)
	return f, nil
}

func uinputIoctl(fd, req, arg uintptr) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	if errno != 0 {
		return errno
	}
	return nil
}

func (u *UnifiedInput) BackendName() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.backendName
}

// Trigger sends a momentary or held key combo mapped in keymap.json.
func (u *UnifiedInput) Trigger(action string) (string, error) {
	bind, ok := u.km[action]
	if !ok {
		return "", fmt.Errorf("no keybind mapped for action %q", action)
	}

	codes := make([]uint16, 0, len(bind.Keys))
	for _, k := range bind.Keys {
		code, ok := LookupLinuxKeyCode(k)
		if !ok {
			return "", fmt.Errorf("unknown key %q in action %q", k, action)
		}
		codes = append(codes, code)
	}

	hold := bind.HoldMs
	if hold <= 0 {
		hold = 60
	}

	u.triggerMu.Lock()
	defer u.triggerMu.Unlock()

	u.mu.Lock()
	hasFile := u.file != nil
	u.mu.Unlock()
	if !hasFile {
		detail := fmt.Sprintf("dry-run [%s] (%dms)", strings.Join(bind.Keys, "+"), hold)
		log.Printf("Touch Command RX: %s -> %s", action, detail)
		return detail, nil
	}

	pressKey := func(code uint16, val int32) error {
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.file == nil {
			return fmt.Errorf("uinput device closed")
		}
		if err := u.emitLocked(uinputEvKey, code, val); err != nil {
			return err
		}
		return u.emitLocked(uinputEvSyn, uinputSyn, 0)
	}

	// Keys still down when we leave (an error part-way through) get released so a
	// failed write can never leave a key stuck in the game.
	down := make([]uint16, 0, len(codes))
	defer func() {
		for i := len(down) - 1; i >= 0; i-- {
			_ = pressKey(down[i], 0)
		}
	}()

	for _, code := range codes {
		if err := pressKey(code, 1); err != nil {
			return "", err
		}
		down = append(down, code)
		if len(codes) > 1 {
			time.Sleep(12 * time.Millisecond)
		}
	}

	time.Sleep(time.Duration(hold) * time.Millisecond)

	for i := len(codes) - 1; i >= 0; i-- {
		if err := pressKey(codes[i], 0); err != nil {
			return "", err
		}
		down = down[:i]
		if len(codes) > 1 {
			time.Sleep(10 * time.Millisecond)
		}
	}

	detail := fmt.Sprintf("[%s] (%dms)", strings.Join(bind.Keys, "+"), hold)
	log.Printf("Touch Command TX (uinput): %s -> %s", action, detail)
	return detail, nil
}

// SetRules updates VKB Pinky Shift / Modifier Bridge rules cleanly, releasing any held modifiers first.
func (u *UnifiedInput) SetRules(rules []ModifierRule) {
	u.mu.Lock()
	defer u.mu.Unlock()

	u.releaseAllLocked()
	u.rules = append([]ModifierRule(nil), rules...)
	u.toggleState = make(map[string]bool)
}

// ActiveModifiers returns the currently held modifier key names.
func (u *UnifiedInput) ActiveModifiers() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := make([]string, 0, len(u.heldKeys))
	for k, held := range u.heldKeys {
		if held {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// HandleStickButton evaluates all enabled ModifierRules when a physical VKB stick button changes state.
func (u *UnifiedInput) HandleStickButton(stick string, buttonNum int, pressed bool) {
	u.mu.Lock()
	changed := false
	for _, r := range u.rules {
		if !r.Enabled || r.Stick != stick || r.ButtonNum != buttonNum {
			continue
		}
		key := canonicalModKey(r.Key)
		if key == "" {
			continue
		}
		if strings.EqualFold(r.Mode, "toggle") {
			if pressed {
				next := !u.toggleState[r.ID]
				u.toggleState[r.ID] = next
				if u.setKeyStateLocked(key, next) {
					changed = true
				}
			}
		} else {
			if u.setKeyStateLocked(key, pressed) {
				changed = true
			}
		}
	}
	cb := u.onModChanged
	var active []string
	if changed && cb != nil {
		for k, h := range u.heldKeys {
			if h {
				active = append(active, k)
			}
		}
		sort.Strings(active)
	}
	u.mu.Unlock()

	if changed && cb != nil {
		cb(active)
	}
}

func (u *UnifiedInput) setKeyStateLocked(key string, down bool) bool {
	if u.heldKeys[key] == down {
		return false
	}
	code, ok := LookupLinuxKeyCode(key)
	if !ok {
		return false
	}
	u.heldKeys[key] = down
	if !down {
		delete(u.heldKeys, key)
	}
	if u.file != nil {
		val := int32(0)
		if down {
			val = 1
		}
		_ = u.emitLocked(uinputEvKey, code, val)
		_ = u.emitLocked(uinputEvSyn, uinputSyn, 0)
	}
	return true
}

func (u *UnifiedInput) emitLocked(evType, code uint16, value int32) error {
	var buf [24]byte
	binary.LittleEndian.PutUint16(buf[16:18], evType)
	binary.LittleEndian.PutUint16(buf[18:20], code)
	binary.LittleEndian.PutUint32(buf[20:24], uint32(value))
	_, err := u.file.Write(buf[:])
	return err
}

func (u *UnifiedInput) releaseAllLocked() {
	for key, held := range u.heldKeys {
		if held {
			if code, ok := LookupLinuxKeyCode(key); ok && u.file != nil {
				_ = u.emitLocked(uinputEvKey, code, 0)
				_ = u.emitLocked(uinputEvSyn, uinputSyn, 0)
			}
		}
	}
	u.heldKeys = make(map[string]bool)
}

func (u *UnifiedInput) Close() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.releaseAllLocked()
	if u.file == nil {
		return nil
	}
	_ = uinputIoctl(u.file.Fd(), uiDevDestroy, 0)
	err := u.file.Close()
	u.file = nil
	return err
}

func canonicalModKey(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	switch k {
	case "rightalt", "ralt":
		return "ralt"
	case "leftalt", "lalt", "alt":
		return "lalt"
	case "rightctrl", "rctrl":
		return "rctrl"
	case "leftctrl", "lctrl", "ctrl":
		return "lctrl"
	case "rightshift", "rshift":
		return "rshift"
	case "leftshift", "lshift", "shift":
		return "lshift"
	default:
		if _, ok := LookupLinuxKeyCode(k); ok {
			return k
		}
		return ""
	}
}
