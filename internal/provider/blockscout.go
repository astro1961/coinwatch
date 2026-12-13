package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Top Ethereum Mainnet ERC-20 contract addresses queried directly on Blockscout v2
// (single-token endpoints return in ~150-300ms vs full table scan timeouts on /tokens?type=ERC-20).
var ethMainnetTokens = []string{
	"0x2260FAC5E5542a773Aa44fBCfeDf7C193bc2C599", // WBTC
	"0x514910771AF9Ca656af840dff83E8264EcF986CA", // LINK
	"0x1f9840a85d5aF5bf1D1762F925BDADdC4201F984", // UNI
	"0x7Fc66500c84A76Ad7e9c93437bFc5Ac33E2DDaE9", // AAVE
	"0x5A98FcBEA516Cf06857215779Fd812CA3beF1B32", // LDO
	"0x6982508145454Ce325dDbE47a25d4ec3d2311933", // PEPE
	"0x95aD61b0a150d79219dCF64E1E6Cc01f0B64C4cE", // SHIB
	"0x57e114B691Db790C35207b2e685D4A43181e6061", // ENA
	"0xfAbA6f8e4a5E8Ab82F62fe7C39859FA577269BE3", // ONDO
	"0x808507121B80c02388fAd14726482e061B8da827", // PENDLE
	"0xC18360217D8F7Ab5e7c516566761Ea12Ce7F9D72", // ENS
	"0xD533a949740bb3306d119CC777fa900bA034cd52", // CRV
	"0xc00e94Cb662C3520282E6f5717214004A7f26888", // COMP
	"0xc944E90C64B2c07662A292be6244BDf05Cda44a7", // GRT
	"0xF57e7e7C23978C3cAEC3C3548E3D615c346e79fF", // IMX
	"0x163f8C2467924be0ae7B5347228CABF260318753", // WLD
	"0xB50721BCf8d664c30412Cfbc6cf7a15145234ad1", // ARB
	"0x45804880De22913dAFE09f4980848ECE6EcbAf78", // PAXG
}

// BlockscoutProvider fetches keyless on-chain market & token data from Blockscout v2 API
// (defaults to Ethereum Mainnet https://eth.blockscout.com, supports any EVM Blockscout instance).
type BlockscoutProvider struct {
	id           string
	displayName  string
	baseURL      string
	apiKey       string
	nativeSymbol string
	nativeName   string
	client       *http.Client
	candleSource []Provider
}

func NewBlockscoutProvider(apiKey string, candleFallbacks ...Provider) *BlockscoutProvider {
	return &BlockscoutProvider{
		id:           "blockscout",
		displayName:  "BLOCKSCOUT",
		baseURL:      "https://eth.blockscout.com",
		apiKey:       strings.TrimSpace(apiKey),
		nativeSymbol: "ETH",
		nativeName:   "Ethereum",
		client:       &http.Client{Timeout: 8 * time.Second},
		candleSource: candleFallbacks,
	}
}

func NewBlockscoutProviderCustom(id, name, baseURL, apiKey string, candleFallbacks ...Provider) *BlockscoutProvider {
	return &BlockscoutProvider{
		id:           id,
		displayName:  strings.ToUpper(name),
		baseURL:      strings.TrimRight(baseURL, "/"),
		apiKey:       strings.TrimSpace(apiKey),
		nativeSymbol: "ETH",
		nativeName:   "Ethereum",
		client:       &http.Client{Timeout: 8 * time.Second},
		candleSource: candleFallbacks,
	}
}

func (b *BlockscoutProvider) ID() string          { return b.id }
func (b *BlockscoutProvider) DisplayName() string { return b.displayName }
func (b *BlockscoutProvider) RequiresKey() bool   { return false }
func (b *BlockscoutProvider) Capabilities() Capabilities {
	return Capabilities{
		SupportsOHLC:    len(b.candleSource) > 0,
		SupportsHistory: len(b.candleSource) > 0,
		VolumeLabel:     "VOL",
	}
}

func (b *BlockscoutProvider) getJSON(ctx context.Context, path string) ([]byte, error) {
	fullURL := b.baseURL + path
	if b.apiKey != "" {
		sep := "?"
		if strings.Contains(fullURL, "?") {
			sep = "&"
		}
		fullURL += sep + "apikey=" + b.apiKey
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from blockscout", resp.StatusCode)
	}
	return body, nil
}

type blockscoutStats struct {
	CoinPrice     string  `json:"coin_price"`
	CoinChangePct float64 `json:"coin_price_change_percentage"`
	MarketCap     string  `json:"market_cap"`
}

type blockscoutToken struct {
	AddressHash    string `json:"address_hash"`
	Name           string `json:"name"`
	Symbol         string `json:"symbol"`
	ExchangeRate   string `json:"exchange_rate"`
	Volume24h      string `json:"volume_24h"`
	CircMarketCap  string `json:"circulating_market_cap"`
}

func parseBlockscoutStats(body []byte, sym, name string) (MarketCoin, error) {
	var st blockscoutStats
	if err := json.Unmarshal(body, &st); err != nil {
		return MarketCoin{}, err
	}
	price, _ := strconv.ParseFloat(st.CoinPrice, 64)
	mcap, _ := strconv.ParseFloat(st.MarketCap, 64)
	if price <= 0 {
		return MarketCoin{}, fmt.Errorf("blockscout stats has no coin_price")
	}
	return MarketCoin{
		Symbol:      sym,
		Name:        name,
		ProviderID:  "native",
		Price:       price,
		Change24h:   st.CoinChangePct,
		MarketCap:   mcap,
		LastUpdated: time.Now(),
	}, nil
}

func parseBlockscoutToken(body []byte) (MarketCoin, bool) {
	var tk blockscoutToken
	if err := json.Unmarshal(body, &tk); err != nil {
		return MarketCoin{}, false
	}
	price, _ := strconv.ParseFloat(tk.ExchangeRate, 64)
	if price <= 0 || tk.Symbol == "" {
		return MarketCoin{}, false
	}
	vol, _ := strconv.ParseFloat(tk.Volume24h, 64)
	mcap, _ := strconv.ParseFloat(tk.CircMarketCap, 64)
	return MarketCoin{
		Symbol:      strings.ToUpper(tk.Symbol),
		Name:        tk.Name,
		ProviderID:  tk.AddressHash,
		Price:       price,
		Volume24h:   vol,
		MarketCap:   mcap,
		LastUpdated: time.Now(),
	}, true
}

func (b *BlockscoutProvider) ListMarkets(ctx context.Context, limit int) ([]MarketCoin, error) {
	statsBody, err := b.getJSON(ctx, "/api/v2/stats")
	if err != nil {
		return nil, err
	}
	var coins []MarketCoin
	if native, err := parseBlockscoutStats(statsBody, b.nativeSymbol, b.nativeName); err == nil {
		coins = append(coins, native)
	}

	// Query top Ethereum mainnet ERC-20 tokens concurrently with bounded concurrency.
	if strings.Contains(b.baseURL, "eth.blockscout.com") {
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		for _, addr := range ethMainnetTokens {
			wg.Add(1)
			go func(a string) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-tctx.Done():
					return
				}
				body, err := b.getJSON(tctx, "/api/v2/tokens/"+a)
				if err != nil {
					return
				}
				if mc, ok := parseBlockscoutToken(body); ok {
					mu.Lock()
					coins = append(coins, mc)
					mu.Unlock()
				}
			}(addr)
		}
		wg.Wait()
	} else {
		// Generic custom Blockscout instance (L2s, testnets, sidechains)
		tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if body, err := b.getJSON(tctx, "/api/v2/tokens?type=ERC-20"); err == nil {
			var listResp struct {
				Items []json.RawMessage `json:"items"`
			}
			if json.Unmarshal(body, &listResp) == nil {
				for _, item := range listResp.Items {
					if mc, ok := parseBlockscoutToken(item); ok {
						coins = append(coins, mc)
					}
				}
			}
		}
	}

	if len(coins) == 0 {
		return nil, fmt.Errorf("blockscout returned no priced assets")
	}

	// Keep native ETH first, sort remaining tokens by MarketCap desc.
	if len(coins) > 1 {
		sort.Slice(coins[1:], func(i, j int) bool {
			return coins[1+i].MarketCap > coins[1+j].MarketCap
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

type blockscoutMarketChart struct {
	ChartData []struct {
		ClosingPrice string `json:"closing_price"`
		Date         string `json:"date"`
		MarketCap    string `json:"market_cap"`
	} `json:"chart_data"`
}

func (b *BlockscoutProvider) getNativeMarketChart(ctx context.Context, limit int) ([]Candle, error) {
	body, err := b.getJSON(ctx, "/api/v2/stats/charts/market")
	if err != nil {
		return nil, err
	}
	var resp blockscoutMarketChart
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	candles := make([]Candle, 0, len(resp.ChartData))
	for _, pt := range resp.ChartData {
		ts, err := time.Parse("2006-01-02", pt.Date)
		if err != nil {
			continue
		}
		p, _ := strconv.ParseFloat(pt.ClosingPrice, 64)
		if p <= 0 {
			continue
		}
		candles = append(candles, Candle{
			Time:  ts.UTC(),
			Open:  p,
			High:  p,
			Low:   p,
			Close: p,
		})
	}
	sort.Slice(candles, func(i, j int) bool { return candles[i].Time.Before(candles[j].Time) })
	if limit > 0 && len(candles) > limit {
		candles = candles[len(candles)-limit:]
	}
	return candles, nil
}

func (b *BlockscoutProvider) GetOHLCV(ctx context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error) {
	// Prefer exchange OHLCV candles so volume histograms, intraday intervals, and candlesticks work fully.
	sym := strings.ToUpper(coin.Symbol)
	if sym == "WBTC" {
		sym = "BTC"
	}
	for _, src := range b.candleSource {
		if candles, err := src.GetOHLCV(ctx, MarketCoin{Symbol: sym, Name: coin.Name}, tf, limit); err == nil && len(candles) > 0 {
			return candles, nil
		}
	}
	if strings.EqualFold(coin.Symbol, b.nativeSymbol) {
		return b.getNativeMarketChart(ctx, limit)
	}
	return nil, fmt.Errorf("no OHLCV source available for %s", coin.Symbol)
}

func (b *BlockscoutProvider) GetOHLCVBefore(ctx context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) ([]Candle, bool, error) {
	sym := strings.ToUpper(coin.Symbol)
	if sym == "WBTC" {
		sym = "BTC"
	}
	for _, src := range b.candleSource {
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

func (b *BlockscoutProvider) GetGlobalStats(ctx context.Context) (GlobalStats, error) {
	return GlobalStats{}, nil
}
