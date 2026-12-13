package provider

import (
	"context"
	"errors"
	"testing"
)

func TestParseBinanceTickers(t *testing.T) {
	raw := `[
		{"symbol":"BTCUSDT","priceChangePercent":"2.50","lastPrice":"95000.5","highPrice":"96000","lowPrice":"92000","quoteVolume":"1500000000"},
		{"symbol":"USDCUSDT","priceChangePercent":"0.01","lastPrice":"1.00","highPrice":"1.00","lowPrice":"1.00","quoteVolume":"900000000"},
		{"symbol":"BTCUPUSDT","priceChangePercent":"5.0","lastPrice":"12.0","highPrice":"13.0","lowPrice":"11.0","quoteVolume":"5000000"},
		{"symbol":"ETHUSDT","priceChangePercent":"-1.20","lastPrice":"3400.0","highPrice":"3500","lowPrice":"3300","quoteVolume":"800000000"},
		{"symbol":"SOLBTC","priceChangePercent":"1.0","lastPrice":"0.002","highPrice":"0.003","lowPrice":"0.001","quoteVolume":"500000"}
	]`
	coins, err := parseBinanceTickers([]byte(raw), 10)
	if err != nil {
		t.Fatalf("parseBinanceTickers error: %v", err)
	}
	if len(coins) != 2 {
		t.Fatalf("expected 2 coins (BTC, ETH), got %d: %+v", len(coins), coins)
	}
	if coins[0].Symbol != "BTC" || coins[0].Name != "Bitcoin" || coins[0].Rank != 1 {
		t.Fatalf("unexpected first coin: %+v", coins[0])
	}
	if coins[1].Symbol != "ETH" || coins[1].Change24h != -1.20 {
		t.Fatalf("unexpected second coin: %+v", coins[1])
	}
}

func TestParseBinanceKlines(t *testing.T) {
	raw := `[
		[1700000000000,"90000","91000","89500","90500","100",1700014399999,"9050000",10,"50","4525000","0"],
		[1700014400000,"90500","92000","90200","91800","120",1700028799999,"11000000",12,"60","5500000","0"]
	]`
	candles, err := parseBinanceKlines([]byte(raw))
	if err != nil {
		t.Fatalf("parseBinanceKlines error: %v", err)
	}
	if len(candles) != 2 {
		t.Fatalf("expected 2 candles, got %d", len(candles))
	}
	if candles[0].Open != 90000 || candles[0].Close != 90500 || candles[0].Volume != 9050000 {
		t.Fatalf("unexpected candle[0]: %+v", candles[0])
	}
	if !candles[1].Time.After(candles[0].Time) {
		t.Fatalf("expected chronological timestamps")
	}
}

func TestParseOKXTickersAndCandles(t *testing.T) {
	tickersRaw := `{"code":"0","data":[
		{"instId":"SOL-USDT","last":"218.5","open24h":"220.0","high24h":"225","low24h":"210","volCcy24h":"6100000000"},
		{"instId":"BTC-USDT","last":"94000","open24h":"92000","high24h":"95000","low24h":"91000","volCcy24h":"25000000000"}
	]}`
	coins, err := parseOKXTickers([]byte(tickersRaw), 10)
	if err != nil {
		t.Fatalf("parseOKXTickers error: %v", err)
	}
	if len(coins) != 2 || coins[0].Symbol != "BTC" || coins[1].Symbol != "SOL" {
		t.Fatalf("unexpected okx coins: %+v", coins)
	}

	// OKX returns newest first; parser must reverse to chronological order.
	candlesRaw := `{"code":"0","data":[
		["1700014400000","91000","92000","90500","91500","50","4500000","4500000","1"],
		["1700000000000","90000","91200","89800","91000","40","3600000","3600000","1"]
	]}`
	candles, err := parseOKXCandles([]byte(candlesRaw))
	if err != nil {
		t.Fatalf("parseOKXCandles error: %v", err)
	}
	if len(candles) != 2 || !candles[1].Time.After(candles[0].Time) {
		t.Fatalf("expected reversed chronological candles, got %+v", candles)
	}
}

func TestParseCoinGecko(t *testing.T) {
	raw := `[{"id":"bitcoin","symbol":"btc","name":"Bitcoin","current_price":94000,"market_cap":1850000000000,"market_cap_rank":1,"total_volume":38000000000,"high_24h":95000,"low_24h":91000,"price_change_percentage_24h":2.3}]`
	coins, err := parseCoinGeckoMarkets([]byte(raw))
	if err != nil || len(coins) != 1 || coins[0].Symbol != "BTC" || coins[0].ProviderID != "bitcoin" {
		t.Fatalf("unexpected cg markets: %+v, err=%v", coins, err)
	}
	chartRaw := `{"prices":[[1700000000000,90000],[1700003600000,91000]],"total_volumes":[[1700000000000,1000000],[1700003600000,1200000]]}`
	candles, err := parseCoinGeckoChart([]byte(chartRaw), 10)
	if err != nil || len(candles) != 2 || candles[1].Volume != 1200000 {
		t.Fatalf("unexpected cg candles: %+v, err=%v", candles, err)
	}
}

type failingProvider struct{ id string }

func (f failingProvider) ID() string                                                      { return f.id }
func (f failingProvider) DisplayName() string                                             { return f.id }
func (f failingProvider) RequiresKey() bool                                               { return false }
func (f failingProvider) Capabilities() Capabilities                                      { return Capabilities{SupportsOHLC: true, VolumeLabel: "VOL"} }
func (f failingProvider) ListMarkets(context.Context, int) ([]MarketCoin, error)          { return nil, errors.New("boom") }
func (f failingProvider) GetOHLCV(context.Context, MarketCoin, Timeframe, int) ([]Candle, error) { return nil, errors.New("boom") }
func (f failingProvider) GetGlobalStats(context.Context) (GlobalStats, error)             { return GlobalStats{}, errors.New("boom") }

func TestRegistryFallbackAndDemo(t *testing.T) {
	demo := NewDemoProvider()
	reg := NewRegistry(failingProvider{id: "broken"}, &demoAsLive{demo})
	coins, used, err := reg.ListMarketsWithFallback(context.Background(), "broken", 5)
	if err != nil {
		t.Fatalf("fallback failed: %v", err)
	}
	if used.ID() != "live-demo" || len(coins) != 5 {
		t.Fatalf("unexpected fallback result: used=%v len=%d", used.ID(), len(coins))
	}
	candles, err := demo.GetOHLCV(context.Background(), coins[0], TF4h, 60)
	if err != nil || len(candles) != 60 {
		t.Fatalf("demo ohlcv failed: len=%d err=%v", len(candles), err)
	}
	older, hasMore, err := demo.GetOHLCVBefore(context.Background(), coins[0], TF1D, candles[0].Time, 100)
	if err != nil || len(older) == 0 || !hasMore {
		t.Fatalf("demo GetOHLCVBefore failed: len=%d hasMore=%v err=%v", len(older), hasMore, err)
	}
	if !older[len(older)-1].Time.Before(candles[0].Time) {
		t.Fatalf("expected older candles strictly before oldest current candle")
	}
}

func TestParseBybitAndCMC(t *testing.T) {
	bybitRaw := `{"retCode":0,"result":{"list":[{"symbol":"BTCUSDT","lastPrice":"95000","price24hPcnt":"0.025","highPrice24h":"96000","lowPrice24h":"93000","turnover24h":"1200000000"}]}}`
	coins, err := parseBybitTickers([]byte(bybitRaw), 10)
	if err != nil || len(coins) != 1 || coins[0].Symbol != "BTC" || coins[0].Change24h < 2.4 {
		t.Fatalf("unexpected bybit tickers: %+v err=%v", coins, err)
	}

	cmcRaw := `{"data":[{"id":1,"name":"Bitcoin","symbol":"BTC","cmc_rank":1,"quote":{"USD":{"price":95100,"volume_24h":32000000000,"percent_change_24h":3.1,"market_cap":1880000000000}}}]}`
	cmcCoins, err := parseCMCListings([]byte(cmcRaw))
	if err != nil || len(cmcCoins) != 1 || cmcCoins[0].Symbol != "BTC" || cmcCoins[0].MarketCap <= 0 {
		t.Fatalf("unexpected cmc listings: %+v err=%v", cmcCoins, err)
	}
}

func TestParseBlockscoutEthplorerAndEtherscan(t *testing.T) {
	bsStats := `{"coin_price":"1461.23","coin_price_change_percentage":1.24,"market_cap":"178686718533.07"}`
	eth, err := parseBlockscoutStats([]byte(bsStats), "ETH", "Ethereum")
	if err != nil || eth.Symbol != "ETH" || eth.Price != 1461.23 || eth.Change24h != 1.24 {
		t.Fatalf("unexpected blockscout stats: %+v err=%v", eth, err)
	}

	bsToken := `{"address_hash":"0x2260","symbol":"WBTC","name":"Wrapped Bitcoin","exchange_rate":"47850","volume_24h":"2114079","circulating_market_cap":"5621494576"}`
	wbtc, ok := parseBlockscoutToken([]byte(bsToken))
	if !ok || wbtc.Symbol != "WBTC" || wbtc.Price != 47850 {
		t.Fatalf("unexpected blockscout token: %+v ok=%v", wbtc, ok)
	}

	ethplorerRaw := `{"tokens":[{"address":"0x0","name":"Ethereum","symbol":"ETH","volume":12000000000,"cap":179000000000,"price":{"rate":1464.81,"diff":-1.13,"volume24h":12000000000,"marketCapUsd":179000000000}},{"address":"0xbad","name":"NoPrice","symbol":"NOP","price":false}]}`
	epCoins, err := parseEthplorerTop([]byte(ethplorerRaw), 10)
	if err != nil || len(epCoins) != 1 || epCoins[0].Symbol != "ETH" || epCoins[0].Price != 1464.81 {
		t.Fatalf("unexpected ethplorer top: %+v err=%v", epCoins, err)
	}

	esRaw := `{"status":"1","message":"OK","result":{"ethbtc":"0.0305","ethusd":"1462.50"}}`
	esPrice, err := parseEtherscanETHPrice([]byte(esRaw))
	if err != nil || esPrice != 1462.50 {
		t.Fatalf("unexpected etherscan ethprice: %.2f err=%v", esPrice, err)
	}
}

type demoAsLive struct{ *DemoProvider }

func (d *demoAsLive) ID() string { return "live-demo" }

func TestGasParsersClassifyAndFormat(t *testing.T) {
	if v, err := parseMempoolFee([]byte(`{"fastestFee":18,"halfHourFee":12,"hourFee":8}`)); err != nil || v != 12 {
		t.Fatalf("parseMempoolFee: got %.2f err=%v", v, err)
	}
	if v, err := parseBlockscoutGas([]byte(`{"gas_prices":{"slow":0.08,"average":0.28,"fast":1.67}}`)); err != nil || v != 0.28 {
		t.Fatalf("parseBlockscoutGas: got %.4f err=%v", v, err)
	}
	if v, err := parseEVMGasPriceHex([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x41314cf000"}`)); err != nil || v != 280 {
		t.Fatalf("parseEVMGasPriceHex: got %.4f err=%v", v, err)
	}
	if v, err := parseSolanaPriorityFees([]byte(`{"result":[{"prioritizationFee":0},{"prioritizationFee":50000},{"prioritizationFee":100000}]}`)); err != nil || v != 15.0 {
		t.Fatalf("parseSolanaPriorityFees: got %.4f err=%v", v, err)
	}
	if v, err := parseXRPLFee([]byte(`{"result":{"drops":{"open_ledger_fee":"10","base_fee":"10"}}}`)); err != nil || v != 10 {
		t.Fatalf("parseXRPLFee: got %.2f err=%v", v, err)
	}
	if v, err := parseAptosGas([]byte(`{"gas_estimate":100}`)); err != nil || v != 100 {
		t.Fatalf("parseAptosGas: got %.2f err=%v", v, err)
	}
	if v, err := parseTronEnergyFee([]byte(`{"chainParameter":[{"key":"getTransactionFee","value":1000},{"key":"getEnergyFee","value":100}]}`)); err != nil || v != 100 {
		t.Fatalf("parseTronEnergyFee: got %.2f err=%v", v, err)
	}
	if v, err := parseSuiGraphQLGas([]byte(`{"data":{"epoch":{"referenceGasPrice":"100"}}}`)); err != nil || v != 100 {
		t.Fatalf("parseSuiGraphQLGas: got %.2f err=%v", v, err)
	}
	if v, err := parseBlockcypherDogeFee([]byte(`{"medium_fee_per_kb":50000000,"low_fee_per_kb":10000000}`)); err != nil || v != 0.5 {
		t.Fatalf("parseBlockcypherDogeFee: got %.4f err=%v", v, err)
	}
	if v, err := parseBlockchairFee([]byte(`{"data":{"suggested_transaction_fee_per_byte_sat":2}}`)); err != nil || v != 2 {
		t.Fatalf("parseBlockchairFee: got %.2f err=%v", v, err)
	}
	if v, err := parseTonGasConfig([]byte(`{"21":{"gas_limits_prices":{"gas_price":6553600}}}`)); err != nil || v != 100 {
		t.Fatalf("parseTonGasConfig: got %.2f err=%v", v, err)
	}
	if v, err := parseCardanoEpochParams([]byte(`[{"min_fee_a":44,"min_fee_b":155381}]`)); err != nil || v < 0.16 || v > 0.17 {
		t.Fatalf("parseCardanoEpochParams: got %.4f err=%v", v, err)
	}
	if v, err := parseStellarFeeStats([]byte(`{"fee_charged":{"p50":"100","mode":"100"}}`)); err != nil || v != 100 {
		t.Fatalf("parseStellarFeeStats: got %.2f err=%v", v, err)
	}
	if v, err := parseNearGasPrice([]byte(`{"result":{"gas_price":"100000000"}}`)); err != nil || v != 100 {
		t.Fatalf("parseNearGasPrice: got %.2f err=%v", v, err)
	}
	if v, err := parseCosmosGasPrice([]byte(`{"price":{"denom":"uatom","amount":"0.005"}}`)); err != nil || v != 0.005 {
		t.Fatalf("parseCosmosGasPrice: got %.4f err=%v", v, err)
	}

	if ChainForSymbol("LINK") != "ETH" || ChainForSymbol("JUP") != "SOL" || ChainForSymbol("MATIC") != "POL" || ChainForSymbol("TRX") != "TRX" || ChainForSymbol("SUI") != "SUI" || ChainForSymbol("NOT") != "TON" {
		t.Fatalf("unexpected ChainForSymbol mapping")
	}
	chains := ChainsForCoins([]MarketCoin{{Symbol: "ETH"}, {Symbol: "LINK"}, {Symbol: "TRX"}, {Symbol: "UNKNOWN"}})
	if len(chains) != 2 {
		t.Fatalf("expected 2 deduplicated chains (ETH, TRX), got %v", chains)
	}
	if ClassifyGas("ETH", 1.2) != GasLevelLow || ClassifyGas("ETH", 12) != GasLevelMedium || ClassifyGas("ETH", 40) != GasLevelHigh {
		t.Fatalf("unexpected ETH gas classification")
	}
	if ClassifyGas("BTC", 5) != GasLevelLow || ClassifyGas("BTC", 20) != GasLevelMedium || ClassifyGas("BTC", 50) != GasLevelHigh {
		t.Fatalf("unexpected BTC gas classification")
	}
	if got := (GasInfo{Chain: "ETH", Value: 0.28, Unit: "gwei"}).Format(); got != "0.28 gwei" {
		t.Fatalf("unexpected Format for ETH gwei: %q", got)
	}
	if got := (GasInfo{Chain: "BTC", Value: 16, Unit: "sat/vB"}).Format(); got != "16 sat/vB" {
		t.Fatalf("unexpected Format for BTC sat/vB: %q", got)
	}
}
