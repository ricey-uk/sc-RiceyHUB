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
	reNonSlugChars     = regexp.MustCompile(`[^a-z0-9]+`)
)

// ShipSilhouetteCache resolves Star Citizen ship top-down silhouettes via the public
// FleetYards API (matching CIG's scIdentifier like "aegs_gladius" -> "aegs-gladius")
// and caches the transparent WebP renders locally on disk for instant offline reuse.
type ShipSilhouetteCache struct {
	cacheDir   string
	apiBase    string
	httpClient *http.Client

	mu       sync.Mutex
	inFlight map[string]chan struct{}
	missTTL  map[string]time.Time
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
	Name         string `json:"name"`
	Slug         string `json:"slug"`
	SCIdentifier string `json:"scIdentifier"`
	Media        struct {
		TopView       *fyMediaItem `json:"topView"`
		LandedTopView *fyMediaItem `json:"landedTopView"`
	} `json:"media"`
}

// buildShipCandidates derives ordered FleetYards slug candidates and search terms
// from Star Citizen telemetry vehicle.state.name (e.g. "AEGS_Gladius_2942") and className.
func buildShipCandidates(rawName, rawClass string) (slugs []string, scID string, searchTerms []string) {
	addUnique := func(dst *[]string, val string) {
		val = strings.Trim(val, "-")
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

	cleaned := strings.TrimSpace(rawName)
	cleaned = reTrailingEntityID.ReplaceAllString(cleaned, "")
	scID = strings.ToLower(strings.ReplaceAll(cleaned, "-", "_"))

	if cleaned != "" {
		fullSlug := strings.Trim(reNonSlugChars.ReplaceAllString(strings.ToLower(cleaned), "-"), "-")
		addUnique(&slugs, fullSlug)

		// Also try without leading 3-4 letter manufacturer prefix (e.g. "aegs-gladius" -> "gladius").
		parts := strings.Split(fullSlug, "-")
		if len(parts) >= 2 && len(parts[0]) <= 4 {
			noPrefixParts := parts[1:]
			noPrefix := strings.Join(noPrefixParts, "-")
			addUnique(&slugs, noPrefix)

			// Normalize Mk1/Mk2/Mk3 -> mk-i / mk-ii / mk-iii (FleetYards uses Roman numerals, e.g. "f7a-hornet-mk-ii").
			romanParts := make([]string, 0, len(noPrefixParts)+1)
			hasRomanChange := false
			for _, p := range noPrefixParts {
				switch p {
				case "mk1":
					romanParts = append(romanParts, "mk", "i")
					hasRomanChange = true
				case "mk2":
					romanParts = append(romanParts, "mk", "ii")
					hasRomanChange = true
				case "mk3":
					romanParts = append(romanParts, "mk", "iii")
					hasRomanChange = true
				default:
					romanParts = append(romanParts, p)
				}
			}
			if hasRomanChange {
				addUnique(&slugs, strings.Join(romanParts, "-"))
			}

			// Handle CIG model/variant ordering like "hornet-f7a-mk2" -> FleetYards "f7a-hornet-mk-ii".
			if len(romanParts) >= 2 {
				swapped := append([]string{romanParts[1], romanParts[0]}, romanParts[2:]...)
				addUnique(&slugs, strings.Join(swapped, "-"))
				addUnique(&searchTerms, strings.Join(swapped, " "))
			}

			if hasRomanChange {
				addUnique(&searchTerms, strings.Join(romanParts, " "))
			}
			addUnique(&searchTerms, strings.ReplaceAll(noPrefix, "-", " "))
			// Broad single-token fallback (matched by scIdentifier first in resolveModel).
			if len(noPrefixParts) >= 2 {
				addUnique(&searchTerms, noPrefixParts[0]+" "+noPrefixParts[1])
				addUnique(&searchTerms, noPrefixParts[0])
			}
		}
		addUnique(&searchTerms, strings.ReplaceAll(fullSlug, "-", " "))
	}

	if cls := strings.TrimSpace(rawClass); cls != "" {
		clsSlug := strings.Trim(reNonSlugChars.ReplaceAllString(strings.ToLower(cls), "-"), "-")
		if clsSlug != "" && !strings.Contains(clsSlug, "fighter") && !strings.Contains(clsSlug, "freight") {
			addUnique(&slugs, clsSlug)
		}
	}

	return slugs, scID, searchTerms
}

// ServeHTTP handles GET /api/ship-image?name=<ship>&class=<class>&mode=flight|landed
func (c *ShipSilhouetteCache) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawName := strings.TrimSpace(r.URL.Query().Get("name"))
	rawClass := strings.TrimSpace(r.URL.Query().Get("class"))
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode != "landed" {
		mode = "flight"
	}

	if rawName == "" && rawClass == "" {
		http.Error(w, "missing ship name", http.StatusBadRequest)
		return
	}

	slugs, scID, searchTerms := buildShipCandidates(rawName, rawClass)
	if len(slugs) == 0 {
		http.NotFound(w, r)
		return
	}
	cacheKey := slugs[0] + "_" + mode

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

	data, err := c.fetchAndCache(r.Context(), cacheKey, slugs, scID, searchTerms, mode)
	if err != nil {
		log.Printf("Ship silhouette lookup miss for %q (%s): %v", rawName, mode, err)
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
	slugs []string,
	scID string,
	searchTerms []string,
	mode string,
) ([]byte, error) {
	model, err := c.resolveModel(ctx, slugs, scID, searchTerms)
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
	log.Printf("Cached ship silhouette %q (%s) -> %s (%d bytes)", model.Name, mode, c.cachePath(cacheKey), len(data))
	return data, nil
}

func (c *ShipSilhouetteCache) resolveModel(ctx context.Context, slugs []string, scID string, searchTerms []string) (*fyModel, error) {
	// 1. Direct slug lookup (handles exact CIG identifiers like "aegs-gladius" -> 200 OK).
	for _, slug := range slugs {
		u := fmt.Sprintf("%s/models/%s", c.apiBase, url.PathEscape(slug))
		m, err := c.getModel(ctx, u)
		if err == nil && m != nil && (m.Media.TopView.bestURL() != "" || m.Media.LandedTopView.bestURL() != "") {
			return m, nil
		}
	}

	// 2. Fallback search via FleetYards models query.
	for _, term := range searchTerms {
		u := fmt.Sprintf("%s/models?q[searchCont]=%s&perPage=8", c.apiBase, url.QueryEscape(term))
		items, err := c.searchModels(ctx, u)
		if err != nil || len(items) == 0 {
			continue
		}
		// Prefer exact scIdentifier match, otherwise first item with a topView.
		for i := range items {
			if scID != "" && strings.EqualFold(items[i].SCIdentifier, scID) && items[i].Media.TopView.bestURL() != "" {
				return &items[i], nil
			}
		}
		for i := range items {
			if items[i].Media.TopView.bestURL() != "" {
				return &items[i], nil
			}
		}
	}

	return nil, fmt.Errorf("no matching FleetYards model for slugs %v", slugs)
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
