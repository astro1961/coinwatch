package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// EtherscanProvider fetches official Ethereum Explorer V2 stats (ETH price, supply, market cap)
// using a user-supplied Etherscan API key (config or ETHERSCAN_API_KEY env), paired with
// Ethplorer/exchange sources for ERC-20 markets and OHLCV/TGE charts.
type EtherscanProvider struct {
	id           string
	displayName  string
	baseURL      string
	apiKey       string
	client       *http.Client
	candleSource []Provider
}

func NewEtherscanProvider(apiKey string, candleFallbacks ...Provider) *EtherscanProvider {
	return NewEtherscanProviderCustom("etherscan", "ETHERSCAN", "https://api.etherscan.io/v2/api", apiKey, candleFallbacks...)
}

func NewEtherscanProviderCustom(id, name, baseURL, apiKey string, candleFallbacks ...Provider) *EtherscanProvider {
	if baseURL == "" {
		baseURL = "https://api.etherscan.io/v2/api"
	}
	return &EtherscanProvider{
		id:           id,
		displayName:  strings.ToUpper(name),
		baseURL:      strings.TrimRight(baseURL, "/"),
		apiKey:       strings.TrimSpace(apiKey),
		client:       &http.Client{Timeout: 8 * time.Second},
		candleSource: candleFallbacks,
	}
}

func (e *EtherscanProvider) ID() string          { return e.id }
func (e *EtherscanProvider) DisplayName() string { return e.displayName }
func (e *EtherscanProvider) RequiresKey() bool   { return true }
func (e *EtherscanProvider) Capabilities() Capabilities {
	return Capabilities{
		SupportsOHLC:    len(e.candleSource) > 0,
		SupportsHistory: len(e.candleSource) > 0,
		VolumeLabel:     "VOL",
	}
}

func (e *EtherscanProvider) getJSON(ctx context.Context, query string) ([]byte, error) {
	url := fmt.Sprintf("%s?chainid=1&%s&apikey=%s", e.baseURL, query, e.apiKey)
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
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from etherscan", resp.StatusCode)
	}
	return body, nil
}

type etherscanPriceResp struct {
	Status  string `json:"status"`
	Message string `json:"message"`
	Result  struct {
		EthBTC string `json:"ethbtc"`
		EthUSD string `json:"ethusd"`
	} `json:"result"`
}

func parseEtherscanETHPrice(body []byte) (float64, error) {
	var resp etherscanPriceResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, fmt.Errorf("decode etherscan ethprice: %w", err)
	}
	if resp.Status != "1" {
		return 0, fmt.Errorf("etherscan api error: %s", resp.Message)
	}
	p, err := strconv.ParseFloat(resp.Result.EthUSD, 64)
	if err != nil || p <= 0 {
		return 0, fmt.Errorf("invalid etherscan ethusd: %q", resp.Result.EthUSD)
	}
	return p, nil
}

func (e *EtherscanProvider) ListMarkets(ctx context.Context, limit int) ([]MarketCoin, error) {
	body, err := e.getJSON(ctx, "module=stats&action=ethprice")
	if err != nil {
		return nil, err
	}
	ethPrice, err := parseEtherscanETHPrice(body)
	if err != nil {
		return nil, err
	}

	ethCoin := MarketCoin{
		Symbol:      "ETH",
		Name:        "Ethereum (Etherscan)",
		ProviderID:  "eth",
		Price:       ethPrice,
		Rank:        1,
		LastUpdated: time.Now(),
	}

	// Enrich with Ethereum ecosystem tokens if an auxiliary source is available.
	coins := []MarketCoin{ethCoin}
	if len(e.candleSource) > 0 {
		if aux, err := e.candleSource[0].ListMarkets(ctx, limit); err == nil {
			for _, c := range aux {
				if strings.EqualFold(c.Symbol, "ETH") {
					coins[0].Change24h = c.Change24h
					coins[0].High24h = c.High24h
					coins[0].Low24h = c.Low24h
					coins[0].Volume24h = c.Volume24h
					coins[0].MarketCap = c.MarketCap
					continue
				}
				coins = append(coins, c)
			}
		}
	}
	if limit > 0 && len(coins) > limit {
		coins = coins[:limit]
	}
	for i := range coins {
		coins[i].Rank = i + 1
	}
	return coins, nil
}

func (e *EtherscanProvider) GetOHLCV(ctx context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error) {
	for _, src := range e.candleSource {
		if candles, err := src.GetOHLCV(ctx, coin, tf, limit); err == nil && len(candles) > 0 {
			return candles, nil
		}
	}
	return nil, fmt.Errorf("no OHLCV source for etherscan")
}

func (e *EtherscanProvider) GetOHLCVBefore(ctx context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) ([]Candle, bool, error) {
	for _, src := range e.candleSource {
		hp, ok := src.(HistoryProvider)
		if !ok {
			continue
		}
		if candles, hasMore, err := hp.GetOHLCVBefore(ctx, coin, tf, before, limit); err == nil {
			return candles, hasMore, nil
		}
	}
	return nil, false, nil
}

func (e *EtherscanProvider) GetGlobalStats(ctx context.Context) (GlobalStats, error) {
	return GlobalStats{}, nil
}
