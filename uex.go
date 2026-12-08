package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// CommodityPriceEntry represents one commodity quote at a specific Star Citizen terminal.
type CommodityPriceEntry struct {
	Commodity string  `json:"commodity"`
	Code      string  `json:"code"`
	Category  string  `json:"category"`
	Illegal   bool    `json:"illegal"`
	System    string  `json:"system"`
	Terminal  string  `json:"terminal"`
	PriceBuy  float64 `json:"priceBuy"`  // price player pays to buy at this terminal (0 = not sold here)
	PriceSell float64 `json:"priceSell"` // price player receives selling at this terminal (0 = not bought here)
	SCUBuy    float64 `json:"scuBuy"`    // available supply in SCU
	SCUSell   float64 `json:"scuSell"`   // available demand in SCU
}

// TradeRoute represents one ranked buy -> sell hauling route.
type TradeRoute struct {
	Commodity     string  `json:"commodity"`
	Code          string  `json:"code"`
	Category      string  `json:"category"`
	Illegal       bool    `json:"illegal"`
	BuySystem     string  `json:"buySystem"`
	BuyTerminal   string  `json:"buyTerminal"`
	SellSystem    string  `json:"sellSystem"`
	SellTerminal  string  `json:"sellTerminal"`
	BuyPrice      float64 `json:"buyPrice"`
	SellPrice     float64 `json:"sellPrice"`
	ProfitPerSCU  float64 `json:"profitPerScu"`
	UnitsSCU      int     `json:"unitsScu"`
	InvestmentUEC int64   `json:"investmentUec"`
	RevenueUEC    int64   `json:"revenueUec"`
	ProfitUEC     int64   `json:"profitUec"`
	ROIPct        float64 `json:"roiPct"`
	CrossSystem   bool    `json:"crossSystem"`
}

// TradeQuery defines filters for the route finder.
type TradeQuery struct {
	SCU            int    `json:"scu"`
	Budget         int64  `json:"budget"`
	System         string `json:"system"` // all, stanton, pyro
	Commodity      string `json:"commodity"`
	IncludeIllegal bool   `json:"includeIllegal"`
	MaxResults     int    `json:"maxResults"`
}

// UEXStatus reports live vs offline cache state.
type UEXStatus struct {
	Source      string    `json:"source"` // "LIVE UEX 2.0", "CACHED UEX 2.0", "BUILT-IN 4.x"
	HasAPIKey   bool      `json:"hasApiKey"`
	UpdatedAt   time.Time `json:"updatedAt"`
	QuoteCount  int       `json:"quoteCount"`
	LastError   string    `json:"lastError,omitempty"`
	Commodities []string  `json:"commodities"`
}

type hubSettings struct {
	UEXAPIKey string `json:"uexApiKey"`
}

// UEXClient queries UEX Corp 2.0 commodity prices with disk caching and a rich offline SC 4.x fallback.
type UEXClient struct {
	mu           sync.RWMutex
	apiKey       string
	settingsPath string
	cachePath    string
	httpClient   *http.Client
	entries      []CommodityPriceEntry
	source       string
	updatedAt    time.Time
	lastError    string
}

func NewUEXClient(apiKey, settingsPath, cacheDir string) *UEXClient {
	c := &UEXClient{
		apiKey:       strings.TrimSpace(apiKey),
		settingsPath: settingsPath,
		cachePath:    filepath.Join(cacheDir, "uex_prices.json"),
		httpClient:   &http.Client{Timeout: 10 * time.Second},
		entries:      builtinSC4Commodities(),
		source:       "BUILT-IN 4.x",
		updatedAt:    time.Now(),
	}

	if c.apiKey == "" && settingsPath != "" {
		if b, err := os.ReadFile(settingsPath); err == nil {
			var s hubSettings
			if json.Unmarshal(b, &s) == nil && strings.TrimSpace(s.UEXAPIKey) != "" {
				c.apiKey = strings.TrimSpace(s.UEXAPIKey)
			}
		}
	}

	c.loadDiskCacheLocked()
	return c
}

func (c *UEXClient) SetAPIKey(key string) error {
	key = strings.TrimSpace(key)
	c.mu.Lock()
	c.apiKey = key
	path := c.settingsPath
	c.mu.Unlock()

	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(hubSettings{UEXAPIKey: key}, "", "  ")
	return os.WriteFile(path, b, 0o600)
}

func (c *UEXClient) Status() UEXStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()

	seen := make(map[string]bool)
	names := make([]string, 0, 32)
	for _, e := range c.entries {
		if !seen[e.Commodity] {
			seen[e.Commodity] = true
			names = append(names, e.Commodity)
		}
	}
	sort.Strings(names)

	return UEXStatus{
		Source:      c.source,
		HasAPIKey:   c.apiKey != "",
		UpdatedAt:   c.updatedAt,
		QuoteCount:  len(c.entries),
		LastError:   c.lastError,
		Commodities: names,
	}
}

func (c *UEXClient) Entries(filterCommodity, filterSystem string) []CommodityPriceEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()

	fc := strings.ToLower(strings.TrimSpace(filterCommodity))
	fs := strings.ToLower(strings.TrimSpace(filterSystem))
	out := make([]CommodityPriceEntry, 0, len(c.entries))
	for _, e := range c.entries {
		if fc != "" && !strings.Contains(strings.ToLower(e.Commodity), fc) && !strings.EqualFold(e.Code, fc) {
			continue
		}
		if fs != "" && fs != "all" && !strings.EqualFold(e.System, fs) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// Refresh fetches live prices from UEX Corp 2.0 API (https://api.uexcorp.space/2.0/commodities_prices_all).
func (c *UEXClient) Refresh(ctx context.Context) (UEXStatus, error) {
	c.mu.RLock()
	apiKey := c.apiKey
	c.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.uexcorp.space/2.0/commodities_prices_all", nil)
	if err != nil {
		return c.Status(), err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "SC-RiceyHUB/1.0 (+https://github.com/ricey-uk)")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("api_key", apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.mu.Lock()
		c.lastError = "Network unavailable (using cached/built-in SC 4.x prices)"
		c.mu.Unlock()
		return c.Status(), err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return c.Status(), err
	}

	if resp.StatusCode != http.StatusOK {
		msg := fmt.Sprintf("UEX API HTTP %d", resp.StatusCode)
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			msg = "UEX API requires a free API key from uexcorp.space/api/apps (using built-in SC 4.x dataset)"
		}
		c.mu.Lock()
		c.lastError = msg
		c.mu.Unlock()
		return c.Status(), fmt.Errorf("%s", msg)
	}

	parsed, err := parseUEXPricesPayload(body)
	if err != nil || len(parsed) == 0 {
		msg := "Could not parse UEX response; keeping current dataset"
		c.mu.Lock()
		c.lastError = msg
		c.mu.Unlock()
		return c.Status(), fmt.Errorf("%s", msg)
	}

	c.mu.Lock()
	c.entries = parsed
	c.source = "LIVE UEX 2.0"
	c.updatedAt = time.Now()
	c.lastError = ""
	c.saveDiskCacheLocked()
	c.mu.Unlock()

	log.Printf("UEX Corp 2.0 sync complete: %d terminal commodity quotes", len(parsed))
	return c.Status(), nil
}

func parseUEXPricesPayload(raw []byte) ([]CommodityPriceEntry, error) {
	var envelope struct {
		Status string `json:"status"`
		Data   []struct {
			CommodityName string  `json:"commodity_name"`
			CommodityCode string  `json:"commodity_code"`
			TerminalName  string  `json:"terminal_name"`
			StarSystem    string  `json:"star_system_name"`
			PriceBuy      float64 `json:"price_buy"`
			PriceSell     float64 `json:"price_sell"`
			SCUBuy        float64 `json:"scu_buy"`
			SCUSell       float64 `json:"scu_sell"`
			IsIllegal     int     `json:"is_illegal"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	out := make([]CommodityPriceEntry, 0, len(envelope.Data))
	for _, row := range envelope.Data {
		if row.CommodityName == "" || row.TerminalName == "" {
			continue
		}
		if row.PriceBuy <= 0 && row.PriceSell <= 0 {
			continue
		}
		sys := row.StarSystem
		if sys == "" {
			sys = inferSystemFromTerminal(row.TerminalName)
		}
		out = append(out, CommodityPriceEntry{
			Commodity: row.CommodityName,
			Code:      row.CommodityCode,
			Category:  inferCategory(row.CommodityName, row.IsIllegal != 0),
			Illegal:   row.IsIllegal != 0,
			System:    sys,
			Terminal:  row.TerminalName,
			PriceBuy:  row.PriceBuy,
			PriceSell: row.PriceSell,
			SCUBuy:    row.SCUBuy,
			SCUSell:   row.SCUSell,
		})
	}
	return out, nil
}

func inferSystemFromTerminal(term string) string {
	low := strings.ToLower(term)
	for _, kw := range []string{"pyro", "checkmate", "orbituary", "ruin", "terminus", "bloom", "monox", "endgame", "patch city", "rats nest", "gaslight", "dudley", "megumi"} {
		if strings.Contains(low, kw) {
			return "Pyro"
		}
	}
	return "Stanton"
}

func inferCategory(name string, illegal bool) string {
	if illegal {
		return "Vice"
	}
	low := strings.ToLower(name)
	switch {
	case strings.Contains(low, "gold") || strings.Contains(low, "beryl") || strings.Contains(low, "titanium") || strings.Contains(low, "laranite") || strings.Contains(low, "bexalite") || strings.Contains(low, "taranite") || strings.Contains(low, "quant"):
		return "Metals & Minerals"
	case strings.Contains(low, "rmc") || strings.Contains(low, "recycled") || strings.Contains(low, "construction") || strings.Contains(low, "scrap"):
		return "Salvage"
	case strings.Contains(low, "medical") || strings.Contains(low, "stim"):
		return "Medical"
	case strings.Contains(low, "spirit") || strings.Contains(low, "food") || strings.Contains(low, "agri"):
		return "Agricultural"
	default:
		return "Commodity"
	}
}

func (c *UEXClient) loadDiskCacheLocked() {
	if c.cachePath == "" {
		return
	}
	data, err := os.ReadFile(c.cachePath)
	if err != nil {
		return
	}
	var cached struct {
		UpdatedAt time.Time             `json:"updatedAt"`
		Entries   []CommodityPriceEntry `json:"entries"`
	}
	if err := json.Unmarshal(data, &cached); err == nil && len(cached.Entries) > 0 {
		c.entries = cached.Entries
		c.updatedAt = cached.UpdatedAt
		c.source = "CACHED UEX 2.0"
	}
}

func (c *UEXClient) saveDiskCacheLocked() {
	if c.cachePath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(c.cachePath), 0o755)
	payload := map[string]any{
		"updatedAt": c.updatedAt,
		"entries":   c.entries,
	}
	if b, err := json.Marshal(payload); err == nil {
		_ = os.WriteFile(c.cachePath, b, 0o644)
	}
}

// FindTradeRoutes computes the highest-profit buy -> sell runs for a given ship SCU and budget.
func (c *UEXClient) FindTradeRoutes(q TradeQuery) []TradeRoute {
	if q.SCU <= 0 {
		q.SCU = 96
	}
	if q.Budget <= 0 {
		q.Budget = 500000
	}
	if q.MaxResults <= 0 || q.MaxResults > 100 {
		q.MaxResults = 25
	}

	c.mu.RLock()
	entries := append([]CommodityPriceEntry(nil), c.entries...)
	c.mu.RUnlock()

	sysFilter := strings.ToLower(strings.TrimSpace(q.System))
	commFilter := strings.ToLower(strings.TrimSpace(q.Commodity))

	type commSide struct {
		buys  []CommodityPriceEntry
		sells []CommodityPriceEntry
	}
	byCommodity := make(map[string]*commSide, 32)
	for _, e := range entries {
		if e.Illegal && !q.IncludeIllegal {
			continue
		}
		if commFilter != "" && !strings.Contains(strings.ToLower(e.Commodity), commFilter) && !strings.EqualFold(e.Code, commFilter) {
			continue
		}
		if sysFilter != "" && sysFilter != "all" && !strings.EqualFold(e.System, sysFilter) {
			continue
		}
		grp := byCommodity[e.Commodity]
		if grp == nil {
			grp = &commSide{}
			byCommodity[e.Commodity] = grp
		}
		if e.PriceBuy > 0 {
			grp.buys = append(grp.buys, e)
		}
		if e.PriceSell > 0 {
			grp.sells = append(grp.sells, e)
		}
	}

	routes := make([]TradeRoute, 0, 64)
	for _, grp := range byCommodity {
		if len(grp.buys) == 0 || len(grp.sells) == 0 {
			continue
		}
		for _, buy := range grp.buys {
			maxAffordable := int(math.Floor(float64(q.Budget) / buy.PriceBuy))
			buyCap := q.SCU
			if maxAffordable < buyCap {
				buyCap = maxAffordable
			}
			if buy.SCUBuy > 0 && int(buy.SCUBuy) < buyCap {
				buyCap = int(buy.SCUBuy)
			}
			if buyCap <= 0 {
				continue
			}
			for _, sell := range grp.sells {
				if sell.PriceSell <= buy.PriceBuy || sell.Terminal == buy.Terminal {
					continue
				}
				units := buyCap
				if sell.SCUSell > 0 && int(sell.SCUSell) < units {
					units = int(sell.SCUSell)
				}
				if units <= 0 {
					continue
				}
				profitPerSCU := sell.PriceSell - buy.PriceBuy

				invest := int64(math.Round(float64(units) * buy.PriceBuy))
				rev := int64(math.Round(float64(units) * sell.PriceSell))
				profit := rev - invest
				if profit <= 0 {
					continue
				}
				roi := (profitPerSCU / buy.PriceBuy) * 100.0

				routes = append(routes, TradeRoute{
					Commodity:     buy.Commodity,
					Code:          buy.Code,
					Category:      buy.Category,
					Illegal:       buy.Illegal || sell.Illegal,
					BuySystem:     buy.System,
					BuyTerminal:   buy.Terminal,
					SellSystem:    sell.System,
					SellTerminal:  sell.Terminal,
					BuyPrice:      buy.PriceBuy,
					SellPrice:     sell.PriceSell,
					ProfitPerSCU:  math.Round(profitPerSCU*100) / 100,
					UnitsSCU:      units,
					InvestmentUEC: invest,
					RevenueUEC:    rev,
					ProfitUEC:     profit,
					ROIPct:        math.Round(roi*10) / 10,
					CrossSystem:   !strings.EqualFold(buy.System, sell.System),
				})
			}
		}
	}

	sort.Slice(routes, func(i, j int) bool {
		if routes[i].ProfitUEC != routes[j].ProfitUEC {
			return routes[i].ProfitUEC > routes[j].ProfitUEC
		}
		return routes[i].ProfitPerSCU > routes[j].ProfitPerSCU
	})

	if len(routes) > q.MaxResults {
		routes = routes[:q.MaxResults]
	}
	return routes
}

// builtinSC4Commodities provides an accurate Stanton & Pyro SC 4.x dataset for offline/mock use.
func builtinSC4Commodities() []CommodityPriceEntry {
	return []CommodityPriceEntry{
		// Gold
		{Commodity: "Gold", Code: "GOLD", Category: "Metals & Minerals", System: "Stanton", Terminal: "SM0-18 (microTech)", PriceBuy: 5980, SCUBuy: 180},
		{Commodity: "Gold", Code: "GOLD", Category: "Metals & Minerals", System: "Stanton", Terminal: "HDMS-Bezdek (Arial)", PriceBuy: 6040, SCUBuy: 140},
		{Commodity: "Gold", Code: "GOLD", Category: "Metals & Minerals", System: "Stanton", Terminal: "Area18 TDD (ArcCorp)", PriceSell: 7490, SCUSell: 400},
		{Commodity: "Gold", Code: "GOLD", Category: "Metals & Minerals", System: "Stanton", Terminal: "New Babbage TDD (microTech)", PriceSell: 7420, SCUSell: 350},
		{Commodity: "Gold", Code: "GOLD", Category: "Metals & Minerals", System: "Stanton", Terminal: "Orison TDD (Crusader)", PriceSell: 7360, SCUSell: 320},
		{Commodity: "Gold", Code: "GOLD", Category: "Metals & Minerals", System: "Pyro", Terminal: "Checkmate Station (Pyro)", PriceBuy: 5620, PriceSell: 7650, SCUBuy: 120, SCUSell: 300},

		// Beryl
		{Commodity: "Beryl", Code: "BERY", Category: "Metals & Minerals", System: "Stanton", Terminal: "SM0-22 (microTech)", PriceBuy: 2210, SCUBuy: 600},
		{Commodity: "Beryl", Code: "BERY", Category: "Metals & Minerals", System: "Stanton", Terminal: "Shubin SCD-1 (Daymar)", PriceBuy: 2260, SCUBuy: 500},
		{Commodity: "Beryl", Code: "BERY", Category: "Metals & Minerals", System: "Stanton", Terminal: "Orison TDD (Crusader)", PriceSell: 2940, SCUSell: 700},
		{Commodity: "Beryl", Code: "BERY", Category: "Metals & Minerals", System: "Stanton", Terminal: "Lorville CBD (Hurston)", PriceSell: 2890, SCUSell: 650},
		{Commodity: "Beryl", Code: "BERY", Category: "Metals & Minerals", System: "Stanton", Terminal: "Area18 TDD (ArcCorp)", PriceSell: 2860, SCUSell: 650},

		// Recycled Material Composite (RMC)
		{Commodity: "Recycled Material Composite", Code: "RMC", Category: "Salvage", System: "Stanton", Terminal: "Picker's Field (Hurston)", PriceBuy: 10150, SCUBuy: 110},
		{Commodity: "Recycled Material Composite", Code: "RMC", Category: "Salvage", System: "Stanton", Terminal: "Rappel (Hurston)", PriceBuy: 10220, SCUBuy: 130},
		{Commodity: "Recycled Material Composite", Code: "RMC", Category: "Salvage", System: "Stanton", Terminal: "Area18 TDD (ArcCorp)", PriceSell: 13950, SCUSell: 350},
		{Commodity: "Recycled Material Composite", Code: "RMC", Category: "Salvage", System: "Stanton", Terminal: "Orison TDD (Crusader)", PriceSell: 13800, SCUSell: 320},
		{Commodity: "Recycled Material Composite", Code: "RMC", Category: "Salvage", System: "Stanton", Terminal: "New Babbage TDD (microTech)", PriceSell: 13720, SCUSell: 300},
		{Commodity: "Recycled Material Composite", Code: "RMC", Category: "Salvage", System: "Pyro", Terminal: "Ruin Station (Pyro)", PriceBuy: 9650, SCUBuy: 160},

		// Medical Supplies
		{Commodity: "Medical Supplies", Code: "MEDS", Category: "Medical", System: "Stanton", Terminal: "Deakins Research (Yela)", PriceBuy: 1620, SCUBuy: 350},
		{Commodity: "Medical Supplies", Code: "MEDS", Category: "Medical", System: "Stanton", Terminal: "Hickes Research (Cellin)", PriceBuy: 1640, SCUBuy: 300},
		{Commodity: "Medical Supplies", Code: "MEDS", Category: "Medical", System: "Stanton", Terminal: "Port Tressler Admin (microTech)", PriceSell: 2140, SCUSell: 400},
		{Commodity: "Medical Supplies", Code: "MEDS", Category: "Medical", System: "Stanton", Terminal: "Seraphim Station Admin (Crusader)", PriceSell: 2110, SCUSell: 400},
		{Commodity: "Medical Supplies", Code: "MEDS", Category: "Medical", System: "Pyro", Terminal: "Orbituary Admin (Pyro)", PriceSell: 2580, SCUSell: 300},

		// Laranite
		{Commodity: "Laranite", Code: "LARA", Category: "Metals & Minerals", System: "Stanton", Terminal: "HDMS-Lathan (Arial)", PriceBuy: 2740, SCUBuy: 260},
		{Commodity: "Laranite", Code: "LARA", Category: "Metals & Minerals", System: "Stanton", Terminal: "ArcCorp Mining 045 (Wala)", PriceBuy: 2780, SCUBuy: 220},
		{Commodity: "Laranite", Code: "LARA", Category: "Metals & Minerals", System: "Stanton", Terminal: "Lorville CBD (Hurston)", PriceSell: 3420, SCUSell: 500},
		{Commodity: "Laranite", Code: "LARA", Category: "Metals & Minerals", System: "Stanton", Terminal: "Area18 TDD (ArcCorp)", PriceSell: 3390, SCUSell: 500},

		// Partillium (High-value Pyro <-> Stanton)
		{Commodity: "Partillium", Code: "PART", Category: "Metals & Minerals", System: "Pyro", Terminal: "Sacren's Plot (Pyro IV)", PriceBuy: 7200, SCUBuy: 200},
		{Commodity: "Partillium", Code: "PART", Category: "Metals & Minerals", System: "Pyro", Terminal: "Checkmate Station (Pyro)", PriceBuy: 7600, SCUBuy: 160},
		{Commodity: "Partillium", Code: "PART", Category: "Metals & Minerals", System: "Stanton", Terminal: "Area18 TDD (ArcCorp)", PriceSell: 10900, SCUSell: 350},
		{Commodity: "Partillium", Code: "PART", Category: "Metals & Minerals", System: "Stanton", Terminal: "New Babbage TDD (microTech)", PriceSell: 10750, SCUSell: 350},

		// Construction Materials
		{Commodity: "Construction Materials", Code: "CMAT", Category: "Salvage", System: "Stanton", Terminal: "Brio's Breaker Yard (Daymar)", PriceBuy: 1920, SCUBuy: 400},
		{Commodity: "Construction Materials", Code: "CMAT", Category: "Salvage", System: "Stanton", Terminal: "Orison TDD (Crusader)", PriceSell: 2610, SCUSell: 600},
		{Commodity: "Construction Materials", Code: "CMAT", Category: "Salvage", System: "Stanton", Terminal: "Lorville CBD (Hurston)", PriceSell: 2580, SCUSell: 600},

		// Titanium
		{Commodity: "Titanium", Code: "TITA", Category: "Metals & Minerals", System: "Stanton", Terminal: "HDMS-Bezdek (Arial)", PriceBuy: 1020, SCUBuy: 800},
		{Commodity: "Titanium", Code: "TITA", Category: "Metals & Minerals", System: "Stanton", Terminal: "Shubin SAL-2 (Lyria)", PriceBuy: 1040, SCUBuy: 750},
		{Commodity: "Titanium", Code: "TITA", Category: "Metals & Minerals", System: "Stanton", Terminal: "Lorville CBD (Hurston)", PriceSell: 1410, SCUSell: 900},
		{Commodity: "Titanium", Code: "TITA", Category: "Metals & Minerals", System: "Stanton", Terminal: "Area18 TDD (ArcCorp)", PriceSell: 1390, SCUSell: 900},

		// Distilled Spirits
		{Commodity: "Distilled Spirits", Code: "SPIR", Category: "Agricultural", System: "Stanton", Terminal: "Terra Mills HydroFarm (Cellin)", PriceBuy: 4950, SCUBuy: 180},
		{Commodity: "Distilled Spirits", Code: "SPIR", Category: "Agricultural", System: "Stanton", Terminal: "GrimHEX Admin (Yela)", PriceSell: 6180, SCUSell: 220},
		{Commodity: "Distilled Spirits", Code: "SPIR", Category: "Agricultural", System: "Pyro", Terminal: "Gaslight Station (Pyro)", PriceSell: 6720, SCUSell: 250},

		// Illegal / Vice commodities (hidden unless IncludeIllegal is checked)
		{Commodity: "SLAM", Code: "SLAM", Category: "Vice", Illegal: true, System: "Stanton", Terminal: "Jumptown (Yela)", PriceBuy: 10800, SCUBuy: 90},
		{Commodity: "SLAM", Code: "SLAM", Category: "Vice", Illegal: true, System: "Stanton", Terminal: "CRU-L4 Locker Room", PriceSell: 14600, SCUSell: 120},
		{Commodity: "SLAM", Code: "SLAM", Category: "Vice", Illegal: true, System: "Stanton", Terminal: "GrimHEX Admin (Yela)", PriceSell: 13900, SCUSell: 140},
		{Commodity: "Maze", Code: "MAZE", Category: "Vice", Illegal: true, System: "Pyro", Terminal: "Ruin Station NQA (Pyro)", PriceBuy: 68500, SCUBuy: 24},
		{Commodity: "Maze", Code: "MAZE", Category: "Vice", Illegal: true, System: "Stanton", Terminal: "Brio's Breaker Yard (Daymar)", PriceSell: 94000, SCUSell: 40},
		{Commodity: "Weevil Eggs", Code: "WEVL", Category: "Vice", Illegal: true, System: "Pyro", Terminal: "Endgame (Pyro)", PriceBuy: 84000, SCUBuy: 16},
		{Commodity: "Weevil Eggs", Code: "WEVL", Category: "Vice", Illegal: true, System: "Stanton", Terminal: "Samson & Son's (Wala)", PriceSell: 112500, SCUSell: 32},
	}
}
