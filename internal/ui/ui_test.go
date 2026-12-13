package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/astro1961/coinwatch/internal/chart"
	"github.com/astro1961/coinwatch/internal/config"
	"github.com/astro1961/coinwatch/internal/i18n"
	"github.com/astro1961/coinwatch/internal/provider"
	"github.com/astro1961/coinwatch/internal/render"
)

func newTestModel(t *testing.T) *Model {
	t.Helper()
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	m := NewModel(Options{
		Registry:      provider.DefaultKeylessRegistry(),
		ConfigPath:    cfgPath,
		Lang:          "en",
		Theme:         render.LoadTheme("", true),
		Demo:          true,
		DisableStream: true,
		Width:         120,
		Height:        36,
	})
	if err := m.LoadSync(context.Background()); err != nil {
		t.Fatalf("LoadSync failed: %v", err)
	}
	return m
}

func TestRenderDashboardFilterPinOverlayMouseAndScrollbar(t *testing.T) {
	m := newTestModel(t)
	defer m.Close()

	view := m.View()
	if !strings.Contains(view, "coinwatch") || !strings.Contains(view, "PINNED / PORTFOLIO") || !strings.Contains(view, "VOL") {
		t.Fatalf("dashboard view missing core sections:\n%s", view)
	}

	// 1. Click (press + release without drag) on chart plot activates crosshair inspector!
	cx := m.chartLayout.PlotRect.X + m.chartLayout.PlotRect.W/2
	cy := m.chartLayout.PlotRect.Y + 2
	m.Update(tea.MouseMsg{X: cx, Y: cy, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.Update(tea.MouseMsg{X: cx, Y: cy, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.inspectIdx < 0 {
		t.Fatalf("expected mouse click on chart to set inspectIdx")
	}
	inspView := m.View()
	if !strings.Contains(inspView, "OVERLAY") {
		t.Fatalf("expected OVERLAY inspector popup on multi-coin chart click:\n%s", inspView)
	}

	// 2. Mouse wheel up on chart zooms in and displays horizontal scrollbar!
	spanBefore := m.viewport.Span()
	m.Update(tea.MouseMsg{X: cx, Y: cy, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	if m.viewport.Span() >= spanBefore {
		t.Fatalf("expected wheel up to zoom in: before=%d after=%d", spanBefore, m.viewport.Span())
	}
	m.View() // rebuild chartLayout with scrollbar
	if m.chartLayout.ScrollLeftRect.W == 0 {
		t.Fatalf("expected horizontal scrollbar after zooming in")
	}
	startBefore := m.viewport.Start
	m.Update(tea.MouseMsg{
		X:      m.chartLayout.ScrollLeftRect.X + 1,
		Y:      m.chartLayout.ScrollLeftRect.Y,
		Button: tea.MouseButtonLeft,
		Action: tea.MouseActionPress,
	})
	if startBefore > 0 && m.viewport.Start >= startBefore {
		t.Fatalf("expected clicking ◄ scrollbar to pan left: before=%d after=%d", startBefore, m.viewport.Start)
	}

	// 3. Drag on chart pans horizontally WITHOUT sticking crosshair!
	m.inspectIdx = -1
	m.Update(tea.MouseMsg{X: cx, Y: cy, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.Update(tea.MouseMsg{X: cx + 10, Y: cy, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m.Update(tea.MouseMsg{X: cx + 10, Y: cy, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.inspectIdx >= 0 {
		t.Fatalf("drag pan must NOT open/stick crosshair inspector, got inspectIdx=%d", m.inspectIdx)
	}

	// 4. Fullscreen toggle via Enter
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.fullscreen {
		t.Fatalf("expected Enter to toggle fullscreen chart")
	}
	if strings.Contains(m.View(), "markets & portfolio") {
		t.Fatalf("expected table hidden in fullscreen mode")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.fullscreen {
		t.Fatalf("expected Esc to exit fullscreen")
	}

	// 5. Ticker filter puts exact ticker match first
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	for _, r := range "SOL" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if len(m.rows) == 0 || m.rows[0].Coin.Symbol != "SOL" {
		t.Fatalf("expected SOL at top after ticker filter, got %+v", m.rows)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// 6. Move pinned coin up (SOL -> index 1)
	m.selected = 2
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("K")})
	if m.rows[1].Coin.Symbol != "SOL" {
		t.Fatalf("expected SOL moved to index 1, got %s", m.rows[1].Coin.Symbol)
	}
}

// Regression Bug #1: Portfolio PnL must only compare cost basis against positions that have BuyPrice > 0.
func TestPortfolioPnLExcludesUnpricedCostPositions(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	m := NewModel(Options{
		Registry:      provider.DefaultKeylessRegistry(),
		ConfigPath:    cfgPath,
		Lang:          "en",
		Theme:         render.LoadTheme("", true),
		Demo:          false,
		DisableStream: true,
		Width:         120,
		Height:        30,
	})
	m.markets = []provider.MarketCoin{
		{Symbol: "BTC", Name: "Bitcoin", Price: 100},
		{Symbol: "ETH", Name: "Ethereum", Price: 100},
	}
	m.cfg.Holdings = map[string]config.Holding{
		"BTC": {Amount: 1, BuyPrice: 100}, // $100 value, $100 cost -> 0% PnL
		"ETH": {Amount: 1, BuyPrice: 0},   // $100 value, NO buy price -> excluded from PnL!
	}
	m.rebuildRows("")

	if m.portfolioTotalVal != 200 {
		t.Fatalf("expected total portfolio balance $200, got %.2f", m.portfolioTotalVal)
	}
	if m.portfolioCostVal != 100 || m.portfolioTotalCost != 100 {
		t.Fatalf("expected priced cost basis 100/100, got %.2f/%.2f", m.portfolioCostVal, m.portfolioTotalCost)
	}
	view := m.View()
	if !strings.Contains(view, "$200.00 (+0.00%)") {
		t.Fatalf("expected Portfolio $200.00 (+0.00%%), not overstated +100%%:\n%s", strings.Split(view, "\n")[0])
	}
}

// Regression Bug #2 & #3: Candle cache TTL expires, in-flight requests deduplicate, and stale provider responses are dropped.
func TestCandleCacheTTLAndStaleProviderRejection(t *testing.T) {
	m := newTestModel(t)
	defer m.Close()

	// Expire BTC cache entry -> ensureChartCandlesCmd must schedule refresh and mark in-flight
	key := m.cacheKey("BTC")
	buf := m.candleCache[key]
	buf.fetchedAt = time.Now().Add(-10 * time.Minute)

	cmd1 := m.ensureChartCandlesCmd(false)
	if cmd1 == nil {
		t.Fatalf("expected stale candle cache entry to trigger background refresh")
	}
	if _, busy := m.inFlightCandles[key]; !busy {
		t.Fatalf("expected BTC candle fetch to be tracked as in-flight")
	}
	// Second immediate call must deduplicate while in-flight
	if cmd2 := m.ensureChartCandlesCmd(false); cmd2 != nil {
		t.Fatalf("expected duplicate in-flight candle fetch to be deduplicated")
	}

	// Switch provider (increments providerGen) and deliver a late marketsLoadedMsg from old gen
	oldGen := m.providerGen
	m.cycleProvider()
	if m.providerGen <= oldGen {
		t.Fatalf("expected providerGen to increment on provider switch")
	}
	chosen := m.selectedProv
	m.Update(marketsLoadedMsg{
		gen:         oldGen,
		requestedID: "demo",
		sourceID:    "demo",
		coins:       []provider.MarketCoin{{Symbol: "STALE", Price: 1}},
	})
	if m.selectedProv != chosen || (len(m.markets) > 0 && m.markets[0].Symbol == "STALE") {
		t.Fatalf("late marketsLoadedMsg from old generation overwrote active provider state")
	}
}

// Regression Bug #6: Corrupted config file must NOT be overwritten on exit/save.
func TestCorruptedConfigNotOverwritten(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "broken.json")
	brokenContent := "{ invalid json with user holdings"
	if err := os.WriteFile(cfgPath, []byte(brokenContent), 0o600); err != nil {
		t.Fatalf("write broken config: %v", err)
	}

	m := NewModel(Options{
		Registry:   provider.DefaultKeylessRegistry(),
		ConfigPath: cfgPath,
		Theme:      render.LoadTheme("", true),
		Demo:       false,
		Width:      100,
		Height:     30,
	})
	if !m.configReadOnly || m.configErr == nil {
		t.Fatalf("expected configReadOnly=true on corrupted config")
	}
	m.Close()

	after, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read broken config after Close: %v", err)
	}
	if string(after) != brokenContent {
		t.Fatalf("corrupted config file was overwritten! got: %q", string(after))
	}
}

// Regression Bug #7: Descending sort preserves stable order for equal values.
func TestDescendingSortStabilityOnEqualValues(t *testing.T) {
	markets := []provider.MarketCoin{
		{Symbol: "AAA", Change24h: 0.0, Volume24h: 100},
		{Symbol: "BBB", Change24h: 0.0, Volume24h: 200},
		{Symbol: "CCC", Change24h: 0.0, Volume24h: 300},
		{Symbol: "DDD", Change24h: 5.0, Volume24h: 50},
	}
	cfg := config.Config{Holdings: map[string]config.Holding{}}
	rows, _, _ := buildDisplayRows(markets, cfg, nil, "", SortChange, true, i18n.For(i18n.LangEN))
	if len(rows) != 4 {
		t.Fatalf("expected 4 rows, got %d", len(rows))
	}
	// DDD (+5%) first, then AAA, BBB, CCC strictly preserving original order!
	want := []string{"DDD", "AAA", "BBB", "CCC"}
	for i, w := range want {
		if rows[i].Coin.Symbol != w {
			t.Fatalf("descending sort broke stability at idx %d: got %s, want %s", i, rows[i].Coin.Symbol, w)
		}
	}
}

// Regression Bug #8: Narrow terminal (58x28) must not have overlapping toolbar HitMap zones.
func TestNarrowTerminalToolbarNoOverlap(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	m := NewModel(Options{
		Registry:   provider.DefaultKeylessRegistry(),
		ConfigPath: cfgPath,
		Theme:      render.LoadTheme("", true),
		Demo:       true,
		Width:      58,
		Height:     28,
	})
	if err := m.LoadSync(context.Background()); err != nil {
		t.Fatalf("LoadSync failed: %v", err)
	}
	_ = m.View()

	// Check every pair of toolbar zones on row y=2 (chart toolbar row) for horizontal overlap!
	var toolbarZones []HitZone
	for _, z := range m.hitMap.zones {
		if z.Rect.Y == 2 && z.Rect.H == 1 {
			toolbarZones = append(toolbarZones, z)
		}
	}
	if len(toolbarZones) == 0 {
		t.Fatalf("expected toolbar zones on row 2")
	}
	for i := 0; i < len(toolbarZones); i++ {
		for j := i + 1; j < len(toolbarZones); j++ {
			a, b := toolbarZones[i].Rect, toolbarZones[j].Rect
			if a.X < b.X+b.W && b.X < a.X+a.W {
				t.Fatalf("toolbar zones overlap at width 58: %+v vs %+v", toolbarZones[i], toolbarZones[j])
			}
		}
	}
}

func TestShiftLeftRightScrollAndZoomOutAnd6M1Y(t *testing.T) {
	m := newTestModel(t)
	defer m.Close()

	// Default 4h loads 500 candles with 120-bar default (100%) window -> immediate zoom-out (<100%) & Shift+Left scroll!
	if m.viewport.Total < 300 || m.viewport.ZoomPercent() != 100 {
		t.Fatalf("expected deep history buffer at 100%% default view, got %+v", m.viewport)
	}

	// Shift+Left immediately scrolls X-axis backward in history
	startBefore := m.viewport.Start
	m.Update(tea.KeyMsg{Type: tea.KeyShiftLeft})
	if m.viewport.Start >= startBefore {
		t.Fatalf("expected Shift+Left to scroll X-axis left: before=%d after=%d", startBefore, m.viewport.Start)
	}

	// Shift+Right scrolls X-axis forward
	afterLeft := m.viewport.Start
	m.Update(tea.KeyMsg{Type: tea.KeyShiftRight})
	if m.viewport.Start <= afterLeft {
		t.Fatalf("expected Shift+Right to scroll X-axis right: before=%d after=%d", afterLeft, m.viewport.Start)
	}

	// '-' zooms OUT below 100%
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("-")})
	if m.viewport.ZoomPercent() >= 100 {
		t.Fatalf("expected '-' to zoom out below 100%%, got %d%%", m.viewport.ZoomPercent())
	}

	// 6M and 1Y timeframes load cleanly
	for _, tf := range []provider.Timeframe{provider.TF6M, provider.TF1Y} {
		m.tf = tf
		m.viewport = chart.Viewport{}
		if err := m.LoadSync(context.Background()); err != nil {
			t.Fatalf("LoadSync for %s failed: %v", tf, err)
		}
		if m.viewport.Span() != tf.DefaultVisibleSpan() {
			t.Fatalf("expected %s visible span %d, got %d", tf, tf.DefaultVisibleSpan(), m.viewport.Span())
		}
		if !strings.Contains(m.View(), string(tf)) {
			t.Fatalf("expected %s visible in view", tf)
		}
	}
}

func TestSettingsLanguageCustomSourceTGEBackfillAndWSTick(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	m := NewModel(Options{
		ConfigPath:    cfgPath,
		Lang:          "ru",
		Theme:         render.LoadTheme("", true),
		Demo:          true,
		DisableStream: true,
		Width:         120,
		Height:        36,
	})
	if err := m.LoadSync(context.Background()); err != nil {
		t.Fatalf("LoadSync failed: %v", err)
	}
	defer m.Close()

	// 1. Russian UI renders localized labels
	if !strings.Contains(m.View(), "рынок и портфель") {
		t.Fatalf("expected Russian table title in RU mode")
	}

	// 2. Open Settings (','), switch language RU -> EN via Enter
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(",")})
	if !m.settings.open {
		t.Fatalf("expected ',' to open Settings modal")
	}
	if !strings.Contains(m.View(), "настройки") {
		t.Fatalf("expected Settings modal rendered in RU")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // row 0 = language -> toggles to EN
	if m.cfg.Language != "en" {
		t.Fatalf("expected language toggled to en, got %s", m.cfg.Language)
	}

	// 3. Add a custom data source via 'a' inside Settings
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if !m.settings.adding {
		t.Fatalf("expected 'a' to open add-source subform")
	}
	for _, r := range "MyProxy" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab}) // -> kind
	m.Update(tea.KeyMsg{Type: tea.KeyTab}) // -> url (pre-filled with "https://")
	for _, r := range "api.example.com" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.settings.adding || len(m.cfg.Providers.CustomSources) != 1 {
		t.Fatalf("expected custom source added cleanly, adding=%v sources=%+v err=%q", m.settings.adding, m.cfg.Providers.CustomSources, m.settings.errMsg)
	}
	if _, ok := m.reg.Get("custom-myproxy"); !ok {
		t.Fatalf("expected custom-myproxy registered in active Registry")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc}) // close Settings

	// 4. TGE backfill seamlessly prepends older candles and shifts Viewport without jumping!
	m.selectedProv = "demo"
	m.dataSourceProv = "demo"
	m.tf = provider.TF1D
	m.viewport = chart.Viewport{}
	if err := m.LoadSync(context.Background()); err != nil {
		t.Fatalf("LoadSync demo 1D failed: %v", err)
	}
	key := m.cacheKey("BTC")
	origLen := len(m.candleCache[key].candles)
	m.viewport.JumpToFraction(0.0) // scroll to left edge
	startBefore := m.viewport.Start
	demoProv, _ := m.reg.Get("demo")
	hp := demoProv.(provider.HistoryProvider)
	older, hasMore, err := hp.GetOHLCVBefore(context.Background(), m.markets[0], m.tf, m.candleCache[key].candles[0].Time, 120)
	if err != nil || len(older) == 0 {
		t.Fatalf("GetOHLCVBefore failed: len=%d err=%v", len(older), err)
	}
	m.Update(olderCandlesLoadedMsg{
		gen:        m.providerGen,
		providerID: "demo",
		symbol:     "BTC",
		tf:         m.tf,
		candles:    older,
		hasMore:    hasMore,
	})
	if len(m.candleCache[key].candles) != origLen+len(older) {
		t.Fatalf("expected %d candles after backfill, got %d", origLen+len(older), len(m.candleCache[key].candles))
	}
	if m.viewport.Start != startBefore+len(older) {
		t.Fatalf("expected Viewport.Start shifted seamlessly by +%d (%d -> %d)", len(older), startBefore, m.viewport.Start)
	}

	// 5. Live WebSocket tick updates coin price and rightmost candle in place
	m.applyWSTick(provider.TickerUpdate{Symbol: "BTC", Price: 123456.78, Change24h: 9.99, Time: time.Now()})
	btc, _ := m.findCoin("BTC")
	if btc.Price != 123456.78 {
		t.Fatalf("expected WS tick to update BTC price to 123456.78, got %.2f", btc.Price)
	}
	lastCandle := m.candleCache[key].candles[len(m.candleCache[key].candles)-1]
	if lastCandle.Close != 123456.78 {
		t.Fatalf("expected WS tick to update rightmost candle close to 123456.78, got %.2f", lastCandle.Close)
	}
}

func TestGasColumnRenderColorAndSort(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	th := render.DefaultTheme()
	m := NewModel(Options{
		Registry:      provider.DefaultKeylessRegistry(),
		ConfigPath:    cfgPath,
		Lang:          "ru",
		Theme:         th,
		Demo:          true,
		DisableStream: true,
		Width:         140,
		Height:        36,
	})
	if err := m.LoadSync(context.Background()); err != nil {
		t.Fatalf("LoadSync failed: %v", err)
	}
	defer m.Close()

	// Color mapping: Low -> green (Up), Medium -> yellow (Warn), High -> red (Down).
	if gasColor(provider.GasLevelLow, th) != th.Up {
		t.Fatalf("expected Low gas color to match th.Up (green)")
	}
	if gasColor(provider.GasLevelMedium, th) != th.Warn {
		t.Fatalf("expected Medium gas color to match th.Warn (yellow)")
	}
	if gasColor(provider.GasLevelHigh, th) != th.Down {
		t.Fatalf("expected High gas color to match th.Down (red)")
	}

	view := m.View()
	if !strings.Contains(view, "ГАЗ") {
		t.Fatalf("expected Russian GAS column header 'ГАЗ' in rendered view")
	}
	// Demo gas values should appear in the rendered table.
	if !strings.Contains(view, "16 sat/vB") || !strings.Contains(view, "32.4 gwei") || !strings.Contains(view, "5.00 µSOL") {
		t.Fatalf("expected demo gas readings in table view")
	}

	// Sort by gas descending: High -> Medium -> Low -> unknown ('—') always at bottom.
	markets := []provider.MarketCoin{
		{Symbol: "ZEC", Name: "Zcash", Price: 40.0},     // no gas
		{Symbol: "SOL", Name: "Solana", Price: 200.0},   // Low
		{Symbol: "BTC", Name: "Bitcoin", Price: 90000},  // Medium
		{Symbol: "ETH", Name: "Ethereum", Price: 3000},  // High
	}
	gas := provider.DemoGasSnapshot()
	rowsDesc, _, _ := buildDisplayRows(markets, config.Config{Holdings: map[string]config.Holding{}}, gas, "", SortGas, true, i18n.For(i18n.LangEN))
	wantDesc := []string{"ETH", "BTC", "SOL", "ZEC"}
	for i, sym := range wantDesc {
		if rowsDesc[i].Coin.Symbol != sym {
			t.Fatalf("SortGas desc idx %d: got %s, want %s", i, rowsDesc[i].Coin.Symbol, sym)
		}
	}

	rowsAsc, _, _ := buildDisplayRows(markets, config.Config{Holdings: map[string]config.Holding{}}, gas, "", SortGas, false, i18n.For(i18n.LangEN))
	wantAsc := []string{"SOL", "BTC", "ETH", "ZEC"}
	for i, sym := range wantAsc {
		if rowsAsc[i].Coin.Symbol != sym {
			t.Fatalf("SortGas asc idx %d: got %s, want %s", i, rowsAsc[i].Coin.Symbol, sym)
		}
	}
}

func TestCollectGasTargetsViewportAndPause(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	m := NewModel(Options{
		Registry:      provider.DefaultKeylessRegistry(),
		ConfigPath:    cfgPath,
		Lang:          "en",
		Theme:         render.LoadTheme("", true),
		DisableStream: true,
		Width:         130,
		Height:        22, // compact table (~4-5 visible rows)
	})
	defer m.Close()

	m.selectedProv = "binance"
	m.dataSourceProv = "binance"
	m.cfg.Pinned = []string{"BTC"}
	m.markets = []provider.MarketCoin{
		{Symbol: "BTC", Volume24h: 1000},
		{Symbol: "ETH", Volume24h: 900},
		{Symbol: "SOL", Volume24h: 800},
		{Symbol: "BNB", Volume24h: 700},
		{Symbol: "TRX", Volume24h: 600},
		{Symbol: "SUI", Volume24h: 500},
		{Symbol: "TON", Volume24h: 400},
		{Symbol: "ADA", Volume24h: 300},
		{Symbol: "XLM", Volume24h: 200},
		{Symbol: "NEAR", Volume24h: 100},
		{Symbol: "ATOM", Volume24h: 90},
		{Symbol: "APT", Volume24h: 80},
	}
	m.rebuildRows("")

	vis, bg, paused := m.collectGasTargets()
	if paused {
		t.Fatalf("expected gas polling active on 130x22 terminal")
	}
	if len(vis) == 0 || len(bg) == 0 {
		t.Fatalf("expected split into visible (%v) and background (%v) chains", vis, bg)
	}

	// Fullscreen pauses gas polling completely.
	m.fullscreen = true
	_, _, paused = m.collectGasTargets()
	if !paused {
		t.Fatalf("expected gas polling paused in fullscreen mode")
	}
	m.fullscreen = false

	// Narrow terminal where GAS column is hidden pauses gas polling.
	m.width = 62
	_, _, paused = m.collectGasTargets()
	if !paused {
		t.Fatalf("expected gas polling paused when GAS column does not fit width=62")
	}

	// Sorting by GAS promotes all active chains to visible priority.
	m.width = 130
	m.sortCol = SortGas
	vis, bg, paused = m.collectGasTargets()
	if paused || len(bg) != 0 || len(vis) != 12 {
		t.Fatalf("expected SortGas to promote all 12 chains to visible, got vis=%d bg=%d paused=%v", len(vis), len(bg), paused)
	}
}
