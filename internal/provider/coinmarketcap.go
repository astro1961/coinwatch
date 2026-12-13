package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CoinMarketCapProvider fetches rankings, market cap, and global metrics from CoinMarketCap Pro API,
// delegating OHLCV candle charts & TGE history backfill cleanly to exchange providers.
type CoinMarketCapProvider struct {
	client       *http.Client
	baseURL      string
	apiKey       string
	candleSource []Provider
}

func NewCoinMarketCapProvider(apiKey string, candleFallbacks ...Provider) *CoinMarketCapProvider {
	return &CoinMarketCapProvider{
		client:       &http.Client{Timeout: 10 * time.Second},
		baseURL:      "https://pro-api.coinmarketcap.com",
		apiKey:       strings.TrimSpace(apiKey),
		candleSource: candleFallbacks,
	}
}

func (c *CoinMarketCapProvider) ID() string          { return "coinmarketcap" }
func (c *CoinMarketCapProvider) DisplayName() string { return "CMC PRO" }
func (c *CoinMarketCapProvider) RequiresKey() bool   { return true }
func (c *CoinMarketCapProvider) Capabilities() Capabilities {
	return Capabilities{
		SupportsOHLC:    len(c.candleSource) > 0,
		SupportsHistory: len(c.candleSource) > 0,
		VolumeLabel:     "VOL",
	}
}

func (c *CoinMarketCapProvider) getJSON(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CMC_PRO_API_KEY", c.apiKey)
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
		return nil, fmt.Errorf("HTTP %d from coinmarketcap", resp.StatusCode)
	}
	return body, nil
}

type cmcListingsResp struct {
	Data []struct {
		ID      int    `json:"id"`
		Name    string `json:"name"`
		Symbol  string `json:"symbol"`
		CMCRank int    `json:"cmc_rank"`
		Quote   map[string]struct {
			Price            float64 `json:"price"`
			Volume24h        float64 `json:"volume_24h"`
			PercentChange24h float64 `json:"percent_change_24h"`
			MarketCap        float64 `json:"market_cap"`
		} `json:"quote"`
	} `json:"data"`
}

func (c *CoinMarketCapProvider) ListMarkets(ctx context.Context, limit int) ([]MarketCoin, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	path := fmt.Sprintf("/v1/cryptocurrency/listings/latest?start=1&limit=%d&convert=USD", limit)
	body, err := c.getJSON(ctx, path)
	if err != nil {
		return nil, err
	}
	return parseCMCListings(body)
}

func parseCMCListings(body []byte) ([]MarketCoin, error) {
	var resp cmcListingsResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode cmc listings: %w", err)
	}
	now := time.Now()
	coins := make([]MarketCoin, 0, len(resp.Data))
	for i, d := range resp.Data {
		q, ok := d.Quote["USD"]
		if !ok || q.Price <= 0 {
			continue
		}
		rank := d.CMCRank
		if rank <= 0 {
			rank = i + 1
		}
		coins = append(coins, MarketCoin{
			Symbol:      strings.ToUpper(d.Symbol),
			Name:        d.Name,
			ProviderID:  fmt.Sprintf("%d", d.ID),
			Price:       q.Price,
			Change24h:   q.PercentChange24h,
			Volume24h:   q.Volume24h,
			MarketCap:   q.MarketCap,
			Rank:        rank,
			LastUpdated: now,
		})
	}
	return coins, nil
}

func (c *CoinMarketCapProvider) GetOHLCV(ctx context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error) {
	var lastErr error
	for _, src := range c.candleSource {
		candles, err := src.GetOHLCV(ctx, MarketCoin{Symbol: coin.Symbol, Name: coin.Name}, tf, limit)
		if err == nil && len(candles) > 0 {
			return candles, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no candle source configured for CMC")
	}
	return nil, lastErr
}

func (c *CoinMarketCapProvider) GetOHLCVBefore(ctx context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) ([]Candle, bool, error) {
	var lastErr error
	for _, src := range c.candleSource {
		hp, ok := src.(HistoryProvider)
		if !ok {
			continue
		}
		candles, hasMore, err := hp.GetOHLCVBefore(ctx, MarketCoin{Symbol: coin.Symbol, Name: coin.Name}, tf, before, limit)
		if err == nil {
			return candles, hasMore, nil
		}
		lastErr = err
	}
	return nil, false, lastErr
}

type cmcGlobalResp struct {
	Data struct {
		BTCDominance float64 `json:"btc_dominance"`
		Quote        map[string]struct {
			TotalMarketCap float64 `json:"total_market_cap"`
			TotalVolume24h float64 `json:"total_volume_24h"`
			MarketCapChg24 float64 `json:"total_market_cap_yesterday_percentage_change"`
		} `json:"quote"`
	} `json:"data"`
}

func (c *CoinMarketCapProvider) GetGlobalStats(ctx context.Context) (GlobalStats, error) {
	body, err := c.getJSON(ctx, "/v1/global-metrics/quotes/latest")
	if err != nil {
		return GlobalStats{}, err
	}
	var resp cmcGlobalResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return GlobalStats{}, err
	}
	q := resp.Data.Quote["USD"]
	return GlobalStats{
		TotalMarketCap: q.TotalMarketCap,
		TotalVolume24h: q.TotalVolume24h,
		BTCDominance:   resp.Data.BTCDominance,
		MarketCapChg24: q.MarketCapChg24,
	}, nil
}
