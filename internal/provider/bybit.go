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
	"time"
)

// BybitProvider fetches keyless public spot market data & deep OHLCV history from Bybit v5 API.
type BybitProvider struct {
	id          string
	displayName string
	client      *http.Client
	baseURL     string
}

func NewBybitProvider() *BybitProvider {
	return &BybitProvider{
		id:          "bybit",
		displayName: "BYBIT",
		client:      &http.Client{Timeout: 8 * time.Second},
		baseURL:     "https://api.bybit.com",
	}
}

func NewBybitProviderCustom(id, name, baseURL string) *BybitProvider {
	return &BybitProvider{
		id:          id,
		displayName: strings.ToUpper(name),
		client:      &http.Client{Timeout: 8 * time.Second},
		baseURL:     strings.TrimRight(baseURL, "/"),
	}
}

func (b *BybitProvider) ID() string          { return b.id }
func (b *BybitProvider) DisplayName() string { return b.displayName }
func (b *BybitProvider) RequiresKey() bool   { return false }
func (b *BybitProvider) Capabilities() Capabilities {
	return Capabilities{
		SupportsOHLC:    true,
		SupportsHistory: true,
		VolumeLabel:     "VOL",
	}
}

func (b *BybitProvider) getJSON(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from bybit", resp.StatusCode)
	}
	return body, nil
}

type bybitTickersResp struct {
	RetCode int `json:"retCode"`
	Result  struct {
		List []struct {
			Symbol      string `json:"symbol"`
			LastPrice   string `json:"lastPrice"`
			Price24hPcnt string `json:"price24hPcnt"`
			HighPrice24h string `json:"highPrice24h"`
			LowPrice24h  string `json:"lowPrice24h"`
			Turnover24h  string `json:"turnover24h"`
		} `json:"list"`
	} `json:"result"`
}

func (b *BybitProvider) ListMarkets(ctx context.Context, limit int) ([]MarketCoin, error) {
	body, err := b.getJSON(ctx, "/v5/market/tickers?category=spot")
	if err != nil {
		return nil, err
	}
	return parseBybitTickers(body, limit)
}

func parseBybitTickers(body []byte, limit int) ([]MarketCoin, error) {
	var resp bybitTickersResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode bybit tickers: %w", err)
	}
	if resp.RetCode != 0 {
		return nil, fmt.Errorf("bybit error code %d", resp.RetCode)
	}
	now := time.Now()
	coins := make([]MarketCoin, 0, 150)
	for _, t := range resp.Result.List {
		if !strings.HasSuffix(t.Symbol, "USDT") {
			continue
		}
		base := strings.TrimSuffix(t.Symbol, "USDT")
		if base == "" || isLeveragedOrStableBase(base) {
			continue
		}
		price, err := strconv.ParseFloat(t.LastPrice, 64)
		if err != nil || price <= 0 {
			continue
		}
		vol, _ := strconv.ParseFloat(t.Turnover24h, 64)
		if vol < 100_000 {
			continue
		}
		pcnt, _ := strconv.ParseFloat(t.Price24hPcnt, 64)
		hi, _ := strconv.ParseFloat(t.HighPrice24h, 64)
		lo, _ := strconv.ParseFloat(t.LowPrice24h, 64)
		coins = append(coins, MarketCoin{
			Symbol:      base,
			Name:        CoinDisplayName(base),
			ProviderID:  t.Symbol,
			Price:       price,
			Change24h:   pcnt * 100.0,
			High24h:     hi,
			Low24h:      lo,
			Volume24h:   vol,
			LastUpdated: now,
		})
	}
	sort.Slice(coins, func(i, j int) bool {
		return coins[i].Volume24h > coins[j].Volume24h
	})
	if limit > 0 && len(coins) > limit {
		coins = coins[:limit]
	}
	for i := range coins {
		coins[i].Rank = i + 1
	}
	return coins, nil
}

func bybitInterval(tf Timeframe) string {
	switch tf {
	case TF15m:
		return "15"
	case TF1h:
		return "60"
	case TF4h, TF1M:
		return "240"
	case TF1D, TF6M, TF1Y:
		return "D"
	case TF1W:
		return "W"
	default:
		return "240"
	}
}

type bybitKlineResp struct {
	RetCode int `json:"retCode"`
	Result  struct {
		List [][]string `json:"list"`
	} `json:"result"`
}

func (b *BybitProvider) GetOHLCV(ctx context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error) {
	if limit <= 0 {
		limit = tf.FetchLimit()
	}
	if limit > 1000 {
		limit = 1000
	}
	sym := strings.ToUpper(coin.Symbol) + "USDT"
	path := fmt.Sprintf("/v5/market/kline?category=spot&symbol=%s&interval=%s&limit=%d", sym, bybitInterval(tf), limit)
	body, err := b.getJSON(ctx, path)
	if err != nil {
		return nil, err
	}
	return parseBybitKlines(body)
}

func (b *BybitProvider) GetOHLCVBefore(ctx context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) ([]Candle, bool, error) {
	if limit <= 0 {
		limit = 500
	}
	if limit > 1000 {
		limit = 1000
	}
	endMs := before.UTC().UnixMilli() - 1
	if endMs <= 0 {
		return nil, false, nil
	}
	sym := strings.ToUpper(coin.Symbol) + "USDT"
	path := fmt.Sprintf("/v5/market/kline?category=spot&symbol=%s&interval=%s&end=%d&limit=%d", sym, bybitInterval(tf), endMs, limit)
	body, err := b.getJSON(ctx, path)
	if err != nil {
		return nil, false, err
	}
	candles, err := parseBybitKlines(body)
	if err != nil {
		return nil, false, err
	}
	filtered := candles[:0]
	for _, c := range candles {
		if c.Time.Before(before) {
			filtered = append(filtered, c)
		}
	}
	return filtered, len(candles) >= limit && len(filtered) > 0, nil
}

func parseBybitKlines(body []byte) ([]Candle, error) {
	var resp bybitKlineResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode bybit klines: %w", err)
	}
	if resp.RetCode != 0 {
		return nil, fmt.Errorf("bybit kline error %d", resp.RetCode)
	}
	candles := make([]Candle, 0, len(resp.Result.List))
	for _, row := range resp.Result.List {
		if len(row) < 7 {
			continue
		}
		tsMs, err := strconv.ParseInt(row[0], 10, 64)
		if err != nil {
			continue
		}
		op, _ := strconv.ParseFloat(row[1], 64)
		hi, _ := strconv.ParseFloat(row[2], 64)
		lo, _ := strconv.ParseFloat(row[3], 64)
		cl, _ := strconv.ParseFloat(row[4], 64)
		turn, _ := strconv.ParseFloat(row[6], 64)
		if turn <= 0 {
			vol, _ := strconv.ParseFloat(row[5], 64)
			turn = vol * cl
		}
		if cl <= 0 {
			continue
		}
		candles = append(candles, Candle{
			Time:   time.UnixMilli(tsMs).UTC(),
			Open:   op,
			High:   hi,
			Low:    lo,
			Close:  cl,
			Volume: turn,
		})
	}
	// Bybit returns newest first; reverse chronologically.
	for i, j := 0, len(candles)-1; i < j; i, j = i+1, j-1 {
		candles[i], candles[j] = candles[j], candles[i]
	}
	return candles, nil
}

func (b *BybitProvider) GetGlobalStats(ctx context.Context) (GlobalStats, error) {
	return GlobalStats{}, nil
}
