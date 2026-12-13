package main

import (
	"math"
	"sort"
	"strings"
)

// RSSignatureDef defines one Star Citizen 4.x base (1x) radar signature entry.
type RSSignatureDef struct {
	BaseRS      int     `json:"baseRs"`
	Name        string  `json:"name"`
	Category    string  `json:"category"` // "Salvage", "Gem", "Ore", "Asteroid", "Surface"
	Tier        string  `json:"tier"`     // S, A, B, C
	Material    string  `json:"material"` // matching UEX / mining material name when applicable
	ValuePerSCU float64 `json:"valuePerScu"`
	SCUPerNode  float64 `json:"scuPerNode"` // rough SCU yield per rock/panel/gem node for cluster estimate
	Notes       string  `json:"notes"`
}

// RSDecodeMatch represents a decoded match for a scanned RS value.
type RSDecodeMatch struct {
	BaseRS          int     `json:"baseRs"`
	Name            string  `json:"name"`
	Category        string  `json:"category"`
	Tier            string  `json:"tier"`
	Material        string  `json:"material,omitempty"`
	NodeCount       int     `json:"nodeCount"`
	ExpectedRS      int     `json:"expectedRs"`
	Delta           int     `json:"delta"`
	Exact           bool    `json:"exact"`
	ValuePerSCU     float64 `json:"valuePerScu"`
	PriceSource     string  `json:"priceSource"` // "UEX LIVE" or "REF 4.x"
	EstClusterSCU   float64 `json:"estClusterScu"`
	EstClusterValue float64 `json:"estClusterValue"`
	Notes           string  `json:"notes"`
}

// RSDecodeResponse is returned by GET /api/ops/decode-rs.
type RSDecodeResponse struct {
	InputRS int             `json:"inputRs"`
	Matches []RSDecodeMatch `json:"matches"`
}

// Built-in Star Citizen 4.x RS (Radar Signature) base values (1x node).
var defaultRSSignatures = []RSSignatureDef{
	// Salvage & Gemstones
	{BaseRS: 2000, Name: "Salvage Panels", Category: "Salvage", Tier: "S", Material: "Recycled Material Composite", ValuePerSCU: 13800, SCUPerNode: 1.8, Notes: "Structural hull panels — ~1.5–2 SCU RMC per panel"},
	{BaseRS: 620, Name: "ROC / Hand Gemstones", Category: "Gem", Tier: "A", Material: "Hadanite", ValuePerSCU: 275000, SCUPerNode: 0.08, Notes: "Hadanite / Aphorite / Dolivine / Janalite surface gems"},

	// SC 4.x Ore-Specific Signatures (1x base)
	{BaseRS: 3170, Name: "Quantainium", Category: "Ore", Tier: "S", Material: "Quantainium", ValuePerSCU: 24500, SCUPerNode: 6.0, Notes: "Volatile S-tier ore — 15m timer once extracted"},
	{BaseRS: 3185, Name: "Stileron", Category: "Ore", Tier: "S", Material: "Stileron", ValuePerSCU: 32000, SCUPerNode: 5.0, Notes: "Rare Pyro S-tier ore — high refinery value"},
	{BaseRS: 3200, Name: "Savrilium", Category: "Ore", Tier: "S", Material: "Savrilium", ValuePerSCU: 28000, SCUPerNode: 5.0, Notes: "Rare high-value 4.x ore"},
	{BaseRS: 3370, Name: "Ouratite", Category: "Ore", Tier: "A", Material: "Ouratite", ValuePerSCU: 14500, SCUPerNode: 6.0, Notes: "Uncommon 4.x ore deposit"},
	{BaseRS: 3385, Name: "Riccite", Category: "Ore", Tier: "S", Material: "Riccite", ValuePerSCU: 26000, SCUPerNode: 5.0, Notes: "Rare Pyro S-tier ore"},
	{BaseRS: 3540, Name: "Beryl", Category: "Ore", Tier: "B", Material: "Beryl", ValuePerSCU: 2800, SCUPerNode: 10.0, Notes: "Common bulk cargo ore"},
	{BaseRS: 3555, Name: "Taranite", Category: "Ore", Tier: "S", Material: "Taranite", ValuePerSCU: 11200, SCUPerNode: 7.5, Notes: "Stable S-tier ore — safe long hauls"},
	{BaseRS: 3570, Name: "Borase", Category: "Ore", Tier: "A", Material: "Borase", ValuePerSCU: 4100, SCUPerNode: 8.5, Notes: "Solid mid-tier refined ore"},
	{BaseRS: 3585, Name: "Gold", Category: "Ore", Tier: "A", Material: "Gold", ValuePerSCU: 7100, SCUPerNode: 7.5, Notes: "High-demand refined precious metal"},
	{BaseRS: 3600, Name: "Bexalite", Category: "Ore", Tier: "S", Material: "Bexalite", ValuePerSCU: 10100, SCUPerNode: 7.5, Notes: "Stable S-tier ore — top Stanton/Pyro target"},
	{BaseRS: 3825, Name: "Laranite", Category: "Ore", Tier: "B", Material: "Laranite", ValuePerSCU: 3400, SCUPerNode: 9.0, Notes: "Reliable mid-tier ore"},

	// Space Asteroid Deposit Types (Aaron Halo / Lagrange / Belts)
	{BaseRS: 1700, Name: "C-Type Asteroid", Category: "Asteroid", Tier: "B", Material: "Bexalite", ValuePerSCU: 10100, SCUPerNode: 6.0, Notes: "Carbonaceous asteroid cluster (Aaron Halo / belts)"},
	{BaseRS: 1720, Name: "S-Type Asteroid", Category: "Asteroid", Tier: "B", Material: "Gold", ValuePerSCU: 7100, SCUPerNode: 6.0, Notes: "Silicaceous asteroid cluster"},
	{BaseRS: 1750, Name: "P-Type Asteroid", Category: "Asteroid", Tier: "B", Material: "Laranite", ValuePerSCU: 3400, SCUPerNode: 6.0, Notes: "Primitive asteroid cluster"},
	{BaseRS: 1850, Name: "M-Type Asteroid", Category: "Asteroid", Tier: "A", Material: "Gold", ValuePerSCU: 7100, SCUPerNode: 6.5, Notes: "Metallic asteroid — strong Gold/Taranite/Bexalite odds"},
	{BaseRS: 1870, Name: "Q-Type Asteroid", Category: "Asteroid", Tier: "S", Material: "Quantainium", ValuePerSCU: 24500, SCUPerNode: 6.0, Notes: "High-priority Q-Type asteroid (Quantainium affinity)"},
	{BaseRS: 1900, Name: "E-Type Asteroid", Category: "Asteroid", Tier: "A", Material: "Taranite", ValuePerSCU: 11200, SCUPerNode: 6.5, Notes: "Enstatite asteroid — high rare-mineral affinity"},

	// Planetary / Moon Surface Deposit Types
	{BaseRS: 1730, Name: "Shale Deposit", Category: "Surface", Tier: "B", Material: "Gold", ValuePerSCU: 7100, SCUPerNode: 6.0, Notes: "Planetary surface deposit (Shale)"},
	{BaseRS: 1770, Name: "Felsic Deposit", Category: "Surface", Tier: "B", Material: "Taranite", ValuePerSCU: 11200, SCUPerNode: 6.0, Notes: "Planetary surface deposit (Felsic Igneous)"},
	{BaseRS: 1790, Name: "Obsidian Deposit", Category: "Surface", Tier: "A", Material: "Bexalite", ValuePerSCU: 10100, SCUPerNode: 6.5, Notes: "Planetary surface deposit — strong rare ore odds"},
	{BaseRS: 1820, Name: "Quartzite Deposit", Category: "Surface", Tier: "A", Material: "Bexalite", ValuePerSCU: 10100, SCUPerNode: 6.5, Notes: "Planetary surface deposit (Quartzite)"},
	{BaseRS: 1920, Name: "Granite Deposit", Category: "Surface", Tier: "A", Material: "Taranite", ValuePerSCU: 11200, SCUPerNode: 6.5, Notes: "Planetary surface deposit — good Taranite/Gold"},
	{BaseRS: 1950, Name: "Igneous Deposit", Category: "Surface", Tier: "B", Material: "Borase", ValuePerSCU: 4100, SCUPerNode: 6.5, Notes: "Planetary surface deposit (Igneous)"},
}

func tierRank(tier string) int {
	switch strings.ToUpper(tier) {
	case "S":
		return 0
	case "A":
		return 1
	case "B":
		return 2
	default:
		return 3
	}
}

func categoryPriority(cat string) int {
	switch cat {
	case "Salvage":
		return 0
	case "Ore":
		return 1
	case "Gem":
		return 2
	case "Asteroid":
		return 3
	case "Surface":
		return 4
	default:
		return 5
	}
}

func bestUEXSellPrice(uex *UEXClient, material string) (float64, bool) {
	if uex == nil || strings.TrimSpace(material) == "" {
		return 0, false
	}
	entries := uex.Entries(material, "all")
	best := 0.0
	for _, e := range entries {
		if e.PriceSell > best {
			best = e.PriceSell
		}
	}
	if best > 0 {
		return best, true
	}
	return 0, false
}

// GetRSSignatureTable returns the RS reference table enriched with live UEX prices where available.
func GetRSSignatureTable(uex *UEXClient) []RSSignatureDef {
	out := make([]RSSignatureDef, len(defaultRSSignatures))
	copy(out, defaultRSSignatures)
	for i := range out {
		if live, ok := bestUEXSellPrice(uex, out[i].Material); ok {
			out[i].ValuePerSCU = live
		}
	}
	return out
}

// DecodeRadarSignature decodes a Star Citizen scanner RS reading into exact (and fallback near) matches.
func DecodeRadarSignature(rs int, uex *UEXClient) RSDecodeResponse {
	resp := RSDecodeResponse{InputRS: rs, Matches: []RSDecodeMatch{}}
	if rs < 400 || rs > 250000 {
		return resp
	}

	var exactMatches []RSDecodeMatch
	var nearMatches []RSDecodeMatch

	for _, def := range defaultRSSignatures {
		if def.BaseRS <= 0 {
			continue
		}
		// Exact multiple check (1x to 30x)
		if rs%def.BaseRS == 0 {
			nodes := rs / def.BaseRS
			if nodes >= 1 && nodes <= 30 {
				exactMatches = append(exactMatches, buildRSMatch(def, nodes, 0, true, uex))
				continue
			}
		}

		// Near-match check (within ±1.5% or ±35 RS, max 20 nodes) for noisy/rounded scanner returns
		nodes := int(math.Round(float64(rs) / float64(def.BaseRS)))
		if nodes < 1 || nodes > 20 {
			continue
		}
		expected := nodes * def.BaseRS
		delta := rs - expected
		absDelta := delta
		if absDelta < 0 {
			absDelta = -absDelta
		}
		tol := int(math.Max(35, float64(expected)*0.015))
		if absDelta > 0 && absDelta <= tol {
			nearMatches = append(nearMatches, buildRSMatch(def, nodes, delta, false, uex))
		}
	}

	sortMatches := func(list []RSDecodeMatch) {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Exact != list[j].Exact {
				return list[i].Exact
			}
			ai, aj := list[i].Delta, list[j].Delta
			if ai < 0 {
				ai = -ai
			}
			if aj < 0 {
				aj = -aj
			}
			if ai != aj {
				return ai < aj
			}
			// Prefer realistic cluster sizes (1..12 nodes) over extreme multiples
			iSensible := list[i].NodeCount <= 12
			jSensible := list[j].NodeCount <= 12
			if iSensible != jSensible {
				return iSensible
			}
			ci, cj := categoryPriority(list[i].Category), categoryPriority(list[j].Category)
			if ci != cj {
				return ci < cj
			}
			ti, tj := tierRank(list[i].Tier), tierRank(list[j].Tier)
			if ti != tj {
				return ti < tj
			}
			return list[i].NodeCount < list[j].NodeCount
		})
	}

	if len(exactMatches) > 0 {
		sortMatches(exactMatches)
		resp.Matches = exactMatches
		return resp
	}

	sortMatches(nearMatches)
	if len(nearMatches) > 5 {
		nearMatches = nearMatches[:5]
	}
	resp.Matches = nearMatches
	return resp
}

func buildRSMatch(def RSSignatureDef, nodes, delta int, exact bool, uex *UEXClient) RSDecodeMatch {
	valPerSCU := def.ValuePerSCU
	src := "REF 4.x"
	if live, ok := bestUEXSellPrice(uex, def.Material); ok {
		valPerSCU = live
		src = "UEX LIVE"
	}
	estSCU := math.Round(def.SCUPerNode*float64(nodes)*10) / 10
	estVal := math.Round(estSCU * valPerSCU)
	return RSDecodeMatch{
		BaseRS:          def.BaseRS,
		Name:            def.Name,
		Category:        def.Category,
		Tier:            def.Tier,
		Material:        def.Material,
		NodeCount:       nodes,
		ExpectedRS:      def.BaseRS * nodes,
		Delta:           delta,
		Exact:           exact,
		ValuePerSCU:     valPerSCU,
		PriceSource:     src,
		EstClusterSCU:   estSCU,
		EstClusterValue: estVal,
		Notes:           def.Notes,
	}
}
