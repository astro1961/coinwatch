package ui

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/astro1961/coinwatch/internal/cache"
	"github.com/astro1961/coinwatch/internal/chart"
	"github.com/astro1961/coinwatch/internal/config"
	"github.com/astro1961/coinwatch/internal/i18n"
	"github.com/astro1961/coinwatch/internal/provider"
	"github.com/astro1961/coinwatch/internal/render"
)

const AppVersion = "v0.2.0"

// Options configures the coinwatch Bubble Tea application.
type Options struct {
	Registry       *provider.Registry
	ProviderID     string
	Lang           string
	ConfigPath     string
	HistoryDir     string
	Theme          render.Theme
	Interval       time.Duration
	Demo           bool
	DisableStream  bool
	Width          int
	Height         int
}

type refreshTickMsg time.Time

type marketsLoadedMsg struct {
	gen         uint64
	requestedID string
	sourceID    string
	coins       []provider.MarketCoin
	err         error
}

type globalStatsLoadedMsg struct {
	gen   uint64
	stats provider.GlobalStats
	err   error
}

type gasUpdateMsg struct {
	gen    uint64
	update provider.GasUpdate
	ch     <-chan provider.GasUpdate
	closed bool
}

type candlesLoadedMsg struct {
	gen        uint64
	providerID string
	symbol     string
	tf         provider.Timeframe
	candles    []provider.Candle
	err        error
}

type olderCandlesLoadedMsg struct {
	gen        uint64
	providerID string
	symbol     string
	tf         provider.Timeframe
	candles    []provider.Candle
	hasMore    bool
	err        error
}

type wsStartedMsg struct {
	gen uint64
	ch  <-chan provider.TickerUpdate
	err error
}

type wsTickMsg struct {
	gen    uint64
	update provider.TickerUpdate
	ch     <-chan provider.TickerUpdate
	closed bool
}

type candleBuffer struct {
	candles       []provider.Candle
	fetchedAt     time.Time
	reachedOrigin bool
	loadingOlder  bool
}

// portfolioModal tracks state when editing a coin's holdings & entry price.
type portfolioModal struct {
	open     bool
	symbol   string
	field    int // 0 = amount, 1 = buyPrice
	amount   string
	buyPrice string
	errMsg   string
}

// Model implements tea.Model for coinwatch.
type Model struct {
	opts         Options
	reg          *provider.Registry
	cfg          config.Config
	th           render.Theme
	historyStore *cache.HistoryStore
	gasStore     *cache.GasStore
	ctx          context.Context
	cancel       context.CancelFunc

	configReadOnly bool
	configErr      error

	width  int
	height int

	// Provider generation & separate selected vs actual data source tracking
	providerGen     uint64
	selectedProv    string
	dataSourceProv  string
	marketsInFlight   bool
	globalInFlight    bool
	lastGlobalFetch   time.Time
	gasSched          *provider.GasScheduler
	gasCancel         context.CancelFunc
	gasActiveGen      uint64
	lastGasTargetsSig string
	lastGasDiskSave   time.Time

	// Live WebSocket state
	wsCancel    context.CancelFunc
	wsActiveGen uint64
	wsConnected bool

	statusText string
	lastUpdate time.Time
	loading    bool

	markets         []provider.MarketCoin
	global          provider.GlobalStats
	gasByChain      map[string]provider.GasInfo
	candleCache     map[string]*candleBuffer // key: provider|symbol|tf
	inFlightCandles map[string]uint64        // key -> providerGen currently fetching

	tf         provider.Timeframe
	chartMode  chart.Mode
	fullscreen bool
	viewport   chart.Viewport
	inspectIdx int // -1 = hidden

	filter       string
	filterActive bool
	sortCol      SortColumn
	sortDesc     bool
	selected     int
	scroll       int
	showHelp     bool
	modal        portfolioModal
	settings     settingsModal

	// Mouse drag state (distinguishes drag-to-pan from click-to-inspect)
	dragging    bool
	dragMoved   bool
	dragStartX  int
	dragLastX   int
	dragAccum   float64
	chartLayout chart.Layout
	hitMap      *HitMap

	// Cached table rows, visual lines, and portfolio totals
	rows               []DisplayRow
	visualLines        []visualLine
	pinnedCount        int
	portfolioTotalVal  float64
	portfolioCostVal   float64
	portfolioTotalCost float64
}

// NewModel initializes coinwatch state, loads persisted config safely, and builds the provider registry.
func NewModel(opts Options) *Model {
	if opts.Interval < 2*time.Second {
		opts.Interval = 15 * time.Second
	}
	w, h := opts.Width, opts.Height
	if w <= 0 {
		w = 120
	}
	if h <= 0 {
		h = 36
	}

	cfg, cfgErr := config.Load(opts.ConfigPath)
	readOnly := cfgErr != nil

	if opts.Lang != "" {
		cfg.Language = string(i18n.Normalize(opts.Lang))
	}
	if opts.Demo {
		cfg.Provider = "demo"
		if len(cfg.Holdings) == 0 {
			cfg.SetHolding("BTC", 0.10, 83800)
			cfg.SetHolding("ETH", 1.20, 3280)
			cfg.SetHolding("SOL", 5.90, 214)
		}
		if len(cfg.Overlays) <= 1 {
			cfg.Overlays = []string{"BTC", "ETH", "SOL"}
		}
	} else if opts.ProviderID != "" {
		cfg.Provider = opts.ProviderID
	}

	reg := opts.Registry
	if reg == nil {
		reg = provider.BuildRegistry(cfg.Providers)
	}

	tf := provider.Timeframe(cfg.Timeframe)
	if !isValidTF(tf) {
		tf = provider.TF4h
	}
	mode := chart.Mode(cfg.ChartMode)
	if mode != chart.ModeSmooth && mode != chart.ModeBraille && mode != chart.ModeCandles {
		mode = chart.ModeSmooth
	}

	var store *cache.HistoryStore
	var gasStore *cache.GasStore
	initialGas := make(map[string]provider.GasInfo)
	if !opts.Demo {
		store = cache.NewHistoryStore(opts.HistoryDir)
		gasStore = cache.NewGasStore("")
		if cached := gasStore.Load(); len(cached) > 0 {
			initialGas = cached
		}
	}

	tr := i18n.For(i18n.Normalize(cfg.Language))
	status := tr.FetchingMarkets
	if cfgErr != nil {
		status = fmt.Sprintf(tr.ConfigErrFmt, cfgErr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	m := &Model{
		opts:            opts,
		reg:             reg,
		cfg:             cfg,
		th:              opts.Theme,
		historyStore:    store,
		gasStore:        gasStore,
		ctx:             ctx,
		cancel:          cancel,
		configReadOnly:  readOnly,
		configErr:       cfgErr,
		width:           w,
		height:          h,
		providerGen:     1,
		selectedProv:    cfg.Provider,
		dataSourceProv:  cfg.Provider,
		gasByChain:      initialGas,
		candleCache:     make(map[string]*candleBuffer),
		inFlightCandles: make(map[string]uint64),
		tf:              tf,
		chartMode:       mode,
		inspectIdx:      -1,
		sortCol:         SortVolume,
		sortDesc:        true,
		loading:         true,
		statusText:      status,
		hitMap:          &HitMap{},
	}
	m.enforceProviderCapabilities()
	return m
}

func (m *Model) tr() i18n.Strings {
	return i18n.For(i18n.Normalize(m.cfg.Language))
}

// Close releases background contexts/WS streams and persists user config and gas cache.
func (m *Model) Close() {
	m.stopWS()
	m.stopGasScheduler()
	if m.cancel != nil {
		m.cancel()
	}
	if !m.opts.Demo {
		if m.gasStore != nil && m.dataSourceProv != "demo" && len(m.gasByChain) > 0 {
			_ = m.gasStore.Save(m.gasByChain)
		}
		m.saveConfig()
	}
}

func (m *Model) stopWS() {
	if m.wsCancel != nil {
		m.wsCancel()
		m.wsCancel = nil
	}
	m.wsConnected = false
	m.wsActiveGen = 0
}

func (m *Model) saveConfig() {
	if m.opts.Demo || m.configReadOnly {
		return
	}
	m.cfg.Provider = m.selectedProv
	m.cfg.Timeframe = string(m.tf)
	m.cfg.ChartMode = string(m.chartMode)
	if err := config.Save(m.opts.ConfigPath, m.cfg); err != nil {
		m.statusText = fmt.Sprintf(m.tr().SaveErrFmt, err)
	}
}

// Init kicks off initial market load, async global stats, and periodic refresh timer.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(
		m.startMarketsFetch(),
		m.maybeStartGlobalStatsFetch(true),
		m.scheduleRefresh(),
	)
}

func (m *Model) scheduleRefresh() tea.Cmd {
	return tea.Tick(m.opts.Interval, func(t time.Time) tea.Msg {
		return refreshTickMsg(t)
	})
}

func (m *Model) startMarketsFetch() tea.Cmd {
	if m.marketsInFlight {
		return nil
	}
	m.marketsInFlight = true
	ctx := m.ctx
	reg := m.reg
	gen := m.providerGen
	provID := m.selectedProv
	return func() tea.Msg {
		coins, used, err := reg.ListMarketsWithFallback(ctx, provID, 120)
		if err != nil {
			return marketsLoadedMsg{gen: gen, requestedID: provID, err: err}
		}
		return marketsLoadedMsg{
			gen:         gen,
			requestedID: provID,
			sourceID:    used.ID(),
			coins:       coins,
		}
	}
}

func (m *Model) maybeStartWS() tea.Cmd {
	if m.opts.Demo || m.opts.DisableStream || m.wsActiveGen == m.providerGen {
		return nil
	}
	p, ok := m.reg.Get(m.dataSourceProv)
	if !ok {
		return nil
	}
	sp, ok := p.(provider.StreamProvider)
	if !ok || !p.Capabilities().SupportsStream {
		return nil
	}
	m.stopWS()
	wsCtx, wsCancel := context.WithCancel(m.ctx)
	m.wsCancel = wsCancel
	m.wsActiveGen = m.providerGen

	// Collect pinned + top 30 market symbols to watch
	seen := make(map[string]bool)
	syms := make([]string, 0, 35)
	for _, s := range m.cfg.Pinned {
		u := strings.ToUpper(s)
		if !seen[u] {
			seen[u] = true
			syms = append(syms, u)
		}
	}
	for _, c := range m.markets {
		if len(syms) >= 35 {
			break
		}
		u := strings.ToUpper(c.Symbol)
		if !seen[u] {
			seen[u] = true
			syms = append(syms, u)
		}
	}

	gen := m.providerGen
	return func() tea.Msg {
		ch, err := sp.SubscribeTickers(wsCtx, syms)
		return wsStartedMsg{gen: gen, ch: ch, err: err}
	}
}

func waitForWSTickCmd(gen uint64, ch <-chan provider.TickerUpdate) tea.Cmd {
	return func() tea.Msg {
		u, ok := <-ch
		if !ok {
			return wsTickMsg{gen: gen, closed: true}
		}
		return wsTickMsg{gen: gen, update: u, ch: ch}
	}
}

func (m *Model) maybeStartGlobalStatsFetch(force bool) tea.Cmd {
	if m.globalInFlight {
		return nil
	}
	if !force && !m.lastGlobalFetch.IsZero() && time.Since(m.lastGlobalFetch) < 60*time.Second {
		return nil
	}
	m.globalInFlight = true
	ctx := m.ctx
	reg := m.reg
	gen := m.providerGen
	provID := m.dataSourceProv
	return func() tea.Msg {
		gctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if p, ok := reg.Get(provID); ok {
			if gs, err := p.GetGlobalStats(gctx); err == nil && gs.TotalMarketCap > 0 {
				return globalStatsLoadedMsg{gen: gen, stats: gs}
			}
		}
		if provID != "demo" {
			if cg, ok := reg.Get("coingecko"); ok {
				gs, err := cg.GetGlobalStats(gctx)
				return globalStatsLoadedMsg{gen: gen, stats: gs, err: err}
			}
		}
		return globalStatsLoadedMsg{gen: gen}
	}
}

func (m *Model) stopGasScheduler() {
	if m.gasCancel != nil {
		m.gasCancel()
		m.gasCancel = nil
	}
	m.gasSched = nil
	m.gasActiveGen = 0
	m.lastGasTargetsSig = ""
}

func (m *Model) isDemoMode() bool {
	return m.opts.Demo || m.selectedProv == "demo" || m.dataSourceProv == "demo"
}

func waitForGasUpdateCmd(gen uint64, ch <-chan provider.GasUpdate) tea.Cmd {
	return func() tea.Msg {
		u, ok := <-ch
		if !ok {
			return gasUpdateMsg{gen: gen, closed: true}
		}
		return gasUpdateMsg{gen: gen, update: u, ch: ch}
	}
}

func (m *Model) maybeStartGasScheduler() tea.Cmd {
	if m.isDemoMode() {
		m.stopGasScheduler()
		if len(m.gasByChain) == 0 {
			m.gasByChain = provider.DemoGasSnapshot()
			m.rebuildRows(m.selectedSymbol())
		}
		return nil
	}
	if m.gasSched != nil && m.gasActiveGen == m.providerGen {
		m.syncGasTargets()
		return nil
	}
	m.stopGasScheduler()
	gctx, gcancel := context.WithCancel(m.ctx)
	sched := provider.NewGasScheduler(provider.GasSchedulerOptions{})
	if len(m.gasByChain) > 0 {
		sched.Seed(m.gasByChain)
	}
	m.gasSched = sched
	m.gasCancel = gcancel
	m.gasActiveGen = m.providerGen
	m.syncGasTargets()
	sched.Start(gctx)
	return waitForGasUpdateCmd(m.providerGen, sched.Updates())
}

func (m *Model) tableHeight() int {
	h := m.height
	if h < 18 {
		h = 18
	}
	bodyH := h - 2
	chartH := maxInt(11, bodyH*46/100)
	tableH := bodyH - chartH
	if tableH < 8 {
		tableH = 8
	}
	return tableH
}

func (m *Model) collectGasTargets() (visible, background []string, paused bool) {
	if m.isDemoMode() || len(m.markets) == 0 {
		return nil, nil, true
	}
	w := m.width
	if w < 60 {
		w = 60
	}
	tableH := m.tableHeight()
	if m.fullscreen || !tableShowsGas(w, tableH) {
		return nil, nil, true
	}

	allChains := provider.ChainsForCoins(m.markets)
	if len(allChains) == 0 {
		return nil, nil, true
	}

	// When sorting by Gas, promote all active chains to visible priority so sort order stabilizes quickly.
	if m.sortCol == SortGas {
		return allChains, nil, false
	}

	visSeen := make(map[string]bool, 12)
	addVis := func(sym string) {
		if ch := provider.ChainForSymbol(sym); ch != "" && !visSeen[ch] {
			visSeen[ch] = true
			visible = append(visible, ch)
		}
	}

	// Pinned coins always stay high priority.
	for i := 0; i < m.pinnedCount && i < len(m.rows); i++ {
		addVis(m.rows[i].Coin.Symbol)
	}

	// Currently visible table rows plus a small ±3-row scroll buffer.
	if len(m.visualLines) > 0 {
		vScroll, maxVis := tableVisibleRange(len(m.visualLines), m.pinnedCount, m.selected, m.scroll, tableH)
		start := vScroll - 3
		if start < 0 {
			start = 0
		}
		end := vScroll + maxVis + 3
		if end > len(m.visualLines) {
			end = len(m.visualLines)
		}
		for i := start; i < end; i++ {
			ln := m.visualLines[i]
			if !ln.isSection && ln.rowIdx >= 0 && ln.rowIdx < len(m.rows) {
				addVis(m.rows[ln.rowIdx].Coin.Symbol)
			}
		}
	}

	for _, ch := range allChains {
		if !visSeen[ch] {
			background = append(background, ch)
		}
	}
	return visible, background, false
}

func (m *Model) syncGasTargets() {
	if m.gasSched == nil {
		return
	}
	vis, bg, paused := m.collectGasTargets()
	sig := "paused"
	if !paused {
		sig = strings.Join(vis, ",") + "|" + strings.Join(bg, ",")
	}
	if sig == m.lastGasTargetsSig {
		return
	}
	m.lastGasTargetsSig = sig
	m.gasSched.SetTargets(vis, bg, paused)
}

func (m *Model) candleTTL() time.Duration {
	switch m.tf {
	case provider.TF15m, provider.TF1h:
		return maxDur(m.opts.Interval, 15*time.Second)
	case provider.TF4h:
		return maxDur(m.opts.Interval*2, 30*time.Second)
	default:
		return maxDur(m.opts.Interval*4, 60*time.Second)
	}
}

func (m *Model) fetchCandlesCmd(gen uint64, provID string, coin provider.MarketCoin, tf provider.Timeframe) tea.Cmd {
	ctx := m.ctx
	reg := m.reg
	sym := strings.ToUpper(coin.Symbol)
	return func() tea.Msg {
		p, ok := reg.Get(provID)
		if !ok {
			return candlesLoadedMsg{gen: gen, providerID: provID, symbol: sym, tf: tf, err: fmt.Errorf("unknown provider %s", provID)}
		}
		candles, err := p.GetOHLCV(ctx, coin, tf, tf.FetchLimit())
		return candlesLoadedMsg{
			gen:        gen,
			providerID: provID,
			symbol:     sym,
			tf:         tf,
			candles:    candles,
			err:        err,
		}
	}
}

func (m *Model) fetchOlderCandlesCmd(gen uint64, provID string, coin provider.MarketCoin, tf provider.Timeframe, before time.Time) tea.Cmd {
	ctx := m.ctx
	reg := m.reg
	sym := strings.ToUpper(coin.Symbol)
	return func() tea.Msg {
		p, ok := reg.Get(provID)
		if !ok {
			return olderCandlesLoadedMsg{gen: gen, providerID: provID, symbol: sym, tf: tf, hasMore: false}
		}
		hp, ok := p.(provider.HistoryProvider)
		if !ok {
			return olderCandlesLoadedMsg{gen: gen, providerID: provID, symbol: sym, tf: tf, hasMore: false}
		}
		candles, hasMore, err := hp.GetOHLCVBefore(ctx, coin, tf, before, 500)
		return olderCandlesLoadedMsg{
			gen:        gen,
			providerID: provID,
			symbol:     sym,
			tf:         tf,
			candles:    candles,
			hasMore:    hasMore,
			err:        err,
		}
	}
}

// maybeBackfillHistoryCmd lazily fetches older historical candles (toward TGE/listing) when
// the user scrolls or zooms close to the left edge of the loaded buffer.
func (m *Model) maybeBackfillHistoryCmd() tea.Cmd {
	if m.viewport.Total <= 0 {
		return nil
	}
	threshold := maxInt(15, m.viewport.Span()/4)
	if m.viewport.Start > threshold {
		return nil
	}
	p, ok := m.reg.Get(m.dataSourceProv)
	if !ok {
		return nil
	}
	if _, ok := p.(provider.HistoryProvider); !ok {
		return nil
	}

	var cmds []tea.Cmd
	for _, sym := range m.activeChartSymbols() {
		key := m.cacheKey(sym)
		buf, ok := m.candleCache[key]
		if !ok || len(buf.candles) == 0 || buf.reachedOrigin || buf.loadingOlder {
			continue
		}
		coin, ok := m.findCoin(sym)
		if !ok {
			continue
		}
		buf.loadingOlder = true
		cmds = append(cmds, m.fetchOlderCandlesCmd(m.providerGen, m.dataSourceProv, coin, m.tf, buf.candles[0].Time))
	}
	return tea.Batch(cmds...)
}

// LoadSync loads markets and active overlay candles synchronously (used for --once and unit tests).
func (m *Model) LoadSync(ctx context.Context) error {
	coins, used, err := m.reg.ListMarketsWithFallback(ctx, m.selectedProv, 120)
	if err != nil {
		return err
	}
	m.dataSourceProv = used.ID()
	m.enforceProviderCapabilities()
	m.markets = coins
	m.lastUpdate = time.Now()
	m.loading = false
	if m.configErr == nil {
		m.statusText = "LIVE"
	}
	if gs, err := used.GetGlobalStats(ctx); err == nil {
		m.global = gs
	}
	if m.opts.Demo || m.dataSourceProv == "demo" {
		m.gasByChain = provider.DemoGasSnapshot()
	} else {
		chains := provider.ChainsForCoins(m.markets)
		nowGas := time.Now()
		var need []string
		for _, ch := range chains {
			if gi, ok := m.gasByChain[ch]; !ok || nowGas.Sub(gi.UpdatedAt) >= provider.ChainBaseTTL(ch) {
				need = append(need, ch)
			}
		}
		if len(need) > 0 {
			gctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			fresh := provider.FetchGasForChains(gctx, need)
			cancel()
			if m.gasByChain == nil {
				m.gasByChain = make(map[string]provider.GasInfo, len(fresh))
			}
			for k, v := range fresh {
				m.gasByChain[k] = v
			}
			if m.gasStore != nil && len(fresh) > 0 {
				_ = m.gasStore.Save(m.gasByChain)
			}
		}
	}
	m.rebuildRows("")

	now := time.Now()
	for _, sym := range m.activeChartSymbols() {
		if coin, ok := m.findCoin(sym); ok {
			if candles, err := used.GetOHLCV(ctx, coin, m.tf, m.tf.FetchLimit()); err == nil && len(candles) > 0 {
				m.mergeIntoBuffer(m.cacheKey(sym), sym, candles, now)
			}
		}
	}
	m.syncViewport()
	return nil
}

// mergeIntoBuffer loads any persisted disk history on first touch, merges incoming candles, and returns prepended count.
func (m *Model) mergeIntoBuffer(key, sym string, incoming []provider.Candle, now time.Time) (*candleBuffer, int) {
	buf, exists := m.candleCache[key]
	if !exists {
		buf = &candleBuffer{}
		if m.historyStore != nil {
			if stored, ok := m.historyStore.Load(m.dataSourceProv, sym, string(m.tf)); ok {
				buf.candles = stored.Candles
				buf.reachedOrigin = stored.ReachedOrigin
			}
		}
		m.candleCache[key] = buf
	}
	merged, prepended := cache.MergeCandles(buf.candles, incoming)
	buf.candles = merged
	if !now.IsZero() {
		buf.fetchedAt = now
	}
	return buf, prepended
}

// Update handles keyboard, mouse, resize, WS ticks, and async data messages.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.syncGasTargets()
		return m, nil

	case refreshTickMsg:
		m.syncGasTargets()
		return m, tea.Batch(
			m.startMarketsFetch(),
			m.maybeStartGlobalStatsFetch(false),
			m.ensureChartCandlesCmd(false),
			m.scheduleRefresh(),
		)

	case marketsLoadedMsg:
		if msg.gen != m.providerGen {
			return m, nil
		}
		m.marketsInFlight = false
		m.loading = false
		if msg.err != nil {
			m.statusText = "Err: " + msg.err.Error()
			return m, nil
		}
		prevSym := m.selectedSymbol()
		m.dataSourceProv = msg.sourceID
		m.enforceProviderCapabilities()
		m.markets = msg.coins
		m.lastUpdate = time.Now()
		if m.configErr == nil {
			if m.dataSourceProv != m.selectedProv {
				m.statusText = fmt.Sprintf(m.tr().FallbackFmt, strings.ToUpper(m.selectedProv), strings.ToUpper(m.dataSourceProv))
			} else {
				m.statusText = "LIVE"
			}
		}
		m.rebuildRows(prevSym)
		return m, tea.Batch(
			m.ensureChartCandlesCmd(false),
			m.maybeStartGlobalStatsFetch(false),
			m.maybeStartGasScheduler(),
			m.maybeStartWS(),
		)

	case wsStartedMsg:
		if msg.gen != m.providerGen {
			return m, nil
		}
		if msg.err != nil || msg.ch == nil {
			m.wsConnected = false
			return m, nil
		}
		m.wsConnected = true
		return m, waitForWSTickCmd(msg.gen, msg.ch)

	case wsTickMsg:
		if msg.gen != m.providerGen {
			return m, nil
		}
		if msg.closed {
			m.wsConnected = false
			return m, nil
		}
		m.applyWSTick(msg.update)
		return m, waitForWSTickCmd(msg.gen, msg.ch)

	case globalStatsLoadedMsg:
		if msg.gen != m.providerGen {
			return m, nil
		}
		m.globalInFlight = false
		if msg.err == nil && msg.stats.TotalMarketCap > 0 {
			m.global = msg.stats
			m.lastGlobalFetch = time.Now()
		}
		return m, nil

	case gasUpdateMsg:
		if msg.gen != m.providerGen {
			return m, nil
		}
		if msg.closed {
			return m, nil
		}
		if m.gasByChain == nil {
			m.gasByChain = make(map[string]provider.GasInfo, 16)
		}
		prev, had := m.gasByChain[msg.update.Chain]
		m.gasByChain[msg.update.Chain] = msg.update.Info
		if !had || prev.Level != msg.update.Info.Level || prev.Format() != msg.update.Info.Format() || m.sortCol == SortGas {
			m.rebuildRows(m.selectedSymbol())
		}
		if m.gasStore != nil && !m.isDemoMode() && (m.lastGasDiskSave.IsZero() || time.Since(m.lastGasDiskSave) >= 15*time.Second) {
			m.lastGasDiskSave = time.Now()
			snapshot := make(map[string]provider.GasInfo, len(m.gasByChain))
			for k, v := range m.gasByChain {
				snapshot[k] = v
			}
			store := m.gasStore
			go func() { _ = store.Save(snapshot) }()
		}
		return m, waitForGasUpdateCmd(msg.gen, msg.ch)

	case candlesLoadedMsg:
		key := fmt.Sprintf("%s|%s|%s", msg.providerID, msg.symbol, msg.tf)
		if curGen, ok := m.inFlightCandles[key]; ok && curGen == msg.gen {
			delete(m.inFlightCandles, key)
		}
		if msg.gen != m.providerGen || msg.providerID != m.dataSourceProv {
			return m, nil
		}
		if msg.err != nil {
			if msg.tf == m.tf && m.isSymbolInActiveChart(msg.symbol) && m.configErr == nil {
				m.statusText = fmt.Sprintf("Chart err (%s): %v", msg.symbol, msg.err)
			}
			return m, nil
		}
		buf, prepended := m.mergeIntoBuffer(key, msg.symbol, msg.candles, time.Now())
		if m.historyStore != nil && len(buf.candles) > 0 {
			candlesCopy := make([]provider.Candle, len(buf.candles))
			copy(candlesCopy, buf.candles)
			reached := buf.reachedOrigin
			store := m.historyStore
			provID, sym, tfStr := msg.providerID, msg.symbol, string(msg.tf)
			go func() { _ = store.Save(provID, sym, tfStr, candlesCopy, reached) }()
		}
		if msg.tf == m.tf {
			syms := m.activeChartSymbols()
			if len(syms) > 0 && syms[0] == msg.symbol && prepended > 0 && m.viewport.Total > 0 {
				m.viewport.ShiftBy(prepended)
				if m.inspectIdx >= 0 {
					m.inspectIdx += prepended
				}
			} else {
				m.syncViewport()
			}
		}
		return m, nil

	case olderCandlesLoadedMsg:
		key := fmt.Sprintf("%s|%s|%s", msg.providerID, msg.symbol, msg.tf)
		buf, exists := m.candleCache[key]
		if exists {
			buf.loadingOlder = false
		}
		if msg.gen != m.providerGen || msg.providerID != m.dataSourceProv {
			return m, nil
		}
		if msg.err != nil {
			return m, nil
		}
		if !exists {
			buf = &candleBuffer{}
			m.candleCache[key] = buf
		}
		merged, prepended := cache.MergeCandles(buf.candles, msg.candles)
		buf.candles = merged
		if !msg.hasMore || prepended == 0 {
			buf.reachedOrigin = true
		}
		if m.historyStore != nil && len(buf.candles) > 0 {
			candlesCopy := make([]provider.Candle, len(buf.candles))
			copy(candlesCopy, buf.candles)
			reached := buf.reachedOrigin
			store := m.historyStore
			provID, sym, tfStr := msg.providerID, msg.symbol, string(msg.tf)
			go func() { _ = store.Save(provID, sym, tfStr, candlesCopy, reached) }()
		}
		// Shift Viewport seamlessly by +prepended so visible screen stays 100% motionless!
		if msg.tf == m.tf && prepended > 0 {
			syms := m.activeChartSymbols()
			if len(syms) > 0 && syms[0] == msg.symbol {
				m.viewport.ShiftBy(prepended)
				if m.inspectIdx >= 0 {
					m.inspectIdx += prepended
				}
			}
		}
		return m, nil

	case tea.MouseMsg:
		next, cmd := m.handleMouse(msg)
		m.syncGasTargets()
		return next, cmd

	case tea.KeyMsg:
		next, cmd := m.handleKey(msg)
		m.syncGasTargets()
		return next, cmd
	}
	return m, nil
}

// applyWSTick updates coin price in place, refreshes portfolio totals, and updates the live rightmost candle.
func (m *Model) applyWSTick(u provider.TickerUpdate) {
	sym := strings.ToUpper(u.Symbol)
	updatedMarket := false
	for i := range m.markets {
		if strings.ToUpper(m.markets[i].Symbol) == sym {
			m.markets[i].Price = u.Price
			if u.Change24h != 0 {
				m.markets[i].Change24h = u.Change24h
			}
			if u.Volume24h > 0 {
				m.markets[i].Volume24h = u.Volume24h
			}
			if u.Price > m.markets[i].High24h {
				m.markets[i].High24h = u.Price
			}
			if m.markets[i].Low24h == 0 || u.Price < m.markets[i].Low24h {
				m.markets[i].Low24h = u.Price
			}
			m.markets[i].LastUpdated = u.Time
			updatedMarket = true
			break
		}
	}
	if updatedMarket {
		// Fast in-place update of visible DisplayRow without re-sorting on every WS tick
		for i := range m.rows {
			if strings.ToUpper(m.rows[i].Coin.Symbol) == sym {
				m.rows[i].Coin.Price = u.Price
				if u.Change24h != 0 {
					m.rows[i].Coin.Change24h = u.Change24h
				}
				if u.Volume24h > 0 {
					m.rows[i].Coin.Volume24h = u.Volume24h
				}
				if m.rows[i].HasHolding {
					m.rows[i].ValueUSD = m.rows[i].Holding.Amount * u.Price
					if m.rows[i].Holding.BuyPrice > 0 {
						m.rows[i].PnLPct = ((u.Price - m.rows[i].Holding.BuyPrice) / m.rows[i].Holding.BuyPrice) * 100.0
					}
				}
				break
			}
		}
		if _, hasH := m.cfg.Holdings[sym]; hasH {
			m.recomputePortfolioTotals()
		}
		m.lastUpdate = time.Now()
	}

	// Update rightmost live candle for active timeframe if cached
	if buf, ok := m.candleCache[m.cacheKey(sym)]; ok && len(buf.candles) > 0 {
		last := &buf.candles[len(buf.candles)-1]
		last.Close = u.Price
		if u.Price > last.High {
			last.High = u.Price
		}
		if u.Price < last.Low {
			last.Low = u.Price
		}
	}
}

func (m *Model) activeCapabilities() provider.Capabilities {
	if p, ok := m.reg.Get(m.dataSourceProv); ok {
		return p.Capabilities()
	}
	if p, ok := m.reg.Get(m.selectedProv); ok {
		return p.Capabilities()
	}
	return provider.Capabilities{SupportsOHLC: true, VolumeLabel: "VOL"}
}

func (m *Model) enforceProviderCapabilities() {
	if !m.activeCapabilities().SupportsOHLC && m.chartMode == chart.ModeCandles {
		m.chartMode = chart.ModeSmooth
	}
}

func (m *Model) syncViewport() {
	syms := m.activeChartSymbols()
	if len(syms) == 0 {
		return
	}
	if buf, ok := m.candleCache[m.cacheKey(syms[0])]; ok && len(buf.candles) > 0 {
		m.viewport.SyncWithDefault(len(buf.candles), m.tf.DefaultVisibleSpan())
		if m.inspectIdx >= len(buf.candles) {
			m.inspectIdx = len(buf.candles) - 1
		}
	}
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if key == "ctrl+c" {
		m.Close()
		return m, tea.Quit
	}

	if m.settings.open {
		return m.handleSettingsKey(msg)
	}

	if m.modal.open {
		return m.handleModalKey(msg)
	}

	if m.showHelp {
		if key == "esc" || key == "?" || key == "f1" || key == "q" {
			m.showHelp = false
		}
		return m, nil
	}

	if m.filterActive {
		switch key {
		case "esc":
			m.filterActive = false
			if m.filter != "" {
				m.filter = ""
				m.rebuildRows("")
			}
			return m, nil
		case "enter":
			m.filterActive = false
			return m, m.ensureChartCandlesCmd(false)
		case "backspace":
			r := []rune(m.filter)
			if len(r) > 0 {
				m.filter = string(r[:len(r)-1])
				m.rebuildRows("")
			}
			return m, nil
		default:
			if len(msg.Runes) > 0 {
				m.filter += string(msg.Runes)
				m.rebuildRows("")
				return m, m.ensureChartCandlesCmd(false)
			}
		}
		return m, nil
	}

	switch key {
	case "q":
		if m.fullscreen {
			m.fullscreen = false
			return m, nil
		}
		m.Close()
		return m, tea.Quit

	case "esc":
		if m.inspectIdx >= 0 {
			m.inspectIdx = -1
			return m, nil
		}
		if m.fullscreen {
			m.fullscreen = false
			return m, nil
		}
		if m.filter != "" {
			m.filter = ""
			m.rebuildRows("")
			return m, nil
		}
		return m, nil

	case "?", "f1":
		m.showHelp = true
		return m, nil

	case ",", "f2":
		m.openSettings()
		return m, nil

	case "/":
		if m.fullscreen {
			m.fullscreen = false
		}
		m.filterActive = true
		return m, nil

	case "enter", "z":
		m.fullscreen = !m.fullscreen
		return m, nil

	case "up", "k":
		if !m.fullscreen && len(m.rows) > 0 && m.selected > 0 {
			m.selected--
			return m, m.onSelectionChanged()
		}
		return m, nil

	case "down", "j":
		if !m.fullscreen && len(m.rows) > 0 && m.selected < len(m.rows)-1 {
			m.selected++
			return m, m.onSelectionChanged()
		}
		return m, nil

	case "K", "shift+up":
		if sym := m.selectedSymbol(); sym != "" && m.cfg.MovePin(sym, -1) {
			m.rebuildRows(sym)
			m.saveConfig()
		}
		return m, nil

	case "J", "shift+down":
		if sym := m.selectedSymbol(); sym != "" && m.cfg.MovePin(sym, 1) {
			m.rebuildRows(sym)
			m.saveConfig()
		}
		return m, nil

	case "p":
		if sym := m.selectedSymbol(); sym != "" {
			m.cfg.TogglePin(sym)
			m.rebuildRows(sym)
			m.saveConfig()
		}
		return m, nil

	case "o":
		if sym := m.selectedSymbol(); sym != "" {
			return m, m.toggleOverlay(sym)
		}
		return m, nil

	case "c":
		caps := m.activeCapabilities()
		switch m.chartMode {
		case chart.ModeSmooth:
			m.chartMode = chart.ModeBraille
		case chart.ModeBraille:
			if caps.SupportsOHLC {
				m.chartMode = chart.ModeCandles
				if sym := m.selectedSymbol(); sym != "" && len(m.cfg.Overlays) > 1 {
					m.cfg.Overlays = []string{sym}
					m.rebuildRows(sym)
				}
			} else {
				m.chartMode = chart.ModeSmooth
			}
		default:
			m.chartMode = chart.ModeSmooth
		}
		m.saveConfig()
		return m, m.ensureChartCandlesCmd(false)

	case "+", "=":
		m.syncViewport()
		m.viewport.Zoom(0.72, m.zoomAnchor())
		return m, nil

	case "-", "_":
		m.syncViewport()
		m.viewport.Zoom(1.38, m.zoomAnchor())
		return m, m.maybeBackfillHistoryCmd()

	case "0":
		m.syncViewport()
		m.viewport.Reset()
		m.inspectIdx = -1
		return m, nil

	case "left", "h":
		m.syncViewport()
		if m.inspectIdx >= 0 {
			step := maxInt(1, m.viewport.Span()/30)
			m.inspectIdx = clampInt(m.inspectIdx-step, 0, maxInt(0, m.viewport.Total-1))
			if m.inspectIdx < m.viewport.Start {
				m.viewport.Pan(m.inspectIdx - m.viewport.Start)
			}
		} else {
			m.viewport.Pan(-maxInt(2, m.viewport.Span()/6))
		}
		return m, m.maybeBackfillHistoryCmd()

	case "right", "l":
		m.syncViewport()
		if m.inspectIdx >= 0 {
			step := maxInt(1, m.viewport.Span()/30)
			m.inspectIdx = clampInt(m.inspectIdx+step, 0, maxInt(0, m.viewport.Total-1))
			if m.inspectIdx > m.viewport.End {
				m.viewport.Pan(m.inspectIdx - m.viewport.End)
			}
		} else {
			m.viewport.Pan(maxInt(2, m.viewport.Span()/6))
		}
		return m, nil

	case "shift+left", "alt+left", "pgup":
		m.syncViewport()
		step := maxInt(2, m.viewport.Span()/5)
		if m.viewport.Pan(-step) && m.inspectIdx >= 0 {
			m.inspectIdx = clampInt(m.inspectIdx-step, m.viewport.Start, m.viewport.End)
		}
		return m, m.maybeBackfillHistoryCmd()

	case "shift+right", "alt+right", "pgdown":
		m.syncViewport()
		step := maxInt(2, m.viewport.Span()/5)
		if m.viewport.Pan(step) && m.inspectIdx >= 0 {
			m.inspectIdx = clampInt(m.inspectIdx+step, m.viewport.Start, m.viewport.End)
		}
		return m, nil

	case "i":
		m.syncViewport()
		if m.inspectIdx >= 0 {
			m.inspectIdx = -1
		} else if m.viewport.Total > 0 {
			m.inspectIdx = (m.viewport.Start + m.viewport.End) / 2
		}
		return m, nil

	case "[":
		return m, m.stepTimeframe(-1)

	case "]":
		return m, m.stepTimeframe(1)

	case "e":
		if sym := m.selectedSymbol(); sym != "" {
			h := m.cfg.Holdings[sym]
			amt := ""
			if h.Amount > 0 {
				amt = strconv.FormatFloat(h.Amount, 'f', -1, 64)
			}
			bp := ""
			if h.BuyPrice > 0 {
				bp = strconv.FormatFloat(h.BuyPrice, 'f', -1, 64)
			}
			m.modal = portfolioModal{
				open:     true,
				symbol:   sym,
				field:    0,
				amount:   amt,
				buyPrice: bp,
			}
		}
		return m, nil

	case "H":
		m.cfg.HideBalances = !m.cfg.HideBalances
		m.saveConfig()
		return m, nil

	case "S":
		return m, m.cycleProvider()

	case "r":
		m.loading = true
		if m.configErr == nil {
			m.statusText = m.tr().Refreshing
		}
		if m.gasSched != nil {
			vis, _, paused := m.collectGasTargets()
			if !paused {
				m.gasSched.RefreshNow(vis)
			}
		}
		return m, tea.Batch(
			m.startMarketsFetch(),
			m.ensureChartCandlesCmd(true),
			m.maybeStartGlobalStatsFetch(true),
			m.maybeStartGasScheduler(),
		)
	}

	return m, nil
}

func (m *Model) zoomAnchor() float64 {
	if m.inspectIdx >= m.viewport.Start && m.inspectIdx <= m.viewport.End && m.viewport.Span() > 1 {
		return float64(m.inspectIdx-m.viewport.Start) / float64(m.viewport.Span()-1)
	}
	return 0.75
}

func (m *Model) handleModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	tr := m.tr()
	switch key {
	case "esc":
		m.modal.open = false
		return m, nil
	case "tab", "down", "up":
		m.modal.field = 1 - m.modal.field
		return m, nil
	case "enter":
		amtStr := strings.TrimSpace(m.modal.amount)
		bpStr := strings.TrimSpace(m.modal.buyPrice)
		amt := 0.0
		bp := 0.0
		var err error
		if amtStr != "" {
			amt, err = strconv.ParseFloat(amtStr, 64)
			if err != nil || amt < 0 {
				m.modal.errMsg = tr.ErrInvalidAmt
				return m, nil
			}
		}
		if bpStr != "" {
			bp, err = strconv.ParseFloat(bpStr, 64)
			if err != nil || bp < 0 {
				m.modal.errMsg = tr.ErrInvalidPrice
				return m, nil
			}
		}
		m.cfg.SetHolding(m.modal.symbol, amt, bp)
		m.modal.open = false
		m.rebuildRows(m.modal.symbol)
		m.saveConfig()
		return m, nil
	case "backspace":
		if m.modal.field == 0 {
			if len(m.modal.amount) > 0 {
				m.modal.amount = m.modal.amount[:len(m.modal.amount)-1]
			}
		} else {
			if len(m.modal.buyPrice) > 0 {
				m.modal.buyPrice = m.modal.buyPrice[:len(m.modal.buyPrice)-1]
			}
		}
		m.modal.errMsg = ""
		return m, nil
	default:
		for _, r := range msg.Runes {
			if (r >= '0' && r <= '9') || r == '.' {
				if m.modal.field == 0 {
					m.modal.amount += string(r)
				} else {
					m.modal.buyPrice += string(r)
				}
				m.modal.errMsg = ""
			}
		}
	}
	return m, nil
}

func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.modal.open || m.showHelp || m.settings.open {
		return m, nil
	}

	// Wheel scrolling / zooming
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		if m.chartLayout.PlotRect.Contains(msg.X, msg.Y) {
			m.syncViewport()
			if msg.Shift {
				step := maxInt(2, m.viewport.Span()/6)
				if msg.Button == tea.MouseButtonWheelUp {
					m.viewport.Pan(-step)
					return m, m.maybeBackfillHistoryCmd()
				}
				m.viewport.Pan(step)
				return m, nil
			}
			anchor := float64(msg.X-m.chartLayout.PlotRect.X) / float64(maxInt(1, m.chartLayout.PlotRect.W-1))
			if msg.Button == tea.MouseButtonWheelUp {
				m.viewport.Zoom(0.78, anchor)
				return m, nil
			}
			m.viewport.Zoom(1.28, anchor)
			return m, m.maybeBackfillHistoryCmd()
		}
		if !m.fullscreen && len(m.rows) > 0 {
			if msg.Button == tea.MouseButtonWheelUp && m.selected > 0 {
				m.selected--
				return m, m.onSelectionChanged()
			}
			if msg.Button == tea.MouseButtonWheelDown && m.selected < len(m.rows)-1 {
				m.selected++
				return m, m.onSelectionChanged()
			}
		}
		return m, nil
	}

	// Smooth horizontal drag panning on chart
	if msg.Action == tea.MouseActionMotion && m.dragging {
		dx := msg.X - m.dragLastX
		if dx != 0 && m.chartLayout.PlotRect.W > 1 {
			if absInt(msg.X-m.dragStartX) >= 1 {
				m.dragMoved = true
			}
			m.syncViewport()
			candlesPerCol := float64(m.viewport.Span()) / float64(maxInt(1, m.chartLayout.PlotRect.W-1))
			m.dragAccum += -float64(dx) * candlesPerCol
			delta := int(math.Trunc(m.dragAccum))
			if delta != 0 {
				m.viewport.Pan(delta)
				m.dragAccum -= float64(delta)
				m.dragLastX = msg.X
				if delta < 0 {
					return m, m.maybeBackfillHistoryCmd()
				}
			} else {
				m.dragLastX = msg.X
			}
		}
		return m, nil
	}

	if msg.Action == tea.MouseActionRelease {
		if m.dragging {
			wasDrag := m.dragMoved
			clickX := m.dragStartX
			m.dragging = false
			m.dragMoved = false
			m.dragAccum = 0
			if !wasDrag && m.viewport.Total > 0 && m.chartLayout.PlotRect.W > 0 {
				m.syncViewport()
				col := clickX - m.chartLayout.PlotRect.X
				idx := m.viewport.ColToIndex(col, m.chartLayout.PlotRect.W)
				if m.inspectIdx == idx {
					m.inspectIdx = -1
				} else {
					m.inspectIdx = idx
				}
			}
		}
		return m, nil
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	if m.chartLayout.ScrollLeftRect.Contains(msg.X, msg.Y) {
		m.syncViewport()
		m.viewport.Pan(-maxInt(2, m.viewport.Span()/4))
		return m, m.maybeBackfillHistoryCmd()
	}
	if m.chartLayout.ScrollRightRect.Contains(msg.X, msg.Y) {
		m.syncViewport()
		m.viewport.Pan(maxInt(2, m.viewport.Span()/4))
		return m, nil
	}
	if m.chartLayout.ScrollTrackRect.Contains(msg.X, msg.Y) {
		m.syncViewport()
		frac := float64(msg.X-m.chartLayout.ScrollTrackRect.X) / float64(maxInt(1, m.chartLayout.ScrollTrackRect.W-1))
		m.viewport.JumpToFraction(frac)
		return m, m.maybeBackfillHistoryCmd()
	}

	if m.chartLayout.PlotRect.Contains(msg.X, msg.Y) {
		m.syncViewport()
		if m.viewport.Total > 0 {
			m.dragging = true
			m.dragMoved = false
			m.dragStartX = msg.X
			m.dragLastX = msg.X
			m.dragAccum = 0
		}
		return m, nil
	}

	zone, ok := m.hitMap.Hit(msg.X, msg.Y)
	if !ok {
		return m, nil
	}

	switch zone.Kind {
	case ZoneSettings:
		m.openSettings()
		return m, nil

	case ZoneTimeframe:
		m.tf = provider.Timeframe(zone.Value)
		m.inspectIdx = -1
		m.viewport = chart.Viewport{}
		m.saveConfig()
		m.syncViewport()
		return m, m.ensureChartCandlesCmd(false)

	case ZoneChartMode:
		requested := chart.Mode(zone.Value)
		if requested == chart.ModeCandles && !m.activeCapabilities().SupportsOHLC {
			return m, nil
		}
		m.chartMode = requested
		if m.chartMode == chart.ModeCandles && len(m.cfg.Overlays) > 1 {
			if sym := m.selectedSymbol(); sym != "" {
				m.cfg.Overlays = []string{sym}
				m.rebuildRows(sym)
			}
		}
		m.saveConfig()
		return m, m.ensureChartCandlesCmd(false)

	case ZoneZoomIn:
		m.syncViewport()
		m.viewport.Zoom(0.72, m.zoomAnchor())
		return m, nil

	case ZoneZoomOut:
		m.syncViewport()
		m.viewport.Zoom(1.38, m.zoomAnchor())
		return m, m.maybeBackfillHistoryCmd()

	case ZoneZoomReset:
		m.syncViewport()
		m.viewport.Reset()
		m.inspectIdx = -1
		return m, nil

	case ZoneFullscreen:
		m.fullscreen = !m.fullscreen
		return m, nil

	case ZoneOverlayChip:
		if len(m.cfg.Overlays) > 1 {
			return m, m.toggleOverlay(zone.Value)
		}
		return m, nil

	case ZoneProvider:
		return m, m.cycleProvider()

	case ZonePrivacy:
		m.cfg.HideBalances = !m.cfg.HideBalances
		m.saveConfig()
		return m, nil

	case ZoneFilter:
		m.filterActive = true
		return m, nil

	case ZoneSortCol:
		col := SortColumn(zone.Value)
		if m.sortCol == col {
			m.sortDesc = !m.sortDesc
		} else {
			m.sortCol = col
			m.sortDesc = col != SortTicker
		}
		m.rebuildRows(m.selectedSymbol())
		return m, nil

	case ZoneRowPin:
		m.cfg.TogglePin(zone.Value)
		m.rebuildRows(zone.Value)
		m.saveConfig()
		return m, nil

	case ZoneRowOverlay:
		return m, m.toggleOverlay(zone.Value)

	case ZoneRow:
		if zone.Index >= 0 && zone.Index < len(m.rows) {
			m.selected = zone.Index
			m.filterActive = false
			return m, m.onSelectionChanged()
		}
	}

	return m, nil
}

func (m *Model) onSelectionChanged() tea.Cmd {
	sym := m.selectedSymbol()
	if sym == "" {
		return nil
	}
	if len(m.cfg.Overlays) <= 1 {
		m.cfg.Overlays = []string{sym}
		m.inspectIdx = -1
		m.rebuildRows(sym)
	}
	m.syncViewport()
	return m.ensureChartCandlesCmd(false)
}

func (m *Model) toggleOverlay(symbol string) tea.Cmd {
	u := strings.ToUpper(symbol)
	found := -1
	for i, s := range m.cfg.Overlays {
		if strings.ToUpper(s) == u {
			found = i
			break
		}
	}
	if found >= 0 {
		if len(m.cfg.Overlays) > 1 {
			m.cfg.Overlays = append(m.cfg.Overlays[:found], m.cfg.Overlays[found+1:]...)
		}
	} else {
		if len(m.cfg.Overlays) >= 5 {
			m.cfg.Overlays = m.cfg.Overlays[1:]
		}
		m.cfg.Overlays = append(m.cfg.Overlays, u)
		if len(m.cfg.Overlays) > 1 && m.chartMode == chart.ModeCandles {
			m.chartMode = chart.ModeSmooth
		}
	}
	m.rebuildRows(m.selectedSymbol())
	m.syncViewport()
	m.saveConfig()
	return m.ensureChartCandlesCmd(false)
}

func (m *Model) stepTimeframe(delta int) tea.Cmd {
	idx := 0
	for i, tf := range provider.AllTimeframes {
		if tf == m.tf {
			idx = i
			break
		}
	}
	next := (idx + delta + len(provider.AllTimeframes)) % len(provider.AllTimeframes)
	m.tf = provider.AllTimeframes[next]
	m.inspectIdx = -1
	m.viewport = chart.Viewport{}
	m.saveConfig()
	m.syncViewport()
	return m.ensureChartCandlesCmd(false)
}

func (m *Model) cycleProvider() tea.Cmd {
	next := m.reg.Next(m.selectedProv)
	if next == nil {
		return nil
	}
	return m.switchToProvider(next.ID())
}

func (m *Model) switchToProvider(provID string) tea.Cmd {
	p, ok := m.reg.Get(provID)
	if !ok {
		return nil
	}
	prevDemo := m.selectedProv == "demo" || m.dataSourceProv == "demo"
	m.providerGen++
	m.stopWS()
	m.stopGasScheduler()
	m.selectedProv = p.ID()
	m.marketsInFlight = false
	m.globalInFlight = false
	if prevDemo != (p.ID() == "demo") {
		if p.ID() == "demo" {
			m.gasByChain = provider.DemoGasSnapshot()
		} else if m.gasStore != nil {
			if cached := m.gasStore.Load(); len(cached) > 0 {
				m.gasByChain = cached
			} else {
				m.gasByChain = make(map[string]provider.GasInfo)
			}
		} else {
			m.gasByChain = make(map[string]provider.GasInfo)
		}
	}
	m.loading = true
	if m.configErr == nil {
		m.statusText = fmt.Sprintf(m.tr().SwitchingFmt, p.DisplayName())
	}
	m.inspectIdx = -1
	m.viewport = chart.Viewport{}
	m.saveConfig()
	return tea.Batch(
		m.startMarketsFetch(),
		m.maybeStartGlobalStatsFetch(true),
	)
}

func (m *Model) ensureChartCandlesCmd(force bool) tea.Cmd {
	ttl := m.candleTTL()
	now := time.Now()
	var cmds []tea.Cmd
	for _, sym := range m.activeChartSymbols() {
		key := m.cacheKey(sym)
		if inGen, busy := m.inFlightCandles[key]; busy && inGen == m.providerGen {
			continue
		}
		if !force {
			if buf, ok := m.candleCache[key]; ok && len(buf.candles) > 0 && now.Sub(buf.fetchedAt) < ttl {
				continue
			}
		}
		if coin, ok := m.findCoin(sym); ok {
			m.inFlightCandles[key] = m.providerGen
			cmds = append(cmds, m.fetchCandlesCmd(m.providerGen, m.dataSourceProv, coin, m.tf))
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) isSymbolInActiveChart(sym string) bool {
	u := strings.ToUpper(sym)
	for _, s := range m.activeChartSymbols() {
		if strings.ToUpper(s) == u {
			return true
		}
	}
	return false
}

func (m *Model) activeChartSymbols() []string {
	if len(m.cfg.Overlays) > 0 {
		if len(m.markets) == 0 {
			return m.cfg.Overlays
		}
		var present []string
		for _, sym := range m.cfg.Overlays {
			if _, ok := m.findCoin(sym); ok {
				present = append(present, sym)
			}
		}
		if len(present) > 0 {
			return present
		}
	}
	if sym := m.selectedSymbol(); sym != "" {
		return []string{sym}
	}
	if len(m.markets) > 0 {
		return []string{m.markets[0].Symbol}
	}
	return nil
}

func (m *Model) cacheKey(sym string) string {
	return fmt.Sprintf("%s|%s|%s", m.dataSourceProv, strings.ToUpper(sym), m.tf)
}

func (m *Model) findCoin(sym string) (provider.MarketCoin, bool) {
	u := strings.ToUpper(sym)
	for _, c := range m.markets {
		if strings.ToUpper(c.Symbol) == u {
			return c, true
		}
	}
	return provider.MarketCoin{}, false
}

func (m *Model) selectedSymbol() string {
	if m.selected >= 0 && m.selected < len(m.rows) {
		return m.rows[m.selected].Coin.Symbol
	}
	return ""
}

func (m *Model) rebuildRows(keepSymbol string) {
	m.rows, m.pinnedCount, m.visualLines = buildDisplayRows(m.markets, m.cfg, m.gasByChain, m.filter, m.sortCol, m.sortDesc, m.tr())
	m.recomputePortfolioTotals()
	if len(m.rows) == 0 {
		m.selected = 0
		return
	}
	if keepSymbol != "" {
		u := strings.ToUpper(keepSymbol)
		for i, r := range m.rows {
			if strings.ToUpper(r.Coin.Symbol) == u {
				m.selected = i
				return
			}
		}
	}
	if m.selected >= len(m.rows) {
		m.selected = len(m.rows) - 1
	}
	if m.selected < 0 {
		m.selected = 0
	}
}

func (m *Model) recomputePortfolioTotals() {
	bySym := make(map[string]float64, len(m.markets))
	for _, c := range m.markets {
		bySym[strings.ToUpper(c.Symbol)] = c.Price
	}
	var totalVal, costVal, totalCost float64
	for sym, h := range m.cfg.Holdings {
		if h.Amount <= 0 {
			continue
		}
		if p, ok := bySym[strings.ToUpper(sym)]; ok && p > 0 {
			posVal := h.Amount * p
			totalVal += posVal
			if h.BuyPrice > 0 {
				costVal += posVal
				totalCost += h.Amount * h.BuyPrice
			}
		}
	}
	m.portfolioTotalVal = totalVal
	m.portfolioCostVal = costVal
	m.portfolioTotalCost = totalCost
}

// View renders the entire btop-style dashboard or fullscreen chart onto a Grid.
func (m *Model) View() string {
	w, h := m.width, m.height
	if w < 50 || h < 16 {
		return "Terminal too small for coinwatch (min 50x16)"
	}

	g := render.NewGrid(w, h, m.th.Text)
	m.hitMap.Reset()

	m.drawTopBar(g, w)

	bodyY := 1
	bodyH := h - 2

	if m.fullscreen {
		m.drawChartPanel(g, 0, bodyY, w, bodyH)
	} else {
		chartH := maxInt(11, bodyH*46/100)
		tableH := bodyH - chartH
		if tableH < 8 {
			tableH = 8
			chartH = bodyH - tableH
		}
		m.drawChartPanel(g, 0, bodyY, w, chartH)
		drawTablePanel(
			g, m.hitMap,
			0, bodyY+chartH, w, tableH,
			m.rows, m.visualLines, m.pinnedCount,
			m.selected, m.scroll,
			m.filter, m.filterActive,
			m.sortCol, m.sortDesc,
			m.cfg.HideBalances,
			m.tr(),
			m.th,
		)
	}

	m.drawFooter(g, w, h-1)

	if m.settings.open {
		m.drawSettingsModal(g, w, h)
	} else if m.showHelp {
		m.drawHelpOverlay(g, w, h)
	} else if m.modal.open {
		m.drawPortfolioModal(g, w, h)
	}

	return g.Render(m.th.Mono)
}

func (m *Model) drawTopBar(g *render.Grid, w int) {
	tr := m.tr()
	g.FillRect(0, 0, w, 1, m.th.Text, m.th.Surface)
	x := 1
	brand := "◈ coinwatch"
	g.PutBg(x, 0, brand, m.th.Hi, m.th.Surface, true)
	x += len([]rune(brand)) + 2

	provLabel := strings.ToUpper(m.dataSourceProv)
	if p, ok := m.reg.Get(m.dataSourceProv); ok {
		provLabel = p.DisplayName()
	}
	if m.loading && m.selectedProv != "" {
		if p, ok := m.reg.Get(m.selectedProv); ok {
			provLabel = p.DisplayName()
		}
	} else if m.dataSourceProv != m.selectedProv {
		provLabel += " (fb)"
	} else if m.wsConnected {
		provLabel += " WS"
	}

	badge := " ● " + provLabel + " "
	badgeCol := m.th.Up
	if m.loading {
		badge = " ◌ " + provLabel + " "
		badgeCol = m.th.PinStar
	} else if m.dataSourceProv != m.selectedProv {
		badgeCol = m.th.PinStar
	}
	g.PutBg(x, 0, badge, badgeCol, m.th.SelBg, true)
	m.hitMap.Add(chart.Rect{X: x, Y: 0, W: len([]rune(badge)), H: 1}, ZoneProvider, m.selectedProv, 0)
	x += len([]rune(badge)) + 2

	if m.global.TotalMarketCap > 0 && w >= 96 {
		mc := fmt.Sprintf("MCap %s", chart.FormatCompactUSD(m.global.TotalMarketCap))
		g.PutBg(x, 0, mc, m.th.Subtext, m.th.Surface, false)
		x += len(mc) + 2
		if m.global.BTCDominance > 0 {
			dom := fmt.Sprintf("BTC.D %.1f%%", m.global.BTCDominance)
			g.PutBg(x, 0, dom, m.th.Subtext, m.th.Surface, false)
			x += len(dom) + 2
		}
	}

	// Right-aligned [ ⚙ ] Settings button and [H] Privacy button
	setBtn := tr.SettingsBtn
	setW := len([]rune(setBtn))
	setX := w - 1 - setW
	g.PutBg(setX, 0, setBtn, m.th.Hi, m.th.SelBg, true)
	m.hitMap.Add(chart.Rect{X: setX, Y: 0, W: setW, H: 1}, ZoneSettings, "", 0)

	privBtn := " [H] "
	rx := setX - 1 - len(privBtn)
	g.PutBg(rx, 0, privBtn, m.th.Subtext, m.th.SelBg, false)
	m.hitMap.Add(chart.Rect{X: rx, Y: 0, W: len(privBtn), H: 1}, ZonePrivacy, "", 0)

	if m.portfolioTotalVal > 0 || len(m.cfg.Holdings) > 0 {
		var pText string
		pCol := m.th.Text
		if m.cfg.HideBalances {
			pText = tr.PortfolioLabel + ": ••••••"
			pCol = m.th.Dim
		} else {
			pText = fmt.Sprintf("%s: %s", tr.PortfolioLabel, chart.FormatPrice(m.portfolioTotalVal))
			if m.portfolioTotalCost > 0 {
				pnl := ((m.portfolioCostVal - m.portfolioTotalCost) / m.portfolioTotalCost) * 100.0
				pText += fmt.Sprintf(" (%+.2f%%)", pnl)
				if pnl >= 0 {
					pCol = m.th.Up
				} else {
					pCol = m.th.Down
				}
			}
		}
		px := rx - 2 - len([]rune(pText))
		if px > x {
			g.PutBg(px, 0, pText, pCol, m.th.Surface, true)
		}
	}
}

func (m *Model) drawChartPanel(g *render.Grid, x, y, w, h int) {
	tr := m.tr()
	caps := m.activeCapabilities()
	syms := m.activeChartSymbols()
	title := "chart"
	volKind := tr.VolWord
	if !caps.SupportsOHLC {
		volKind = tr.Vol24hWord
	}
	if len(syms) == 1 {
		title = fmt.Sprintf(tr.ChartTitleSingle, syms[0], volKind)
	} else if len(syms) > 1 {
		title = fmt.Sprintf(tr.ChartTitleOverlay, len(syms), volKind)
	}
	rightTitle := fmt.Sprintf(tr.ZoomLabel, m.viewport.ZoomPercent(), m.tf)
	borderCol := m.th.Focus
	if m.filterActive {
		borderCol = m.th.Border
	}
	g.Box(x, y, w, h, title, rightTitle, borderCol, m.th.Text, m.th.Subtext)

	if h < 8 || w < 30 {
		return
	}

	// Row y+1: Reserve right-hand zoom/fullscreen controls FIRST so narrow terminals never overlap!
	ty := y + 1
	fsLbl := tr.BtnZoom
	if m.fullscreen {
		fsLbl = tr.BtnBack
	}
	if w < 68 {
		fsLbl = " ⛶ "
		if m.fullscreen {
			fsLbl = " ✕ "
		}
	}
	fsW := len([]rune(fsLbl))
	fsX := x + w - 2 - fsW
	g.PutBg(fsX, ty, fsLbl, m.th.Hi, m.th.SelBg, true)
	m.hitMap.Add(chart.Rect{X: fsX, Y: ty, W: fsW, H: 1}, ZoneFullscreen, "", 0)

	rightEdge := fsX - 1
	btnReset := "1:1"
	if rightEdge-len(btnReset) > x+12 {
		resetX := rightEdge - len(btnReset)
		g.PutBg(resetX, ty, btnReset, m.th.Subtext, m.th.Surface, false)
		m.hitMap.Add(chart.Rect{X: resetX, Y: ty, W: len(btnReset), H: 1}, ZoneZoomReset, "", 0)
		rightEdge = resetX - 1
	}

	btnPlus := "+"
	btnMinus := "-"
	if w >= 74 {
		btnPlus = " + "
		btnMinus = " - "
	}
	if rightEdge-len(btnPlus) > x+10 {
		plusX := rightEdge - len(btnPlus)
		g.PutBg(plusX, ty, btnPlus, m.th.Text, m.th.Surface, true)
		m.hitMap.Add(chart.Rect{X: plusX, Y: ty, W: len(btnPlus), H: 1}, ZoneZoomIn, "", 0)
		rightEdge = plusX - 1
	}
	if rightEdge-len(btnMinus) > x+8 {
		minusX := rightEdge - len(btnMinus)
		g.PutBg(minusX, ty, btnMinus, m.th.Text, m.th.Surface, true)
		m.hitMap.Add(chart.Rect{X: minusX, Y: ty, W: len(btnMinus), H: 1}, ZoneZoomOut, "", 0)
		rightEdge = minusX - 1
	}

	// Left-hand toolbar items strictly bounded by rightLimit (rune-accurate widths!)
	rightLimit := rightEdge
	cx := x + 2
	for _, tf := range provider.AllTimeframes {
		lbl := string(tf)
		if tf == m.tf {
			lbl = " " + lbl + " "
		}
		lw := len([]rune(lbl))
		if cx+lw > rightLimit {
			break
		}
		if tf == m.tf {
			g.PutBg(cx, ty, lbl, m.th.Bg, m.th.Hi, true)
		} else {
			g.Put(cx, ty, lbl, m.th.Subtext, false)
		}
		m.hitMap.Add(chart.Rect{X: cx, Y: ty, W: lw, H: 1}, ZoneTimeframe, string(tf), 0)
		cx += lw + 1
	}

	type modeBtn struct {
		m   chart.Mode
		lbl string
	}
	modes := []modeBtn{{chart.ModeSmooth, tr.ModeSmooth}, {chart.ModeBraille, tr.ModeBraille}}
	if caps.SupportsOHLC {
		modes = append(modes, modeBtn{chart.ModeCandles, tr.ModeCandles})
	}
	if cx+2 < rightLimit {
		firstW := len([]rune(modes[0].lbl))
		if m.chartMode == modes[0].m {
			firstW += 2
		}
		if cx+2+firstW <= rightLimit {
			g.PutRune(cx, ty, '│', m.th.Div, false)
			cx += 2
			for _, mb := range modes {
				lbl := mb.lbl
				active := m.chartMode == mb.m && (mb.m != chart.ModeCandles || len(syms) <= 1)
				if active {
					lbl = " " + lbl + " "
				}
				lw := len([]rune(lbl))
				if cx+lw > rightLimit {
					break
				}
				if active {
					g.PutBg(cx, ty, lbl, m.th.Bg, m.th.Hi, true)
				} else {
					g.Put(cx, ty, lbl, m.th.Subtext, false)
				}
				m.hitMap.Add(chart.Rect{X: cx, Y: ty, W: lw, H: 1}, ZoneChartMode, string(mb.m), 0)
				cx += lw + 1
			}
		}
	}

	// Build chart series and render overlay legend chips that fit before rightLimit
	series := make([]chart.Series, 0, len(syms))
	loadingOlder := false
	reachedOrigin := false
	drewChipDiv := false

	for i, sym := range syms {
		var candles []provider.Candle
		if buf, ok := m.candleCache[m.cacheKey(sym)]; ok {
			candles = buf.candles
			if buf.loadingOlder {
				loadingOlder = true
			}
			if i == 0 {
				reachedOrigin = buf.reachedOrigin
			}
		}
		col := m.th.SeriesColor(i)
		series = append(series, chart.Series{
			Symbol:  sym,
			Candles: candles,
			Color:   col,
		})

		pctStr := ""
		if len(candles) >= 2 {
			vp := m.viewport
			vp.SyncWithDefault(len(candles), m.tf.DefaultVisibleSpan())
			base := candles[vp.Start].Close
			last := candles[vp.End].Close
			if base > 0 {
				pctStr = fmt.Sprintf("%+.1f%%", ((last-base)/base)*100.0)
			}
		}
		chip := fmt.Sprintf("●%s %s", sym, pctStr)
		if len(syms) > 1 {
			chip = fmt.Sprintf("●%s %s×", sym, pctStr)
		}
		chipW := len([]rune(chip))
		need := chipW
		if !drewChipDiv {
			need += 2
		}
		if cx+need <= rightLimit {
			if !drewChipDiv {
				g.PutRune(cx, ty, '│', m.th.Div, false)
				cx += 2
				drewChipDiv = true
			}
			g.PutBg(cx, ty, chip, col, m.th.Surface, true)
			m.hitMap.Add(chart.Rect{X: cx, Y: ty, W: chipW, H: 1}, ZoneOverlayChip, sym, i)
			cx += chipW + 1
		}
	}

	chartY := y + 2
	chartH := h - 3

	if m.fullscreen && len(syms) > 0 && h >= 12 {
		if coin, ok := m.findCoin(syms[0]); ok {
			sy := y + 2
			stats := fmt.Sprintf(" %s (%s)  %s: %s (%+.2f%%)   24h %s: %s   24h %s: %s   24h %s: %s",
				coin.Symbol, coin.Name, tr.InspPrice, chart.FormatPrice(coin.Price), coin.Change24h,
				tr.InspHigh, chart.FormatPrice(coin.High24h), tr.InspLow, chart.FormatPrice(coin.Low24h),
				caps.VolumeLabel, chart.FormatCompactUSD(coin.Volume24h))
			g.PutTruncBg(x+1, sy, w-2, stats, m.th.Subtext, m.th.Surface, false)
			chartY = y + 3
			chartH = h - 4
		}
	}

	m.chartLayout = chart.Render(g, chart.Params{
		X:             x + 1,
		Y:             chartY,
		W:             w - 2,
		H:             chartH,
		Series:        series,
		Mode:          m.chartMode,
		SupportsOHLC:  caps.SupportsOHLC,
		VolumeLabel:   caps.VolumeLabel,
		Viewport:      m.viewport,
		InspectIdx:    m.inspectIdx,
		LoadingOlder:  loadingOlder,
		ReachedOrigin: reachedOrigin,
		Labels: chart.Labels{
			LoadingChart:  tr.LoadingChart,
			NotEnoughData: tr.NotEnoughData,
			Open:          tr.InspOpen,
			High:          tr.InspHigh,
			Low:           tr.InspLow,
			Close:         tr.InspClose,
			Price:         tr.InspPrice,
			Range:         tr.InspRange,
			NA:            tr.InspNA,
			OverlayTag:    tr.InspOvlTag,
			LoadingOlder:  tr.LoadingOlder,
			OriginPrefix:  tr.OriginPrefix,
		},
		Theme: m.th,
	})
}

func (m *Model) drawFooter(g *render.Grid, w, y int) {
	tr := m.tr()
	g.FillRect(0, y, w, 1, m.th.Dim, m.th.Surface)
	keys := tr.FooterMain
	if m.fullscreen {
		keys = tr.FooterFullscreen
	}
	status := m.statusText
	if !m.lastUpdate.IsZero() && status == "LIVE" {
		status = fmt.Sprintf(tr.UpdatedFmt, m.lastUpdate.Format("15:04:05"))
	}
	statusCol := m.th.Dim
	if m.configReadOnly || strings.HasPrefix(status, "Err:") || strings.HasPrefix(status, "Save ") || strings.HasPrefix(status, "Ошибка") {
		statusCol = m.th.Down
	}
	stW := len([]rune(status))
	maxKeysW := w - stW - 3
	if maxKeysW > 10 {
		g.PutTruncBg(0, y, maxKeysW, keys, m.th.Subtext, m.th.Surface, false)
	}
	stX := w - 1 - stW
	if stX < 1 {
		stX = 1
	}
	g.PutTruncBg(stX, y, w-stX, status, statusCol, m.th.Surface, m.configReadOnly)
}

func (m *Model) drawHelpOverlay(g *render.Grid, w, h int) {
	tr := m.tr()
	bw := minInt(70, w-4)
	bh := minInt(len(tr.HelpLines)+3, h-4)
	bx := (w - bw) / 2
	by := (h - bh) / 2
	g.BoxFilled(bx, by, bw, bh, tr.HelpTitle, tr.HelpClose, m.th.Focus, m.th.Hi, m.th.Dim, m.th.Surface)

	for i, ln := range tr.HelpLines {
		if i >= bh-2 {
			break
		}
		col := m.th.Subtext
		bold := false
		if !strings.HasPrefix(ln, " ") && ln != "" {
			col = m.th.Hi
			bold = true
		}
		g.PutTruncBg(bx+2, by+1+i, bw-4, ln, col, m.th.Surface, bold)
	}
}

func (m *Model) drawPortfolioModal(g *render.Grid, w, h int) {
	tr := m.tr()
	bw := minInt(50, w-4)
	bh := 10
	bx := (w - bw) / 2
	by := (h - bh) / 2
	g.BoxFilled(bx, by, bw, bh, tr.PortTitlePrefix+m.modal.symbol, tr.PortHintRight, m.th.Focus, m.th.Hi, m.th.Dim, m.th.Surface)

	amtLbl := fmt.Sprintf(tr.PortAmountFmt, m.modal.symbol)
	bpLbl := tr.PortBuyPrice
	g.PutBg(bx+2, by+2, amtLbl, m.th.Subtext, m.th.Surface, m.modal.field == 0)
	amtVal := m.modal.amount
	if m.modal.field == 0 {
		amtVal += "█"
		g.PutTruncBg(bx+24, by+2, bw-26, fmt.Sprintf("%-18s", amtVal), m.th.Text, m.th.SelBg, true)
	} else {
		g.PutTruncBg(bx+24, by+2, bw-26, fmt.Sprintf("%-18s", amtVal), m.th.Subtext, m.th.Bg, false)
	}

	g.PutBg(bx+2, by+4, bpLbl, m.th.Subtext, m.th.Surface, m.modal.field == 1)
	bpVal := m.modal.buyPrice
	if m.modal.field == 1 {
		bpVal += "█"
		g.PutTruncBg(bx+24, by+4, bw-26, fmt.Sprintf("%-18s", bpVal), m.th.Text, m.th.SelBg, true)
	} else {
		g.PutTruncBg(bx+24, by+4, bw-26, fmt.Sprintf("%-18s", bpVal), m.th.Subtext, m.th.Bg, false)
	}

	if m.modal.errMsg != "" {
		g.PutTruncBg(bx+2, by+6, bw-4, m.modal.errMsg, m.th.Down, m.th.Surface, true)
	} else {
		g.PutTruncBg(bx+2, by+6, bw-4, tr.PortFooterHint, m.th.Dim, m.th.Surface, false)
	}
	g.PutTruncBg(bx+2, by+7, bw-4, tr.PortAutoPinNote, m.th.PinStar, m.th.Surface, false)
}

func isValidTF(tf provider.Timeframe) bool {
	for _, x := range provider.AllTimeframes {
		if x == tf {
			return true
		}
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxDur(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
