package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Binding maps a physical VKB stick control (optionally with a keyboard modifier layer) to a Star Citizen action.
type Binding struct {
	ID             string `json:"id"`
	Stick          string `json:"stick"`                    // "left" or "right"
	Input          string `json:"input"`                    // e.g. "button1", "hat1_up", "x", "rotz", "z"
	Modifier       string `json:"modifier,omitempty"`       // "", "ralt", "rctrl", "lshift", etc.
	ActionMap      string `json:"actionMap"`                // e.g. "spaceship_movement"
	Action         string `json:"action"`                   // e.g. "v_boost"
	Label          string `json:"label"`                    // Human-friendly label
	ActivationMode string `json:"activationMode,omitempty"` // "", "press", "delayed_press", "double_tap", "hold"
	MultiTap       int    `json:"multiTap,omitempty"`       // 0 or 2
}

// AxisTuning stores per-axis Star Citizen deadzone, saturation, curve exponent, and inversion.
type AxisTuning struct {
	Stick      string  `json:"stick"`      // "left" or "right"
	Input      string  `json:"input"`      // "x", "y", "rotz", "z", "rotx", "roty"
	OptionKey  string  `json:"optionKey"`  // SC <options> element e.g. "flight_move_pitch"
	Label      string  `json:"label"`      // Display label e.g. "Right Y — Pitch"
	Deadzone   float64 `json:"deadzone"`   // 0.00 .. 0.30
	Saturation float64 `json:"saturation"` // 0.50 .. 1.00
	Exponent   float64 `json:"exponent"`   // 1.00 .. 3.00
	Invert     bool    `json:"invert"`
}

// ModifierRule configures the built-in Linux /dev/uinput JoyToKey-style modifier bridge.
type ModifierRule struct {
	ID        string `json:"id"`
	Stick     string `json:"stick"`     // "left" or "right"
	ButtonNum int    `json:"buttonNum"` // 1-based VKB button number (e.g. 5 = Pinky D1)
	Key       string `json:"key"`       // e.g. "ralt", "rctrl", "lshift", "f13"
	Mode      string `json:"mode"`      // "hold" or "toggle"
	Label     string `json:"label"`
	Enabled   bool   `json:"enabled"`
}

// Conflict reports two bindings occupying the same physical input + modifier layer in overlapping contexts.
type Conflict struct {
	Stick    string   `json:"stick"`
	Input    string   `json:"input"`
	Modifier string   `json:"modifier"`
	Actions  []string `json:"actions"`
}

// Profile is the complete sc-RiceyJOY HOSAS configuration.
type Profile struct {
	Name          string                `json:"name"`
	Description   string                `json:"description"`
	LeftInstance  int                   `json:"leftInstance"`  // 1 => js1, 2 => js2
	RightInstance int                   `json:"rightInstance"` // 2 => js2, 1 => js1
	LeftProduct   string                `json:"leftProduct"`
	RightProduct  string                `json:"rightProduct"`
	Bindings      []Binding             `json:"bindings"`
	Axes          map[string]AxisTuning `json:"axes"`
	Modifiers     []ModifierRule        `json:"modifiers"`
	HardwareMap   map[string]string     `json:"hardwareMap,omitempty"` // "<stick>.<controlId>" -> verified evdev/SC input e.g. "left.f1": "button27"
}

// PresetInfo summarizes a built-in starter profile.
type PresetInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

const (
	DefaultLeftProduct  = "VKB-Sim (C) Alex Oz 2023  VKBsim Gladiator EVO L"
	DefaultRightProduct = "VKB-Sim (C) Alex Oz 2023  VKBsim Gladiator EVO R"
)

func defaultAxesTuning() map[string]AxisTuning {
	return map[string]AxisTuning{
		"left.x":     {Stick: "left", Input: "x", OptionKey: "flight_move_strafe_lateral", Label: "Left X — Strafe L/R", Deadzone: 0.02, Saturation: 1.0, Exponent: 1.3, Invert: false},
		"left.y":     {Stick: "left", Input: "y", OptionKey: "flight_move_strafe_longitudinal", Label: "Left Y (OTA) — Strafe Fwd/Back", Deadzone: 0.02, Saturation: 1.0, Exponent: 1.2, Invert: true},
		"left.rotz":  {Stick: "left", Input: "rotz", OptionKey: "flight_move_strafe_vertical", Label: "Left Twist — Strafe Up/Down", Deadzone: 0.04, Saturation: 1.0, Exponent: 1.4, Invert: false},
		"left.z":     {Stick: "left", Input: "z", OptionKey: "flight_move_speed_range_abs", Label: "Left Base Wheel — Speed Limiter", Deadzone: 0.01, Saturation: 1.0, Exponent: 1.0, Invert: false},
		"right.x":    {Stick: "right", Input: "x", OptionKey: "flight_move_yaw", Label: "Right X — Yaw", Deadzone: 0.02, Saturation: 1.0, Exponent: 1.8, Invert: false},
		"right.y":    {Stick: "right", Input: "y", OptionKey: "flight_move_pitch", Label: "Right Y — Pitch", Deadzone: 0.02, Saturation: 1.0, Exponent: 1.8, Invert: false},
		"right.rotz": {Stick: "right", Input: "rotz", OptionKey: "flight_move_roll", Label: "Right Twist — Roll", Deadzone: 0.04, Saturation: 1.0, Exponent: 1.6, Invert: false},
		"right.z":    {Stick: "right", Input: "z", OptionKey: "flight_move_accel_range_abs", Label: "Right Base Wheel — Accel Limiter", Deadzone: 0.01, Saturation: 1.0, Exponent: 1.0, Invert: false},
	}
}

func makeBinding(stick, input, modifier, actionMap, action string) Binding {
	label := prettyActionName(action)
	if def, ok := FindActionDef(actionMap, action); ok {
		label = def.Label
	}
	return Binding{
		ID:        fmt.Sprintf("%s:%s:%s:%s:%s", stick, input, modifier, actionMap, action),
		Stick:     stick,
		Input:     input,
		Modifier:  modifier,
		ActionMap: actionMap,
		Action:    action,
		Label:     label,
	}
}

// BuiltinPresets lists available starter HOSAS templates.
func BuiltinPresets() []PresetInfo {
	return []PresetInfo{
		{
			ID:          "vkb-ota-sc4",
			Name:        "Dual VKB EVO OTA — Star Citizen 4.x (Pinky Shift)",
			Description: "Space-sim HOSAS (Right X=Yaw, Twist=Roll; Left OTA 6-DOF Strafe) with Left Pinky D1 -> RightAlt Shift Layer.",
		},
		{
			ID:          "vkb-flightsim-sc4",
			Name:        "Dual VKB EVO — Flight-Sim (Right X=Roll, Twist=Yaw)",
			Description: "Aviation-style roll on Right X and yaw on Right Twist, Left OTA 6-DOF Strafe + Pinky Shift Layer.",
		},
		{
			ID:          "blank",
			Name:        "Blank Dual VKB EVO Profile",
			Description: "Clean slate with VKB Gladiator EVO L & R devices, default deadzones, and no bindings.",
		},
	}
}

// BuildPreset constructs one of the built-in starter profiles.
func BuildPreset(id string) *Profile {
	switch id {
	case "blank":
		return &Profile{
			Name:          "SC-RiceyJOY Blank",
			Description:   "Clean Dual VKB Gladiator EVO HOSAS profile",
			LeftInstance:  1,
			RightInstance: 2,
			LeftProduct:   DefaultLeftProduct,
			RightProduct:  DefaultRightProduct,
			Bindings:      []Binding{},
			Axes:          defaultAxesTuning(),
			Modifiers: []ModifierRule{
				{ID: "mod-pinky-l", Stick: "left", ButtonNum: 5, Key: "ralt", Mode: "hold", Label: "Left Pinky D1 -> RightAlt (Shift Layer)", Enabled: true},
			},
		}

	case "vkb-flightsim-sc4":
		p := BuildPreset("vkb-ota-sc4")
		p.Name = "SC-RiceyJOY VKB EVO Flight-Sim"
		p.Description = "Dual VKB Gladiator EVO SCG Premium (Roll on Right X, Yaw on Right Twist)"
		for i := range p.Bindings {
			if p.Bindings[i].Stick == "right" && p.Bindings[i].Input == "x" {
				p.Bindings[i] = makeBinding("right", "x", "", "spaceship_movement", "v_roll")
			} else if p.Bindings[i].Stick == "right" && p.Bindings[i].Input == "rotz" {
				p.Bindings[i] = makeBinding("right", "rotz", "", "spaceship_movement", "v_yaw")
			}
		}
		rx := p.Axes["right.x"]
		rx.OptionKey = "flight_move_roll"
		rx.Label = "Right X — Roll"
		p.Axes["right.x"] = rx
		rz := p.Axes["right.rotz"]
		rz.OptionKey = "flight_move_yaw"
		rz.Label = "Right Twist — Yaw"
		p.Axes["right.rotz"] = rz
		return p

	default: // "vkb-ota-sc4"
		return &Profile{
			Name:          "SC-RiceyJOY VKB EVO OTA",
			Description:   "Dual VKB Gladiator NXT EVO SCG Premium (Left Omni Throttle + Right Stick) with Left Pinky D1 Shift Layer",
			LeftInstance:  1,
			RightInstance: 2,
			LeftProduct:   DefaultLeftProduct,
			RightProduct:  DefaultRightProduct,
			Axes:          defaultAxesTuning(),
			Modifiers: []ModifierRule{
				{ID: "mod-pinky-l", Stick: "left", ButtonNum: 5, Key: "ralt", Mode: "hold", Label: "Left Pinky D1 -> RightAlt (Shift Layer)", Enabled: true},
			},
			Bindings: []Binding{
				// LEFT STICK (OTA) — Axes
				makeBinding("left", "x", "", "spaceship_movement", "v_strafe_lateral"),
				makeBinding("left", "y", "", "spaceship_movement", "v_strafe_longitudinal"),
				makeBinding("left", "rotz", "", "spaceship_movement", "v_strafe_vertical"),
				makeBinding("left", "z", "", "spaceship_movement", "v_ifcs_speed_limiter_abs"),

				// LEFT STICK — Base Layer Buttons
				makeBinding("left", "button1", "", "spaceship_movement", "v_boost"),
				makeBinding("left", "button2", "", "spaceship_movement", "v_space_brake"),
				makeBinding("left", "button3", "", "spaceship_general", "v_master_mode_cycle"),
				makeBinding("left", "button4", "", "spaceship_quantum", "v_toggle_qdrive_engagement"),
				makeBinding("left", "button21", "", "spaceship_movement", "v_ifcs_speed_limiter_up"),
				makeBinding("left", "button22", "", "spaceship_movement", "v_ifcs_speed_limiter_down"),
				// A3 Hat: Countermeasures & Radar
				makeBinding("left", "button6", "", "spaceship_radar", "v_invoke_ping"),
				makeBinding("left", "button7", "", "spaceship_defensive", "v_weapon_countermeasure_decoy_launch"),
				makeBinding("left", "button8", "", "spaceship_defensive", "v_weapon_countermeasure_noise_launch"),
				makeBinding("left", "button9", "", "spaceship_defensive", "v_weapon_countermeasure_decoy_burst_increase"),
				makeBinding("left", "button10", "", "spaceship_scanning", "v_scanning_trigger_scan"),
				// A4 Hat: Flight Systems (Coupled, Cruise, Gear, VTOL, Lights)
				makeBinding("left", "button11", "", "spaceship_movement", "v_ifcs_toggle_cruise_control"),
				makeBinding("left", "button12", "", "spaceship_movement", "v_toggle_vtol"),
				makeBinding("left", "button13", "", "spaceship_movement", "v_toggle_landing_system"),
				makeBinding("left", "button14", "", "spaceship_movement", "v_ifcs_toggle_vector_decoupling"),
				makeBinding("left", "button15", "", "spaceship_general", "v_lights"),
				// C1 Hat: Power Triangle
				makeBinding("left", "button16", "", "spaceship_power", "v_power_set_weapons_max"),
				makeBinding("left", "button17", "", "spaceship_power", "v_power_set_shields_max"),
				makeBinding("left", "button18", "", "spaceship_power", "v_power_reset_assignments"),
				makeBinding("left", "button19", "", "spaceship_power", "v_power_set_thrusters_max"),
				makeBinding("left", "button20", "", "spaceship_general", "v_flightready"),
				// Base F1-F3 (27-29) & Encoders (23-24)
				makeBinding("left", "button27", "", "spaceship_power", "v_power_toggle"),
				makeBinding("left", "button28", "", "spaceship_power", "v_power_toggle_thrusters"),
				makeBinding("left", "button29", "", "spaceship_power", "v_power_toggle_shields"),
				makeBinding("left", "button23", "", "spaceship_scanning", "v_inc_scan_focus_level"),
				makeBinding("left", "button24", "", "spaceship_scanning", "v_dec_scan_focus_level"),

				// LEFT STICK — Shift Layer (Hold Pinky D1 -> ralt)
				makeBinding("left", "button13", "ralt", "spaceship_movement", "v_atc_request"),
				makeBinding("left", "button12", "ralt", "spaceship_movement", "v_transform_cycle"),
				makeBinding("left", "button14", "ralt", "spaceship_movement", "v_ifcs_toggle_gsafe"),
				makeBinding("left", "button11", "ralt", "spaceship_movement", "v_ifcs_toggle_esp"),
				makeBinding("left", "button27", "ralt", "spaceship_general", "v_doors_toggle_all"),
				makeBinding("left", "button28", "ralt", "spaceship_general", "v_doors_lock_all"),
				makeBinding("left", "button29", "ralt", "seat_general", "v_exit_seat"),
				makeBinding("left", "button3", "ralt", "spaceship_general", "v_operator_mode_cycle_forward"),

				// RIGHT STICK — Axes
				makeBinding("right", "x", "", "spaceship_movement", "v_yaw"),
				makeBinding("right", "y", "", "spaceship_movement", "v_pitch"),
				makeBinding("right", "rotz", "", "spaceship_movement", "v_roll"),
				makeBinding("right", "z", "", "spaceship_movement", "v_accel_range_abs"),

				// RIGHT STICK — Base Layer Buttons
				makeBinding("right", "button1", "", "spaceship_weapons", "v_attack_group1"),
				makeBinding("right", "button2", "", "spaceship_weapons", "v_attack_group2"),
				makeBinding("right", "button3", "", "spaceship_missiles", "v_weapon_toggle_launch_missile"),
				makeBinding("right", "button4", "", "spaceship_missiles", "v_weapon_cycle_missile_fwd"),
				makeBinding("right", "button5", "", "spaceship_weapons", "v_weapon_gimbal_mode_cycle_all"),
				makeBinding("right", "button21", "", "spaceship_missiles", "v_weapon_increase_max_missiles"),
				makeBinding("right", "button22", "", "spaceship_missiles", "v_weapon_decrease_max_missiles"),
				// A3 Hat: Targeting
				makeBinding("right", "button6", "", "spaceship_targeting", "v_target_lock_selected"),
				makeBinding("right", "button7", "", "spaceship_targeting_advanced", "v_target_cycle_hostile_fwd"),
				makeBinding("right", "button8", "", "spaceship_targeting_advanced", "v_target_cycle_hostile_reset"),
				makeBinding("right", "button9", "", "spaceship_targeting_advanced", "v_target_cycle_hostile_back"),
				makeBinding("right", "button10", "", "spaceship_targeting", "v_target_pin_selected"),
				// A4 Hat: Shield Face Distribution
				makeBinding("right", "button11", "", "spaceship_defensive", "v_shield_raise_level_forward"),
				makeBinding("right", "button12", "", "spaceship_defensive", "v_shield_raise_level_right"),
				makeBinding("right", "button13", "", "spaceship_defensive", "v_shield_raise_level_back"),
				makeBinding("right", "button14", "", "spaceship_defensive", "v_shield_raise_level_left"),
				makeBinding("right", "button15", "", "spaceship_defensive", "v_shield_reset_level"),
				// C1 Hat: View, Match Velocity & Sub-Target
				makeBinding("right", "button16", "", "spaceship_movement", "v_target_match_vel"),
				makeBinding("right", "button17", "", "spaceship_targeting_advanced", "v_target_cycle_subitem_fwd"),
				makeBinding("right", "button18", "", "spaceship_view", "v_view_look_behind"),
				makeBinding("right", "button19", "", "spaceship_targeting_advanced", "v_target_cycle_attacker_fwd"),
				makeBinding("right", "button20", "", "spaceship_view", "v_view_cycle_fwd"),
				// A1 POV: Camera Zoom / Freelook
				makeBinding("right", "hat1_up", "", "spaceship_view", "v_view_dynamic_zoom_in"),
				makeBinding("right", "hat1_down", "", "spaceship_view", "v_view_dynamic_zoom_out"),
				makeBinding("right", "button30", "", "spaceship_view", "v_view_freelook_mode"),
				// Base F1-F3 (27-29): Weapons & Mining/Salvage
				makeBinding("right", "button27", "", "spaceship_weapons", "v_weapon_staggered_fire_toggle"),
				makeBinding("right", "button28", "", "spaceship_weapons", "v_weapon_pip_toggle_lead_lag"),
				makeBinding("right", "button29", "", "spaceship_mining", "v_toggle_mining_laser_fire"),

				// RIGHT STICK — Shift Layer (Hold Left Pinky D1 -> ralt)
				makeBinding("right", "button1", "ralt", "spaceship_weapons", "v_attack_all"),
				makeBinding("right", "button3", "ralt", "spaceship_missiles", "v_weapon_reset_max_missiles"),
				makeBinding("right", "button6", "ralt", "spaceship_targeting", "v_target_unlock_selected"),
				makeBinding("right", "button10", "ralt", "spaceship_targeting", "v_target_hail"),
				makeBinding("right", "button21", "ralt", "spaceship_weapons", "v_weapon_preset_next"),
				makeBinding("right", "button22", "ralt", "spaceship_weapons", "v_weapon_preset_prev"),
				makeBinding("right", "button29", "ralt", "spaceship_mining", "v_toggle_mining_laser_type"),
			},
		}
	}
}

// SwapInstances swaps Left <-> Right stick assignments, moving bindings & axes between panels
// while flipping js1/js2 instances so exported XML keeps the exact Star Citizen device mapping.
func (p *Profile) SwapInstances() {
	p.LeftInstance, p.RightInstance = p.RightInstance, p.LeftInstance
	if p.LeftInstance <= 0 {
		p.LeftInstance = 1
	}
	if p.RightInstance <= 0 {
		p.RightInstance = 2
	}

	// Move bindings between left <-> right stick panels
	for i := range p.Bindings {
		if p.Bindings[i].Stick == "left" {
			p.Bindings[i].Stick = "right"
		} else if p.Bindings[i].Stick == "right" {
			p.Bindings[i].Stick = "left"
		}
		b := p.Bindings[i]
		p.Bindings[i].ID = fmt.Sprintf("%s:%s:%s:%s:%s", b.Stick, b.Input, b.Modifier, b.ActionMap, b.Action)
	}

	// Swap per-stick axis tuning entries (left.<axis> <-> right.<axis>)
	if len(p.Axes) > 0 {
		swapped := make(map[string]AxisTuning, len(p.Axes))
		for _, ax := range p.Axes {
			if ax.Stick == "left" {
				ax.Stick = "right"
			} else if ax.Stick == "right" {
				ax.Stick = "left"
			}
			swapped[ax.Stick+"."+ax.Input] = ax
		}
		p.Axes = swapped
	}
}

// DetectConflicts finds bindings assigned to the same stick, input, and modifier layer in overlapping actionmaps.
func DetectConflicts(p *Profile) []Conflict {
	type slotKey struct {
		stick, input, modifier string
	}
	bySlot := make(map[slotKey][]Binding)
	for _, b := range p.Bindings {
		if b.Stick == "" || b.Input == "" || b.Action == "" {
			continue
		}
		k := slotKey{b.Stick, b.Input, strings.ToLower(strings.TrimSpace(b.Modifier))}
		bySlot[k] = append(bySlot[k], b)
	}

	conflicts := []Conflict{}
	for k, list := range bySlot {
		if len(list) < 2 {
			continue
		}
		// Check if any pair shares overlapping Star Citizen flight contexts
		overlapping := false
		for i := 0; i < len(list) && !overlapping; i++ {
			for j := i + 1; j < len(list); j++ {
				if contextsOverlap(list[i].ActionMap, list[j].ActionMap) {
					overlapping = true
					break
				}
			}
		}
		if !overlapping {
			continue
		}
		names := make([]string, 0, len(list))
		for _, b := range list {
			names = append(names, fmt.Sprintf("%s (%s)", b.Label, b.ActionMap))
		}
		conflicts = append(conflicts, Conflict{
			Stick:    k.stick,
			Input:    k.input,
			Modifier: k.modifier,
			Actions:  names,
		})
	}

	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].Stick != conflicts[j].Stick {
			return conflicts[i].Stick < conflicts[j].Stick
		}
		if conflicts[i].Modifier != conflicts[j].Modifier {
			return conflicts[i].Modifier < conflicts[j].Modifier
		}
		return conflicts[i].Input < conflicts[j].Input
	})
	return conflicts
}

func contextsOverlap(am1, am2 string) bool {
	if am1 == am2 {
		return true
	}
	// On-foot / UI / optical tracking vs cockpit flight don't collide
	isShip := func(am string) bool {
		return strings.HasPrefix(am, "spaceship_") || am == "seat_general" || am == "lights_controller"
	}
	if isShip(am1) != isShip(am2) {
		return false
	}
	// Mutually exclusive Star Citizen 4.x Operator Modes (Guns / Missiles / Scan / Mining / Salvage / Quantum)
	opModes := map[string]bool{
		"spaceship_weapons":  true,
		"spaceship_missiles": true,
		"spaceship_scanning": true,
		"spaceship_mining":   true,
		"spaceship_salvage":  true,
		"spaceship_quantum":  true,
		"spaceship_docking":  true,
	}
	if opModes[am1] && opModes[am2] {
		return false
	}
	// Turret vs pilot movement don't overlap
	if (strings.Contains(am1, "turret") && !strings.Contains(am2, "turret")) ||
		(strings.Contains(am2, "turret") && !strings.Contains(am1, "turret")) {
		return false
	}
	return true
}

// --- Star Citizen layout_*_exported.xml XML structs ---

type scActionMapsXML struct {
	XMLName       xml.Name          `xml:"ActionMaps"`
	Version       string            `xml:"version,attr"`
	OptionsVer    string            `xml:"optionsVersion,attr"`
	RebindVer     string            `xml:"rebindVersion,attr"`
	ProfileName   string            `xml:"profileName,attr"`
	UIHeader      scUIHeaderXML     `xml:"CustomisationUIHeader"`
	DeviceOptions []scDeviceOptsXML `xml:"deviceoptions"`
	Options       []scOptionsXML    `xml:"options"`
	Modifiers     scModifiersXML    `xml:"modifiers"`
	ActionMaps    []scActionMapXML  `xml:"actionmap"`
}

type scUIHeaderXML struct {
	Label       string       `xml:"label,attr"`
	Description string       `xml:"description,attr"`
	Image       string       `xml:"image,attr"`
	Devices     scDevicesXML `xml:"devices"`
	Categories  scCatsXML    `xml:"categories"`
}

type scDevicesXML struct {
	Keyboard []scDeviceInstXML `xml:"keyboard"`
	Mouse    []scDeviceInstXML `xml:"mouse"`
	Joystick []scDeviceInstXML `xml:"joystick"`
}

type scDeviceInstXML struct {
	Instance int `xml:"instance,attr"`
}

type scCatsXML struct {
	Category []scCatXML `xml:"category"`
}

type scCatXML struct {
	Label string `xml:"label,attr"`
}

type scDeviceOptsXML struct {
	Name    string          `xml:"name,attr"`
	Options []scDevOptEntry `xml:"option"`
}

type scDevOptEntry struct {
	Input      string `xml:"input,attr"`
	Deadzone   string `xml:"deadzone,attr,omitempty"`
	Saturation string `xml:"saturation,attr,omitempty"`
}

type scOptionsXML struct {
	Type     string        `xml:"type,attr"`
	Instance int           `xml:"instance,attr"`
	Product  string        `xml:"Product,attr,omitempty"`
	Entries  []scOptTagXML `xml:",any"`
}

type scOptTagXML struct {
	XMLName  xml.Name
	Invert   string `xml:"invert,attr,omitempty"`
	Exponent string `xml:"exponent,attr,omitempty"`
}

type scModifiersXML struct {
	Items []scModifierItemXML `xml:"add"`
}

type scModifierItemXML struct {
	Input string `xml:"input,attr"`
}

type scActionMapXML struct {
	Name    string        `xml:"name,attr"`
	Actions []scActionXML `xml:"action"`
}

type scActionXML struct {
	Name    string        `xml:"name,attr"`
	Rebinds []scRebindXML `xml:"rebind"`
}

type scRebindXML struct {
	Input          string `xml:"input,attr"`
	MultiTap       int    `xml:"multiTap,attr,omitempty"`
	ActivationMode string `xml:"activationMode,attr,omitempty"`
}

// ExportSCXML serializes a Profile into Star Citizen's layout_<name>_exported.xml format.
func ExportSCXML(p *Profile) ([]byte, error) {
	if p == nil {
		return nil, fmt.Errorf("nil profile")
	}
	leftInst := p.LeftInstance
	rightInst := p.RightInstance
	if leftInst <= 0 {
		leftInst = 1
	}
	if rightInst <= 0 {
		rightInst = 2
	}
	leftProd := strings.TrimSpace(p.LeftProduct)
	if leftProd == "" {
		leftProd = DefaultLeftProduct
	}
	rightProd := strings.TrimSpace(p.RightProduct)
	if rightProd == "" {
		rightProd = DefaultRightProduct
	}

	doc := scActionMapsXML{
		Version:     "1",
		OptionsVer:  "2",
		RebindVer:   "2",
		ProfileName: p.Name,
		UIHeader: scUIHeaderXML{
			Label:       p.Name,
			Description: p.Description,
			Devices: scDevicesXML{
				Keyboard: []scDeviceInstXML{{Instance: 1}},
				Mouse:    []scDeviceInstXML{{Instance: 1}},
				Joystick: []scDeviceInstXML{{Instance: 1}, {Instance: 2}},
			},
			Categories: scCatsXML{
				Category: []scCatXML{
					{Label: "@ui_CCSpaceFlight"},
					{Label: "@ui_CCSeatGeneral"},
				},
			},
		},
	}

	// Build <deviceoptions> deadzones/saturation per physical stick
	leftDevOpts := scDeviceOptsXML{Name: leftProd}
	rightDevOpts := scDeviceOptsXML{Name: rightProd}
	leftCurveOpts := scOptionsXML{Type: "joystick", Instance: leftInst, Product: leftProd}
	rightCurveOpts := scOptionsXML{Type: "joystick", Instance: rightInst, Product: rightProd}

	axisKeys := make([]string, 0, len(p.Axes))
	for k := range p.Axes {
		axisKeys = append(axisKeys, k)
	}
	sort.Strings(axisKeys)

	for _, k := range axisKeys {
		ax := p.Axes[k]
		dz := fmt.Sprintf("%.2f", clampFloat(ax.Deadzone, 0, 0.5))
		sat := fmt.Sprintf("%.2f", clampFloat(ax.Saturation, 0.2, 1.0))
		devEntry := scDevOptEntry{Input: ax.Input, Deadzone: dz, Saturation: sat}

		var optEntry *scOptTagXML
		if ax.OptionKey != "" {
			inv := "0"
			if ax.Invert {
				inv = "1"
			}
			exp := fmt.Sprintf("%.2f", clampFloat(ax.Exponent, 1.0, 4.0))
			optEntry = &scOptTagXML{
				XMLName:  xml.Name{Local: ax.OptionKey},
				Invert:   inv,
				Exponent: exp,
			}
		}

		if ax.Stick == "left" {
			leftDevOpts.Options = append(leftDevOpts.Options, devEntry)
			if optEntry != nil {
				leftCurveOpts.Entries = append(leftCurveOpts.Entries, *optEntry)
			}
		} else if ax.Stick == "right" {
			rightDevOpts.Options = append(rightDevOpts.Options, devEntry)
			if optEntry != nil {
				rightCurveOpts.Entries = append(rightCurveOpts.Entries, *optEntry)
			}
		}
	}

	if len(leftDevOpts.Options) > 0 {
		doc.DeviceOptions = append(doc.DeviceOptions, leftDevOpts)
	}
	if len(rightDevOpts.Options) > 0 {
		doc.DeviceOptions = append(doc.DeviceOptions, rightDevOpts)
	}
	if leftInst < rightInst {
		doc.Options = append(doc.Options, leftCurveOpts, rightCurveOpts)
	} else {
		doc.Options = append(doc.Options, rightCurveOpts, leftCurveOpts)
	}

	// Group bindings by actionmap -> action
	byMap := make(map[string]map[string][]scRebindXML)
	for _, b := range p.Bindings {
		if b.ActionMap == "" || b.Action == "" || b.Input == "" {
			continue
		}
		inst := leftInst
		if b.Stick == "right" {
			inst = rightInst
		}
		fullInput := fmt.Sprintf("js%d_%s", inst, b.Input)
		if mod := strings.ToLower(strings.TrimSpace(b.Modifier)); mod != "" {
			fullInput = mod + "+" + fullInput
		}

		if byMap[b.ActionMap] == nil {
			byMap[b.ActionMap] = make(map[string][]scRebindXML)
		}
		byMap[b.ActionMap][b.Action] = append(byMap[b.ActionMap][b.Action], scRebindXML{
			Input:          fullInput,
			MultiTap:       b.MultiTap,
			ActivationMode: b.ActivationMode,
		})
	}

	mapNames := make([]string, 0, len(byMap))
	for m := range byMap {
		mapNames = append(mapNames, m)
	}
	sort.Strings(mapNames)

	for _, amName := range mapNames {
		am := scActionMapXML{Name: amName}
		actNames := make([]string, 0, len(byMap[amName]))
		for a := range byMap[amName] {
			actNames = append(actNames, a)
		}
		sort.Strings(actNames)
		for _, actName := range actNames {
			am.Actions = append(am.Actions, scActionXML{
				Name:    actName,
				Rebinds: byMap[amName][actName],
			})
		}
		doc.ActionMaps = append(doc.ActionMaps, am)
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", " ")
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("encode SC XML: %w", err)
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// ImportSCXML parses a Star Citizen layout_*_exported.xml file into a Profile.
func ImportSCXML(data []byte) (*Profile, error) {
	var doc scActionMapsXML
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse SC XML: %w", err)
	}

	p := BuildPreset("blank")
	if strings.TrimSpace(doc.ProfileName) != "" {
		p.Name = strings.TrimSpace(doc.ProfileName)
	} else if strings.TrimSpace(doc.UIHeader.Label) != "" {
		p.Name = strings.TrimSpace(doc.UIHeader.Label)
	}
	if strings.TrimSpace(doc.UIHeader.Description) != "" {
		p.Description = strings.TrimSpace(doc.UIHeader.Description)
	}

	// Infer which instance is left vs right from <options Product="..."> (handles DirectInput GUID suffixes like {0200231D-...})
	detectedLeft, detectedRight := 0, 0
	for _, opt := range doc.Options {
		if opt.Type != "joystick" {
			continue
		}
		side := detectStickSideFromProduct(opt.Product)
		if side == "left" {
			detectedLeft = opt.Instance
			if strings.TrimSpace(opt.Product) != "" {
				p.LeftProduct = strings.TrimSpace(opt.Product)
			}
		} else if side == "right" {
			detectedRight = opt.Instance
			if strings.TrimSpace(opt.Product) != "" {
				p.RightProduct = strings.TrimSpace(opt.Product)
			}
		}
	}

	// Fallback: infer Left vs Right from movement axes in XML when Product names aren't present
	// (e.g. strafe axes belong on Left OTA, pitch/yaw/roll belong on Right stick)
	if detectedLeft == 0 && detectedRight == 0 {
		instStrafeScore := map[int]int{}
		instRotScore := map[int]int{}
		for _, am := range doc.ActionMaps {
			for _, act := range am.Actions {
				for _, rb := range act.Rebinds {
					inst := extractJSInstance(rb.Input)
					if inst <= 0 {
						continue
					}
					switch act.Name {
					case "v_strafe_longitudinal", "v_strafe_lateral", "v_strafe_vertical":
						instStrafeScore[inst]++
					case "v_pitch", "v_yaw", "v_roll":
						instRotScore[inst]++
					}
				}
			}
		}
		if instRotScore[1] > instStrafeScore[1] && instStrafeScore[2] > instRotScore[2] {
			detectedRight = 1
			detectedLeft = 2
		} else if instStrafeScore[1] > instRotScore[1] && instRotScore[2] > instStrafeScore[2] {
			detectedLeft = 1
			detectedRight = 2
		}
	}

	if detectedLeft > 0 && detectedRight > 0 && detectedLeft != detectedRight {
		p.LeftInstance = detectedLeft
		p.RightInstance = detectedRight
	} else if detectedRight == 1 {
		p.RightInstance = 1
		p.LeftInstance = 2
	} else if detectedLeft == 2 {
		p.LeftInstance = 2
		p.RightInstance = 1
	} else {
		p.LeftInstance = 1
		p.RightInstance = 2
	}

	// Parse <deviceoptions> deadzones & saturation
	for _, dev := range doc.DeviceOptions {
		stick := detectStickSideFromProduct(dev.Name)
		if stick == "" {
			stick = "left"
		}
		for _, o := range dev.Options {
			key := stick + "." + o.Input
			ax, exists := p.Axes[key]
			if !exists {
				ax = AxisTuning{Stick: stick, Input: o.Input, Label: strings.ToUpper(stick + " " + o.Input), Saturation: 1.0, Exponent: 1.0}
			}
			if v, err := strconv.ParseFloat(o.Deadzone, 64); err == nil {
				ax.Deadzone = v
			}
			if v, err := strconv.ParseFloat(o.Saturation, 64); err == nil {
				ax.Saturation = v
			}
			p.Axes[key] = ax
		}
	}

	// Parse <options type="joystick"> curves & inversions
	for _, opt := range doc.Options {
		if opt.Type != "joystick" {
			continue
		}
		stick := "left"
		if opt.Instance == p.RightInstance {
			stick = "right"
		}
		for _, e := range opt.Entries {
			tag := e.XMLName.Local
			for k, ax := range p.Axes {
				if ax.Stick == stick && ax.OptionKey == tag {
					if v, err := strconv.ParseFloat(e.Exponent, 64); err == nil {
						ax.Exponent = v
					}
					if e.Invert == "1" || strings.EqualFold(e.Invert, "true") {
						ax.Invert = true
					} else if e.Invert == "0" || strings.EqualFold(e.Invert, "false") {
						ax.Invert = false
					}
					p.Axes[k] = ax
				}
			}
		}
	}

	// Parse <actionmap> rebinds
	for _, am := range doc.ActionMaps {
		for _, act := range am.Actions {
			for _, rb := range act.Rebinds {
				stick, input, mod, ok := parseSCJoystickInput(rb.Input, p.LeftInstance, p.RightInstance)
				if !ok {
					continue
				}
				b := makeBinding(stick, input, mod, am.Name, act.Name)
				b.MultiTap = rb.MultiTap
				b.ActivationMode = rb.ActivationMode
				p.Bindings = append(p.Bindings, b)
			}
		}
	}

	return p, nil
}

// parseSCJoystickInput parses strings like "js1_button5", "ralt+js2_hat1_up", "js2_rotz".
func parseSCJoystickInput(raw string, leftInst, rightInst int) (stick, input, modifier string, ok bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || !strings.Contains(s, "js") {
		return "", "", "", false
	}

	parts := strings.Split(s, "+")
	var jsPart string
	var mods []string
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "js") && strings.Contains(part, "_") {
			jsPart = part
		} else if part != "" {
			mods = append(mods, part)
		}
	}
	if jsPart == "" {
		return "", "", "", false
	}

	idx := strings.IndexByte(jsPart, '_')
	if idx <= 2 || idx+1 >= len(jsPart) {
		return "", "", "", false
	}
	instNum, err := strconv.Atoi(jsPart[2:idx])
	if err != nil {
		return "", "", "", false
	}
	input = jsPart[idx+1:]
	if input == "" {
		return "", "", "", false
	}

	if instNum == rightInst {
		stick = "right"
	} else if instNum == leftInst {
		stick = "left"
	} else if instNum == 2 {
		stick = "right"
	} else {
		stick = "left"
	}

	return stick, input, strings.Join(mods, "+"), true
}

func detectStickSideFromProduct(product string) string {
	low := strings.ToLower(strings.TrimSpace(product))
	if low == "" {
		return ""
	}
	// Match VKB Gladiator EVO DirectInput GUIDs (PID 0200 = Right, PID 0201 = Left, VID 231D)
	if strings.Contains(low, "0200231d") {
		return "right"
	}
	if strings.Contains(low, "0201231d") {
		return "left"
	}
	// Strip trailing DirectInput GUID "{...}" before checking name suffixes
	if idx := strings.IndexByte(low, '{'); idx >= 0 {
		low = strings.TrimSpace(low[:idx])
	}
	if strings.Contains(low, "left") || strings.Contains(low, "evo l") || strings.HasSuffix(low, " l") {
		return "left"
	}
	if strings.Contains(low, "right") || strings.Contains(low, "evo r") || strings.HasSuffix(low, " r") {
		return "right"
	}
	return ""
}

func extractJSInstance(raw string) int {
	s := strings.ToLower(strings.TrimSpace(raw))
	for _, part := range strings.Split(s, "+") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "js") {
			if idx := strings.IndexByte(part, '_'); idx > 2 {
				if n, err := strconv.Atoi(part[2:idx]); err == nil {
					return n
				}
			}
		}
	}
	return 0
}

func prettyActionName(action string) string {
	s := strings.TrimPrefix(action, "v_")
	s = strings.ReplaceAll(s, "_", " ")
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

func clampFloat(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// EvalResponseCurve computes Star Citizen's deadzone + saturation + power curve output for normalized input x in [-1, 1].
func EvalResponseCurve(x, deadzone, saturation, exponent float64, invert bool) float64 {
	if invert {
		x = -x
	}
	sign := 1.0
	if x < 0 {
		sign = -1.0
		x = -x
	}
	dz := clampFloat(deadzone, 0, 0.5)
	sat := clampFloat(saturation, 0.1, 1.0)
	exp := clampFloat(exponent, 1.0, 4.0)
	if x <= dz {
		return 0
	}
	if sat <= dz {
		return sign
	}
	norm := (x - dz) / (sat - dz)
	if norm > 1.0 {
		norm = 1.0
	}
	return sign * math.Pow(norm, exp)
}
