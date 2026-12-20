package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	reTrailingEntityID = regexp.MustCompile(`[_-]\d{4,}$`)
	reTrailingASOPIdx  = regexp.MustCompile(`\s+-\s+\d{1,3}$`)
	reNonSlugChars     = regexp.MustCompile(`[^a-z0-9]+`)
)

// ShipSilhouetteCache resolves Star Citizen ship top-down silhouettes via the public
// FleetYards API (matching CIG's scIdentifier like "aegs_gladius" -> "aegs-gladius"
// and SC 5.0 localized display names like "4 Anvil F7A Hornet Mk II")
// and caches the transparent WebP renders locally on disk for instant offline reuse.
type ShipSilhouetteCache struct {
	cacheDir   string
	apiBase    string
	httpClient *http.Client

	mu       sync.Mutex
	inFlight map[string]chan struct{}
	missTTL  map[string]time.Time
	specMem  map[string]ShipSpec
}

// ShipSpec holds cargo SCU and role metadata for Auto-SCU trade sync & ship info cards.
type ShipSpec struct {
	HasVehicle   bool    `json:"hasVehicle"`
	DisplayName  string  `json:"displayName"`
	RawName      string  `json:"rawName,omitempty"`
	ClassName    string  `json:"className,omitempty"`
	Manufacturer string  `json:"manufacturer,omitempty"`
	Role         string  `json:"role,omitempty"`
	CargoSCU     int     `json:"cargoScu"`
	OreSCU       int     `json:"oreScu,omitempty"`
	SalvageSCU   int     `json:"salvageScu,omitempty"`
	Source       string  `json:"source"` // "FLEETYARDS", "BUILT-IN", "NONE"
	Length       float64 `json:"length,omitempty"`
	MinCrew      int     `json:"minCrew,omitempty"`
	MaxCrew      int     `json:"maxCrew,omitempty"`
}

func NewShipSilhouetteCache(cacheDir string) *ShipSilhouetteCache {
	return &ShipSilhouetteCache{
		cacheDir: cacheDir,
		apiBase:  "https://api.fleetyards.net/v1",
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		inFlight: make(map[string]chan struct{}),
		missTTL:  make(map[string]time.Time),
		specMem:  make(map[string]ShipSpec),
	}
}

type fyMediaItem struct {
	SmallURL  string `json:"smallUrl"`
	MediumURL string `json:"mediumUrl"`
	URL       string `json:"url"`
}

func (m *fyMediaItem) bestURL() string {
	if m == nil {
		return ""
	}
	if m.SmallURL != "" {
		return m.SmallURL
	}
	if m.MediumURL != "" {
		return m.MediumURL
	}
	return m.URL
}

type fyModel struct {
	Name                string  `json:"name"`
	RSIName             string  `json:"rsiName"`
	Slug                string  `json:"slug"`
	SCIdentifier        string  `json:"scIdentifier"`
	Cargo               float64 `json:"cargo"`
	Classification      string  `json:"classification"`
	ClassificationLabel string  `json:"classificationLabel"`
	Length              float64 `json:"length"`
	MinCrew             int     `json:"minCrew"`
	MaxCrew             int     `json:"maxCrew"`
	Crew                *struct {
		Value int    `json:"value"`
		Label string `json:"label"`
	} `json:"crew"`
	Metrics *struct {
		Cargo    float64 `json:"cargo"`
		MaxCargo float64 `json:"maxCargo"`
		Length   float64 `json:"length"`
	} `json:"metrics"`
	Manufacturer struct {
		Name      string `json:"name"`
		ShortName string `json:"shortName"`
		Code      string `json:"code"`
	} `json:"manufacturer"`
	Media struct {
		TopView       *fyMediaItem `json:"topView"`
		LandedTopView *fyMediaItem `json:"landedTopView"`
	} `json:"media"`
}

// shipLookupQuery captures normalized ship identification signals for FleetYards resolution.
type shipLookupQuery struct {
	cacheKey    string
	slugs       []string
	scID        string
	mfgCode     string
	modelTokens []string
	generation  string // normalized "mk-i".."mk-v" if explicitly requested
	searchTerms []string
}

type mfgAlias struct {
	prefix string // dash-slug form, ordered longest-first
	code   string // canonical FleetYards manufacturer code
}

var shipMfgAliases = []mfgAlias{
	{"musashi-industrial-and-starflight-concern", "misc"},
	{"roberts-space-industries", "rsi"},
	{"consolidated-outland", "cnou"},
	{"drake-interplanetary", "drak"},
	{"kruger-intergalactic", "krig"},
	{"tumbril-land-systems", "tmbl"},
	{"crusader-industries", "crus"},
	{"greycat-industrial", "grin"},
	{"musashi-industrial", "misc"},
	{"argo-astronautics", "argo"},
	{"gatac-manufacture", "gama"},
	{"origin-jumpworks", "orig"},
	{"anvil-aerospace", "anvl"},
	{"aegis-dynamics", "aegs"},
	{"grey-s-market", "grey"},
	{"greys-market", "grey"},
	{"crusader", "crus"},
	{"esperia", "espr"},
	{"greycat", "grin"},
	{"tumbril", "tmbl"},
	{"vanduul", "vncl"},
	{"kruger", "krig"},
	{"origin", "orig"},
	{"grey-s", "grey"},
	{"aegis", "aegs"},
	{"anvil", "anvl"},
	{"aopoa", "xnaa"},
	{"drake", "drak"},
	{"gatac", "gama"},
	{"greys", "grey"},
	{"mirai", "mrai"},
	{"aegs", "aegs"},
	{"anvl", "anvl"},
	{"aopo", "xnaa"},
	{"argo", "argo"},
	{"banu", "banu"},
	{"cnou", "cnou"},
	{"crus", "crus"},
	{"drak", "drak"},
	{"espr", "espr"},
	{"gama", "gama"},
	{"glsn", "grey"},
	{"grey", "grey"},
	{"grin", "grin"},
	{"krig", "krig"},
	{"mira", "mrai"},
	{"misc", "misc"},
	{"mrai", "mrai"},
	{"orig", "orig"},
	{"tmbl", "tmbl"},
	{"vncl", "vncl"},
	{"xian", "xnaa"},
	{"xnaa", "xnaa"},
	{"c-o", "cnou"},
	{"rsi", "rsi"},
}

// cigSCIDToSlug maps irregular CIG internal scIdentifiers whose internal codename
// diverges from their FleetYards slug, enabling instant single-request resolution.
var cigSCIDToSlug = map[string]string{
	"aegs_gladius_pir":                 "aegs-gladius-pirate-edition",
	"aegs_hammerhead_gs":               "aegs-hammerhead",
	"aegs_idris_m_pu":                  "aegs-idris-m",
	"aegs_vanguard":                    "aegs-vanguard-warden",
	"anvl_auxilia":                     "anvl-hm6-auxilia",
	"anvl_ballista":                    "anvl-hm6-ballista",
	"anvl_centurion":                   "anvl-hm6-centurion",
	"anvl_hornet_f7a_mk1":              "anvl-f7a-hornet-mk-i",
	"anvl_hornet_f7a_mk2":              "anvl-f7a-hornet-mk-ii",
	"anvl_hornet_f7c":                  "anvl-f7c-hornet-mk-i",
	"anvl_hornet_f7c_mk2":              "anvl-f7c-hornet-mk-ii",
	"anvl_hornet_f7c_wildfire":         "anvl-f7c-hornet-wildfire-mk-i",
	"anvl_hornet_f7cm":                 "anvl-f7c-m-super-hornet-mk-i",
	"anvl_hornet_f7cm_heartseeker":     "anvl-f7c-m-super-hornet-heartseeker-mk-i",
	"anvl_hornet_f7cm_mk2":             "anvl-f7c-m-super-hornet-mk-ii",
	"anvl_hornet_f7cr":                 "anvl-f7c-r-hornet-tracker-mk-i",
	"anvl_hornet_f7cr_mk2":             "anvl-f7c-r-hornet-tracker-mk-ii",
	"anvl_hornet_f7cs":                 "anvl-f7c-s-hornet-ghost-mk-i",
	"anvl_hornet_f7cs_mk2":             "anvl-f7c-s-hornet-ghost-mk-ii",
	"anvl_lightning_f8c":               "anvl-f8c-lightning",
	"anvl_lightning_f8c_exec":          "anvl-f8c-lightning-executive-edition",
	"anvl_spartan":                     "anvl-hm6-spartan",
	"argo_atls_geo_ikti_ntls":          "argo-atls-ikti-akuma",
	"argo_csv_cargo":                   "argo-csv-sm",
	"argo_mpuv":                        "argo-mpuv-cargo",
	"argo_mpuv_1t":                     "argo-mpuv",
	"argo_mpuv_transport":              "argo-mpuv-personnel",
	"crus_spirit_a1":                   "crus-a1-spirit",
	"crus_spirit_c1":                   "crus-c1-spirit",
	"crus_starfighter_inferno":         "crus-ares-inferno",
	"crus_starfighter_ion":             "crus-ares-ion",
	"crus_starlifter_a2":               "crus-a2-hercules",
	"crus_starlifter_c2":               "crus-c2-hercules",
	"crus_starlifter_m2":               "crus-m2-hercules",
	"crus_star_runner":                 "crus-mercury-star-runner",
	"drak_dragonfly":                   "drak-dragonfly-black",
	"drak_dragonfly_pink":              "drak-dragonfly-starkitten-edition",
	"drak_dragonfly_yellow":            "drak-dragonfly-yellowjacket",
	"glsn_basher":                      "grey-basher",
	"glsn_shiv":                        "grey-shiv",
	"krig_l21_wolf":                    "krig-l-21-wolf",
	"krig_l22_alphawolf":               "krig-l-22-alpha-wolf",
	"krig_p52_merlin":                  "krig-p-52-merlin",
	"krig_p72_archimedes":              "krig-p-72-archimedes",
	"krig_s65_stingray":                "krig-s-65-stingray",
	"misc_fury":                        "mrai-fury",
	"misc_fury_lx":                     "mrai-fury-lx",
	"misc_fury_miru":                   "mrai-fury-mx",
	"misc_raptor_cargo":                "misc-pelican",
	"misc_razor":                       "mrai-razor",
	"misc_razor_ex":                    "mrai-razor-ex",
	"misc_razor_lx":                    "mrai-razor-lx",
	"misc_reliant":                     "misc-reliant-kore",
	"orig_600i":                        "orig-600i-explorer",
	"orig_890jump":                     "orig-890-jump",
	"rsi_aurora_gs_cl":                 "rsi-aurora-mk-i-cl",
	"rsi_aurora_gs_es":                 "rsi-aurora-mk-i-es",
	"rsi_aurora_gs_ln":                 "rsi-aurora-mk-i-ln",
	"rsi_aurora_gs_lx":                 "rsi-aurora-mk-i-lx",
	"rsi_aurora_gs_mr":                 "rsi-aurora-mk-i-mr",
	"rsi_aurora_gs_se":                 "rsi-aurora-mk-i-se",
	"rsi_aurora_mk2":                   "rsi-aurora-mk-ii",
	"rsi_bengal_pu_ai_uee":             "rsi-bengal",
	"rsi_constellation_andromeda_gs":   "rsi-constellation-mk-iv-andromeda",
	"rsi_constellation_aquila_gs":      "rsi-constellation-mk-iv-aquila",
	"rsi_constellation_mk5_centaurus":  "rsi-constellation-mk-v-centaurus",
	"rsi_constellation_phoenix_gs":     "rsi-constellation-mk-iv-phoenix",
	"rsi_constellation_taurus_gs":      "rsi-constellation-mk-iv-taurus",
	"rsi_ursa_rover":                   "rsi-ursa",
	"rsi_ursa_rover_emerald":           "rsi-ursa-fortuna",
	"rsi_zeus_cl":                      "rsi-zeus-mk-ii-cl",
	"rsi_zeus_es":                      "rsi-zeus-mk-ii-es",
	"vncl_blade":                       "espr-blade",
	"vncl_glaive":                      "espr-glaive",
	"vncl_mauler":                      "vncl-mauler-destroyer",
	"vncl_stinger":                     "espr-stinger",
	"xian_nox":                         "xnaa-nox",
	"xian_nox_kue":                     "xnaa-nox-kue",
	"xian_scout":                       "xnaa-khartu-al",
	"xnaa_santokyai":                   "xnaa-san-tok-yai",
}

var shipDiacriticReplacer = strings.NewReplacer(
	"ā", "a", "á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a",
	"ē", "e", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"ī", "i", "í", "i", "ì", "i", "î", "i", "ï", "i",
	"ō", "o", "ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o",
	"ū", "u", "ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ñ", "n", "ç", "c", "ÿ", "y",
	"Ā", "a", "Á", "a", "À", "a", "Â", "a", "Ä", "a",
	"Ē", "e", "É", "e", "È", "e", "Ê", "e", "Ë", "e",
	"Ī", "i", "Í", "i", "Ì", "i", "Î", "i", "Ï", "i",
	"Ō", "o", "Ó", "o", "Ò", "o", "Ô", "o", "Ö", "o",
	"Ū", "u", "Ú", "u", "Ù", "u", "Û", "u", "Ü", "u",
)

func slugifyShipText(s string) string {
	s = strings.TrimSpace(s)
	s = reTrailingASOPIdx.ReplaceAllString(s, "")
	s = reTrailingEntityID.ReplaceAllString(s, "")
	s = shipDiacriticReplacer.Replace(strings.ToLower(s))
	return strings.Trim(reNonSlugChars.ReplaceAllString(s, "-"), "-")
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func detectMfgCodeFromSlug(slug string) (code string, rest string) {
	for _, a := range shipMfgAliases {
		if slug == a.prefix {
			return a.code, ""
		}
		if strings.HasPrefix(slug, a.prefix+"-") {
			return a.code, strings.TrimPrefix(slug, a.prefix+"-")
		}
	}
	return "", slug
}

// stripLeadingASOPNumber removes SC 5.0 ASOP/fleet prefix digits like "4-anvil-f7a-hornet-mk-ii"
// or "1-rsi-galaxy" without touching real numeric ship models like "890-jump" or "100i".
func stripLeadingASOPNumber(slug string) string {
	parts := strings.Split(slug, "-")
	if len(parts) < 2 || !isAllDigits(parts[0]) {
		return slug
	}
	rest := strings.Join(parts[1:], "-")
	if code, _ := detectMfgCodeFromSlug(rest); code != "" {
		return rest
	}
	// Strip 1-2 digit fleet index (e.g. "2-890-jump" -> "890-jump"), preserving 3-digit "890-jump".
	if len(parts[0]) <= 2 {
		return rest
	}
	return slug
}

func isCIGShipClass(raw string) bool {
	s := strings.TrimSpace(raw)
	if !strings.Contains(s, "_") {
		return false
	}
	slug := slugifyShipText(s)
	code, rest := detectMfgCodeFromSlug(slug)
	return code != "" && rest != ""
}

func normalizeRomanTokens(parts []string) ([]string, bool) {
	out := make([]string, 0, len(parts)+1)
	changed := false
	for _, p := range parts {
		switch p {
		case "mk1":
			out = append(out, "mk", "i")
			changed = true
		case "mk2":
			out = append(out, "mk", "ii")
			changed = true
		case "mk3":
			out = append(out, "mk", "iii")
			changed = true
		case "mk4":
			out = append(out, "mk", "iv")
			changed = true
		case "mk5":
			out = append(out, "mk", "v")
			changed = true
		case "1":
			if len(out) > 0 && out[len(out)-1] == "mk" {
				out = append(out, "i")
				changed = true
				continue
			}
			out = append(out, p)
		case "2":
			if len(out) > 0 && out[len(out)-1] == "mk" {
				out = append(out, "ii")
				changed = true
				continue
			}
			out = append(out, p)
		case "3":
			if len(out) > 0 && out[len(out)-1] == "mk" {
				out = append(out, "iii")
				changed = true
				continue
			}
			out = append(out, p)
		case "4":
			if len(out) > 0 && out[len(out)-1] == "mk" {
				out = append(out, "iv")
				changed = true
				continue
			}
			out = append(out, p)
		case "5":
			if len(out) > 0 && out[len(out)-1] == "mk" {
				out = append(out, "v")
				changed = true
				continue
			}
			out = append(out, p)
		default:
			out = append(out, p)
		}
	}
	return out, changed
}

// extractGeneration separates "mk i".."mk v" from model tokens.
func extractGeneration(tokens []string) (gen string, rest []string) {
	rest = make([]string, 0, len(tokens))
	for i := 0; i < len(tokens); i++ {
		if tokens[i] == "mk" && i+1 < len(tokens) {
			switch tokens[i+1] {
			case "i", "ii", "iii", "iv", "v":
				gen = "mk-" + tokens[i+1]
				i++
				continue
			}
		}
		rest = append(rest, tokens[i])
	}
	return gen, rest
}

func sameManufacturer(a, b string) bool {
	if a == "" || b == "" {
		return true
	}
	if a == b {
		return true
	}
	// Known CIG internal vs lore brand pairs.
	pair := a + ":" + b
	switch pair {
	case "misc:mrai", "mrai:misc",
		"vncl:espr", "espr:vncl",
		"glsn:grey", "grey:glsn":
		return true
	}
	return false
}

// buildShipLookup derives canonical cacheKey, ordered FleetYards slug candidates,
// exact scIdentifier, manufacturer code, normalized model tokens, and safe search terms.
func buildShipLookup(rawName, rawClass, rawMfg string) shipLookupQuery {
	var q shipLookupQuery

	addUnique := func(dst *[]string, val string) {
		val = strings.Trim(val, "- ")
		if val == "" {
			return
		}
		for _, existing := range *dst {
			if existing == val {
				return
			}
		}
		*dst = append(*dst, val)
	}

	// Determine manufacturer code from explicit rawMfg if present.
	if mfgSlug := slugifyShipText(rawMfg); mfgSlug != "" {
		if code, _ := detectMfgCodeFromSlug(mfgSlug); code != "" {
			q.mfgCode = code
		}
	}

	addFromSource := func(src string, isClass bool) (mfgCode, modelSlug string) {
		slug := slugifyShipText(src)
		if slug == "" {
			return "", ""
		}
		if !isClass {
			slug = stripLeadingASOPNumber(slug)
		}
		code, rest := detectMfgCodeFromSlug(slug)
		if code != "" && q.mfgCode == "" {
			q.mfgCode = code
		}
		effectiveCode := code
		if effectiveCode == "" {
			effectiveCode = q.mfgCode
		}
		if rest == "" {
			return effectiveCode, ""
		}

		// Expand CIG scIdentifier exact alias only for underscore CIG class identifiers
		// (so localized "Argo MPUV" resolves to argo-mpuv, while CIG class "ARGO_MPUV" resolves to argo-mpuv-cargo).
		if isClass {
			scCandidate := strings.ReplaceAll(slug, "-", "_")
			if mapped, ok := cigSCIDToSlug[scCandidate]; ok {
				addUnique(&q.slugs, mapped)
			}
		}

		parts := strings.Split(rest, "-")
		romanParts, hasRoman := normalizeRomanTokens(parts)
		romanSlug := strings.Join(romanParts, "-")

		// 1. Canonical FleetYards slug "<mfgCode>-<model>" (matches 256/256 FleetYards models!)
		if effectiveCode != "" {
			if hasRoman {
				addUnique(&q.slugs, effectiveCode+"-"+romanSlug)
			}
			addUnique(&q.slugs, effectiveCode+"-"+rest)
			// Cross-brand slugs for Mirai/MISC & Esperia/Vanduul
			if effectiveCode == "misc" {
				addUnique(&q.slugs, "mrai-"+romanSlug)
			} else if effectiveCode == "vncl" {
				addUnique(&q.slugs, "espr-"+romanSlug)
			}
		}

		// 2. Swapped model/variant ordering for CIG class names like "hornet-f7a-mk-ii" -> "f7a-hornet-mk-ii".
		if len(romanParts) >= 2 {
			swapped := append([]string{romanParts[1], romanParts[0]}, romanParts[2:]...)
			swappedSlug := strings.Join(swapped, "-")
			if effectiveCode != "" {
				addUnique(&q.slugs, effectiveCode+"-"+swappedSlug)
			}
			addUnique(&q.slugs, swappedSlug)
		}

		// 3. Bare model slugs (FleetYards 301-redirects unique bare slugs to "<mfg>-<slug>").
		if hasRoman {
			addUnique(&q.slugs, romanSlug)
		}
		addUnique(&q.slugs, rest)

		// 4. Safe model-only search terms (NEVER include manufacturer names!).
		addUnique(&q.searchTerms, strings.Join(romanParts, " "))
		if len(romanParts) >= 2 && isClass {
			swapped := append([]string{romanParts[1], romanParts[0]}, romanParts[2:]...)
			addUnique(&q.searchTerms, strings.Join(swapped, " "))
		}
		if hasRoman {
			addUnique(&q.searchTerms, strings.ReplaceAll(rest, "-", " "))
		}

		return effectiveCode, romanSlug
	}

	// Prefer CIG className for scIdentifier when it carries an underscore entity class (e.g. "ANVL_Hornet_F7A_Mk2").
	classIsCIG := isCIGShipClass(rawClass)
	nameIsCIG := isCIGShipClass(rawName)

	var primaryMfg, primaryModel string
	if classIsCIG {
		clsCleaned := reTrailingEntityID.ReplaceAllString(strings.TrimSpace(rawClass), "")
		q.scID = strings.ToLower(strings.ReplaceAll(clsCleaned, "-", "_"))
		primaryMfg, primaryModel = addFromSource(rawClass, true)
	}

	if strings.TrimSpace(rawName) != "" {
		if q.scID == "" && nameIsCIG {
			nameCleaned := reTrailingEntityID.ReplaceAllString(strings.TrimSpace(rawName), "")
			q.scID = strings.ToLower(strings.ReplaceAll(nameCleaned, "-", "_"))
		}
		nmMfg, nmModel := addFromSource(rawName, nameIsCIG)
		if primaryModel == "" {
			primaryMfg, primaryModel = nmMfg, nmModel
		}
	}

	if !classIsCIG && strings.TrimSpace(rawClass) != "" {
		clsSlug := slugifyShipText(rawClass)
		if clsSlug != "" && !isGenericRoleClass(clsSlug) {
			if primaryModel == "" {
				primaryMfg, primaryModel = addFromSource(rawClass, false)
			}
		}
	}

	// Extract model tokens and generation from the cleanest model slug (preferring localized name
	// when rawName is a real ship name and not a generic/custom string, or mapped CIG slug).
	tokenSource := primaryModel
	if mapped, ok := cigSCIDToSlug[q.scID]; ok {
		if _, mappedModel := detectMfgCodeFromSlug(mapped); mappedModel != "" {
			tokenSource = mappedModel
		}
	} else if !nameIsCIG && strings.TrimSpace(rawName) != "" {
		nmSlug := stripLeadingASOPNumber(slugifyShipText(rawName))
		if _, nmRest := detectMfgCodeFromSlug(nmSlug); nmRest != "" {
			romanParts, _ := normalizeRomanTokens(strings.Split(nmRest, "-"))
			tokenSource = strings.Join(romanParts, "-")
		}
	}

	if tokenSource != "" {
		rawTokens := expandCompoundTokens(strings.Split(tokenSource, "-"))
		q.generation, q.modelTokens = extractGeneration(rawTokens)

		// Add clean search terms without generation (e.g. "constellation andromeda" -> "andromeda", "constellation")
		// so FleetYards substring search finds "Constellation Mk IV Andromeda", "Aurora Mk I MR", "HM6 Ballista", etc.
		if len(q.modelTokens) >= 2 {
			addUnique(&q.searchTerms, strings.Join(q.modelTokens, " "))
		}
		// Pick distinctive chassis/variant tokens (longest first, skipping short/generic words).
		distinctive := distinctiveSearchTokens(q.modelTokens)
		for _, tok := range distinctive {
			addUnique(&q.searchTerms, tok)
		}
	}

	// Canonical cache key: prefer mapped FleetYards slug for CIG scIDs so localized names
	// ("4 Anvil F7A Hornet Mk II") and CIG class IDs ("ANVL_Hornet_F7A_Mk2") share one cache entry.
	switch {
	case q.scID != "":
		if mapped, ok := cigSCIDToSlug[q.scID]; ok {
			q.cacheKey = strings.ReplaceAll(mapped, "-", "_")
		} else {
			q.cacheKey = q.scID
		}
	case primaryMfg != "" && primaryModel != "":
		q.cacheKey = primaryMfg + "_" + strings.ReplaceAll(primaryModel, "-", "_")
	case primaryModel != "":
		q.cacheKey = strings.ReplaceAll(primaryModel, "-", "_")
	case len(q.slugs) > 0:
		q.cacheKey = strings.ReplaceAll(q.slugs[0], "-", "_")
	}

	return q
}

func isGenericRoleClass(clsSlug string) bool {
	for _, kw := range []string{"fighter", "freight", "combat", "transport", "explorer", "exploration", "industrial", "multi", "bomber", "gunship", "ground", "racing", "touring", "medical", "support", "starter", "corvette", "frigate", "destroyer", "carrier", "dropship", "interdiction", "stealth", "salvage", "mining", "snub"} {
		if strings.Contains(clsSlug, kw) {
			return true
		}
	}
	return false
}

func expandCompoundTokens(tokens []string) []string {
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		switch tok {
		case "f7cm":
			out = append(out, "f7c", "m")
		case "f7cr":
			out = append(out, "f7c", "r")
		case "f7cs":
			out = append(out, "f7c", "s")
		case "890jump":
			out = append(out, "890", "jump")
		case "santokyai":
			out = append(out, "san", "tok", "yai")
		case "alphawolf":
			out = append(out, "alpha", "wolf")
		case "p52":
			out = append(out, "p", "52")
		case "p72":
			out = append(out, "p", "72")
		case "l21":
			out = append(out, "l", "21")
		case "l22":
			out = append(out, "l", "22")
		case "s65":
			out = append(out, "s", "65")
		default:
			if tok != "" {
				out = append(out, tok)
			}
		}
	}
	return out
}

func isFillerQueryToken(tok string) bool {
	switch tok {
	case "rover", "ship", "vehicle", "edition", "class":
		return true
	}
	return false
}

func isGenericSearchToken(tok string) bool {
	if len(tok) < 3 {
		return true
	}
	switch tok {
	case "mk", "super", "star", "edition", "rover", "black", "red", "blue", "white", "gold",
		"steel", "cargo", "exec", "executive", "pirate", "heartseeker", "wildfire", "tracker",
		"ghost", "best", "show", "bis", "carbon", "talus", "medic", "medical", "combat",
		"fighter", "freight", "heavy", "light", "medium", "alpha", "beta", "gamma", "delta",
		"max", "dur", "mis", "sen", "tana", "mako", "kore", "touring", "explorer", "jump",
		"runner", "force", "base", "compact", "personnel", "transport", "utility", "geo":
		return true
	}
	return false
}

// distinctiveSearchTokens returns up to 3 high-signal chassis/variant tokens for fallback
// FleetYards substring search, never including manufacturer names or generic words.
func distinctiveSearchTokens(tokens []string) []string {
	var out []string
	add := func(tok string) {
		for _, e := range out {
			if e == tok {
				return
			}
		}
		out = append(out, tok)
	}
	// Prefer longer tokens first (e.g. "andromeda" before "constellation", "hornet", "ballista", "zeus").
	for pass := 0; pass < 2; pass++ {
		for _, tok := range tokens {
			if isGenericSearchToken(tok) {
				continue
			}
			if _, rest := detectMfgCodeFromSlug(tok); rest == "" {
				// Never search by a bare manufacturer name!
				continue
			}
			if pass == 0 && len(tok) >= 5 {
				add(tok)
			} else if pass == 1 && len(tok) >= 3 {
				add(tok)
			}
			if len(out) >= 3 {
				return out
			}
		}
	}
	// Allow 3-4 char alphanumeric model codes like "600i", "400i", "300i", "100i", "roc", "stv", "ptv", "mtc", "nox", "csv", "mpuv".
	if len(out) == 0 {
		for _, tok := range tokens {
			if len(tok) >= 3 && !isFillerQueryToken(tok) {
				if _, rest := detectMfgCodeFromSlug(tok); rest == "" {
					continue
				}
				add(tok)
				if len(out) >= 2 {
					return out
				}
			}
		}
	}
	return out
}

// buildShipCandidates is preserved for backward compatibility and tests.
func buildShipCandidates(rawName, rawClass string) (slugs []string, scID string, searchTerms []string) {
	q := buildShipLookup(rawName, rawClass, "")
	return q.slugs, q.scID, q.searchTerms
}

// scoreShipModel strictly evaluates whether a FleetYards model matches the requested ship.
// Returns -1 when the candidate does NOT match (preventing wrong-ship fallbacks like Anvil Arrow).
func scoreShipModel(m *fyModel, q shipLookupQuery) int {
	if m == nil {
		return -1
	}
	if m.Media.TopView.bestURL() == "" && m.Media.LandedTopView.bestURL() == "" {
		return -1
	}

	// 1. Exact CIG scIdentifier match is authoritative.
	if q.scID != "" && m.SCIdentifier != "" && strings.EqualFold(m.SCIdentifier, q.scID) {
		return 1000
	}

	// 2. Exact slug match against any generated candidate slug.
	mSlug := strings.ToLower(strings.TrimSpace(m.Slug))
	for _, s := range q.slugs {
		if mSlug != "" && mSlug == s {
			return 950
		}
	}

	// 3. Manufacturer guard (allow CIG cross-brand pairs like MISC<->Mirai, VNCL<->Esperia).
	itemMfg := strings.ToLower(strings.TrimSpace(m.Manufacturer.Code))
	if itemMfg == "" && mSlug != "" {
		itemMfg, _ = detectMfgCodeFromSlug(mSlug)
	}
	if q.mfgCode != "" && itemMfg != "" && !sameManufacturer(q.mfgCode, itemMfg) {
		return -1
	}

	// Build candidate token set from model slug (without mfg prefix), name, and rsiName.
	itemSlugModel := mSlug
	if _, rest := detectMfgCodeFromSlug(mSlug); rest != "" {
		itemSlugModel = rest
	}
	itemRawTokens := expandCompoundTokens(strings.Split(itemSlugModel, "-"))
	itemGen, itemTokens := extractGeneration(itemRawTokens)

	// Merge rsiName tokens (e.g. "Mercury" for "Mercury Star Runner") into matching set.
	itemTokenSet := make(map[string]bool, len(itemTokens)+4)
	for _, t := range itemTokens {
		itemTokenSet[t] = true
	}
	if rsiSlug := slugifyShipText(m.RSIName); rsiSlug != "" {
		_, rsiToks := extractGeneration(expandCompoundTokens(strings.Split(rsiSlug, "-")))
		for _, t := range rsiToks {
			itemTokenSet[t] = true
		}
	}

	// 4. Generation check: explicit Mk I / Mk II / Mk III / Mk IV / Mk V MUST match exactly.
	if q.generation != "" && itemGen != q.generation {
		return -1
	}

	// 5. Strict token coverage: EVERY non-filler query token must exist in the candidate.
	reqCount := 0
	for _, qt := range q.modelTokens {
		if isFillerQueryToken(qt) {
			continue
		}
		reqCount++
		if !itemTokenSet[qt] {
			return -1
		}
	}
	if reqCount == 0 {
		return -1
	}

	// Score matched candidate: prefer exact token count, standard edition, and Mk I when gen omitted.
	score := 500 + reqCount*30
	if q.mfgCode != "" && itemMfg == q.mfgCode {
		score += 20
	}

	querySet := make(map[string]bool, len(q.modelTokens))
	for _, qt := range q.modelTokens {
		querySet[qt] = true
	}

	extraPenalty := 0
	for _, it := range itemTokens {
		if querySet[it] {
			continue
		}
		// Special/limited editions are penalized unless the query explicitly asked for them.
		switch it {
		case "pirate", "executive", "starkitten", "heartseeker", "wildfire", "fortuna",
			"emerald", "yellowjacket", "best", "show", "bis", "carbon", "talus", "akuma", "edition":
			extraPenalty += 35
		case "hm6":
			// FleetYards prefixes Ballista/Spartan/Centurion/Auxilia with "HM6".
			extraPenalty += 2
		default:
			extraPenalty += 15
		}
	}
	score -= extraPenalty

	// When query omitted generation, slightly prefer Mk I over Mk II so "F7C Hornet" -> "F7C Hornet Mk I".
	if q.generation == "" && itemGen != "" {
		switch itemGen {
		case "mk-i":
			score += 12
		case "mk-iv":
			score += 8
		case "mk-ii":
			score += 4
		}
	}

	return score
}

// ServeHTTP handles GET /api/ship-image?name=<ship>&class=<class>&mfg=<mfg>&mode=flight|landed
func (c *ShipSilhouetteCache) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawName := strings.TrimSpace(r.URL.Query().Get("name"))
	rawClass := strings.TrimSpace(r.URL.Query().Get("class"))
	rawMfg := strings.TrimSpace(r.URL.Query().Get("mfg"))
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode != "landed" {
		mode = "flight"
	}

	if rawName == "" && rawClass == "" {
		http.Error(w, "missing ship name", http.StatusBadRequest)
		return
	}

	q := buildShipLookup(rawName, rawClass, rawMfg)
	if q.cacheKey == "" || len(q.slugs) == 0 {
		http.NotFound(w, r)
		return
	}
	cacheKey := q.cacheKey + "_" + mode

	// Fast path: check disk cache first.
	if data, ok := c.readCache(cacheKey); ok {
		serveWebP(w, data)
		return
	}

	// Check negative-cache TTL so missing/unreleased ships don't spam upstream.
	c.mu.Lock()
	if until, ok := c.missTTL[cacheKey]; ok && time.Now().Before(until) {
		c.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	// Deduplicate concurrent fetches for the same ship.
	if ch, busy := c.inFlight[cacheKey]; busy {
		c.mu.Unlock()
		select {
		case <-ch:
		case <-r.Context().Done():
			return
		}
		if data, ok := c.readCache(cacheKey); ok {
			serveWebP(w, data)
			return
		}
		http.NotFound(w, r)
		return
	}
	doneCh := make(chan struct{})
	c.inFlight[cacheKey] = doneCh
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.inFlight, cacheKey)
		close(doneCh)
		c.mu.Unlock()
	}()

	data, err := c.fetchAndCache(r.Context(), cacheKey, q, mode)
	if err != nil {
		log.Printf("Ship silhouette lookup miss for %q (class=%q mfg=%q mode=%s): %v", rawName, rawClass, rawMfg, mode, err)
		c.mu.Lock()
		c.missTTL[cacheKey] = time.Now().Add(10 * time.Minute)
		c.mu.Unlock()
		http.NotFound(w, r)
		return
	}

	serveWebP(w, data)
}

func serveWebP(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (c *ShipSilhouetteCache) cachePath(cacheKey string) string {
	safe := reNonSlugChars.ReplaceAllString(strings.ToLower(cacheKey), "_")
	return filepath.Join(c.cacheDir, safe+".webp")
}

func (c *ShipSilhouetteCache) readCache(cacheKey string) ([]byte, bool) {
	if c.cacheDir == "" {
		return nil, false
	}
	b, err := os.ReadFile(c.cachePath(cacheKey))
	if err != nil || len(b) == 0 {
		return nil, false
	}
	return b, true
}

func (c *ShipSilhouetteCache) writeCache(cacheKey string, data []byte) {
	if c.cacheDir == "" || len(data) == 0 {
		return
	}
	if err := os.MkdirAll(c.cacheDir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(c.cachePath(cacheKey), data, 0o644)
}

func (c *ShipSilhouetteCache) fetchAndCache(
	ctx context.Context,
	cacheKey string,
	q shipLookupQuery,
	mode string,
) ([]byte, error) {
	model, err := c.resolveModel(ctx, q)
	if err != nil {
		return nil, err
	}

	var imgURL string
	if mode == "landed" {
		imgURL = model.Media.LandedTopView.bestURL()
	}
	if imgURL == "" {
		imgURL = model.Media.TopView.bestURL()
	}
	if imgURL == "" {
		return nil, fmt.Errorf("model %q has no topView media", model.Slug)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "sc-ricey-mfd/1.0")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image download HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty image body")
	}

	c.writeCache(cacheKey, data)
	c.writeSpecCache(q.cacheKey, modelToSpec(model, "", ""))
	log.Printf("Cached ship silhouette %q [%s] (%s) -> %s (%d bytes)", model.Name, model.Slug, mode, c.cachePath(cacheKey), len(data))
	return data, nil
}

func modelToSpec(m *fyModel, rawName, rawClass string) ShipSpec {
	role := strings.TrimSpace(m.ClassificationLabel)
	if role == "" {
		role = strings.TrimSpace(m.Classification)
	}
	cargo := m.Cargo
	if m.Metrics != nil && m.Metrics.Cargo > 0 {
		cargo = m.Metrics.Cargo
	}
	length := m.Length
	if m.Metrics != nil && m.Metrics.Length > 0 {
		length = m.Metrics.Length
	}
	minCrew := m.MinCrew
	maxCrew := m.MaxCrew
	if minCrew == 0 && m.Crew != nil && m.Crew.Value > 0 {
		minCrew = m.Crew.Value
		if maxCrew == 0 {
			maxCrew = m.Crew.Value
		}
	}
	return ShipSpec{
		HasVehicle:   true,
		DisplayName:  strings.ToUpper(strings.TrimSpace(m.Name)),
		RawName:      rawName,
		ClassName:    rawClass,
		Manufacturer: strings.TrimSpace(m.Manufacturer.Name),
		Role:         role,
		CargoSCU:     int(cargo + 0.5),
		Source:       "FLEETYARDS",
		Length:       length,
		MinCrew:      minCrew,
		MaxCrew:      maxCrew,
	}
}

func (c *ShipSilhouetteCache) specCachePath(slugKey string) string {
	safe := reNonSlugChars.ReplaceAllString(strings.ToLower(slugKey), "_")
	return filepath.Join(c.cacheDir, safe+"_spec.json")
}

func (c *ShipSilhouetteCache) readSpecCache(slugKey string) (ShipSpec, bool) {
	c.mu.Lock()
	if s, ok := c.specMem[slugKey]; ok {
		c.mu.Unlock()
		return s, true
	}
	c.mu.Unlock()
	if c.cacheDir == "" {
		return ShipSpec{}, false
	}
	b, err := os.ReadFile(c.specCachePath(slugKey))
	if err != nil || len(b) == 0 {
		return ShipSpec{}, false
	}
	var s ShipSpec
	if err := json.Unmarshal(b, &s); err != nil {
		return ShipSpec{}, false
	}
	c.mu.Lock()
	c.specMem[slugKey] = s
	c.mu.Unlock()
	return s, true
}

func (c *ShipSilhouetteCache) writeSpecCache(slugKey string, spec ShipSpec) {
	c.mu.Lock()
	c.specMem[slugKey] = spec
	c.mu.Unlock()
	if c.cacheDir == "" {
		return
	}
	if err := os.MkdirAll(c.cacheDir, 0o755); err != nil {
		return
	}
	if b, err := json.Marshal(spec); err == nil {
		_ = os.WriteFile(c.specCachePath(slugKey), b, 0o644)
	}
}

// Built-in Star Citizen cargo/ore/salvage capacity table for instant offline & mock Auto-SCU sync.
type builtInShipEntry struct {
	tokens     []string
	role       string
	cargoSCU   int
	oreSCU     int
	salvageSCU int
}

var builtInShipSpecs = []builtInShipEntry{
	// Freight & Multi-Role Haulers
	{tokens: []string{"hull", "c"}, role: "Heavy Freight", cargoSCU: 4608},
	{tokens: []string{"hull", "a"}, role: "Light Freight", cargoSCU: 64},
	{tokens: []string{"c2", "hercules"}, role: "Heavy Freight", cargoSCU: 696},
	{tokens: []string{"starlifter", "c2"}, role: "Heavy Freight", cargoSCU: 696},
	{tokens: []string{"m2", "hercules"}, role: "Military Transport", cargoSCU: 522},
	{tokens: []string{"starlifter", "m2"}, role: "Military Transport", cargoSCU: 522},
	{tokens: []string{"a2", "hercules"}, role: "Heavy Bomber", cargoSCU: 216},
	{tokens: []string{"starlifter", "a2"}, role: "Heavy Bomber", cargoSCU: 216},
	{tokens: []string{"caterpillar"}, role: "Heavy Freight", cargoSCU: 576},
	{tokens: []string{"carrack"}, role: "Expedition", cargoSCU: 456},
	{tokens: []string{"890", "jump"}, role: "Luxury Touring", cargoSCU: 388},
	{tokens: []string{"starlancer", "max"}, role: "Heavy Freight", cargoSCU: 224},
	{tokens: []string{"starlancer", "tac"}, role: "Gunship", cargoSCU: 96},
	{tokens: []string{"constellation", "taurus"}, role: "Medium Freight", cargoSCU: 174},
	{tokens: []string{"constellation", "andromeda"}, role: "Gunship / Freight", cargoSCU: 96},
	{tokens: []string{"constellation", "aquila"}, role: "Exploration", cargoSCU: 96},
	{tokens: []string{"constellation", "phoenix"}, role: "Luxury Touring", cargoSCU: 80},
	{tokens: []string{"zeus", "cl"}, role: "Medium Freight", cargoSCU: 128},
	{tokens: []string{"zeus", "es"}, role: "Exploration", cargoSCU: 32},
	{tokens: []string{"freelancer", "max"}, role: "Medium Freight", cargoSCU: 120},
	{tokens: []string{"freelancer", "dur"}, role: "Exploration", cargoSCU: 36},
	{tokens: []string{"freelancer", "mis"}, role: "Gunship", cargoSCU: 36},
	{tokens: []string{"freelancer"}, role: "Medium Freight", cargoSCU: 66},
	{tokens: []string{"mercury"}, role: "Data / Freight", cargoSCU: 114},
	{tokens: []string{"star", "runner"}, role: "Data / Freight", cargoSCU: 114},
	{tokens: []string{"raft"}, role: "Medium Freight", cargoSCU: 96},
	{tokens: []string{"corsair"}, role: "Exploration", cargoSCU: 72},
	{tokens: []string{"galaxy"}, role: "Modular Multi-Role", cargoSCU: 64},
	{tokens: []string{"c1", "spirit"}, role: "Medium Freight", cargoSCU: 64},
	{tokens: []string{"spirit", "c1"}, role: "Medium Freight", cargoSCU: 64},
	{tokens: []string{"a1", "spirit"}, role: "Medium Bomber", cargoSCU: 0},
	{tokens: []string{"cutlass", "black"}, role: "Medium Fighter / Freight", cargoSCU: 46},
	{tokens: []string{"cutlass", "red"}, role: "Medical", cargoSCU: 12},
	{tokens: []string{"cutlass", "blue"}, role: "Interdiction", cargoSCU: 12},
	{tokens: []string{"cutlass", "steel"}, role: "Dropship", cargoSCU: 0},
	{tokens: []string{"400i"}, role: "Touring", cargoSCU: 42},
	{tokens: []string{"600i"}, role: "Exploration", cargoSCU: 40},
	{tokens: []string{"valkyrie"}, role: "Dropship", cargoSCU: 30},
	{tokens: []string{"nomad"}, role: "Light Freight", cargoSCU: 24},
	{tokens: []string{"315p"}, role: "Pathfinder", cargoSCU: 12},
	{tokens: []string{"300i"}, role: "Touring", cargoSCU: 8},
	{tokens: []string{"avenger", "titan"}, role: "Light Freight", cargoSCU: 8},
	{tokens: []string{"intrepid"}, role: "Starter / Light Freight", cargoSCU: 8},
	{tokens: []string{"cutter", "rambler"}, role: "Starter", cargoSCU: 2},
	{tokens: []string{"cutter"}, role: "Starter", cargoSCU: 4},
	{tokens: []string{"syulen"}, role: "Starter", cargoSCU: 6},
	{tokens: []string{"c8x", "pisces"}, role: "Snub / Pathfinder", cargoSCU: 4},
	{tokens: []string{"c8r", "pisces"}, role: "Medical Snub", cargoSCU: 0},
	{tokens: []string{"aurora", "cl"}, role: "Light Freight", cargoSCU: 6},
	{tokens: []string{"aurora"}, role: "Starter", cargoSCU: 3},
	{tokens: []string{"mustang", "alpha"}, role: "Starter", cargoSCU: 4},

	// Mining & Salvage Industrial Vessels
	{tokens: []string{"reclaimer"}, role: "Heavy Salvage", cargoSCU: 420, salvageSCU: 420},
	{tokens: []string{"mole"}, role: "Medium Mining", cargoSCU: 96, oreSCU: 96},
	{tokens: []string{"prospector"}, role: "Light Mining", cargoSCU: 32, oreSCU: 32},
	{tokens: []string{"golem"}, role: "Starter Mining", cargoSCU: 32, oreSCU: 32},
	{tokens: []string{"vulture"}, role: "Light Salvage", cargoSCU: 12, salvageSCU: 25},
	{tokens: []string{"fortune"}, role: "Light Salvage", cargoSCU: 12, salvageSCU: 24},
	{tokens: []string{"roc", "ds"}, role: "Ground Mining", cargoSCU: 3, oreSCU: 3},
	{tokens: []string{"roc"}, role: "Ground Mining", cargoSCU: 1, oreSCU: 1},

	// Combat Fighters (0 SCU)
	{tokens: []string{"hornet"}, role: "Medium Fighter", cargoSCU: 0},
	{tokens: []string{"gladius"}, role: "Light Fighter", cargoSCU: 0},
	{tokens: []string{"arrow"}, role: "Light Fighter", cargoSCU: 0},
	{tokens: []string{"sabre"}, role: "Stealth Fighter", cargoSCU: 0},
	{tokens: []string{"vanguard"}, role: "Heavy Fighter", cargoSCU: 0},
	{tokens: []string{"f8c"}, role: "Heavy Fighter", cargoSCU: 0},
	{tokens: []string{"guardian"}, role: "Heavy Fighter", cargoSCU: 0},
	{tokens: []string{"scorpius"}, role: "Heavy Fighter", cargoSCU: 0},
	{tokens: []string{"ares"}, role: "Heavy Fighter", cargoSCU: 0},
	{tokens: []string{"buccaneer"}, role: "Light Fighter", cargoSCU: 0},
	{tokens: []string{"talon"}, role: "Light Fighter", cargoSCU: 0},
	{tokens: []string{"fury"}, role: "Snub Fighter", cargoSCU: 0},
	{tokens: []string{"eclipse"}, role: "Stealth Bomber", cargoSCU: 0},
	{tokens: []string{"retaliator"}, role: "Heavy Bomber", cargoSCU: 0},
	{tokens: []string{"polaris"}, role: "Corvette", cargoSCU: 576},
	{tokens: []string{"hammerhead"}, role: "Heavy Gunship", cargoSCU: 40},
	{tokens: []string{"redeemer"}, role: "Gunship", cargoSCU: 2},
}

func lookupBuiltInShipSpec(displayName, rawName, rawClass string) (ShipSpec, bool) {
	hay := strings.ToLower(strings.TrimSpace(rawName + " " + rawClass + " " + displayName))
	hay = reNonSlugChars.ReplaceAllString(hay, " ")
	wordSet := make(map[string]bool)
	for _, w := range expandCompoundTokens(strings.Fields(hay)) {
		wordSet[w] = true
	}
	for _, entry := range builtInShipSpecs {
		matched := true
		for _, tok := range entry.tokens {
			if !wordSet[tok] {
				matched = false
				break
			}
		}
		if matched {
			return ShipSpec{
				HasVehicle:  true,
				DisplayName: displayName,
				RawName:     rawName,
				ClassName:   rawClass,
				Role:        entry.role,
				CargoSCU:    entry.cargoSCU,
				OreSCU:      entry.oreSCU,
				SalvageSCU:  entry.salvageSCU,
				Source:      "BUILT-IN",
			}, true
		}
	}
	return ShipSpec{}, false
}

// LookupSpec resolves ship cargo/role specs from local cache, built-in table, or live FleetYards API.
func (c *ShipSilhouetteCache) LookupSpec(ctx context.Context, displayName, rawName, rawClass string) ShipSpec {
	return c.LookupSpecWithManufacturer(ctx, displayName, rawName, rawClass, "")
}

// LookupSpecWithManufacturer resolves ship cargo/role specs using name, class, and manufacturer.
func (c *ShipSilhouetteCache) LookupSpecWithManufacturer(ctx context.Context, displayName, rawName, rawClass, rawMfg string) ShipSpec {
	q := buildShipLookup(rawName, rawClass, rawMfg)
	if q.cacheKey != "" {
		if cached, ok := c.readSpecCache(q.cacheKey); ok {
			if displayName != "" {
				cached.DisplayName = displayName
			}
			cached.RawName = rawName
			cached.ClassName = rawClass
			// Enrich industrial ore/salvage bay capacities from built-in table if applicable.
			if builtIn, ok := lookupBuiltInShipSpec(displayName, rawName, rawClass); ok {
				if cached.OreSCU == 0 {
					cached.OreSCU = builtIn.OreSCU
				}
				if cached.SalvageSCU == 0 {
					cached.SalvageSCU = builtIn.SalvageSCU
				}
			}
			return cached
		}
	}

	// Instant built-in lookup (works offline and in mock mode without blocking UI)
	if builtIn, ok := lookupBuiltInShipSpec(displayName, rawName, rawClass); ok {
		return builtIn
	}

	// Live FleetYards fallback for ships outside the built-in table
	if q.cacheKey != "" && ctx != nil {
		lookupCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if model, err := c.resolveModel(lookupCtx, q); err == nil && model != nil {
			spec := modelToSpec(model, rawName, rawClass)
			if displayName != "" {
				spec.DisplayName = displayName
			}
			c.writeSpecCache(q.cacheKey, spec)
			return spec
		}
	}

	return ShipSpec{
		HasVehicle:  rawName != "" || rawClass != "",
		DisplayName: displayName,
		RawName:     rawName,
		ClassName:   rawClass,
		Source:      "UNKNOWN",
	}
}

func (c *ShipSilhouetteCache) resolveModel(ctx context.Context, q shipLookupQuery) (*fyModel, error) {
	// 1. Direct slug lookup (hits 256/256 FleetYards models in 1 request when mfg+model match).
	for _, slug := range q.slugs {
		u := fmt.Sprintf("%s/models/%s", c.apiBase, url.PathEscape(slug))
		m, err := c.getModel(ctx, u)
		if err == nil && m != nil && (m.Media.TopView.bestURL() != "" || m.Media.LandedTopView.bestURL() != "") {
			return m, nil
		}
	}

	// 2. Fallback search via FleetYards models query with strict candidate scoring.
	var bestModel *fyModel
	bestScore := -1
	for _, term := range q.searchTerms {
		u := fmt.Sprintf("%s/models?q[searchCont]=%s&perPage=25", c.apiBase, url.QueryEscape(term))
		items, err := c.searchModels(ctx, u)
		if err != nil || len(items) == 0 {
			continue
		}
		for i := range items {
			score := scoreShipModel(&items[i], q)
			if score > bestScore {
				bestScore = score
				copied := items[i]
				bestModel = &copied
			}
		}
		// Stop early once we have a high-confidence match (exact scID, exact slug, or strong token match).
		if bestScore >= 450 {
			return bestModel, nil
		}
	}

	if bestModel != nil && bestScore >= 400 {
		return bestModel, nil
	}

	return nil, fmt.Errorf("no matching FleetYards model for slugs %v (terms %v)", q.slugs, q.searchTerms)
}

func (c *ShipSilhouetteCache) getModel(ctx context.Context, endpoint string) (*fyModel, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "sc-ricey-mfd/1.0")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var m fyModel
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (c *ShipSilhouetteCache) searchModels(ctx context.Context, endpoint string) ([]fyModel, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "sc-ricey-mfd/1.0")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var wrapper struct {
		Items []fyModel `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&wrapper); err != nil {
		return nil, err
	}
	return wrapper.Items, nil
}
