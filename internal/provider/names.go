package provider

import "strings"

// knownCoinNames maps common tickers to human-friendly names for exchange APIs
// that only return symbols (e.g. Binance, OKX).
var knownCoinNames = map[string]string{
	"BTC":   "Bitcoin",
	"ETH":   "Ethereum",
	"SOL":   "Solana",
	"BNB":   "BNB",
	"XRP":   "XRP",
	"ADA":   "Cardano",
	"DOGE":  "Dogecoin",
	"TRX":   "TRON",
	"AVAX":  "Avalanche",
	"LINK":  "Chainlink",
	"TON":   "Toncoin",
	"SUI":   "Sui",
	"DOT":   "Polkadot",
	"SHIB":  "Shiba Inu",
	"LTC":   "Litecoin",
	"BCH":   "Bitcoin Cash",
	"NEAR":  "NEAR Protocol",
	"UNI":   "Uniswap",
	"APT":   "Aptos",
	"ICP":   "Internet Computer",
	"PEPE":  "Pepe",
	"XLM":   "Stellar",
	"HBAR":  "Hedera",
	"ATOM":  "Cosmos",
	"ARB":   "Arbitrum",
	"OP":    "Optimism",
	"POL":   "Polygon",
	"MATIC": "Polygon",
	"FIL":   "Filecoin",
	"VET":   "VeChain",
	"ALGO":  "Algorand",
	"AAVE":  "Aave",
	"RENDER": "Render",
	"RNDR":  "Render",
	"INJ":   "Injective",
	"FET":   "Artificial Superint.",
	"TAO":   "Bittensor",
	"SEI":   "Sei",
	"WIF":   "dogwifhat",
	"BONK":  "Bonk",
	"FLOKI": "FLOKI",
	"JUP":   "Jupiter",
	"STX":   "Stacks",
	"IMX":   "Immutable",
	"GRT":   "The Graph",
	"MKR":   "Maker",
	"RUNE":  "THORChain",
	"LDO":   "Lido DAO",
	"ENA":   "Ethena",
	"ONDO":  "Ondo",
	"PENDLE": "Pendle",
	"WLD":   "Worldcoin",
	"TIA":   "Celestia",
	"PYTH":  "Pyth Network",
	"XMR":   "Monero",
	"ETC":   "Ethereum Classic",
	"KAS":   "Kaspa",
	"FTM":   "Fantom",
	"S":     "Sonic",
	"CRV":   "Curve DAO",
	"SNX":   "Synthetix",
	"COMP":  "Compound",
	"ENS":   "Ethereum Name Svc",
	"SAND":  "The Sandbox",
	"MANA":  "Decentraland",
	"AXS":   "Axie Infinity",
	"GALA":  "Gala",
	"CHZ":   "Chiliz",
	"CAKE":  "PancakeSwap",
	"ZEC":   "Zcash",
	"DASH":  "Dash",
	"XTZ":   "Tezos",
	"EOS":   "EOS",
	"IOTA":  "IOTA",
	"NEO":   "Neo",
	"THETA": "Theta Network",
	"EGLD":  "MultiversX",
	"FLOW":  "Flow",
	"KAVA":  "Kava",
	"DYDX":  "dYdX",
	"GMX":   "GMX",
	"1INCH": "1inch",
	"SUSHI": "SushiSwap",
	"ZRO":   "LayerZero",
	"STRK":  "Starknet",
	"ZK":    "ZKsync",
	"NOT":   "Notcoin",
	"ORDI":  "ORDI",
	"TRUMP": "TRUMP",
	"USDC":  "USD Coin",
	"FDUSD": "First Digital USD",
	"USDE":  "Ethena USDe",
	"DAI":   "Dai",
	"PAXG":  "PAX Gold",
}

// stablecoins excluded from default USDT spot rankings to keep market view focused on traded assets.
var excludedStableBase = map[string]bool{
	"USDC": true, "FDUSD": true, "TUSD": true, "BUSD": true,
	"USDP": true, "DAI": true, "EUR": true, "GBP": true,
	"AUD": true, "AEUR": true, "EURI": true, "USD1": true,
	"BFUSD": true, "USDE": true, "RLUSD": true, "XUSD": true,
}

func CoinDisplayName(symbol string) string {
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	if name, ok := knownCoinNames[sym]; ok {
		return name
	}
	return sym
}

func isLeveragedOrStableBase(base string) bool {
	if excludedStableBase[base] {
		return true
	}
	for _, suf := range []string{"UP", "DOWN", "BULL", "BEAR"} {
		if len(base) > len(suf)+1 && strings.HasSuffix(base, suf) {
			return true
		}
	}
	return false
}
