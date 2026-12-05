package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// KeyBinding defines the key combination and hold duration for an MFD action.
type KeyBinding struct {
	Keys        []string `json:"keys"`
	HoldMs      int      `json:"hold_ms"`
	Description string   `json:"description,omitempty"`
}

// KeyMap maps MFD command actions (e.g. "ship.power") to key bindings.
type KeyMap map[string]KeyBinding

// DefaultKeyMap returns Star Citizen default bindings for all MFD touch buttons.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		"ship.power":          {Keys: []string{"u"}, HoldMs: 60, Description: "Toggle ship powerplants (SC default: U)"},
		"ship.engines":        {Keys: []string{"i"}, HoldMs: 60, Description: "Toggle ship engines (SC default: I)"},
		"ship.shields":        {Keys: []string{"o"}, HoldMs: 60, Description: "Toggle ship shields (SC default: O)"},
		"ship.weapons":        {Keys: []string{"p"}, HoldMs: 60, Description: "Toggle ship weapons power (SC default: P)"},
		"ship.landing_gear":   {Keys: []string{"n"}, HoldMs: 60, Description: "Toggle landing gear (SC default: N)"},
		"ship.vtol":           {Keys: []string{"k"}, HoldMs: 60, Description: "Toggle VTOL thrusters (SC default: K)"},
		"ship.transform":      {Keys: []string{"rightalt", "k"}, HoldMs: 60, Description: "Toggle wing/hull config (SC default: RightAlt+K)"},
		"ship.doors":          {Keys: []string{"rightalt", "o"}, HoldMs: 60, Description: "Open/close exterior doors (customize as needed)"},
		"ship.door_locks":     {Keys: []string{"rightalt", "l"}, HoldMs: 60, Description: "Lock/unlock exterior doors (customize as needed)"},
		"ship.lights":         {Keys: []string{"l"}, HoldMs: 60, Description: "Toggle ship lights (SC default: L)"},
		"ship.coupled":        {Keys: []string{"c"}, HoldMs: 60, Description: "Toggle Coupled/Decoupled (SC default: C)"},
		"ship.cruise":         {Keys: []string{"leftalt", "c"}, HoldMs: 60, Description: "Toggle Cruise Control (SC default: LeftAlt+C)"},
		"ship.speed_limiter":  {Keys: []string{"leftalt", "m"}, HoldMs: 60, Description: "Toggle Speed Limiter (customize as needed)"},
		"ship.esp":            {Keys: []string{"rightalt", "e"}, HoldMs: 60, Description: "Toggle IFCS ESP (customize as needed)"},
		"ship.gsafe":          {Keys: []string{"rightalt", "g"}, HoldMs: 60, Description: "Toggle IFCS G-Safe (customize as needed)"},
		"ship.light_amp":      {Keys: []string{"rightalt", "t"}, HoldMs: 60, Description: "Toggle Light Amplification (customize as needed)"},
		"ship.quantum":        {Keys: []string{"b"}, HoldMs: 60, Description: "Quantum spool/engage (SC default: tap B)"},
		"ship.master_mode":    {Keys: []string{"b"}, HoldMs: 450, Description: "Switch Master Mode SCM/NAV (SC default: hold B)"},
		"ship.ping":           {Keys: []string{"tab"}, HoldMs: 350, Description: "Radar Ping (SC default: Tab)"},
		"ship.decoy":          {Keys: []string{"h"}, HoldMs: 60, Description: "Launch Decoy (SC default: H)"},
		"ship.noise":          {Keys: []string{"j"}, HoldMs: 60, Description: "Launch Noise Field (SC default: J)"},
		"ship.gimbal":         {Keys: []string{"g"}, HoldMs: 60, Description: "Toggle Gimbal Lock (SC default: G)"},
		"ship.staggered_fire": {Keys: []string{"rightalt", "x"}, HoldMs: 60, Description: "Toggle Staggered Fire (customize as needed)"},
	}
}

// LoadKeyMap loads keybindings from a JSON file, falling back to DefaultKeyMap if the file does not exist.
func LoadKeyMap(path string) (KeyMap, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultKeyMap(), false, nil
		}
		return nil, false, fmt.Errorf("read keymap %q: %w", path, err)
	}

	var km KeyMap
	if err := json.Unmarshal(data, &km); err != nil {
		return nil, false, fmt.Errorf("parse keymap %q: %w", path, err)
	}

	// Validate all configured key names upfront.
	for action, bind := range km {
		if len(bind.Keys) == 0 {
			return nil, false, fmt.Errorf("keymap action %q has no keys", action)
		}
		for _, k := range bind.Keys {
			if _, ok := LookupLinuxKeyCode(k); !ok {
				return nil, false, fmt.Errorf("keymap action %q references unknown key %q", action, k)
			}
		}
	}

	return km, true, nil
}

// linuxKeyCodes maps normalized key names to Linux input-event-codes.h KEY_* values.
var linuxKeyCodes = map[string]uint16{
	"esc":        1,
	"escape":     1,
	"1":          2,
	"2":          3,
	"3":          4,
	"4":          5,
	"5":          6,
	"6":          7,
	"7":          8,
	"8":          9,
	"9":          10,
	"0":          11,
	"minus":      12,
	"equal":      13,
	"backspace":  14,
	"tab":        15,
	"q":          16,
	"w":          17,
	"e":          18,
	"r":          19,
	"t":          20,
	"y":          21,
	"u":          22,
	"i":          23,
	"o":          24,
	"p":          25,
	"leftbrace":  26,
	"rightbrace": 27,
	"enter":      28,
	"return":     28,
	"leftctrl":   29,
	"lctrl":      29,
	"ctrl":       29,
	"a":          30,
	"s":          31,
	"d":          32,
	"f":          33,
	"g":          34,
	"h":          35,
	"j":          36,
	"k":          37,
	"l":          38,
	"semicolon":  39,
	"apostrophe": 40,
	"grave":      41,
	"leftshift":  42,
	"lshift":     42,
	"shift":      42,
	"backslash":  43,
	"z":          44,
	"x":          45,
	"c":          46,
	"v":          47,
	"b":          48,
	"n":          49,
	"m":          50,
	"comma":      51,
	"dot":        52,
	"period":     52,
	"slash":      53,
	"rightshift": 54,
	"rshift":     54,
	"kpasterisk": 55,
	"leftalt":    56,
	"lalt":       56,
	"alt":        56,
	"space":      57,
	"capslock":   58,
	"f1":         59,
	"f2":         60,
	"f3":         61,
	"f4":         62,
	"f5":         63,
	"f6":         64,
	"f7":         65,
	"f8":         66,
	"f9":         67,
	"f10":        68,
	"kp7":        71,
	"kp8":        72,
	"kp9":        73,
	"kpminus":    74,
	"kp4":        75,
	"kp5":        76,
	"kp6":        77,
	"kpplus":     78,
	"kp1":        79,
	"kp2":        80,
	"kp3":        81,
	"kp0":        82,
	"kpdot":      83,
	"f11":        87,
	"f12":        88,
	"kpenter":    96,
	"rightctrl":  97,
	"rctrl":      97,
	"kpslash":    98,
	"rightalt":   100,
	"ralt":       100,
	"home":       102,
	"up":         103,
	"pageup":     104,
	"left":       105,
	"right":      106,
	"end":        107,
	"down":       108,
	"pagedown":   109,
	"insert":     110,
	"delete":     111,
	"leftmeta":   125,
	"lmeta":      125,
	"super":      125,
	"rightmeta":  126,
	"rmeta":      126,
	"f13":        183,
	"f14":        184,
	"f15":        185,
	"f16":        186,
	"f17":        187,
	"f18":        188,
	"f19":        189,
	"f20":        190,
}

// LookupLinuxKeyCode resolves a key name like "u", "KEY_U", or "rightalt" to its Linux evdev key code.
func LookupLinuxKeyCode(name string) (uint16, bool) {
	norm := strings.ToLower(strings.TrimSpace(name))
	norm = strings.TrimPrefix(norm, "key_")
	norm = strings.ReplaceAll(norm, "_", "")
	norm = strings.ReplaceAll(norm, "-", "")
	code, ok := linuxKeyCodes[norm]
	return code, ok
}

// AllRegisteredKeyCodes returns all unique key codes in the key table.
func AllRegisteredKeyCodes() []uint16 {
	seen := make(map[uint16]struct{}, len(linuxKeyCodes))
	codes := make([]uint16, 0, len(linuxKeyCodes))
	for _, c := range linuxKeyCodes {
		if _, ok := seen[c]; !ok {
			seen[c] = struct{}{}
			codes = append(codes, c)
		}
	}
	return codes
}
