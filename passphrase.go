package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc/metadata"
)

const (
	scPassphraseMaxBytes  = 128
	scPassphraseAttrName  = "GameTelemetryPassphrase"
	scPassphraseHelpLabel = "Options > Comms, FOIP, VR & Head Tracking"
)

// ValidateTelemetryPassphrase trims and validates a Star Citizen 5.0 telemetry passphrase.
// An empty trimmed string returns ("", nil).
func ValidateTelemetryPassphrase(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > scPassphraseMaxBytes {
		return "", fmt.Errorf("passphrase exceeds %d bytes", scPassphraseMaxBytes)
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < 0x20 || trimmed[i] > 0x7e {
			return "", errors.New("passphrase must contain only printable ASCII characters")
		}
	}
	return trimmed, nil
}

// ParsePassphraseXML extracts GameTelemetryPassphrase from a Star Citizen attributes.xml file.
func ParsePassphraseXML(xmlText string) (string, bool, error) {
	dec := xml.NewDecoder(strings.NewReader(xmlText))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "Attr" {
			continue
		}
		var nameVal, rawVal string
		hasVal := false
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "name":
				nameVal = attr.Value
			case "value":
				rawVal = attr.Value
				hasVal = true
			}
		}
		if nameVal != scPassphraseAttrName {
			continue
		}
		if !hasVal {
			return "", false, nil
		}
		pass, vErr := ValidateTelemetryPassphrase(rawVal)
		if vErr != nil {
			return "", false, vErr
		}
		if pass == "" {
			return "", false, nil
		}
		return pass, true, nil
	}
}

type profileCandidate struct {
	path    string
	modTime time.Time
}

func findChildFold(dir, target string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), target) {
			return filepath.Join(dir, entry.Name()), true
		}
	}
	return "", false
}

func collectProfileAttributesXML(root string) []profileCandidate {
	userDir, ok := findChildFold(root, "USER")
	if !ok {
		return nil
	}
	clientDir, ok := findChildFold(userDir, "Client")
	if !ok {
		return nil
	}
	clients, err := os.ReadDir(clientDir)
	if err != nil {
		return nil
	}
	var out []profileCandidate
	for _, c := range clients {
		if !c.IsDir() {
			continue
		}
		profilesDir, ok := findChildFold(filepath.Join(clientDir, c.Name()), "Profiles")
		if !ok {
			continue
		}
		defDir, ok := findChildFold(profilesDir, "default")
		if !ok {
			continue
		}
		attrPath, ok := findChildFold(defDir, "attributes.xml")
		if !ok {
			continue
		}
		st, err := os.Stat(attrPath)
		if err != nil || st.IsDir() {
			continue
		}
		out = append(out, profileCandidate{path: attrPath, modTime: st.ModTime()})
	}
	return out
}

// DiscoverTelemetryPassphrase resolves the Star Citizen 5.0 gRPC passphrase from an explicit
// flag/env value, an explicit -game-dir / SC_GAME_DIR path, or common Linux Wine/LUG prefixes.
func DiscoverTelemetryPassphrase(explicit, gameDir string) (passphrase string, source string, err error) {
	if strings.TrimSpace(explicit) != "" {
		pass, vErr := ValidateTelemetryPassphrase(explicit)
		if vErr != nil {
			return "", "flag/env", vErr
		}
		return pass, "flag/env", nil
	}

	var roots []string
	addRoot := func(p string) {
		p = filepath.Clean(p)
		if st, sErr := os.Stat(p); sErr != nil || !st.IsDir() {
			return
		}
		for _, existing := range roots {
			if existing == p {
				return
			}
		}
		roots = append(roots, p)
	}

	if gd := strings.TrimSpace(gameDir); gd != "" {
		if strings.HasPrefix(gd, "~/") {
			if home, hErr := os.UserHomeDir(); hErr == nil {
				gd = filepath.Join(home, gd[2:])
			}
		}
		addRoot(gd)
		for _, suffix := range []string{
			"LIVE", "PTU", "EPTU", "TECH-PREVIEW",
			"drive_c/Program Files/Roberts Space Industries/StarCitizen/LIVE",
			"drive_c/Program Files/Roberts Space Industries/StarCitizen/PTU",
			"drive_c/Program Files/Roberts Space Industries/StarCitizen/EPTU",
			"drive_c/Program Files/Roberts Space Industries/StarCitizen/TECH-PREVIEW",
		} {
			addRoot(filepath.Join(gd, suffix))
		}
	}

	if home, hErr := os.UserHomeDir(); hErr == nil {
		for _, rel := range []string{
			"Games/star-citizen/drive_c/Program Files/Roberts Space Industries/StarCitizen",
			"Games/StarCitizen/drive_c/Program Files/Roberts Space Industries/StarCitizen",
			"Games/rsi-launcher/drive_c/Program Files/Roberts Space Industries/StarCitizen",
			".wine/drive_c/Program Files/Roberts Space Industries/StarCitizen",
		} {
			base := filepath.Join(home, rel)
			for _, ch := range []string{"LIVE", "PTU", "EPTU", "TECH-PREVIEW"} {
				addRoot(filepath.Join(base, ch))
			}
		}
	}

	var candidates []profileCandidate
	for _, r := range roots {
		candidates = append(candidates, collectProfileAttributesXML(r)...)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].modTime.Equal(candidates[j].modTime) {
			return candidates[i].modTime.After(candidates[j].modTime)
		}
		return candidates[i].path < candidates[j].path
	})

	for _, cand := range candidates {
		raw, rErr := os.ReadFile(cand.path)
		if rErr != nil {
			continue
		}
		pass, found, pErr := ParsePassphraseXML(string(raw))
		if pErr != nil {
			continue
		}
		if found {
			return pass, cand.path, nil
		}
	}
	return "", "", nil
}

// withTelemetryAuth attaches Star Citizen 5.0's required Bearer passphrase metadata to an outgoing gRPC context.
func withTelemetryAuth(ctx context.Context, passphrase string) context.Context {
	if passphrase == "" {
		return ctx
	}
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+passphrase)
}
