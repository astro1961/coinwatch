package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Holding stores optional user portfolio position for a coin.
type Holding struct {
	Amount   float64 `json:"amount"`
	BuyPrice float64 `json:"buy_price,omitempty"`
}

// CustomSource defines a user-configured market data API source (custom mirror, proxy, or explorer endpoint).
type CustomSource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // "binance", "okx", "bybit", "coingecko", "blockscout", "ethplorer", "etherscan"
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key,omitempty"`
}

// ProviderSettings stores optional API keys and user-defined custom data sources.
type ProviderSettings struct {
	CoinGeckoDemoKey string         `json:"coingecko_demo_key,omitempty"`
	CoinGeckoProKey  string         `json:"coingecko_pro_key,omitempty"`
	CoinMarketCapKey string         `json:"coinmarketcap_key,omitempty"`
	EtherscanAPIKey  string         `json:"etherscan_api_key,omitempty"`
	BlockscoutAPIKey string         `json:"blockscout_api_key,omitempty"`
	EthplorerAPIKey  string         `json:"ethplorer_api_key,omitempty"`
	CustomSources    []CustomSource `json:"custom_sources,omitempty"`
}

// Config persists user preferences, language, API keys/sources, pinned coins order, chart overlays, and portfolio holdings.
type Config struct {
	Language     string             `json:"language"`
	Provider     string             `json:"provider"`
	Timeframe    string             `json:"timeframe"`
	ChartMode    string             `json:"chart_mode"` // "smooth", "braille", or "candles"
	HideBalances bool               `json:"hide_balances"`
	Pinned       []string           `json:"pinned"`
	Overlays     []string           `json:"overlays"`
	Holdings     map[string]Holding `json:"holdings"`
	Providers    ProviderSettings   `json:"providers"`
}

// DefaultConfig returns sensible initial defaults with BTC, ETH, SOL pinned for quick overview.
func DefaultConfig() Config {
	return Config{
		Language:     "ru",
		Provider:     "binance",
		Timeframe:    "4h",
		ChartMode:    "smooth",
		HideBalances: false,
		Pinned:       []string{"BTC", "ETH", "SOL"},
		Overlays:     []string{"BTC"},
		Holdings:     map[string]Holding{},
	}
}

// DefaultPath returns ~/.config/coinwatch/config.json.
func DefaultPath() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "coinwatch", "config.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "coinwatch", "config.json")
}

// Load reads config from path, falling back to DefaultConfig if the file does not exist.
func Load(path string) (Config, error) {
	cfg := DefaultConfig()
	if path == "" {
		path = DefaultPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig(), err
	}
	cfg.normalize()
	return cfg, nil
}

// Save atomically writes the config to path with owner-only permissions (0600) to protect API keys.
func Save(path string, cfg Config) error {
	if path == "" {
		path = DefaultPath()
	}
	cfg.normalize()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (c *Config) normalize() {
	lang := strings.ToLower(strings.TrimSpace(c.Language))
	if lang != "en" && lang != "ru" {
		lang = "ru"
	}
	c.Language = lang

	if c.Provider == "" {
		c.Provider = "binance"
	}
	if c.Timeframe == "" {
		c.Timeframe = "4h"
	}
	if c.ChartMode == "line" || (c.ChartMode != "smooth" && c.ChartMode != "braille" && c.ChartMode != "candles") {
		c.ChartMode = "smooth"
	}
	if c.Holdings == nil {
		c.Holdings = map[string]Holding{}
	}
	c.Pinned = dedupUpper(c.Pinned)
	c.Overlays = dedupUpper(c.Overlays)
	if len(c.Overlays) > 5 {
		c.Overlays = c.Overlays[:5]
	}

	// Sanitize custom sources
	validSources := make([]CustomSource, 0, len(c.Providers.CustomSources))
	seenID := make(map[string]bool)
	for _, s := range c.Providers.CustomSources {
		s.Name = strings.TrimSpace(s.Name)
		s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
		s.Kind = strings.ToLower(strings.TrimSpace(s.Kind))
		if s.Name == "" || s.BaseURL == "" {
			continue
		}
		switch s.Kind {
		case "binance", "okx", "bybit", "coingecko", "blockscout", "ethplorer", "etherscan":
		default:
			s.Kind = "binance"
		}
		if s.ID == "" {
			s.ID = slugID(s.Name)
		}
		if seenID[s.ID] {
			continue
		}
		seenID[s.ID] = true
		validSources = append(validSources, s)
	}
	c.Providers.CustomSources = validSources
}

func slugID(name string) string {
	var b strings.Builder
	b.WriteString("custom-")
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == ' ' || r == '-' || r == '_' {
			b.WriteByte('-')
		}
	}
	return b.String()
}

// AddCustomSource appends a custom data source and returns its normalized ID.
func (c *Config) AddCustomSource(name, kind, baseURL, apiKey string) string {
	src := CustomSource{
		ID:      slugID(name),
		Name:    strings.TrimSpace(name),
		Kind:    strings.ToLower(strings.TrimSpace(kind)),
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		APIKey:  strings.TrimSpace(apiKey),
	}
	// Replace if same ID exists
	for i, existing := range c.Providers.CustomSources {
		if existing.ID == src.ID {
			c.Providers.CustomSources[i] = src
			c.normalize()
			return src.ID
		}
	}
	c.Providers.CustomSources = append(c.Providers.CustomSources, src)
	c.normalize()
	return src.ID
}

// RemoveCustomSource deletes a custom data source by index.
func (c *Config) RemoveCustomSource(idx int) bool {
	if idx < 0 || idx >= len(c.Providers.CustomSources) {
		return false
	}
	removed := c.Providers.CustomSources[idx]
	c.Providers.CustomSources = append(c.Providers.CustomSources[:idx], c.Providers.CustomSources[idx+1:]...)
	if c.Provider == removed.ID {
		c.Provider = "binance"
	}
	return true
}

// MaskKey masks an API key for safe display in Settings.
func MaskKey(key string) string {
	k := strings.TrimSpace(key)
	if k == "" {
		return "(not set)"
	}
	if len(k) <= 6 {
		return "••••••"
	}
	return k[:3] + "••••" + k[len(k)-3:]
}

func dedupUpper(list []string) []string {
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, s := range list {
		u := strings.ToUpper(strings.TrimSpace(s))
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

// IsPinned reports whether symbol is pinned to the top section.
func (c *Config) IsPinned(symbol string) bool {
	u := strings.ToUpper(symbol)
	for _, s := range c.Pinned {
		if s == u {
			return true
		}
	}
	return false
}

// TogglePin pins or unpins a coin. Newly pinned coins are appended to the pinned block.
func (c *Config) TogglePin(symbol string) bool {
	u := strings.ToUpper(symbol)
	for i, s := range c.Pinned {
		if s == u {
			c.Pinned = append(c.Pinned[:i], c.Pinned[i+1:]...)
			return false
		}
	}
	c.Pinned = append(c.Pinned, u)
	return true
}

// MovePin moves a pinned symbol up (delta < 0) or down (delta > 0) within the pinned list.
func (c *Config) MovePin(symbol string, delta int) bool {
	u := strings.ToUpper(symbol)
	idx := -1
	for i, s := range c.Pinned {
		if s == u {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	next := idx + delta
	if next < 0 || next >= len(c.Pinned) {
		return false
	}
	c.Pinned[idx], c.Pinned[next] = c.Pinned[next], c.Pinned[idx]
	return true
}

// SetHolding updates or deletes a portfolio holding for symbol.
// Setting a positive holding automatically pins the coin so portfolio assets stay visible on top.
func (c *Config) SetHolding(symbol string, amount, buyPrice float64) {
	u := strings.ToUpper(symbol)
	if c.Holdings == nil {
		c.Holdings = map[string]Holding{}
	}
	if amount <= 0 {
		delete(c.Holdings, u)
		return
	}
	c.Holdings[u] = Holding{Amount: amount, BuyPrice: buyPrice}
	if !c.IsPinned(u) {
		c.Pinned = append(c.Pinned, u)
	}
}
