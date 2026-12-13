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

// EthplorerProvider fetches Ethereum & top ERC-20 token markets from Ethplorer (free Ethereum Explorer API
// using built-in "freekey" or an optional user-provided API key), with hybrid exchange OHLCV/TGE charts.
type EthplorerProvider struct {
	id           string
	displayName  string
	baseURL      string
	apiKey       string
	client       *http.Client
	candleSource []Provider
}

func NewEthplorerProvider(apiKey string, candleFallbacks ...Provider) *EthplorerProvider {
	return NewEthplorerProviderCustom("ethplorer", "ETHPLORER", "https://api.ethplorer.io", apiKey, candleFallbacks...)
}

func NewEthplorerProviderCustom(id, name, baseURL, apiKey string, candleFallbacks ...Provider) *EthplorerProvider {
	k := strings.TrimSpace(apiKey)
	if k == "" {
		k = "freekey"
	}
	if baseURL == "" {
		baseURL = "https://api.ethplorer.io"
	}
	return &EthplorerProvider{
		id:           id,
		displayName:  strings.ToUpper(name),
		baseURL:      strings.TrimRight(baseURL, "/"),
		apiKey:       k,
		client:       &http.Client{Timeout: 8 * time.Second},
		candleSource: candleFallbacks,
	}
}

func (e *EthplorerProvider) ID() string          { return e.id }
func (e *EthplorerProvider) DisplayName() string { return e.displayName }
func (e *EthplorerProvider) RequiresKey() bool   { return false }
func (e *EthplorerProvider) Capabilities() Capabilities {
	return Capabilities{
		SupportsOHLC:    len(e.candleSource) > 0,
		SupportsHistory: len(e.candleSource) > 0,
		VolumeLabel:     "VOL",
	}
}

type ethplorerTopResp struct {
	Tokens []struct {
		Address string          `json:"address"`
		Name    string          `json:"name"`
		Symbol  string          `json:"symbol"`
		Volume  float64         `json:"volume"`
		Cap     float64         `json:"cap"`
		Price   json.RawMessage `json:"price"` // can be object or bool false!
	} `json:"tokens"`
}

type ethplorerPriceObj struct {
	Rate         float64 `json:"rate"`
	Diff         float64 `json:"diff"`
	Volume24h    float64 `json:"volume24h"`
	MarketCapUSD float64 `json:"marketCapUsd"`
}

func parseEthplorerTop(body []byte, limit int) ([]MarketCoin, error) {
	var resp ethplorerTopResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode ethplorer top: %w", err)
	}
	now := time.Now()
	seen := make(map[string]bool)
	coins := make([]MarketCoin, 0, len(resp.Tokens))
	for _, tk := range resp.Tokens {
		sym := strings.ToUpper(strings.TrimSpace(tk.Symbol))
		if sym == "" || seen[sym] {
			continue
		}
		var po ethplorerPriceObj
		if err := json.Unmarshal(tk.Price, &po); err != nil || po.Rate <= 0 {
			continue
		}
		seen[sym] = true
		vol := po.Volume24h
		if vol <= 0 {
			vol = tk.Volume
		}
		mcap := po.MarketCapUSD
		if mcap <= 0 {
			mcap = tk.Cap
		}
		coins = append(coins, MarketCoin{
			Symbol:      sym,
			Name:        tk.Name,
			ProviderID:  tk.Address,
			Price:       po.Rate,
			Change24h:   po.Diff,
			Volume24h:   vol,
			MarketCap:   mcap,
			LastUpdated: now,
		})
	}
	if limit > 0 && len(coins) > limit {
		coins = coins[:limit]
	}
	for i := range coins {
		coins[i].Rank = i + 1
	}
	return coins, nil
}

func (e *EthplorerProvider) ListMarkets(ctx context.Context, limit int) ([]MarketCoin, error) {
	if limit <= 0 || limit > 50 {
		limit = 50 // Ethplorer freekey caps /getTop at 50 tokens
	}
	url := fmt.Sprintf("%s/getTop?apiKey=%s&criteria=cap&limit=%d", e.baseURL, e.apiKey, limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from ethplorer", resp.StatusCode)
	}
	return parseEthplorerTop(body, limit)
}

func (e *EthplorerProvider) GetOHLCV(ctx context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error) {
	sym := strings.ToUpper(coin.Symbol)
	if sym == "WBTC" || sym == "CBBTC" {
		sym = "BTC"
	} else if sym == "WETH" || sym == "STETH" {
		sym = "ETH"
	}
	var lastErr error
	for _, src := range e.candleSource {
		if candles, err := src.GetOHLCV(ctx, MarketCoin{Symbol: sym, Name: coin.Name}, tf, limit); err == nil && len(candles) > 0 {
			return candles, nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no candle source for %s", coin.Symbol)
	}
	return nil, lastErr
}

func (e *EthplorerProvider) GetOHLCVBefore(ctx context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) ([]Candle, bool, error) {
	sym := strings.ToUpper(coin.Symbol)
	if sym == "WBTC" || sym == "CBBTC" {
		sym = "BTC"
	} else if sym == "WETH" || sym == "STETH" {
		sym = "ETH"
	}
	for _, src := range e.candleSource {
		hp, ok := src.(HistoryProvider)
		if !ok {
			continue
		}
		if candles, hasMore, err := hp.GetOHLCVBefore(ctx, MarketCoin{Symbol: sym, Name: coin.Name}, tf, before, limit); err == nil {
			return candles, hasMore, nil
		}
	}
	return nil, false, nil
}

func (e *EthplorerProvider) GetGlobalStats(ctx context.Context) (GlobalStats, error) {
	return GlobalStats{}, nil
}
