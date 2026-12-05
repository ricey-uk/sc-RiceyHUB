package main

// ControlDef describes a physical switch, hat direction, button, or axis on a VKB Gladiator NXT EVO SCG Premium.
type ControlDef struct {
	ID        string `json:"id"`        // Physical control ID e.g. "trig1", "a3_up", "axis_x"
	Input     string `json:"input"`     // SC input suffix e.g. "button1", "hat1_up", "x", "rotz"
	Label     string `json:"label"`     // Short display label e.g. "TRIG 1"
	Name      string `json:"name"`      // Full human name e.g. "Main Trigger — Stage 1"
	Group     string `json:"group"`     // triggers, buttons, a1, a3, a4, c1, base, axes
	Kind      string `json:"kind"`      // button, hat, axis
	ButtonNum int    `json:"buttonNum"` // 1-based VKB/SC button index (0 for hats/axes)
	AxisCode  string `json:"axisCode"`  // Linux ABS name for axes: x, y, z, rx, ry, rz, throttle, rudder
}

// SCActionDef describes a Star Citizen action in actionmaps.xml.
type SCActionDef struct {
	ActionMap string `json:"actionMap"`
	Action    string `json:"action"`
	Label     string `json:"label"`
	Category  string `json:"category"`
	Kind      string `json:"kind"` // "button", "axis", "both"
	Hint      string `json:"hint,omitempty"`
}

// VKBGladiatorEVOPremiumControls returns the canonical VKB Gladiator NXT EVO SCG Premium physical layout.
func VKBGladiatorEVOPremiumControls() []ControlDef {
	return []ControlDef{
		// Triggers
		{ID: "trig1", Input: "button1", Label: "TRIG 1", Name: "Main Trigger — Stage 1", Group: "triggers", Kind: "button", ButtonNum: 1},
		{ID: "trig2", Input: "button2", Label: "TRIG 2", Name: "Main Trigger — Stage 2 (Detent)", Group: "triggers", Kind: "button", ButtonNum: 2},
		{ID: "rf_push", Input: "button21", Label: "RF PUSH", Name: "Rapid-Fire Trigger — Push Up/Fwd", Group: "triggers", Kind: "button", ButtonNum: 21},
		{ID: "rf_pull", Input: "button22", Label: "RF PULL", Name: "Rapid-Fire Trigger — Pull Down", Group: "triggers", Kind: "button", ButtonNum: 22},

		// Core Grip Buttons
		{ID: "a2", Input: "button3", Label: "A2", Name: "A2 Red Thumb Button", Group: "buttons", Kind: "button", ButtonNum: 3},
		{ID: "b1", Input: "button4", Label: "B1", Name: "B1 Index Side Button", Group: "buttons", Kind: "button", ButtonNum: 4},
		{ID: "d1", Input: "button5", Label: "D1 PINKY", Name: "D1 Pinky Button (Ideal Shift/Modifier)", Group: "buttons", Kind: "button", ButtonNum: 5},

		// A1 Analog Ministick / POV Hat
		{ID: "a1_up", Input: "hat1_up", Label: "A1 UP", Name: "A1 Ministick POV — Up", Group: "a1", Kind: "hat"},
		{ID: "a1_right", Input: "hat1_right", Label: "A1 RIGHT", Name: "A1 Ministick POV — Right", Group: "a1", Kind: "hat"},
		{ID: "a1_down", Input: "hat1_down", Label: "A1 DOWN", Name: "A1 Ministick POV — Down", Group: "a1", Kind: "hat"},
		{ID: "a1_left", Input: "hat1_left", Label: "A1 LEFT", Name: "A1 Ministick POV — Left", Group: "a1", Kind: "hat"},
		{ID: "a1_push", Input: "button30", Label: "A1 PUSH", Name: "A1 Ministick Center Push (Long-Press: POV/Analog)", Group: "a1", Kind: "button", ButtonNum: 30},

		// A3 Center 4-Way + Push Hat
		{ID: "a3_up", Input: "button6", Label: "A3 UP", Name: "A3 Center Hat — Up", Group: "a3", Kind: "button", ButtonNum: 6},
		{ID: "a3_right", Input: "button7", Label: "A3 RIGHT", Name: "A3 Center Hat — Right", Group: "a3", Kind: "button", ButtonNum: 7},
		{ID: "a3_down", Input: "button8", Label: "A3 DOWN", Name: "A3 Center Hat — Down", Group: "a3", Kind: "button", ButtonNum: 8},
		{ID: "a3_left", Input: "button9", Label: "A3 LEFT", Name: "A3 Center Hat — Left", Group: "a3", Kind: "button", ButtonNum: 9},
		{ID: "a3_push", Input: "button10", Label: "A3 PUSH", Name: "A3 Center Hat — Push", Group: "a3", Kind: "button", ButtonNum: 10},

		// A4 Top-Outer 4-Way + Push Hat
		{ID: "a4_up", Input: "button11", Label: "A4 UP", Name: "A4 Outer Hat — Up", Group: "a4", Kind: "button", ButtonNum: 11},
		{ID: "a4_right", Input: "button12", Label: "A4 RIGHT", Name: "A4 Outer Hat — Right", Group: "a4", Kind: "button", ButtonNum: 12},
		{ID: "a4_down", Input: "button13", Label: "A4 DOWN", Name: "A4 Outer Hat — Down", Group: "a4", Kind: "button", ButtonNum: 13},
		{ID: "a4_left", Input: "button14", Label: "A4 LEFT", Name: "A4 Outer Hat — Left", Group: "a4", Kind: "button", ButtonNum: 14},
		{ID: "a4_push", Input: "button15", Label: "A4 PUSH", Name: "A4 Outer Hat — Push", Group: "a4", Kind: "button", ButtonNum: 15},

		// C1 Thumb 4-Way + Push Hat
		{ID: "c1_up", Input: "button16", Label: "C1 UP", Name: "C1 Thumb Hat — Up", Group: "c1", Kind: "button", ButtonNum: 16},
		{ID: "c1_right", Input: "button17", Label: "C1 RIGHT", Name: "C1 Thumb Hat — Right", Group: "c1", Kind: "button", ButtonNum: 17},
		{ID: "c1_down", Input: "button18", Label: "C1 DOWN", Name: "C1 Thumb Hat — Down", Group: "c1", Kind: "button", ButtonNum: 18},
		{ID: "c1_left", Input: "button19", Label: "C1 LEFT", Name: "C1 Thumb Hat — Left", Group: "c1", Kind: "button", ButtonNum: 19},
		{ID: "c1_push", Input: "button20", Label: "C1 PUSH", Name: "C1 Thumb Hat — Push", Group: "c1", Kind: "button", ButtonNum: 20},

		// EVO Base Controls (En1=23/24, Sw1=25/26, F1=27, F2=28, F3=29)
		{ID: "en1_up", Input: "button23", Label: "EN1 UP", Name: "Base Encoder En1 — Scroll Up", Group: "base", Kind: "button", ButtonNum: 23},
		{ID: "en1_down", Input: "button24", Label: "EN1 DN", Name: "Base Encoder En1 — Scroll Down", Group: "base", Kind: "button", ButtonNum: 24},
		{ID: "sw1_up", Input: "button25", Label: "SW1 UP", Name: "Base Rocker Sw1 — Up", Group: "base", Kind: "button", ButtonNum: 25},
		{ID: "sw1_down", Input: "button26", Label: "SW1 DN", Name: "Base Rocker Sw1 — Down", Group: "base", Kind: "button", ButtonNum: 26},
		{ID: "f1", Input: "button27", Label: "F1", Name: "Base Button F1 (Center)", Group: "base", Kind: "button", ButtonNum: 27},
		{ID: "f2", Input: "button28", Label: "F2", Name: "Base Button F2 (Left)", Group: "base", Kind: "button", ButtonNum: 28},
		{ID: "f3", Input: "button29", Label: "F3", Name: "Base Button F3 (Right)", Group: "base", Kind: "button", ButtonNum: 29},

		// Analog Axes
		{ID: "axis_x", Input: "x", Label: "STICK X", Name: "Main Stick X-Axis (Left / Right)", Group: "axes", Kind: "axis", AxisCode: "x"},
		{ID: "axis_y", Input: "y", Label: "STICK Y", Name: "Main Stick Y-Axis (Forward / Back)", Group: "axes", Kind: "axis", AxisCode: "y"},
		{ID: "axis_rotz", Input: "rotz", Label: "TWIST RZ", Name: "Stick Twist Axis (Z-Rotation)", Group: "axes", Kind: "axis", AxisCode: "rz"},
		{ID: "axis_z", Input: "z", Label: "THROTTLE", Name: "Base Mini-Throttle Wheel (Z)", Group: "axes", Kind: "axis", AxisCode: "z"},
		{ID: "axis_rotx", Input: "rotx", Label: "A1 MINI X", Name: "A1 Ministick Analog X-Axis", Group: "axes", Kind: "axis", AxisCode: "rx"},
		{ID: "axis_roty", Input: "roty", Label: "A1 MINI Y", Name: "A1 Ministick Analog Y-Axis", Group: "axes", Kind: "axis", AxisCode: "ry"},
	}
}

// StarCitizenActionCatalog returns the curated Star Citizen 4.x HOSAS action catalog.
func StarCitizenActionCatalog() []SCActionDef {
	return []SCActionDef{
		// Flight — Movement Axes
		{ActionMap: "spaceship_movement", Action: "v_pitch", Label: "Pitch", Category: "Flight — Movement", Kind: "axis", Hint: "Right Stick Y"},
		{ActionMap: "spaceship_movement", Action: "v_yaw", Label: "Yaw", Category: "Flight — Movement", Kind: "axis", Hint: "Right Stick X (Space) or Twist"},
		{ActionMap: "spaceship_movement", Action: "v_roll", Label: "Roll", Category: "Flight — Movement", Kind: "axis", Hint: "Right Stick Twist or X"},
		{ActionMap: "spaceship_movement", Action: "v_strafe_longitudinal", Label: "Strafe Forward / Back (Abs)", Category: "Flight — Movement", Kind: "axis", Hint: "Left Omni Throttle Y"},
		{ActionMap: "spaceship_movement", Action: "v_strafe_lateral", Label: "Strafe Left / Right (Abs)", Category: "Flight — Movement", Kind: "axis", Hint: "Left Stick X"},
		{ActionMap: "spaceship_movement", Action: "v_strafe_vertical", Label: "Strafe Up / Down (Abs)", Category: "Flight — Movement", Kind: "axis", Hint: "Left Stick Twist"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_speed_limiter_abs", Label: "Speed Limiter (Abs Axis)", Category: "Flight — Movement", Kind: "axis", Hint: "Left Base Throttle Wheel"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_throttle_set_abs", Label: "Throttle Forward (Abs)", Category: "Flight — Movement", Kind: "axis"},
		{ActionMap: "spaceship_movement", Action: "v_accel_range_abs", Label: "Acceleration Limiter (Abs)", Category: "Flight — Movement", Kind: "axis", Hint: "Right Base Throttle Wheel"},

		// Flight — Movement Buttons & IFCS
		{ActionMap: "spaceship_movement", Action: "v_boost", Label: "Boost / Afterburner", Category: "Flight — Movement", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_space_brake", Label: "Spacebrake", Category: "Flight — Movement", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_speed_limiter_up", Label: "Speed Limiter Increase", Category: "Flight — Movement", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_speed_limiter_down", Label: "Speed Limiter Decrease", Category: "Flight — Movement", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_speed_limiter_toggle", Label: "Speed Limiter Toggle", Category: "Flight — Movement", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_speed_limiter_reset_scm", Label: "Speed Limiter Reset to SCM", Category: "Flight — Movement", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_toggle_vector_decoupling", Label: "Coupled / Decoupled Toggle", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_toggle_cruise_control", Label: "Cruise Control Toggle", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_toggle_esp", Label: "ESP Toggle", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_ifcs_toggle_gsafe", Label: "G-Safe Toggle", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_target_match_vel", Label: "Match Target Velocity", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_toggle_landing_system", Label: "Landing Gear Toggle", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_autoland", Label: "Autoland (Hold)", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_toggle_vtol", Label: "VTOL Mode Toggle", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_transform_cycle", Label: "Ship Configuration / Wings", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_movement", Action: "v_atc_request", Label: "Request Landing (ATC)", Category: "Flight — IFCS & Modes", Kind: "button"},

		// Master Modes & Quantum
		{ActionMap: "spaceship_general", Action: "v_master_mode_cycle", Label: "Master Mode Cycle (SCM/NAV)", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_master_mode_set_scm", Label: "Set Master Mode: SCM", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_master_mode_set_nav", Label: "Set Master Mode: NAV", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_operator_mode_cycle_forward", Label: "Operator Mode Next (Guns/Missile/Scan)", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_operator_mode_cycle_back", Label: "Operator Mode Previous", Category: "Flight — IFCS & Modes", Kind: "button"},
		{ActionMap: "spaceship_quantum", Action: "v_toggle_qdrive_engagement", Label: "Quantum Engage / Spool", Category: "Flight — IFCS & Modes", Kind: "button"},

		// Weapons & Fire
		{ActionMap: "spaceship_weapons", Action: "v_attack_group1", Label: "Fire Weapon Group 1", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_weapons", Action: "v_attack_group2", Label: "Fire Weapon Group 2", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_weapons", Action: "v_attack_all", Label: "Fire All Weapon Groups", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_weapons", Action: "v_weapon_gimbal_mode_cycle_all", Label: "Cycle Gimbal Mode", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_weapons", Action: "v_weapon_staggered_fire_toggle", Label: "Toggle Staggered Fire", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_weapons", Action: "v_weapon_preset_next", Label: "Next Weapon Preset", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_weapons", Action: "v_weapon_preset_prev", Label: "Previous Weapon Preset", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_weapons", Action: "v_weapon_pip_toggle_lead_lag", Label: "Toggle Lead / Lag PIP", Category: "Weapons & Missiles", Kind: "button"},

		// Missiles
		{ActionMap: "spaceship_missiles", Action: "v_weapon_toggle_launch_missile", Label: "Launch Missile", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_missiles", Action: "v_weapon_cycle_missile_fwd", Label: "Cycle Missile Type", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_missiles", Action: "v_weapon_increase_max_missiles", Label: "Increase Missile Salvo", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_missiles", Action: "v_weapon_decrease_max_missiles", Label: "Decrease Missile Salvo", Category: "Weapons & Missiles", Kind: "button"},
		{ActionMap: "spaceship_missiles", Action: "v_weapon_reset_max_missiles", Label: "Reset Missile Salvo", Category: "Weapons & Missiles", Kind: "button"},

		// Targeting
		{ActionMap: "spaceship_targeting", Action: "v_target_lock_selected", Label: "Lock Target Under Reticle", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting", Action: "v_target_unlock_selected", Label: "Unlock Target", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting_advanced", Action: "v_target_cycle_hostile_fwd", Label: "Cycle Hostile Forward", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting_advanced", Action: "v_target_cycle_hostile_back", Label: "Cycle Hostile Back", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting_advanced", Action: "v_target_cycle_hostile_reset", Label: "Target Nearest Hostile", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting_advanced", Action: "v_target_cycle_attacker_fwd", Label: "Cycle Attackers Forward", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting_advanced", Action: "v_target_cycle_friendly_fwd", Label: "Cycle Friendly Forward", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting_advanced", Action: "v_target_cycle_all_fwd", Label: "Cycle All Targets Forward", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting_advanced", Action: "v_target_cycle_subitem_fwd", Label: "Cycle Sub-Target Forward", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting_advanced", Action: "v_target_cycle_subitem_reset", Label: "Reset Sub-Target", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting", Action: "v_target_pin_selected", Label: "Pin / Unpin Target", Category: "Targeting", Kind: "button"},
		{ActionMap: "spaceship_targeting", Action: "v_target_hail", Label: "Hail Target", Category: "Targeting", Kind: "button"},

		// Defensives — Countermeasures & Shields
		{ActionMap: "spaceship_defensive", Action: "v_weapon_countermeasure_decoy_launch", Label: "Launch Decoy", Category: "Defensives & Shields", Kind: "button"},
		{ActionMap: "spaceship_defensive", Action: "v_weapon_countermeasure_decoy_burst_increase", Label: "Increase Decoy Burst", Category: "Defensives & Shields", Kind: "button"},
		{ActionMap: "spaceship_defensive", Action: "v_weapon_countermeasure_decoy_burst_decrease", Label: "Decrease Decoy Burst", Category: "Defensives & Shields", Kind: "button"},
		{ActionMap: "spaceship_defensive", Action: "v_weapon_countermeasure_noise_launch", Label: "Launch Noise Field", Category: "Defensives & Shields", Kind: "button"},
		{ActionMap: "spaceship_defensive", Action: "v_shield_raise_level_forward", Label: "Shield Focus — Front", Category: "Defensives & Shields", Kind: "button"},
		{ActionMap: "spaceship_defensive", Action: "v_shield_raise_level_back", Label: "Shield Focus — Back", Category: "Defensives & Shields", Kind: "button"},
		{ActionMap: "spaceship_defensive", Action: "v_shield_raise_level_left", Label: "Shield Focus — Left", Category: "Defensives & Shields", Kind: "button"},
		{ActionMap: "spaceship_defensive", Action: "v_shield_raise_level_right", Label: "Shield Focus — Right", Category: "Defensives & Shields", Kind: "button"},
		{ActionMap: "spaceship_defensive", Action: "v_shield_reset_level", Label: "Shield Balance — Reset", Category: "Defensives & Shields", Kind: "button"},

		// Power & Ship Systems
		{ActionMap: "spaceship_power", Action: "v_power_toggle", Label: "Ship Power Toggle", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_power", Action: "v_power_toggle_thrusters", Label: "Engines Power Toggle", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_power", Action: "v_power_toggle_shields", Label: "Shields Power Toggle", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_power", Action: "v_power_toggle_weapons", Label: "Weapons Power Toggle", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_power", Action: "v_power_set_weapons_max", Label: "Power Max: Weapons", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_power", Action: "v_power_set_shields_max", Label: "Power Max: Shields", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_power", Action: "v_power_set_thrusters_max", Label: "Power Max: Engines", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_power", Action: "v_power_reset_assignments", Label: "Power Reset Balanced", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_flightready", Label: "Flight Ready", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_lights", Label: "Ship Headlights Toggle", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_doors_toggle_all", Label: "Open / Close All Doors", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_doors_lock_all", Label: "Lock / Unlock Doors", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_self_destruct", Label: "Self-Destruct", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "spaceship_general", Action: "v_eject", Label: "Eject", Category: "Power & Systems", Kind: "button"},
		{ActionMap: "seat_general", Action: "v_exit_seat", Label: "Exit Seat", Category: "Power & Systems", Kind: "button"},

		// Radar & Scanning
		{ActionMap: "spaceship_radar", Action: "v_invoke_ping", Label: "Radar Ping", Category: "Radar, Mining & Salvage", Kind: "button"},
		{ActionMap: "spaceship_scanning", Action: "v_scanning_trigger_scan", Label: "Trigger Active Scan", Category: "Radar, Mining & Salvage", Kind: "button"},
		{ActionMap: "spaceship_scanning", Action: "v_inc_scan_focus_level", Label: "Scan Angle Increase", Category: "Radar, Mining & Salvage", Kind: "button"},
		{ActionMap: "spaceship_scanning", Action: "v_dec_scan_focus_level", Label: "Scan Angle Decrease", Category: "Radar, Mining & Salvage", Kind: "button"},

		// Mining & Salvage
		{ActionMap: "spaceship_mining", Action: "v_toggle_mining_laser_fire", Label: "Mining Laser Toggle", Category: "Radar, Mining & Salvage", Kind: "button"},
		{ActionMap: "spaceship_mining", Action: "v_toggle_mining_laser_type", Label: "Mining Mode (Fracture/Extract)", Category: "Radar, Mining & Salvage", Kind: "button"},
		{ActionMap: "spaceship_mining", Action: "v_mining_throttle", Label: "Mining Laser Power (Axis)", Category: "Radar, Mining & Salvage", Kind: "axis"},
		{ActionMap: "spaceship_mining", Action: "v_mining_use_consumable1", Label: "Mining Module 1", Category: "Radar, Mining & Salvage", Kind: "button"},
		{ActionMap: "spaceship_mining", Action: "v_mining_use_consumable2", Label: "Mining Module 2", Category: "Radar, Mining & Salvage", Kind: "button"},
		{ActionMap: "spaceship_mining", Action: "v_mining_use_consumable3", Label: "Mining Module 3", Category: "Radar, Mining & Salvage", Kind: "button"},
		{ActionMap: "spaceship_salvage", Action: "v_salvage_toggle_fire_focused", Label: "Salvage Beam Toggle", Category: "Radar, Mining & Salvage", Kind: "button"},
		{ActionMap: "spaceship_salvage", Action: "v_salvage_toggle_gimbal_mode", Label: "Salvage Gimbal Mode", Category: "Radar, Mining & Salvage", Kind: "button"},

		// Camera & View
		{ActionMap: "spaceship_view", Action: "v_view_cycle_fwd", Label: "Cycle Camera View (F4)", Category: "Camera & View", Kind: "button"},
		{ActionMap: "spaceship_view", Action: "v_view_look_behind", Label: "Look Behind", Category: "Camera & View", Kind: "button"},
		{ActionMap: "spaceship_view", Action: "v_view_freelook_mode", Label: "Free Look Toggle", Category: "Camera & View", Kind: "button"},
		{ActionMap: "spaceship_view", Action: "v_view_dynamic_zoom_abs", Label: "Dynamic Zoom (Axis)", Category: "Camera & View", Kind: "axis"},
		{ActionMap: "spaceship_view", Action: "v_view_dynamic_zoom_in", Label: "Zoom In", Category: "Camera & View", Kind: "button"},
		{ActionMap: "spaceship_view", Action: "v_view_dynamic_zoom_out", Label: "Zoom Out", Category: "Camera & View", Kind: "button"},
		{ActionMap: "spaceship_view", Action: "v_view_pitch", Label: "Look Pitch (Axis)", Category: "Camera & View", Kind: "axis"},
		{ActionMap: "spaceship_view", Action: "v_view_yaw", Label: "Look Yaw (Axis)", Category: "Camera & View", Kind: "axis"},
	}
}

// FindActionDef looks up a known Star Citizen action by actionMap + action name.
func FindActionDef(actionMap, action string) (SCActionDef, bool) {
	for _, a := range StarCitizenActionCatalog() {
		if a.ActionMap == actionMap && a.Action == action {
			return a, true
		}
	}
	return SCActionDef{}, false
}
