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

// OKXProvider fetches keyless public spot market data, deep history, & WebSocket ticks from OKX v5 API.
type OKXProvider struct {
	id          string
	displayName string
	client      *http.Client
	baseURL     string
	wsURL       string
}

// NewOKXProvider creates a keyless OKX public data provider.
func NewOKXProvider() *OKXProvider {
	return &OKXProvider{
		id:          "okx",
		displayName: "OKX",
		client:      &http.Client{Timeout: 8 * time.Second},
		baseURL:     "https://www.okx.com",
		wsURL:       "wss://ws.okx.com:8443/ws/v5/public",
	}
}

// NewOKXProviderCustom creates an OKX-compatible custom source.
func NewOKXProviderCustom(id, name, baseURL string) *OKXProvider {
	return &OKXProvider{
		id:          id,
		displayName: strings.ToUpper(name),
		client:      &http.Client{Timeout: 8 * time.Second},
		baseURL:     strings.TrimRight(baseURL, "/"),
	}
}

func (o *OKXProvider) ID() string          { return o.id }
func (o *OKXProvider) DisplayName() string { return o.displayName }
func (o *OKXProvider) RequiresKey() bool   { return false }
func (o *OKXProvider) Capabilities() Capabilities {
	return Capabilities{
		SupportsOHLC:    true,
		SupportsHistory: true,
		SupportsStream:  o.wsURL != "",
		VolumeLabel:     "VOL",
	}
}

func (o *OKXProvider) getJSON(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := o.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from okx", resp.StatusCode)
	}
	return body, nil
}

type okxTickersResp struct {
	Code string `json:"code"`
	Data []struct {
		InstID    string `json:"instId"`
		Last      string `json:"last"`
		Open24h   string `json:"open24h"`
		High24h   string `json:"high24h"`
		Low24h    string `json:"low24h"`
		VolCcy24h string `json:"volCcy24h"`
	} `json:"data"`
}

func (o *OKXProvider) ListMarkets(ctx context.Context, limit int) ([]MarketCoin, error) {
	body, err := o.getJSON(ctx, "/api/v5/market/tickers?instType=SPOT")
	if err != nil {
		return nil, err
	}
	return parseOKXTickers(body, limit)
}

func parseOKXTickers(body []byte, limit int) ([]MarketCoin, error) {
	var resp okxTickersResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode okx tickers: %w", err)
	}
	if resp.Code != "0" && resp.Code != "" {
		return nil, fmt.Errorf("okx api error code %s", resp.Code)
	}
	now := time.Now()
	coins := make([]MarketCoin, 0, 150)
	for _, t := range resp.Data {
		if !strings.HasSuffix(t.InstID, "-USDT") {
			continue
		}
		base := strings.TrimSuffix(t.InstID, "-USDT")
		if base == "" || isLeveragedOrStableBase(base) {
			continue
		}
		price, err := strconv.ParseFloat(t.Last, 64)
		if err != nil || price <= 0 {
			continue
		}
		vol, _ := strconv.ParseFloat(t.VolCcy24h, 64)
		if vol < 100_000 {
			continue
		}
		open24, _ := strconv.ParseFloat(t.Open24h, 64)
		chg := 0.0
		if open24 > 0 {
			chg = ((price - open24) / open24) * 100.0
		}
		hi, _ := strconv.ParseFloat(t.High24h, 64)
		lo, _ := strconv.ParseFloat(t.Low24h, 64)
		coins = append(coins, MarketCoin{
			Symbol:      base,
			Name:        CoinDisplayName(base),
			ProviderID:  t.InstID,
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

func okxBar(tf Timeframe) string {
	switch tf {
	case TF15m:
		return "15m"
	case TF1h:
		return "1H"
	case TF4h:
		return "4H"
	case TF1D:
		return "1Dutc"
	case TF1W:
		return "1Wutc"
	case TF1M:
		return "4H"
	case TF6M, TF1Y:
		return "1Dutc"
	default:
		return "4H"
	}
}

func (o *OKXProvider) instIDFor(coin MarketCoin) string {
	if strings.Contains(coin.ProviderID, "-") {
		return coin.ProviderID
	}
	return strings.ToUpper(coin.Symbol) + "-USDT"
}

type okxCandlesResp struct {
	Code string     `json:"code"`
	Data [][]string `json:"data"`
}

func (o *OKXProvider) GetOHLCV(ctx context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error) {
	if limit <= 0 {
		limit = tf.FetchLimit()
	}
	if limit > 800 {
		limit = 800
	}
	instID := o.instIDFor(coin)
	bar := okxBar(tf)

	var all []Candle
	var afterMs int64
	for len(all) < limit {
		pageLim := limit - len(all)
		if pageLim > 300 {
			pageLim = 300
		}
		path := fmt.Sprintf("/api/v5/market/candles?instId=%s&bar=%s&limit=%d", instID, bar, pageLim)
		if afterMs > 0 {
			path += fmt.Sprintf("&after=%d", afterMs)
		}
		body, err := o.getJSON(ctx, path)
		if err != nil {
			if len(all) > 0 {
				break
			}
			return nil, err
		}
		page, err := parseOKXCandles(body)
		if err != nil {
			if len(all) > 0 {
				break
			}
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		all = append(page, all...)
		oldest := page[0].Time.UnixMilli()
		if afterMs > 0 && oldest >= afterMs {
			break
		}
		afterMs = oldest
		if len(page) < pageLim {
			break
		}
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	return all, nil
}

// GetOHLCVBefore paginates OKX archive /history-candles backward toward listing/TGE.
func (o *OKXProvider) GetOHLCVBefore(ctx context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) ([]Candle, bool, error) {
	if limit <= 0 {
		limit = 300
	}
	if limit > 300 {
		limit = 300
	}
	instID := o.instIDFor(coin)
	bar := okxBar(tf)
	afterMs := before.UTC().UnixMilli()
	if afterMs <= 0 {
		return nil, false, nil
	}

	var all []Candle
	hasMore := true
	for len(all) < limit {
		pageLim := limit - len(all)
		if pageLim > 100 {
			pageLim = 100 // OKX history-candles max limit is 100 per call
		}
		path := fmt.Sprintf("/api/v5/market/history-candles?instId=%s&bar=%s&after=%d&limit=%d", instID, bar, afterMs, pageLim)
		body, err := o.getJSON(ctx, path)
		if err != nil {
			if len(all) > 0 {
				break
			}
			return nil, false, err
		}
		page, err := parseOKXCandles(body)
		if err != nil {
			if len(all) > 0 {
				break
			}
			return nil, false, err
		}
		if len(page) == 0 {
			hasMore = false
			break
		}
		filtered := page[:0]
		for _, c := range page {
			if c.Time.Before(before) {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) == 0 {
			hasMore = false
			break
		}
		all = append(filtered, all...)
		oldest := filtered[0].Time.UnixMilli()
		if oldest >= afterMs {
			hasMore = false
			break
		}
		afterMs = oldest
		if len(page) < pageLim {
			hasMore = false
			break
		}
	}
	return all, hasMore && len(all) > 0, nil
}

// SubscribeTickers opens an OKX v5 public WebSocket ticker stream for up to 30 tracked symbols.
func (o *OKXProvider) SubscribeTickers(ctx context.Context, symbols []string) (<-chan TickerUpdate, error) {
	if o.wsURL == "" || len(symbols) == 0 {
		return nil, fmt.Errorf("okx websocket unavailable")
	}
	dialer := websocket.Dialer{HandshakeTimeout: 6 * time.Second}
	conn, _, err := dialer.DialContext(ctx, o.wsURL, nil)
	if err != nil {
		return nil, err
	}

	maxSubs := 30
	if len(symbols) < maxSubs {
		maxSubs = len(symbols)
	}
	args := make([]map[string]string, 0, maxSubs)
	for i := 0; i < maxSubs; i++ {
		sym := strings.ToUpper(strings.TrimSpace(symbols[i]))
		if sym != "" {
			args = append(args, map[string]string{"channel": "tickers", "instId": sym + "-USDT"})
		}
	}
	sub := map[string]any{"op": "subscribe", "args": args}
	if err := conn.WriteJSON(sub); err != nil {
		_ = conn.Close()
		return nil, err
	}

	ch := make(chan TickerUpdate, 64)
	go func() {
		defer close(ch)
		defer conn.Close()
		go func() {
			<-ctx.Done()
			_ = conn.Close()
		}()

		type wsTickerMsg struct {
			Data []struct {
				InstID    string `json:"instId"`
				Last      string `json:"last"`
				Open24h   string `json:"open24h"`
				VolCcy24h string `json:"volCcy24h"`
				Ts        string `json:"ts"`
			} `json:"data"`
		}
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg wsTickerMsg
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			for _, d := range msg.Data {
				if !strings.HasSuffix(d.InstID, "-USDT") {
					continue
				}
				sym := strings.TrimSuffix(d.InstID, "-USDT")
				price, err := strconv.ParseFloat(d.Last, 64)
				if err != nil || price <= 0 {
					continue
				}
				op, _ := strconv.ParseFloat(d.Open24h, 64)
				chg := 0.0
				if op > 0 {
					chg = ((price - op) / op) * 100.0
				}
				vol, _ := strconv.ParseFloat(d.VolCcy24h, 64)
				tsMs, _ := strconv.ParseInt(d.Ts, 10, 64)
				ts := time.Now().UTC()
				if tsMs > 0 {
					ts = time.UnixMilli(tsMs).UTC()
				}
				select {
				case ch <- TickerUpdate{
					Symbol:    sym,
					Price:     price,
					Change24h: chg,
					Volume24h: vol,
					Time:      ts,
				}:
				default:
				}
			}
		}
	}()
	return ch, nil
}

func parseOKXCandles(body []byte) ([]Candle, error) {
	var resp okxCandlesResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode okx candles: %w", err)
	}
	if resp.Code != "0" && resp.Code != "" {
		return nil, fmt.Errorf("okx candles error code %s", resp.Code)
	}
	candles := make([]Candle, 0, len(resp.Data))
	for _, row := range resp.Data {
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
		volQuote := 0.0
		if len(row) >= 8 {
			volQuote, _ = strconv.ParseFloat(row[7], 64)
		}
		if volQuote <= 0 {
			volBase, _ := strconv.ParseFloat(row[5], 64)
			volQuote = volBase * cl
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
			Volume: volQuote,
		})
	}
	for i, j := 0, len(candles)-1; i < j; i, j = i+1, j-1 {
		candles[i], candles[j] = candles[j], candles[i]
	}
	return candles, nil
}

func (o *OKXProvider) GetGlobalStats(ctx context.Context) (GlobalStats, error) {
	return GlobalStats{}, nil
}
