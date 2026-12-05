package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// ProfileStore manages thread-safe access, JSON persistence, and ModifierBridge syncing.
type ProfileStore struct {
	mu      sync.RWMutex
	path    string
	profile *Profile
	bridge  *ModifierBridge
}

func NewProfileStore(path string, bridge *ModifierBridge) *ProfileStore {
	s := &ProfileStore{
		path:   path,
		bridge: bridge,
	}
	if p, err := loadProfileFile(path); err == nil && p != nil {
		s.profile = normalizeProfile(p)
	} else {
		s.profile = normalizeProfile(BuildPreset("vkb-ota-sc4"))
	}
	if bridge != nil {
		bridge.SetRules(s.profile.Modifiers)
	}
	return s
}

func (s *ProfileStore) Get() *Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneProfile(s.profile)
}

func (s *ProfileStore) Set(p *Profile) (*Profile, error) {
	norm := normalizeProfile(p)
	s.mu.Lock()
	s.profile = norm
	s.mu.Unlock()

	if s.bridge != nil {
		s.bridge.SetRules(norm.Modifiers)
	}
	if s.path != "" {
		if err := saveProfileFile(s.path, norm); err != nil {
			return cloneProfile(norm), err
		}
	}
	return cloneProfile(norm), nil
}

func (s *ProfileStore) SwapSticks() (*Profile, error) {
	s.mu.Lock()
	s.profile.SwapInstances()
	cp := cloneProfile(s.profile)
	s.mu.Unlock()

	if s.path != "" {
		if err := saveProfileFile(s.path, cp); err != nil {
			return cp, err
		}
	}
	return cp, nil
}

func normalizeProfile(p *Profile) *Profile {
	if p == nil {
		return BuildPreset("vkb-ota-sc4")
	}
	cp := cloneProfile(p)
	if strings.TrimSpace(cp.Name) == "" {
		cp.Name = "SC-RiceyJOY HOSAS"
	}
	if cp.LeftInstance <= 0 {
		cp.LeftInstance = 1
	}
	if cp.RightInstance <= 0 {
		cp.RightInstance = 2
	}
	if cp.LeftProduct == "" {
		cp.LeftProduct = DefaultLeftProduct
	}
	if cp.RightProduct == "" {
		cp.RightProduct = DefaultRightProduct
	}
	if cp.Axes == nil {
		cp.Axes = defaultAxesTuning()
	}
	if cp.Bindings == nil {
		cp.Bindings = []Binding{}
	}
	if cp.Modifiers == nil {
		cp.Modifiers = []ModifierRule{}
	}
	if cp.HardwareMap == nil {
		cp.HardwareMap = map[string]string{}
	}
	for i := range cp.Bindings {
		if cp.Bindings[i].ID == "" {
			b := cp.Bindings[i]
			cp.Bindings[i].ID = fmt.Sprintf("%s:%s:%s:%s:%s", b.Stick, b.Input, b.Modifier, b.ActionMap, b.Action)
		}
		if cp.Bindings[i].Label == "" {
			if def, ok := FindActionDef(cp.Bindings[i].ActionMap, cp.Bindings[i].Action); ok {
				cp.Bindings[i].Label = def.Label
			} else {
				cp.Bindings[i].Label = prettyActionName(cp.Bindings[i].Action)
			}
		}
	}
	return cp
}

func cloneProfile(p *Profile) *Profile {
	if p == nil {
		return nil
	}
	b, _ := json.Marshal(p)
	var out Profile
	_ = json.Unmarshal(b, &out)
	if out.HardwareMap == nil {
		out.HardwareMap = map[string]string{}
	}
	return &out
}

func loadProfileFile(path string) (*Profile, error) {
	if path == "" {
		return nil, os.ErrNotExist
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p Profile
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func saveProfileFile(path string, p *Profile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var nonAlnumRe = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// SCExportFilename returns Star Citizen's expected layout_<name>_exported.xml filename.
func SCExportFilename(profileName string) string {
	slug := strings.Trim(nonAlnumRe.ReplaceAllString(strings.TrimSpace(profileName), "_"), "_")
	if slug == "" {
		slug = "sc_riceyjoy"
	}
	return fmt.Sprintf("layout_%s_exported.xml", slug)
}
