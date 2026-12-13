# COINWATCH

[![Go](https://img.shields.io/badge/Go-Pure%20Go%20(CGO__ENABLED%3D0)-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Version](https://img.shields.io/badge/version-v0.2.0-green.svg)](docs/ROADMAP.md)

**COINWATCH** is a fast, `btop`-style terminal dashboard (TUI) for cryptocurrency markets, interactive charts, on-chain network gas monitoring, and personal portfolio tracking. Built in pure Go (`CGO_ENABLED=0`) with [Bubble Tea](https://github.com/charmbracelet/bubbletea), it runs out of the box with zero API keys required.

![Coinwatch Multi-Coin Overlay Dashboard](docs/screenshots/dashboard-overlay.png)

## Why Coinwatch?

- **Stay in the terminal**: monitor live prices, OHLC candles, volume histograms, network gas fees, and portfolio PnL without keeping heavy browser tabs open.
- **Zero-config start**: uses public keyless endpoints (`Binance`, `OKX`, `Bybit`, `CoinGecko`, `Blockscout`, `Ethplorer`) with automatic failover, plus an offline `--demo` mode.
- **Full mouse & keyboard control**: click rows, pin assets, drag to pan history back to TGE/listing, scroll wheel to zoom, and click anywhere on the chart to inspect exact OHLCV values.

---

## Screenshots

### OHLC Candlesticks & Volume Histogram (`1D`)
![Coinwatch OHLC Candlesticks](docs/screenshots/dashboard-candles.png)

### Braille Multi-Coin Overlay & Localized UI (`RU` / `EN`)
![Coinwatch Braille Russian UI](docs/screenshots/dashboard-braille-ru.png)

---

## Features & How It Works

### Interactive Charts & Deep History
- **3 Chart Modes** (`c`):
  - **Smooth line** (`╭─╯`)
  - **High-res Braille line** (`⠀..⣿`)
  - **OHLC Candlesticks** (`▀`/`▄`/`█`/`│`)
- **Synchronized Volume Histogram** directly beneath the price chart.
- **Multi-coin Overlay** (up to 5 coins, `o` or click `●`): compares selected assets on an auto-normalized `%` scale from the start of the visible window with color-matched chips.
- **Fullscreen Zoom & Pan** (`Enter` / `z` / `[⛶ Zoom]`): zoom with mouse wheel or `+`/`-`, pan with mouse drag or `Shift+←`/`Shift+→`, reset to `100%` with `0`.
- **Lazy History Backfill to TGE/Listing**: panning left automatically fetches older historical candles (`Binance`, `OKX`, `Bybit`, `CoinGecko`, `Demo`) and caches them locally in `~/.cache/coinwatch/history/`.
- **Click-to-Inspect Crosshair**: click on the chart (or press `i`) to inspect the exact timestamp, OHLC / overlay prices & `%`, and volume.

### Market Table, Portfolio & Network Gas
- **Pinned Assets & Custom Order**: pin favorite coins (`p` / click `★`) to keep them at the top and reorder with `K`/`J` or `Shift+↑`/`Shift+↓`.
- **Portfolio Tracking & Privacy**: set holdings & optional buy price (`e`) to view live position value and `PnL%`; mask balances instantly with `H`.
- **Live Ticker Filter**: press `/` to filter by ticker or coin name with exact-ticker prioritization.
- **Live Network Gas Column (`GAS`)**: displays congestion-colored fee metrics (e.g., `gwei`, `sat/vB`, `µSOL`, `sun`) for supported chains and tokens, cached locally and refreshed on a background schedule.

### Pluggable Data Providers & Real-Time Streaming
- **Keyless built-in providers**: `binance` (default), `okx`, `bybit`, `coingecko`, `blockscout`, `ethplorer`, and `demo`.
- **Optional API-key providers**: `CoinGecko Demo/Pro`, `CoinMarketCap Pro`, `Etherscan`, plus unlimited **custom data sources** (custom mirrors/proxies compatible with `binance`, `okx`, `bybit`, `coingecko`, `blockscout`, `ethplorer`, `etherscan`).
- **Automatic Failover**: if the active market provider is unreachable, Coinwatch seamlessly falls back to the next available live provider.
- **Real-Time WebSocket Streams**: live ticker ticks and rightmost candle updates for `Binance` and `OKX` (`● BINANCE WS`), with graceful fallback to REST polling.

### Customization, Themes & Localization
- **In-App Settings Modal** (`,` or `F2` or click `⚙`): switch UI language (`Русский` / `English`), active provider, API keys, and custom sources without restarting.
- **Calm `btop` Palette**: Catppuccin Mocha by default; automatically loads `~/.config/btop/themes/current.theme` when present, or accepts `--theme <file>` and `--mono`.
- **Safe Local Config**: saved atomically with `0600` permissions to `~/.config/coinwatch/config.json`.

---

## Installation

### Requirements
- Go toolchain installed (`go version`)
- A terminal with UTF-8 / Unicode support (24-bit TrueColor recommended; `--mono` supported)

### Option 1: Install via `go install`
```bash
go install github.com/astro1961/coinwatch/cmd/coinwatch@latest
```

### Option 2: Build from Source
```bash
git clone https://github.com/astro1961/coinwatch.git
cd coinwatch
make build
```
The compiled binary is written to `./dist/coinwatch`.

To cross-compile for Linux and Windows (`amd64`):
```bash
make build-all
```

---

## Usage

```bash
# Run live with default keyless provider (Binance + automatic failover)
./dist/coinwatch

# Run offline demo mode with synthetic market data & sample portfolio
./dist/coinwatch --demo

# Start with English UI and OKX provider
./dist/coinwatch --lang en --provider okx

# Render a single static frame to stdout (useful for scripts or screenshots)
./dist/coinwatch --once --width 120 --height 36

# Print version
./dist/coinwatch --version
```

### CLI Flags

| Flag | Default | Description |
|---|---|---|
| `--provider <id>` | config (`binance`) | Market data provider: `binance`, `okx`, `bybit`, `coingecko`, `blockscout`, `ethplorer`, `etherscan`, `coinmarketcap`, `demo`, or custom ID |
| `--lang <code>` | config (`ru`) | Interface language: `ru` or `en` |
| `--theme <path>` | auto (`btop`) | Path to a `btop` `.theme` file (auto-loads `~/.config/btop/themes/current.theme`) |
| `--mono` | `false` | Disable ANSI colors (monochrome mode) |
| `--demo` | `false` | Run with offline synthetic market data |
| `--interval <dur>` | `15s` | Market data refresh interval |
| `--config <path>` | `~/.config/coinwatch/config.json` | Custom config file path |
| `--once` | `false` | Render a single frame to stdout and exit |
| `--width <n>` | `120` | Frame width for `--once` mode |
| `--height <n>` | `36` | Frame height for `--once` mode |
| `--version` | `false` | Print version and exit |

### Environment Variables (Optional API Keys)

API keys can be configured interactively in the Settings modal (`,` / `F2`) or passed via environment variables:

- `COINGECKO_API_KEY` — CoinGecko Demo API key
- `COINGECKO_PRO_API_KEY` — CoinGecko Pro API key
- `CMC_PRO_API_KEY` — CoinMarketCap Pro API key
- `ETHERSCAN_API_KEY` — Etherscan API key
- `BLOCKSCOUT_API_KEY` — Blockscout API key
- `ETHPLORER_API_KEY` — Ethplorer API key

---

## Keybindings & Mouse Controls

### Navigation, Filter & Portfolio

| Key / Mouse | Action |
|---|---|
| `↑` / `↓`, `k` / `j`, Click row | Select coin and update chart |
| `/` | Open live ticker/name filter (`Enter` applies, `Esc` clears) |
| `p` / Click `★` | Pin / unpin selected coin to the top section |
| `K` / `J`, `Shift+↑` / `Shift+↓` | Reorder pinned coins up / down |
| `e` | Edit portfolio holdings & buy price (`Tab` switches field, `0` removes) |
| `H` / Click `[H]` | Hide / show portfolio balances (privacy mask) |
| `,` / `F2` / Click `⚙` | Open Settings (language, provider, API keys, custom sources) |

### Chart, Overlay, Zoom & History

| Key / Mouse | Action |
|---|---|
| `o` / Click `●` | Add / remove coin in multi-coin `%` overlay (up to 5 coins) |
| `c` / Click mode pill | Cycle chart mode: `Smooth` → `Braille` → `Candles` |
| `Enter` / `z` / Click `⛶ Zoom` | Toggle fullscreen chart mode |
| Click chart / `i` | Toggle crosshair inspector (price, OHLC, overlay `%`, volume) |
| `←` / `→`, `h` / `l` | Step crosshair (when active) or pan chart horizontally |
| `Shift+←` / `Shift+→`, `Alt+←` / `Alt+→`, `PgUp` / `PgDn`, Drag | Pan X-axis (panning left lazily backfills history to TGE/listing) |
| Mouse Wheel / `+` / `=` / `-` / `_` | Zoom in / zoom out |
| `0` | Reset zoom to `100%` and close inspector |
| `[` / `]` / Click TF pill | Switch timeframe (`15m`, `1h`, `4h`, `1D`, `1W`, `1M`, `6M`, `1Y`) |

### General & Data Controls

| Key / Mouse | Action |
|---|---|
| `S` / Click provider badge | Cycle active data provider |
| `r` | Force refresh markets, chart, global stats, and gas fees |
| `?` / `F1` | Toggle built-in help overlay |
| `Esc` | Close modal/inspector, exit fullscreen, or clear active filter |
| `q` / `Ctrl+C` | Exit fullscreen (if open) or quit Coinwatch |

---

## Development

```bash
# Run unit tests with race detector
make test

# Run static analysis
make vet

# Build and run live or demo
make run
make demo
```

See [docs/ROADMAP.md](docs/ROADMAP.md) for completed milestones and upcoming ideas.

## License

Released under the [MIT License](LICENSE).
