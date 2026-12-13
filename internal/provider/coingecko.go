package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// CoinGeckoProvider fetches market & global data from CoinGecko v3 API (Free, Demo key, or Pro key).
type CoinGeckoProvider struct {
	id          string
	displayName string
	client      *http.Client
	baseURL     string
	demoKey     string
	proKey      string
	mu          sync.RWMutex
	symbolID    map[string]string
}

func NewCoinGeckoProvider() *CoinGeckoProvider {
	return NewCoinGeckoProviderWithKeys("coingecko", "COINGECKO", "", "", "")
}

func NewCoinGeckoProviderWithKeys(id, name, baseURL, demoKey, proKey string) *CoinGeckoProvider {
	if baseURL == "" {
		if proKey != "" {
			baseURL = "https://pro-api.coingecko.com/api/v3"
		} else {
			baseURL = "https://api.coingecko.com/api/v3"
		}
	}
	disp := strings.ToUpper(name)
	if proKey != "" && id == "coingecko" {
		disp = "COINGECKO PRO"
	} else if demoKey != "" && id == "coingecko" {
		disp = "COINGECKO DEMO"
	}
	return &CoinGeckoProvider{
		id:          id,
		displayName: disp,
		client:      &http.Client{Timeout: 10 * time.Second},
		baseURL:     strings.TrimRight(baseURL, "/"),
		demoKey:     strings.TrimSpace(demoKey),
		proKey:      strings.TrimSpace(proKey),
		symbolID:    map[string]string{"BTC": "bitcoin", "ETH": "ethereum", "SOL": "solana", "BNB": "binancecoin", "XRP": "ripple"},
	}
}

func (c *CoinGeckoProvider) ID() string          { return c.id }
func (c *CoinGeckoProvider) DisplayName() string { return c.displayName }
func (c *CoinGeckoProvider) RequiresKey() bool   { return false }
func (c *CoinGeckoProvider) Capabilities() Capabilities {
	return Capabilities{
		SupportsOHLC:    false,
		SupportsHistory: c.proKey != "" || c.demoKey != "",
		VolumeLabel:     "24H VOL",
	}
}

func (c *CoinGeckoProvider) getJSON(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "coinwatch/0.2")
	if c.proKey != "" {
		req.Header.Set("x-cg-pro-api-key", c.proKey)
	} else if c.demoKey != "" {
		req.Header.Set("x-cg-demo-api-key", c.demoKey)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from coingecko", resp.StatusCode)
	}
	return body, nil
}

type cgMarketItem struct {
	ID                string  `json:"id"`
	Symbol            string  `json:"symbol"`
	Name              string  `json:"name"`
	CurrentPrice      float64 `json:"current_price"`
	MarketCap         float64 `json:"market_cap"`
	MarketCapRank     int     `json:"market_cap_rank"`
	TotalVolume       float64 `json:"total_volume"`
	High24h           float64 `json:"high_24h"`
	Low24h            float64 `json:"low_24h"`
	PriceChangePct24h float64 `json:"price_change_percentage_24h"`
}

func (c *CoinGeckoProvider) ListMarkets(ctx context.Context, limit int) ([]MarketCoin, error) {
	if limit <= 0 || limit > 250 {
		limit = 100
	}
	path := fmt.Sprintf("/coins/markets?vs_currency=usd&order=market_cap_desc&per_page=%d&page=1&sparkline=false", limit)
	body, err := c.getJSON(ctx, path)
	if err != nil {
		return nil, err
	}
	coins, err := parseCoinGeckoMarkets(body)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	for _, mc := range coins {
		if _, ok := c.symbolID[mc.Symbol]; !ok {
			c.symbolID[mc.Symbol] = mc.ProviderID
		}
	}
	c.mu.Unlock()
	return coins, nil
}

func parseCoinGeckoMarkets(body []byte) ([]MarketCoin, error) {
	var raw []cgMarketItem
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode coingecko markets: %w", err)
	}
	now := time.Now()
	coins := make([]MarketCoin, 0, len(raw))
	for i, item := range raw {
		sym := strings.ToUpper(item.Symbol)
		if sym == "" || item.CurrentPrice <= 0 {
			continue
		}
		rank := item.MarketCapRank
		if rank <= 0 {
			rank = i + 1
		}
		coins = append(coins, MarketCoin{
			Symbol:      sym,
			Name:        item.Name,
			ProviderID:  item.ID,
			Price:       item.CurrentPrice,
			Change24h:   item.PriceChangePct24h,
			High24h:     item.High24h,
			Low24h:      item.Low24h,
			Volume24h:   item.TotalVolume,
			MarketCap:   item.MarketCap,
			Rank:        rank,
			LastUpdated: now,
		})
	}
	return coins, nil
}

func cgDays(tf Timeframe) string {
	switch tf {
	case TF15m:
		return "1"
	case TF1h:
		return "7"
	case TF4h:
		return "30"
	case TF1D:
		return "90"
	case TF1W:
		return "365"
	case TF1M:
		return "30"
	case TF6M:
		return "180"
	case TF1Y:
		return "365"
	default:
		return "30"
	}
}

type cgMarketChartResp struct {
	Prices       [][]float64 `json:"prices"`
	TotalVolumes [][]float64 `json:"total_volumes"`
}

func (c *CoinGeckoProvider) resolveID(coin MarketCoin) string {
	id := coin.ProviderID
	if id == "" || strings.HasSuffix(id, "USDT") || strings.Contains(id, "-") {
		c.mu.RLock()
		mapped, ok := c.symbolID[strings.ToUpper(coin.Symbol)]
		c.mu.RUnlock()
		if ok {
			return mapped
		}
		return strings.ToLower(coin.Name)
	}
	return id
}

func (c *CoinGeckoProvider) GetOHLCV(ctx context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error) {
	path := fmt.Sprintf("/coins/%s/market_chart?vs_currency=usd&days=%s", c.resolveID(coin), cgDays(tf))
	body, err := c.getJSON(ctx, path)
	if err != nil {
		return nil, err
	}
	return parseCoinGeckoChart(body, limit)
}

// GetOHLCVBefore fetches older CoinGecko price points via /market_chart/range when a Pro/Demo key is configured.
func (c *CoinGeckoProvider) GetOHLCVBefore(ctx context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) ([]Candle, bool, error) {
	// Free CoinGecko API enforces a strict 365-day historical limit.
	if c.proKey == "" && time.Since(before) >= 355*24*time.Hour {
		return nil, false, nil
	}
	window := 180 * 24 * time.Hour
	if tf == TF15m || tf == TF1h {
		window = 30 * 24 * time.Hour
	} else if tf == TF1Y || tf == TF1W {
		window = 365 * 24 * time.Hour
	}
	toUnix := before.UTC().Unix() - 1
	fromUnix := before.UTC().Add(-window).Unix()
	if c.proKey == "" {
		minAllowed := time.Now().UTC().Add(-364 * 24 * time.Hour).Unix()
		if fromUnix < minAllowed {
			fromUnix = minAllowed
		}
		if fromUnix >= toUnix {
			return nil, false, nil
		}
	}
	path := fmt.Sprintf("/coins/%s/market_chart/range?vs_currency=usd&from=%d&to=%d", c.resolveID(coin), fromUnix, toUnix)
	body, err := c.getJSON(ctx, path)
	if err != nil {
		return nil, false, err
	}
	candles, err := parseCoinGeckoChart(body, limit)
	if err != nil {
		return nil, false, err
	}
	filtered := candles[:0]
	for _, pt := range candles {
		if pt.Time.Before(before) {
			filtered = append(filtered, pt)
		}
	}
	hasMore := len(filtered) > 2 && (c.proKey != "" || time.Since(filtered[0].Time) < 355*24*time.Hour)
	return filtered, hasMore, nil
}

func parseCoinGeckoChart(body []byte, limit int) ([]Candle, error) {
	var resp cgMarketChartResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode coingecko chart: %w", err)
	}
	n := len(resp.Prices)
	if n == 0 {
		return nil, fmt.Errorf("empty coingecko chart")
	}
	candles := make([]Candle, 0, n)
	for i := 0; i < n; i++ {
		if len(resp.Prices[i]) < 2 {
			continue
		}
		ts := time.UnixMilli(int64(resp.Prices[i][0])).UTC()
		price := resp.Prices[i][1]
		if price <= 0 {
			continue
		}
		vol24h := 0.0
		if i < len(resp.TotalVolumes) && len(resp.TotalVolumes[i]) >= 2 {
			vol24h = resp.TotalVolumes[i][1]
		}
		candles = append(candles, Candle{
			Time:   ts,
			Open:   price,
			High:   price,
			Low:    price,
			Close:  price,
			Volume: vol24h,
		})
	}
	if limit > 0 && len(candles) > limit {
		candles = candles[len(candles)-limit:]
	}
	return candles, nil
}

type cgGlobalResp struct {
	Data struct {
		TotalMarketCap    map[string]float64 `json:"total_market_cap"`
		TotalVolume       map[string]float64 `json:"total_volume"`
		MarketCapPct      map[string]float64 `json:"market_cap_percentage"`
		MarketCapChange24 float64            `json:"market_cap_change_percentage_24h_usd"`
	} `json:"data"`
}

func (c *CoinGeckoProvider) GetGlobalStats(ctx context.Context) (GlobalStats, error) {
	body, err := c.getJSON(ctx, "/global")
	if err != nil {
		return GlobalStats{}, err
	}
	var resp cgGlobalResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return GlobalStats{}, err
	}
	return GlobalStats{
		TotalMarketCap: resp.Data.TotalMarketCap["usd"],
		TotalVolume24h: resp.Data.TotalVolume["usd"],
		BTCDominance:   resp.Data.MarketCapPct["btc"],
		MarketCapChg24: resp.Data.MarketCapChange24,
	}, nil
}
