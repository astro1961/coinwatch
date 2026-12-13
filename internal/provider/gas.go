package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GasLevel classifies network fee congestion for color-coding in the UI.
type GasLevel uint8

const (
	GasLevelUnknown GasLevel = iota
	GasLevelLow              // Green
	GasLevelMedium           // Yellow
	GasLevelHigh             // Red
)

// GasInfo holds a live network gas / transaction fee reading for a blockchain.
type GasInfo struct {
	Chain     string
	Value     float64
	Unit      string
	Level     GasLevel
	UpdatedAt time.Time
}

// Shared HTTP client with connection pooling and TLS session reuse across gas refreshes.
var gasHTTPClient = &http.Client{
	Timeout: 4 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     90 * time.Second,
	},
}

// Format returns a compact human-readable representation (e.g. "0.28 gwei", "12 sat/vB", "100 sun").
func (g GasInfo) Format() string {
	if g.Unit == "" || math.IsNaN(g.Value) || math.IsInf(g.Value, 0) || g.Value < 0 {
		return "—"
	}
	var num string
	switch g.Unit {
	case "sat/vB", "drops", "octa", "sun", "MIST", "stroop":
		if g.Value < 10 && g.Value != math.Trunc(g.Value) {
			num = fmt.Sprintf("%.1f", g.Value)
		} else {
			num = fmt.Sprintf("%.0f", math.Round(g.Value))
		}
	default:
		switch {
		case g.Value >= 100:
			num = fmt.Sprintf("%.0f", g.Value)
		case g.Value >= 10:
			num = fmt.Sprintf("%.1f", g.Value)
		case g.Value >= 0.1:
			num = fmt.Sprintf("%.2f", g.Value)
		case g.Value >= 0.001:
			num = fmt.Sprintf("%.3f", g.Value)
		default:
			num = "<0.001"
		}
	}
	return num + " " + g.Unit
}

// symbolToChain maps coin/token tickers to the canonical blockchain whose network gas applies.
var symbolToChain = map[string]string{
	// UTXO networks
	"BTC":  "BTC",
	"LTC":  "LTC",
	"BCH":  "BCH",
	"DOGE": "DOGE",

	// Ethereum Mainnet & major ERC-20 tokens (gwei)
	"ETH":    "ETH",
	"WBTC":   "ETH",
	"LINK":   "ETH",
	"UNI":    "ETH",
	"AAVE":   "ETH",
	"LDO":    "ETH",
	"PEPE":   "ETH",
	"SHIB":   "ETH",
	"ENA":    "ETH",
	"ONDO":   "ETH",
	"PENDLE": "ETH",
	"ENS":    "ETH",
	"CRV":    "ETH",
	"COMP":   "ETH",
	"GRT":    "ETH",
	"IMX":    "ETH",
	"WLD":    "ETH",
	"PAXG":   "ETH",
	"MKR":    "ETH",
	"SNX":    "ETH",
	"SAND":   "ETH",
	"MANA":   "ETH",
	"AXS":    "ETH",
	"GALA":   "ETH",
	"1INCH":  "ETH",
	"SUSHI":  "ETH",
	"ZRO":    "ETH",
	"STRK":   "ETH",
	"FET":    "ETH",
	"RNDR":   "ETH",
	"FLOKI":  "ETH",
	"CHZ":    "ETH",
	"USDC":   "ETH",
	"USDT":   "ETH",
	"DAI":    "ETH",
	"USDE":   "ETH",
	"FDUSD":  "ETH",

	// EVM L1s & L2s (gwei)
	"BNB":   "BNB",
	"CAKE":  "BNB",
	"POL":   "POL",
	"MATIC": "POL",
	"AVAX":  "AVAX",
	"ARB":   "ARB",
	"GMX":   "ARB",
	"OP":    "OP",
	"S":     "S",
	"FTM":   "S",
	"ZK":    "ZK",
	"SEI":   "SEI",
	"MNT":   "MNT",
	"ETC":   "ETC",

	// Solana & major SPL tokens (µSOL)
	"SOL":    "SOL",
	"JUP":    "SOL",
	"WIF":    "SOL",
	"BONK":   "SOL",
	"PYTH":   "SOL",
	"RENDER": "SOL",
	"TRUMP":  "SOL",

	// TRON (sun/energy)
	"TRX": "TRX",
	"BTT": "TRX",
	"JST": "TRX",
	"SUN": "TRX",

	// Sui (MIST)
	"SUI": "SUI",

	// TON & major jettons (nTON/gas)
	"TON": "TON",
	"NOT": "TON",

	// Cardano (ADA/tx)
	"ADA": "ADA",

	// Stellar (stroops)
	"XLM": "XLM",

	// NEAR Protocol (µNEAR/TGas)
	"NEAR": "NEAR",

	// Cosmos Hub (uatom/gas)
	"ATOM": "ATOM",

	// XRP Ledger (drops)
	"XRP": "XRP",

	// Aptos (octa)
	"APT": "APT",
}

// ChainForSymbol returns the canonical chain key for a coin/token ticker, or "" if unmapped.
func ChainForSymbol(symbol string) string {
	return symbolToChain[strings.ToUpper(strings.TrimSpace(symbol))]
}

// ChainsForCoins returns the deduplicated list of supported chain keys present in coins.
func ChainsForCoins(coins []MarketCoin) []string {
	if len(coins) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, 16)
	out := make([]string, 0, 16)
	for _, c := range coins {
		if ch := ChainForSymbol(c.Symbol); ch != "" {
			if _, ok := seen[ch]; !ok {
				seen[ch] = struct{}{}
				out = append(out, ch)
			}
		}
	}
	return out
}

// ClassifyGas maps a numeric fee in native chain units to Low / Medium / High congestion.
func ClassifyGas(chain string, value float64) GasLevel {
	if value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return GasLevelUnknown
	}
	switch strings.ToUpper(chain) {
	case "ETH":
		switch {
		case value < 5:
			return GasLevelLow
		case value < 25:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "BTC":
		switch {
		case value <= 10:
			return GasLevelLow
		case value <= 30:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "LTC":
		switch {
		case value <= 5:
			return GasLevelLow
		case value <= 20:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "BCH":
		switch {
		case value <= 2:
			return GasLevelLow
		case value <= 10:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "DOGE":
		switch {
		case value <= 0.5:
			return GasLevelLow
		case value <= 2.0:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "BNB":
		switch {
		case value <= 1.0:
			return GasLevelLow
		case value <= 3.0:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "POL":
		switch {
		case value <= 50:
			return GasLevelLow
		case value <= 150:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "AVAX":
		switch {
		case value <= 25:
			return GasLevelLow
		case value <= 50:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "ETC":
		switch {
		case value <= 5:
			return GasLevelLow
		case value <= 20:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "ARB", "ZK":
		switch {
		case value <= 0.1:
			return GasLevelLow
		case value <= 0.5:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "OP", "MNT":
		switch {
		case value <= 0.05:
			return GasLevelLow
		case value <= 0.25:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "S":
		switch {
		case value <= 50:
			return GasLevelLow
		case value <= 150:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "SEI":
		switch {
		case value <= 20:
			return GasLevelLow
		case value <= 100:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "SOL":
		switch {
		case value <= 15:
			return GasLevelLow
		case value <= 100:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "TRX":
		switch {
		case value <= 150:
			return GasLevelLow
		case value <= 300:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "SUI":
		switch {
		case value <= 750:
			return GasLevelLow
		case value <= 1500:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "TON":
		switch {
		case value <= 400:
			return GasLevelLow
		case value <= 1000:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "ADA":
		switch {
		case value <= 0.20:
			return GasLevelLow
		case value <= 0.50:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "XLM":
		switch {
		case value <= 200:
			return GasLevelLow
		case value <= 2000:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "NEAR":
		switch {
		case value <= 200:
			return GasLevelLow
		case value <= 1000:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "ATOM":
		switch {
		case value <= 0.01:
			return GasLevelLow
		case value <= 0.05:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "XRP":
		switch {
		case value <= 20:
			return GasLevelLow
		case value <= 100:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	case "APT":
		switch {
		case value <= 120:
			return GasLevelLow
		case value <= 250:
			return GasLevelMedium
		default:
			return GasLevelHigh
		}
	default:
		return GasLevelUnknown
	}
}

func makeGasInfo(chain string, value float64, unit string, now time.Time) GasInfo {
	return GasInfo{
		Chain:     chain,
		Value:     value,
		Unit:      unit,
		Level:     ClassifyGas(chain, value),
		UpdatedAt: now,
	}
}

// DemoGasSnapshot returns deterministic synthetic gas readings covering Low, Medium, and High levels.
func DemoGasSnapshot() map[string]GasInfo {
	now := time.Now()
	return map[string]GasInfo{
		"BTC":  makeGasInfo("BTC", 16, "sat/vB", now),     // Medium (yellow)
		"ETH":  makeGasInfo("ETH", 32.4, "gwei", now),     // High (red)
		"SOL":  makeGasInfo("SOL", 5.0, "µSOL", now),      // Low (green)
		"BNB":  makeGasInfo("BNB", 0.50, "gwei", now),     // Low (green)
		"POL":  makeGasInfo("POL", 185, "gwei", now),      // High (red)
		"AVAX": makeGasInfo("AVAX", 31.5, "gwei", now),    // Medium (yellow)
		"ARB":  makeGasInfo("ARB", 0.02, "gwei", now),     // Low (green)
		"OP":   makeGasInfo("OP", 0.01, "gwei", now),      // Low (green)
		"LTC":  makeGasInfo("LTC", 1, "sat/vB", now),      // Low (green)
		"BCH":  makeGasInfo("BCH", 1, "sat/vB", now),      // Low (green)
		"DOGE": makeGasInfo("DOGE", 0.52, "DOGE/kB", now), // Medium (yellow)
		"ETC":  makeGasInfo("ETC", 1.2, "gwei", now),      // Low (green)
		"S":    makeGasInfo("S", 55, "gwei", now),         // Medium (yellow)
		"ZK":   makeGasInfo("ZK", 0.05, "gwei", now),      // Low (green)
		"SEI":  makeGasInfo("SEI", 12, "gwei", now),       // Low (green)
		"MNT":  makeGasInfo("MNT", 0.02, "gwei", now),     // Low (green)
		"TRX":  makeGasInfo("TRX", 210, "sun", now),       // Medium (yellow)
		"SUI":  makeGasInfo("SUI", 100, "MIST", now),      // Low (green)
		"TON":  makeGasInfo("TON", 66.7, "nTON", now),     // Low (green)
		"ADA":  makeGasInfo("ADA", 0.17, "ADA", now),      // Low (green)
		"XLM":  makeGasInfo("XLM", 100, "stroop", now),    // Low (green)
		"NEAR": makeGasInfo("NEAR", 100, "µNEAR", now),    // Low (green)
		"ATOM": makeGasInfo("ATOM", 0.005, "uatom", now),  // Low (green)
		"XRP":  makeGasInfo("XRP", 10, "drops", now),      // Low (green)
		"APT":  makeGasInfo("APT", 100, "octa", now),      // Low (green)
	}
}

// GasFetchError carries structured HTTP/network error details so the gas scheduler
// can apply Retry-After hints, per-chain backoff, and global offline detection.
type GasFetchError struct {
	StatusCode int
	RetryAfter time.Duration
	Network    bool
	Err        error
}

func (e *GasFetchError) Error() string {
	if e == nil {
		return ""
	}
	if e.StatusCode > 0 {
		if e.RetryAfter > 0 {
			return fmt.Sprintf("HTTP %d (retry-after %s)", e.StatusCode, e.RetryAfter)
		}
		return fmt.Sprintf("HTTP %d", e.StatusCode)
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "gas fetch failed"
}

func (e *GasFetchError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

type gasChainFetcher func(ctx context.Context, client *http.Client, now time.Time) (GasInfo, error)

func evmGasFetcher(chain, rpcURL string) gasChainFetcher {
	return func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		gwei, err := fetchEVMGasPriceGwei(c, client, rpcURL)
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo(chain, gwei, "gwei", now), nil
	}
}

var gasChainOrder = []string{
	"BTC", "LTC", "BCH", "DOGE",
	"ETH", "BNB", "POL", "AVAX", "ARB", "OP", "S", "ZK", "SEI", "MNT", "ETC",
	"SOL", "TRX", "SUI", "TON", "ADA", "XLM", "NEAR", "ATOM", "XRP", "APT",
}

var gasChainFetchers = map[string]gasChainFetcher{
	"BTC": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchMempoolFee(c, client, "https://mempool.space/api/v1/fees/recommended")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("BTC", v, "sat/vB", now), nil
	},
	"LTC": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchMempoolFee(c, client, "https://litecoinspace.org/api/v1/fees/recommended")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("LTC", v, "sat/vB", now), nil
	},
	"BCH": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchBlockchairFeeSatPerByte(c, client, "https://api.blockchair.com/bitcoin-cash/stats")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("BCH", v, "sat/vB", now), nil
	},
	"DOGE": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchBlockcypherDogeFeePerKB(c, client, "https://api.blockcypher.com/v1/doge/main")
		if err == nil {
			return makeGasInfo("DOGE", v, "DOGE/kB", now), nil
		}
		if c.Err() != nil {
			return GasInfo{}, err
		}
		satB, err2 := fetchBlockchairFeeSatPerByte(c, client, "https://api.blockchair.com/dogecoin/stats")
		if err2 == nil {
			return makeGasInfo("DOGE", satB*1000.0/1e8, "DOGE/kB", now), nil
		}
		return GasInfo{}, err2
	},
	"ETH": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		// Lightweight ~45-byte JSON-RPC primary; Blockscout stats as fallback.
		gwei, err := fetchEVMGasPriceGwei(c, client, "https://ethereum-rpc.publicnode.com")
		if err == nil {
			return makeGasInfo("ETH", gwei, "gwei", now), nil
		}
		if c.Err() != nil {
			return GasInfo{}, err
		}
		gwei, err2 := fetchBlockscoutETHGas(c, client, "https://eth.blockscout.com/api/v2/stats")
		if err2 == nil {
			return makeGasInfo("ETH", gwei, "gwei", now), nil
		}
		return GasInfo{}, err2
	},
	"BNB":  evmGasFetcher("BNB", "https://bsc-rpc.publicnode.com"),
	"POL":  evmGasFetcher("POL", "https://polygon-bor-rpc.publicnode.com"),
	"AVAX": evmGasFetcher("AVAX", "https://avalanche-c-chain-rpc.publicnode.com"),
	"ARB":  evmGasFetcher("ARB", "https://arbitrum-one-rpc.publicnode.com"),
	"OP":   evmGasFetcher("OP", "https://optimism-rpc.publicnode.com"),
	"S":    evmGasFetcher("S", "https://sonic-rpc.publicnode.com"),
	"ZK":   evmGasFetcher("ZK", "https://mainnet.era.zksync.io"),
	"SEI":  evmGasFetcher("SEI", "https://sei-evm-rpc.publicnode.com"),
	"MNT":  evmGasFetcher("MNT", "https://mantle-rpc.publicnode.com"),
	"ETC":  evmGasFetcher("ETC", "https://etc.etcdesktop.com"),
	"SOL": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchSolanaFeeMicroSOL(c, client, "https://solana-rpc.publicnode.com")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("SOL", v, "µSOL", now), nil
	},
	"TRX": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchTronEnergyFeeSun(c, client, "https://tron-rpc.publicnode.com/wallet/getchainparameters")
		if err == nil {
			return makeGasInfo("TRX", v, "sun", now), nil
		}
		if c.Err() != nil {
			return GasInfo{}, err
		}
		v, err2 := fetchTronEnergyFeeSun(c, client, "https://api.trongrid.io/wallet/getchainparameters")
		if err2 == nil {
			return makeGasInfo("TRX", v, "sun", now), nil
		}
		return GasInfo{}, err2
	},
	"SUI": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchSuiGraphQLGasMist(c, client, "https://graphql.mainnet.sui.io/graphql")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("SUI", v, "MIST", now), nil
	},
	"TON": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchTonGasNanoTon(c, client, "https://tonapi.io/v2/blockchain/config")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("TON", v, "nTON", now), nil
	},
	"ADA": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchCardanoFeeADA(c, client, "https://api.koios.rest/api/v1/epoch_params?limit=1")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("ADA", v, "ADA", now), nil
	},
	"XLM": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchStellarFeeStroops(c, client, "https://horizon.stellar.org/fee_stats")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("XLM", v, "stroop", now), nil
	},
	"NEAR": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchNearGasMicroNear(c, client, "https://free.rpc.fastnear.com")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("NEAR", v, "µNEAR", now), nil
	},
	"ATOM": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchCosmosGasUAtom(c, client, "https://cosmos-rest.publicnode.com/feemarket/v1/gas_price/uatom")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("ATOM", v, "uatom", now), nil
	},
	"XRP": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchXRPLFeeDrops(c, client, "https://xrplcluster.com")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("XRP", v, "drops", now), nil
	},
	"APT": func(c context.Context, client *http.Client, now time.Time) (GasInfo, error) {
		v, err := fetchAptosGasOcta(c, client, "https://api.mainnet.aptoslabs.com/v1/estimate_gas_price")
		if err != nil {
			return GasInfo{}, err
		}
		return makeGasInfo("APT", v, "octa", now), nil
	},
}

// SupportedGasChains returns a copy of all canonical chain keys supported by FetchChainGas.
func SupportedGasChains() []string {
	out := make([]string, len(gasChainOrder))
	copy(out, gasChainOrder)
	return out
}

// FetchChainGas queries live network gas for a single canonical chain key (e.g. "ETH", "BTC", "SUI").
func FetchChainGas(ctx context.Context, chain string) (GasInfo, error) {
	ch := strings.ToUpper(strings.TrimSpace(chain))
	fn, ok := gasChainFetchers[ch]
	if !ok {
		return GasInfo{}, fmt.Errorf("unsupported gas chain %q", chain)
	}
	return fn(ctx, gasHTTPClient, time.Now())
}

// FetchAllGas queries all supported chains with bounded concurrency.
func FetchAllGas(ctx context.Context) map[string]GasInfo {
	return FetchGasForChains(ctx, nil)
}

// FetchGasForChains queries live network gas for the requested chains (or all supported chains
// if chains is empty) using a bounded worker pool so one-shot fetches never burst all RPCs at once.
func FetchGasForChains(ctx context.Context, chains []string) map[string]GasInfo {
	var targets []string
	if len(chains) == 0 {
		targets = SupportedGasChains()
	} else {
		seen := make(map[string]struct{}, len(chains))
		for _, ch := range chains {
			u := strings.ToUpper(strings.TrimSpace(ch))
			if _, ok := gasChainFetchers[u]; ok {
				if _, dup := seen[u]; !dup {
					seen[u] = struct{}{}
					targets = append(targets, u)
				}
			}
		}
	}
	if len(targets) == 0 {
		return map[string]GasInfo{}
	}

	const maxBatchConcurrency = 4
	sem := make(chan struct{}, maxBatchConcurrency)
	out := make(map[string]GasInfo, len(targets))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, ch := range targets {
		if ctx.Err() != nil {
			break
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			break
		}
		if ctx.Err() != nil {
			<-sem
			break
		}
		wg.Add(1)
		go func(chain string) {
			defer wg.Done()
			defer func() { <-sem }()
			if info, err := FetchChainGas(ctx, chain); err == nil {
				mu.Lock()
				out[chain] = info
				mu.Unlock()
			}
		}(ch)
	}
	wg.Wait()
	return out
}

func classifyNetworkError(err error) error {
	if err == nil {
		return nil
	}
	var gfe *GasFetchError
	if errors.As(err, &gfe) {
		return err
	}
	isNet := errors.Is(err, context.DeadlineExceeded)
	if !isNet {
		var ne net.Error
		if errors.As(err, &ne) {
			isNet = true
		}
	}
	return &GasFetchError{Network: isNet, Err: err}
}

func parseRetryAfter(val string, now time.Time) time.Duration {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0
	}
	if secs, err := strconv.Atoi(val); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(val); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

func doGasRequest(req *http.Request, client *http.Client) ([]byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, classifyNetworkError(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, classifyNetworkError(err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &GasFetchError{
			StatusCode: resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
		}
	}
	return body, nil
}

func doGasGET(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	return doGasRequest(req, client)
}

func doGasPOST(ctx context.Context, client *http.Client, url string, payload []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	return doGasRequest(req, client)
}

func fetchMempoolFee(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseMempoolFee(body)
}

func parseMempoolFee(body []byte) (float64, error) {
	var resp struct {
		FastestFee  float64 `json:"fastestFee"`
		HalfHourFee float64 `json:"halfHourFee"`
		HourFee     float64 `json:"hourFee"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	if resp.HalfHourFee > 0 {
		return resp.HalfHourFee, nil
	}
	if resp.FastestFee > 0 {
		return resp.FastestFee, nil
	}
	return 0, fmt.Errorf("no fee in mempool response")
}

func fetchBlockchairFeeSatPerByte(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseBlockchairFee(body)
}

func parseBlockchairFee(body []byte) (float64, error) {
	var resp struct {
		Data struct {
			SuggestedFee float64 `json:"suggested_transaction_fee_per_byte_sat"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	if resp.Data.SuggestedFee <= 0 {
		return 0, fmt.Errorf("missing blockchair fee")
	}
	return resp.Data.SuggestedFee, nil
}

func fetchBlockcypherDogeFeePerKB(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseBlockcypherDogeFee(body)
}

func parseBlockcypherDogeFee(body []byte) (float64, error) {
	var resp struct {
		MediumFeePerKB float64 `json:"medium_fee_per_kb"`
		LowFeePerKB    float64 `json:"low_fee_per_kb"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	fee := resp.MediumFeePerKB
	if fee <= 0 {
		fee = resp.LowFeePerKB
	}
	if fee <= 0 {
		return 0, fmt.Errorf("missing doge fee")
	}
	return fee / 1e8, nil
}

func fetchBlockscoutETHGas(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseBlockscoutGas(body)
}

func parseBlockscoutGas(body []byte) (float64, error) {
	var resp struct {
		GasPrices *struct {
			Slow    float64 `json:"slow"`
			Average float64 `json:"average"`
			Fast    float64 `json:"fast"`
		} `json:"gas_prices"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	if resp.GasPrices == nil {
		return 0, fmt.Errorf("missing gas_prices")
	}
	if resp.GasPrices.Average > 0 {
		return resp.GasPrices.Average, nil
	}
	if resp.GasPrices.Fast > 0 {
		return resp.GasPrices.Fast, nil
	}
	return 0, fmt.Errorf("zero gas_prices")
}

func fetchEVMGasPriceGwei(ctx context.Context, client *http.Client, rpcURL string) (float64, error) {
	body, err := doGasPOST(ctx, client, rpcURL, []byte(`{"jsonrpc":"2.0","method":"eth_gasPrice","params":[],"id":1}`))
	if err != nil {
		return 0, err
	}
	return parseEVMGasPriceHex(body)
}

func parseEVMGasPriceHex(body []byte) (float64, error) {
	var resp struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	hexStr := strings.TrimPrefix(strings.TrimSpace(resp.Result), "0x")
	if hexStr == "" {
		return 0, fmt.Errorf("empty eth_gasPrice result")
	}
	wei, err := strconv.ParseUint(hexStr, 16, 64)
	if err != nil {
		return 0, err
	}
	return float64(wei) / 1e9, nil
}

func fetchSolanaFeeMicroSOL(ctx context.Context, client *http.Client, rpcURL string) (float64, error) {
	body, err := doGasPOST(ctx, client, rpcURL, []byte(`{"jsonrpc":"2.0","method":"getRecentPrioritizationFees","params":[],"id":1}`))
	if err != nil {
		return 0, err
	}
	return parseSolanaPriorityFees(body)
}

func parseSolanaPriorityFees(body []byte) (float64, error) {
	var resp struct {
		Result []struct {
			PrioritizationFee float64 `json:"prioritizationFee"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	if len(resp.Result) == 0 {
		return 0, fmt.Errorf("empty solana fees")
	}
	vals := make([]float64, 0, len(resp.Result))
	for _, r := range resp.Result {
		vals = append(vals, r.PrioritizationFee)
	}
	sort.Float64s(vals)
	medianMicroLamportsPerCU := vals[len(vals)/2]
	// Standard Solana tx: 5,000 lamports base fee + ~200,000 CU * priority fee (microLamports/CU) / 1e6.
	// 1,000 lamports = 1 µSOL (1e-6 SOL).
	totalLamports := 5000.0 + medianMicroLamportsPerCU*0.2
	return totalLamports / 1000.0, nil
}

func fetchTronEnergyFeeSun(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseTronEnergyFee(body)
}

func parseTronEnergyFee(body []byte) (float64, error) {
	var resp struct {
		ChainParameter []struct {
			Key   string  `json:"key"`
			Value float64 `json:"value"`
		} `json:"chainParameter"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	for _, p := range resp.ChainParameter {
		if p.Key == "getEnergyFee" && p.Value > 0 {
			return p.Value, nil
		}
	}
	return 0, fmt.Errorf("getEnergyFee not found")
}

func fetchSuiGraphQLGasMist(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasPOST(ctx, client, url, []byte(`{"query":"{ epoch { referenceGasPrice } }"}`))
	if err != nil {
		return 0, err
	}
	return parseSuiGraphQLGas(body)
}

func parseSuiGraphQLGas(body []byte) (float64, error) {
	var resp struct {
		Data struct {
			Epoch struct {
				ReferenceGasPrice string `json:"referenceGasPrice"`
			} `json:"epoch"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(resp.Data.Epoch.ReferenceGasPrice), 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("invalid sui referenceGasPrice %q", resp.Data.Epoch.ReferenceGasPrice)
	}
	return v, nil
}

func fetchTonGasNanoTon(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseTonGasConfig(body)
}

func parseTonGasConfig(body []byte) (float64, error) {
	var resp struct {
		Workchain struct {
			GasLimitsPrices struct {
				GasPrice float64 `json:"gas_price"`
			} `json:"gas_limits_prices"`
		} `json:"21"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	if resp.Workchain.GasLimitsPrices.GasPrice <= 0 {
		return 0, fmt.Errorf("missing ton config[21] gas_price")
	}
	// TON stores gas_price scaled by 2^16 = 65536 nanotons per gas unit.
	return resp.Workchain.GasLimitsPrices.GasPrice / 65536.0, nil
}

func fetchCardanoFeeADA(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseCardanoEpochParams(body)
}

func parseCardanoEpochParams(body []byte) (float64, error) {
	var resp []struct {
		MinFeeA float64 `json:"min_fee_a"`
		MinFeeB float64 `json:"min_fee_b"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	if len(resp) == 0 || resp[0].MinFeeB <= 0 {
		return 0, fmt.Errorf("missing cardano epoch params")
	}
	// Typical Cardano transfer ~300 bytes: (min_fee_a * 300 + min_fee_b) lovelace -> ADA.
	lovelace := resp[0].MinFeeA*300.0 + resp[0].MinFeeB
	return lovelace / 1e6, nil
}

func fetchStellarFeeStroops(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseStellarFeeStats(body)
}

func parseStellarFeeStats(body []byte) (float64, error) {
	var resp struct {
		FeeCharged struct {
			P50  string `json:"p50"`
			Mode string `json:"mode"`
		} `json:"fee_charged"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	s := strings.TrimSpace(resp.FeeCharged.P50)
	if s == "" {
		s = strings.TrimSpace(resp.FeeCharged.Mode)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("invalid stellar fee %q", s)
	}
	return v, nil
}

func fetchNearGasMicroNear(ctx context.Context, client *http.Client, rpcURL string) (float64, error) {
	body, err := doGasPOST(ctx, client, rpcURL, []byte(`{"jsonrpc":"2.0","id":"1","method":"gas_price","params":[null]}`))
	if err != nil {
		return 0, err
	}
	return parseNearGasPrice(body)
}

func parseNearGasPrice(body []byte) (float64, error) {
	var resp struct {
		Result struct {
			GasPrice string `json:"gas_price"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	yoctoPerGas, err := strconv.ParseFloat(strings.TrimSpace(resp.Result.GasPrice), 64)
	if err != nil || yoctoPerGas <= 0 {
		return 0, fmt.Errorf("invalid near gas_price %q", resp.Result.GasPrice)
	}
	// 1 TGas = 10^12 gas, 1 µNEAR = 10^18 yoctoNEAR => yoctoPerGas / 1e6 = µNEAR per TGas.
	return yoctoPerGas / 1e6, nil
}

func fetchCosmosGasUAtom(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseCosmosGasPrice(body)
}

func parseCosmosGasPrice(body []byte) (float64, error) {
	var resp struct {
		Price struct {
			Amount string `json:"amount"`
		} `json:"price"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(resp.Price.Amount), 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("invalid cosmos gas price %q", resp.Price.Amount)
	}
	return v, nil
}

func fetchXRPLFeeDrops(ctx context.Context, client *http.Client, rpcURL string) (float64, error) {
	body, err := doGasPOST(ctx, client, rpcURL, []byte(`{"method":"fee","params":[{}]}`))
	if err != nil {
		return 0, err
	}
	return parseXRPLFee(body)
}

func parseXRPLFee(body []byte) (float64, error) {
	var resp struct {
		Result struct {
			Drops struct {
				OpenLedgerFee string `json:"open_ledger_fee"`
				BaseFee       string `json:"base_fee"`
			} `json:"drops"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	s := strings.TrimSpace(resp.Result.Drops.OpenLedgerFee)
	if s == "" {
		s = strings.TrimSpace(resp.Result.Drops.BaseFee)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("invalid xrpl fee %q", s)
	}
	return v, nil
}

func fetchAptosGasOcta(ctx context.Context, client *http.Client, url string) (float64, error) {
	body, err := doGasGET(ctx, client, url)
	if err != nil {
		return 0, err
	}
	return parseAptosGas(body)
}

func parseAptosGas(body []byte) (float64, error) {
	var resp struct {
		GasEstimate float64 `json:"gas_estimate"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	if resp.GasEstimate <= 0 {
		return 0, fmt.Errorf("invalid aptos gas_estimate")
	}
	return resp.GasEstimate, nil
}
