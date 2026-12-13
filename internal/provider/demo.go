package provider

import (
	"context"
	"math"
	"strings"
	"sync"
	"time"
)

type demoCoinSpec struct {
	symbol string
	name   string
	price  float64
	chg24  float64
	vol24  float64
	mcap   float64
	seed   int
}

var demoSpecs = []demoCoinSpec{
	{"BTC", "Bitcoin", 94210.00, 2.41, 38.4e9, 1.86e12, 11},
	{"ETH", "Ethereum", 3420.50, 1.15, 18.2e9, 412e9, 23},
	{"SOL", "Solana", 218.50, -0.90, 6.1e9, 104e9, 37},
	{"BNB", "BNB", 685.20, 0.80, 2.4e9, 98e9, 53},
	{"XRP", "XRP", 2.45, 5.12, 9.8e9, 140e9, 67},
	{"ADA", "Cardano", 1.12, -1.30, 1.7e9, 39e9, 79},
	{"DOGE", "Dogecoin", 0.392, 3.85, 4.9e9, 57e9, 89},
	{"AVAX", "Avalanche", 42.80, 3.40, 1.1e9, 17.5e9, 101},
	{"LINK", "Chainlink", 24.15, 1.95, 890e6, 15.2e9, 113},
	{"SUI", "Sui", 3.84, 6.20, 1.5e9, 11.4e9, 127},
	{"DOT", "Polkadot", 8.65, -0.45, 620e6, 13.1e9, 139},
	{"NEAR", "NEAR Protocol", 6.42, 4.10, 740e6, 7.6e9, 149},
	{"ARB", "Arbitrum", 1.04, -2.15, 580e6, 4.2e9, 163},
	{"OP", "Optimism", 2.18, 1.70, 410e6, 2.9e9, 173},
	{"AAVE", "Aave", 278.40, 4.85, 690e6, 4.1e9, 181},
	{"LTC", "Litecoin", 118.90, 0.55, 920e6, 8.9e9, 193},
	{"UNI", "Uniswap", 14.30, -1.05, 510e6, 8.5e9, 199},
	{"APT", "Aptos", 12.60, 2.90, 480e6, 6.7e9, 211},
}

// DemoProvider generates deterministic, smoothly ticking synthetic market data for --demo and tests.
type DemoProvider struct {
	mu   sync.Mutex
	tick int
}

// NewDemoProvider creates an offline demo provider.
func NewDemoProvider() *DemoProvider {
	return &DemoProvider{}
}

func (d *DemoProvider) ID() string          { return "demo" }
func (d *DemoProvider) DisplayName() string { return "DEMO" }
func (d *DemoProvider) RequiresKey() bool   { return false }
func (d *DemoProvider) Capabilities() Capabilities {
	return Capabilities{SupportsOHLC: true, SupportsHistory: true, VolumeLabel: "VOL"}
}

func (d *DemoProvider) ListMarkets(_ context.Context, limit int) ([]MarketCoin, error) {
	d.mu.Lock()
	d.tick++
	t := d.tick
	d.mu.Unlock()

	now := time.Now()
	out := make([]MarketCoin, 0, len(demoSpecs))
	for i, s := range demoSpecs {
		jitter := math.Sin(float64(t)*0.35+float64(s.seed))*0.0045 + math.Cos(float64(t)*0.17+float64(i))*0.0025
		p := s.price * (1.0 + jitter)
		out = append(out, MarketCoin{
			Symbol:      s.symbol,
			Name:        s.name,
			ProviderID:  s.symbol + "USDT",
			Price:       p,
			Change24h:   s.chg24 + jitter*100,
			High24h:     p * 1.032,
			Low24h:      p * 0.968,
			Volume24h:   s.vol24 * (1.0 + jitter*3),
			MarketCap:   s.mcap * (1.0 + jitter),
			Rank:        i + 1,
			LastUpdated: now,
		})
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (d *DemoProvider) GetOHLCV(_ context.Context, coin MarketCoin, tf Timeframe, limit int) ([]Candle, error) {
	if limit <= 0 {
		limit = tf.FetchLimit()
	}
	if limit > 1000 {
		limit = 1000
	}
	spec := demoSpecs[0]
	found := false
	sym := strings.ToUpper(coin.Symbol)
	for _, s := range demoSpecs {
		if s.symbol == sym {
			spec = s
			found = true
			break
		}
	}
	if !found && coin.Price > 0 {
		spec = demoCoinSpec{symbol: sym, name: coin.Name, price: coin.Price, vol24: maxFloat(coin.Volume24h, 50e6), seed: len(sym) * 31}
	}

	step := tf.Duration()
	endTime := time.Now().UTC().Truncate(time.Minute)
	startTime := endTime.Add(-time.Duration(limit-1) * step)

	seed := uint64(spec.seed*9301 + 49297 + len(tf)*131)
	nextRand := func() float64 {
		seed = (seed*6364136223846793005 + 1442695040888963407)
		return float64((seed>>33)&0x7fffffff) / float64(0x7fffffff)
	}

	p := spec.price * (1.0 - spec.chg24/100.0*1.4)
	if p <= 0 {
		p = spec.price
	}
	candles := make([]Candle, 0, limit)
	for i := 0; i < limit; i++ {
		ts := startTime.Add(time.Duration(i) * step)
		drift := (spec.price - p) / float64(limit-i+8)
		wave := math.Sin(float64(i)*0.18+float64(spec.seed)) * p * 0.0065
		noise := (nextRand() - 0.49) * p * 0.016
		op := p
		cl := math.Max(spec.price*0.05, op+drift+wave+noise)
		hi := math.Max(op, cl) * (1.0 + nextRand()*0.008)
		lo := math.Min(op, cl) * (1.0 - nextRand()*0.008)
		vol := (spec.vol24 / 24.0) * (0.4 + nextRand()*1.5) * (math.Abs(cl-op)/op*60 + 0.65)
		candles = append(candles, Candle{
			Time:   ts,
			Open:   op,
			High:   hi,
			Low:    lo,
			Close:  cl,
			Volume: vol,
		})
		p = cl
	}
	if len(candles) > 0 {
		candles[len(candles)-1].Close = spec.price
		if spec.price > candles[len(candles)-1].High {
			candles[len(candles)-1].High = spec.price
		}
		if spec.price < candles[len(candles)-1].Low {
			candles[len(candles)-1].Low = spec.price
		}
	}
	return candles, nil
}

// GetOHLCVBefore generates deterministic historical candles back to a synthetic per-coin TGE date.
func (d *DemoProvider) GetOHLCVBefore(_ context.Context, coin MarketCoin, tf Timeframe, before time.Time, limit int) ([]Candle, bool, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	sym := strings.ToUpper(coin.Symbol)
	tge := time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC)
	switch sym {
	case "BTC", "ETH":
		tge = time.Date(2017, 8, 17, 0, 0, 0, 0, time.UTC)
	case "SOL":
		tge = time.Date(2020, 8, 11, 0, 0, 0, 0, time.UTC)
	case "SUI", "ARB":
		tge = time.Date(2023, 5, 3, 0, 0, 0, 0, time.UTC)
	}
	step := tf.Duration()
	if !before.After(tge.Add(step)) {
		return nil, false, nil
	}

	spec := demoSpecs[0]
	for _, s := range demoSpecs {
		if s.symbol == sym {
			spec = s
			break
		}
	}

	// Build candles ending strictly at before - step, stopping at TGE.
	count := limit
	maxSteps := int(before.Sub(tge) / step)
	hasMore := true
	if maxSteps <= count {
		count = maxSteps
		hasMore = false
	}
	if count <= 0 {
		return nil, false, nil
	}

	startTime := before.Add(-time.Duration(count) * step)
	seed := uint64(spec.seed*7919 + int(startTime.Unix()/3600))
	nextRand := func() float64 {
		seed = (seed*6364136223846793005 + 1442695040888963407)
		return float64((seed>>33)&0x7fffffff) / float64(0x7fffffff)
	}

	// Scale historical price gently lower further in the past
	yearsAgo := time.Since(startTime).Hours() / (24 * 365)
	p := spec.price / (1.0 + yearsAgo*0.35)
	if p <= 0 {
		p = spec.price * 0.2
	}
	candles := make([]Candle, 0, count)
	for i := 0; i < count; i++ {
		ts := startTime.Add(time.Duration(i) * step)
		op := p
		cl := math.Max(spec.price*0.02, op*(1.0+(nextRand()-0.495)*0.025))
		hi := math.Max(op, cl) * (1.0 + nextRand()*0.01)
		lo := math.Min(op, cl) * (1.0 - nextRand()*0.01)
		vol := (spec.vol24 / 24.0) * (0.3 + nextRand()*1.2)
		candles = append(candles, Candle{
			Time:   ts,
			Open:   op,
			High:   hi,
			Low:    lo,
			Close:  cl,
			Volume: vol,
		})
		p = cl
	}
	return candles, hasMore, nil
}

func (d *DemoProvider) GetGlobalStats(_ context.Context) (GlobalStats, error) {
	return GlobalStats{
		TotalMarketCap: 3.24e12,
		TotalVolume24h: 128.6e9,
		BTCDominance:   56.4,
		MarketCapChg24: 1.92,
	}, nil
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
