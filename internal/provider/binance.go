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

	"github.com/gorilla/websocket"
)

// BinanceProvider fetches keyless public market data & WebSocket ticks from Binance Vision / Spot API.
type BinanceProvider struct {
	id          string
	displayName string
	client      *http.Client
	endpoints   []string
	wsEndpoints []string
}

// NewBinanceProvider creates a keyless Binance public data provider.
func NewBinanceProvider() *BinanceProvider {
	return &BinanceProvider{
		id:          "binance",
		displayName: "BINANCE",
		client:      &http.Client{Timeout: 8 * time.Second},
		endpoints: []string{
			"https://data-api.binance.vision",
			"https://api.binance.com",
		},
		wsEndpoints: []string{
			"wss://data-stream.binance.vision/ws/!miniTicker@arr",
			"wss://stream.binance.com:9443/ws/!miniTicker@arr",
		},
	}
}

// NewBinanceProviderCustom creates a Binance-compatible custom source pointing to baseURL.
func NewBinanceProviderCustom(id, name, baseURL string) *BinanceProvider {
	return &BinanceProvider{
		id:          id,
		displayName: strings.ToUpper(name),
		client:      &http.Client{Timeout: 8 * time.Second},
		endpoints:   []string{strings.TrimRight(baseURL, "/")},
	}
}

func (b *BinanceProvider) ID() string          { return b.id }
func (b *BinanceProvider) DisplayName() string { return b.displayName }
func (b *BinanceProvider) RequiresKey() bool   { return false }
func (b *BinanceProvider) Capabilities() Capabilities {
	return Capabilities{
		SupportsOHLC:    true,
		SupportsHistory: true,
		SupportsStream:  len(b.wsEndpoints) > 0,
		VolumeLabel:     "VOL",
	}
}

func (b *BinanceProvider) getJSON(ctx context.Context, path string) ([]byte, error) {
	var lastErr error
	for _, base := range b.endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Accept", "application/json")
		resp, err := b.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode == http.StatusOK {
			return body, nil
		}
		lastErr = fmt.Errorf("HTTP %d from %s", resp.StatusCode, base)
	}
	return nil, lastErr
}

type binanceTicker24h struct {
	Symbol             string `json:"symbol"`
	PriceChangePercent string `json:"priceChangePercent"`
	LastPrice          string `json:"lastPrice"`
	HighPrice          string `json:"highPrice"`
	LowPrice           string `json:"lowPrice"`
	QuoteVolume        string `json:"quoteVolume"`
}

func (b *BinanceProvider) ListMarkets(ctx context.Context, limit int) ([]MarketCoin, error) {
	body, err := b.getJSON(ctx, "/api/v3/ticker/24hr")
	if err != nil {
		return nil, err
	}
	return parseBinanceTickers(body, limit)
}

func parseBinanceTickers(body []byte, limit int) ([]MarketCoin, error) {
	var raw []binanceTicker24h
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode binance tickers: %w", err)
	}
	now := time.Now()
	coins := make([]MarketCoin, 0, 200)
	for _, t := range raw {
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
		vol, _ := strconv.ParseFloat(t.QuoteVolume, 64)
		if vol < 100_000 {
			continue
		}
		chg, _ := strconv.ParseFloat(t.PriceChangePercent, 64)
		hi, _ := strconv.ParseFloat(t.HighPrice, 64)
		lo, _ := strconv.ParseFloat(t.LowPrice, 64)

		coins = append(coins, MarketCoin{
			Symbol:      base,
			Name:        CoinDisplayName(base),
			ProviderID:  t.Symbol,
			Price:       price,
			Change24h:   chg,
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

func binanceInterval(tf Timeframe) string {
	switch tf {
	case TF15m:
		return "15m"
	case TF1h:
		return "1h"
	case TF4h:
		return "4h"
	case TF1D:
		return "1d"
	case TF1W:
		return "1w"
	case TF1M:
		return "4h"
	case TF6M, TF1Y:
		return "1d"
	default:
		return "4h"
	}
}

func (b *BinanceProvider) pairFor(coin MarketCoin) string {
	if strings.HasSuffix(coin.ProviderID, "USDT") && !strings.Contains(coin.ProviderID, "-") {
		return coin.ProviderID
	}
	return strings.ToUpper(coin.Symbol) + "USDT"
}

func (b *BinanceProvider) GetOHLCV(ctx context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error) {
	if limit <= 0 {
		limit = tf.FetchLimit()
	}
	if limit > 1000 {
		limit = 1000
	}
	path := fmt.Sprintf("/api/v3/klines?symbol=%s&interval=%s&limit=%d", b.pairFor(coin), binanceInterval(tf), limit)
	body, err := b.getJSON(ctx, path)
	if err != nil {
		return nil, err
	}
	return parseBinanceKlines(body)
}

// GetOHLCVBefore fetches older candles strictly before `before`, enabling lazy backfill back to TGE/listing.
func (b *BinanceProvider) GetOHLCVBefore(ctx context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) ([]Candle, bool, error) {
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
	path := fmt.Sprintf("/api/v3/klines?symbol=%s&interval=%s&endTime=%d&limit=%d", b.pairFor(coin), binanceInterval(tf), endMs, limit)
	body, err := b.getJSON(ctx, path)
	if err != nil {
		return nil, false, err
	}
	candles, err := parseBinanceKlines(body)
	if err != nil {
		return nil, false, err
	}
	// Trim any candle >= before for strict deduplication.
	filtered := candles[:0]
	for _, c := range candles {
		if c.Time.Before(before) {
			filtered = append(filtered, c)
		}
	}
	hasMore := len(candles) >= limit && len(filtered) > 0
	return filtered, hasMore, nil
}

// SubscribeTickers opens a live Binance !miniTicker@arr WebSocket stream filtered to tracked symbols.
func (b *BinanceProvider) SubscribeTickers(ctx context.Context, symbols []string) (<-chan TickerUpdate, error) {
	if len(b.wsEndpoints) == 0 {
		return nil, fmt.Errorf("websocket not configured")
	}
	watch := make(map[string]string, len(symbols))
	for _, s := range symbols {
		u := strings.ToUpper(strings.TrimSpace(s))
		if u != "" {
			watch[u+"USDT"] = u
		}
	}

	dialer := websocket.Dialer{HandshakeTimeout: 6 * time.Second}
	var conn *websocket.Conn
	var lastErr error
	for _, wsURL := range b.wsEndpoints {
		c, _, err := dialer.DialContext(ctx, wsURL, nil)
		if err == nil {
			conn = c
			break
		}
		lastErr = err
	}
	if conn == nil {
		return nil, lastErr
	}

	ch := make(chan TickerUpdate, 64)
	go func() {
		defer close(ch)
		defer conn.Close()
		go func() {
			<-ctx.Done()
			_ = conn.Close()
		}()

		type miniTicker struct {
			Symbol   string `json:"s"`
			Close    string `json:"c"`
			Open     string `json:"o"`
			QuoteVol string `json:"q"`
			EventMs  int64  `json:"E"`
		}
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var arr []miniTicker
			if err := json.Unmarshal(data, &arr); err != nil {
				continue
			}
			for _, mt := range arr {
				sym, ok := watch[mt.Symbol]
				if len(watch) > 0 && !ok {
					continue
				}
				if !ok {
					if !strings.HasSuffix(mt.Symbol, "USDT") {
						continue
					}
					sym = strings.TrimSuffix(mt.Symbol, "USDT")
				}
				price, err := strconv.ParseFloat(mt.Close, 64)
				if err != nil || price <= 0 {
					continue
				}
				op, _ := strconv.ParseFloat(mt.Open, 64)
				chg := 0.0
				if op > 0 {
					chg = ((price - op) / op) * 100.0
				}
				qvol, _ := strconv.ParseFloat(mt.QuoteVol, 64)
				ts := time.UnixMilli(mt.EventMs).UTC()
				if mt.EventMs <= 0 {
					ts = time.Now().UTC()
				}
				select {
				case ch <- TickerUpdate{
					Symbol:    sym,
					Price:     price,
					Change24h: chg,
					Volume24h: qvol,
					Time:      ts,
				}:
				default:
					// Drop if UI channel is full to keep WS reader non-blocking.
				}
			}
		}
	}()
	return ch, nil
}

func parseBinanceKlines(body []byte) ([]Candle, error) {
	var raw [][]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode binance klines: %w", err)
	}
	candles := make([]Candle, 0, len(raw))
	for _, row := range raw {
		if len(row) < 8 {
			continue
		}
		var openTimeMs int64
		if err := json.Unmarshal(row[0], &openTimeMs); err != nil {
			continue
		}
		o := parseQuotedFloat(row[1])
		h := parseQuotedFloat(row[2])
		l := parseQuotedFloat(row[3])
		c := parseQuotedFloat(row[4])
		quoteVol := parseQuotedFloat(row[7])
		if quoteVol <= 0 {
			quoteVol = parseQuotedFloat(row[5]) * c
		}
		if c <= 0 {
			continue
		}
		candles = append(candles, Candle{
			Time:   time.UnixMilli(openTimeMs).UTC(),
			Open:   o,
			High:   h,
			Low:    l,
			Close:  c,
			Volume: quoteVol,
		})
	}
	return candles, nil
}

func parseQuotedFloat(raw json.RawMessage) float64 {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		v, _ := strconv.ParseFloat(s, 64)
		return v
	}
	var f float64
	_ = json.Unmarshal(raw, &f)
	return f
}

func (b *BinanceProvider) GetGlobalStats(ctx context.Context) (GlobalStats, error) {
	return GlobalStats{}, nil
}
