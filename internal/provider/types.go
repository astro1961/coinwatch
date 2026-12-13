package provider

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/astro1961/coinwatch/internal/config"
)

// Timeframe represents a chart candle interval or range preset.
type Timeframe string

const (
	TF15m Timeframe = "15m"
	TF1h  Timeframe = "1h"
	TF4h  Timeframe = "4h"
	TF1D  Timeframe = "1D"
	TF1W  Timeframe = "1W"
	TF1M  Timeframe = "1M"
	TF6M  Timeframe = "6M"
	TF1Y  Timeframe = "1Y"
)

// AllTimeframes is the ordered list of selectable chart timeframes.
var AllTimeframes = []Timeframe{TF15m, TF1h, TF4h, TF1D, TF1W, TF1M, TF6M, TF1Y}

// Duration returns the approximate duration of a single candle for the timeframe.
func (tf Timeframe) Duration() time.Duration {
	switch tf {
	case TF15m:
		return 15 * time.Minute
	case TF1h:
		return time.Hour
	case TF4h:
		return 4 * time.Hour
	case TF1D:
		return 24 * time.Hour
	case TF1W:
		return 7 * 24 * time.Hour
	case TF1M:
		return 4 * time.Hour
	case TF6M, TF1Y:
		return 24 * time.Hour
	default:
		return 4 * time.Hour
	}
}

// FetchLimit returns how many historical candles to fetch initially.
func (tf Timeframe) FetchLimit() int {
	switch tf {
	case TF15m, TF1h, TF4h, TF1D:
		return 500
	case TF1W:
		return 260
	case TF1M:
		return 360
	case TF6M:
		return 365
	case TF1Y:
		return 730
	default:
		return 400
	}
}

// DefaultVisibleSpan returns the initial 100% viewport candle count for the timeframe.
func (tf Timeframe) DefaultVisibleSpan() int {
	switch tf {
	case TF15m, TF1h, TF4h:
		return 120
	case TF1D:
		return 90
	case TF1W:
		return 104
	case TF1M:
		return 180
	case TF6M:
		return 180
	case TF1Y:
		return 365
	default:
		return 120
	}
}

// MarketCoin represents a single cryptocurrency market snapshot.
type MarketCoin struct {
	Symbol      string
	Name        string
	ProviderID  string
	Price       float64
	Change24h   float64
	High24h     float64
	Low24h      float64
	Volume24h   float64
	MarketCap   float64
	Rank        int
	LastUpdated time.Time
}

// Candle represents one OHLCV bar.
type Candle struct {
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

// GlobalStats holds optional top-bar market metrics.
type GlobalStats struct {
	TotalMarketCap float64
	TotalVolume24h float64
	BTCDominance   float64
	MarketCapChg24 float64
}

// TickerUpdate represents a real-time price tick from a WebSocket StreamProvider.
type TickerUpdate struct {
	Symbol    string
	Price     float64
	Change24h float64
	Volume24h float64
	Time      time.Time
}

// Capabilities describes what chart/stream features a provider natively supports.
type Capabilities struct {
	SupportsOHLC    bool
	SupportsHistory bool
	SupportsStream  bool
	VolumeLabel     string
}

// Provider is the pluggable interface implemented by all market data sources.
type Provider interface {
	ID() string
	DisplayName() string
	RequiresKey() bool
	Capabilities() Capabilities
	ListMarkets(ctx context.Context, limit int) ([]MarketCoin, error)
	GetOHLCV(ctx context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error)
	GetGlobalStats(ctx context.Context) (GlobalStats, error)
}

// HistoryProvider is an optional interface for providers supporting lazy backward pagination to TGE/listing.
type HistoryProvider interface {
	GetOHLCVBefore(ctx context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) (candles []Candle, hasMore bool, err error)
}

// StreamProvider is an optional interface for real-time WebSocket price streams.
type StreamProvider interface {
	SubscribeTickers(ctx context.Context, symbols []string) (<-chan TickerUpdate, error)
}

// Registry manages registered market data providers and failover.
type Registry struct {
	order     []string
	providers map[string]Provider
}

// NewRegistry builds a provider registry preserving registration order.
func NewRegistry(ps ...Provider) *Registry {
	r := &Registry{
		providers: make(map[string]Provider, len(ps)),
	}
	for _, p := range ps {
		if p == nil {
			continue
		}
		id := p.ID()
		if _, exists := r.providers[id]; !exists {
			r.order = append(r.order, id)
		}
		r.providers[id] = p
	}
	return r
}

func (r *Registry) Get(id string) (Provider, bool) {
	p, ok := r.providers[id]
	return p, ok
}

func (r *Registry) List() []Provider {
	out := make([]Provider, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.providers[id])
	}
	return out
}

func (r *Registry) Next(currentID string) Provider {
	if len(r.order) == 0 {
		return nil
	}
	for i, id := range r.order {
		if id == currentID {
			return r.providers[r.order[(i+1)%len(r.order)]]
		}
	}
	return r.providers[r.order[0]]
}

// DefaultKeylessRegistry returns the standard keyless providers without custom config.
func DefaultKeylessRegistry() *Registry {
	return BuildRegistry(config.ProviderSettings{})
}

// BuildRegistry constructs the live provider registry from saved ProviderSettings + environment variables.
func BuildRegistry(settings config.ProviderSettings) *Registry {
	bn := NewBinanceProvider()
	okx := NewOKXProvider()
	bybit := NewBybitProvider()

	cgDemo := strings.TrimSpace(settings.CoinGeckoDemoKey)
	if cgDemo == "" {
		cgDemo = strings.TrimSpace(os.Getenv("COINGECKO_API_KEY"))
	}
	cgPro := strings.TrimSpace(settings.CoinGeckoProKey)
	if cgPro == "" {
		cgPro = strings.TrimSpace(os.Getenv("COINGECKO_PRO_API_KEY"))
	}
	cg := NewCoinGeckoProviderWithKeys("coingecko", "COINGECKO", "", cgDemo, cgPro)
	blockscoutKey := strings.TrimSpace(settings.BlockscoutAPIKey)
	if blockscoutKey == "" {
		blockscoutKey = strings.TrimSpace(os.Getenv("BLOCKSCOUT_API_KEY"))
	}
	blockscout := NewBlockscoutProvider(blockscoutKey, bn, okx, bybit)

	ethplorerKey := strings.TrimSpace(settings.EthplorerAPIKey)
	if ethplorerKey == "" {
		ethplorerKey = strings.TrimSpace(os.Getenv("ETHPLORER_API_KEY"))
	}
	ethplorer := NewEthplorerProvider(ethplorerKey, bn, okx, bybit)

	list := []Provider{bn, okx, bybit, cg, blockscout, ethplorer}

	etherscanKey := strings.TrimSpace(settings.EtherscanAPIKey)
	if etherscanKey == "" {
		etherscanKey = strings.TrimSpace(os.Getenv("ETHERSCAN_API_KEY"))
	}
	if etherscanKey != "" {
		list = append(list, NewEtherscanProvider(etherscanKey, ethplorer, bn, okx))
	}

	cmcKey := strings.TrimSpace(settings.CoinMarketCapKey)
	if cmcKey == "" {
		cmcKey = strings.TrimSpace(os.Getenv("CMC_PRO_API_KEY"))
	}
	if cmcKey != "" {
		list = append(list, NewCoinMarketCapProvider(cmcKey, bn, okx))
	}

	// Register user-defined custom sources
	for _, src := range settings.CustomSources {
		switch src.Kind {
		case "okx":
			list = append(list, NewOKXProviderCustom(src.ID, src.Name, src.BaseURL))
		case "bybit":
			list = append(list, NewBybitProviderCustom(src.ID, src.Name, src.BaseURL))
		case "coingecko":
			list = append(list, NewCoinGeckoProviderWithKeys(src.ID, src.Name, src.BaseURL, src.APIKey, ""))
		case "blockscout":
			list = append(list, NewBlockscoutProviderCustom(src.ID, src.Name, src.BaseURL, src.APIKey, bn, okx))
		case "ethplorer":
			list = append(list, NewEthplorerProviderCustom(src.ID, src.Name, src.BaseURL, src.APIKey, bn, okx))
		case "etherscan":
			list = append(list, NewEtherscanProviderCustom(src.ID, src.Name, src.BaseURL, src.APIKey, ethplorer, bn, okx))
		default:
			list = append(list, NewBinanceProviderCustom(src.ID, src.Name, src.BaseURL))
		}
	}

	list = append(list, NewDemoProvider())
	return NewRegistry(list...)
}

// ListMarketsWithFallback fetches markets from primaryID and falls back to other live providers on error.
func (r *Registry) ListMarketsWithFallback(ctx context.Context, primaryID string, limit int) ([]MarketCoin, Provider, error) {
	candidates := r.fallbackOrder(primaryID)
	var lastErr error
	for _, p := range candidates {
		coins, err := p.ListMarkets(ctx, limit)
		if err == nil && len(coins) > 0 {
			return coins, p, nil
		}
		lastErr = fmt.Errorf("%s: %w", p.ID(), err)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no providers registered")
	}
	return nil, nil, lastErr
}

func (r *Registry) fallbackOrder(primaryID string) []Provider {
	var out []Provider
	if p, ok := r.providers[primaryID]; ok {
		out = append(out, p)
		if primaryID == "demo" {
			return out
		}
	}
	for _, id := range r.order {
		if id == primaryID || id == "demo" {
			continue
		}
		out = append(out, r.providers[id])
	}
	return out
}
