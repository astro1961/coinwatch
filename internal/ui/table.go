package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/astro1961/coinwatch/internal/chart"
	"github.com/astro1961/coinwatch/internal/config"
	"github.com/astro1961/coinwatch/internal/i18n"
	"github.com/astro1961/coinwatch/internal/provider"
	"github.com/astro1961/coinwatch/internal/render"
)

// SortColumn defines sortable columns for the Market section (Pinned preserves user order).
type SortColumn string

const (
	SortVolume SortColumn = "volume"
	SortPrice  SortColumn = "price"
	SortChange SortColumn = "change24h"
	SortTicker SortColumn = "ticker"
	SortGas    SortColumn = "gas"
)

// DisplayRow represents one selectable coin row in the unified table (Pinned first, then Market).
type DisplayRow struct {
	Coin       provider.MarketCoin
	Pinned     bool
	OverlayIdx int // -1 if not overlaid, >=0 color index
	Holding    config.Holding
	HasHolding bool
	ValueUSD   float64
	PnLPct     float64
	HasPnL     bool
	Gas        provider.GasInfo
	HasGas     bool
}

// visualLine is a cached precomputed display line (section header or coin row index).
type visualLine struct {
	isSection bool
	label     string
	isPinSec  bool
	rowIdx    int
}

func compareMarketCoin(a, b provider.MarketCoin, col SortColumn) int {
	switch col {
	case SortTicker:
		if a.Symbol < b.Symbol {
			return -1
		}
		if a.Symbol > b.Symbol {
			return 1
		}
		return 0
	case SortPrice:
		if a.Price < b.Price {
			return -1
		}
		if a.Price > b.Price {
			return 1
		}
		return 0
	case SortChange:
		if a.Change24h < b.Change24h {
			return -1
		}
		if a.Change24h > b.Change24h {
			return 1
		}
		return 0
	default:
		if a.Volume24h < b.Volume24h {
			return -1
		}
		if a.Volume24h > b.Volume24h {
			return 1
		}
		return 0
	}
}

// buildDisplayRows builds the ordered list and cached visual lines:
// 1) Pinned coins in exact user order (filtered by ticker query if set)
// 2) Remaining market coins sorted strictly by sortCol/sortDesc (exact ticker matches boosted when filtering)
func buildDisplayRows(
	markets []provider.MarketCoin,
	cfg config.Config,
	gasByChain map[string]provider.GasInfo,
	filter string,
	sortCol SortColumn,
	sortDesc bool,
	tr i18n.Strings,
) ([]DisplayRow, int, []visualLine) {
	bySym := make(map[string]provider.MarketCoin, len(markets))
	for _, m := range markets {
		bySym[strings.ToUpper(m.Symbol)] = m
	}

	ovMap := make(map[string]int, len(cfg.Overlays))
	for i, s := range cfg.Overlays {
		ovMap[strings.ToUpper(s)] = i
	}

	q := strings.ToUpper(strings.TrimSpace(filter))
	matches := func(m provider.MarketCoin) bool {
		if q == "" {
			return true
		}
		return strings.Contains(strings.ToUpper(m.Symbol), q) ||
			strings.Contains(strings.ToUpper(m.Name), q)
	}

	makeRow := func(m provider.MarketCoin, pinned bool) DisplayRow {
		sym := strings.ToUpper(m.Symbol)
		ovIdx, ok := ovMap[sym]
		if !ok {
			ovIdx = -1
		}
		h, hasH := cfg.Holdings[sym]
		if h.Amount <= 0 {
			hasH = false
		}
		row := DisplayRow{
			Coin:       m,
			Pinned:     pinned,
			OverlayIdx: ovIdx,
			Holding:    h,
			HasHolding: hasH,
		}
		if hasH {
			row.ValueUSD = h.Amount * m.Price
			if h.BuyPrice > 0 {
				row.PnLPct = ((m.Price - h.BuyPrice) / h.BuyPrice) * 100.0
				row.HasPnL = true
			}
		}
		if len(gasByChain) > 0 {
			if chain := provider.ChainForSymbol(sym); chain != "" {
				if gi, ok := gasByChain[chain]; ok {
					row.Gas = gi
					row.HasGas = true
				}
			}
		}
		return row
	}

	pinnedSet := make(map[string]bool, len(cfg.Pinned))
	var pinnedRows []DisplayRow
	for _, sym := range cfg.Pinned {
		u := strings.ToUpper(sym)
		pinnedSet[u] = true
		m, ok := bySym[u]
		if !ok {
			continue
		}
		if matches(m) {
			pinnedRows = append(pinnedRows, makeRow(m, true))
		}
	}

	var marketRows []DisplayRow
	for _, m := range markets {
		u := strings.ToUpper(m.Symbol)
		if pinnedSet[u] {
			continue
		}
		if matches(m) {
			marketRows = append(marketRows, makeRow(m, false))
		}
	}

	// Strict weak ordering comparator: equal elements always return false, preserving SliceStable order.
	sort.SliceStable(marketRows, func(i, j int) bool {
		if q != "" {
			si := strings.ToUpper(marketRows[i].Coin.Symbol)
			sj := strings.ToUpper(marketRows[j].Coin.Symbol)
			ri := matchRank(si, q)
			rj := matchRank(sj, q)
			if ri != rj {
				return ri < rj
			}
		}
		if sortCol == SortGas {
			hi, hj := marketRows[i].HasGas, marketRows[j].HasGas
			if hi != hj {
				return hi
			}
			if !hi {
				return false
			}
			cmp := compareGas(marketRows[i].Gas, marketRows[j].Gas)
			if sortDesc {
				return cmp > 0
			}
			return cmp < 0
		}
		cmp := compareMarketCoin(marketRows[i].Coin, marketRows[j].Coin, sortCol)
		if sortDesc {
			return cmp > 0
		}
		return cmp < 0
	})

	all := make([]DisplayRow, 0, len(pinnedRows)+len(marketRows))
	all = append(all, pinnedRows...)
	all = append(all, marketRows...)

	lines := buildVisualLines(all, len(pinnedRows), tr)
	return all, len(pinnedRows), lines
}

func buildVisualLines(rows []DisplayRow, pinnedCount int, tr i18n.Strings) []visualLine {
	lines := make([]visualLine, 0, len(rows)+2)
	if pinnedCount > 0 {
		lines = append(lines, visualLine{
			isSection: true,
			isPinSec:  true,
			label:     fmt.Sprintf(tr.SecPinnedFmt, pinnedCount),
			rowIdx:    -1,
		})
		for i := 0; i < pinnedCount; i++ {
			lines = append(lines, visualLine{rowIdx: i})
		}
	}
	if len(rows) > pinnedCount {
		lines = append(lines, visualLine{
			isSection: true,
			label:     tr.SecMarket,
			rowIdx:    -1,
		})
		for i := pinnedCount; i < len(rows); i++ {
			lines = append(lines, visualLine{rowIdx: i})
		}
	}
	return lines
}

func matchRank(sym, q string) int {
	if sym == q {
		return 0
	}
	if strings.HasPrefix(sym, q) {
		return 1
	}
	if strings.Contains(sym, q) {
		return 2
	}
	return 3
}

// drawTablePanel renders the filter bar, pinned portfolio section, market section, and populates HitMap.
const gasColW = 13

func tableShowsGas(w, h int) bool {
	if h < 6 {
		return false
	}
	_, _, _, showGas, _ := tableGasColumnLayout(0, w)
	return showGas
}

func tableGasColumnLayout(x, w int) (showName, showHoldings, showPnL, showGas bool, colGas int) {
	innerW := w - 2
	if innerW < 34 {
		return false, false, false, false, 0
	}
	showName = innerW >= 78
	showHoldings = innerW >= 96
	showPnL = innerW >= 112

	colTick := x + 8
	colName := x + 16
	colPrice := colTick + 9
	if showName {
		colPrice = colName + 15
	}
	colChg := colPrice + 14
	colVol := colChg + 10
	colHold := colVol + 11
	colVal := colHold + 12
	colPnL := colVal + 11
	colGas = colVol + 11
	if showHoldings && colVal+10 < x+w-1 {
		colGas = colVal + 11
	}
	if showPnL && colPnL+8 < x+w-1 {
		colGas = colPnL + 10
	}
	showGas = colGas+gasColW <= x+w-1
	return
}

func tableVisibleRange(linesLen, pinnedCount, selected, scroll, h int) (vScroll, maxVisible int) {
	selVisual := selected
	if pinnedCount > 0 {
		selVisual++ // pinned header
		if selected >= pinnedCount {
			selVisual++ // market header
		}
	} else {
		selVisual++ // market header only
	}

	maxVisible = h - 5
	if maxVisible < 1 {
		maxVisible = 1
	}
	vScroll = scroll
	if vScroll < 0 {
		vScroll = 0
	}
	if selVisual < vScroll {
		vScroll = selVisual
	}
	if selVisual >= vScroll+maxVisible {
		vScroll = selVisual - maxVisible + 1
	}
	if vScroll > linesLen-maxVisible && linesLen > maxVisible {
		vScroll = linesLen - maxVisible
	}
	if vScroll < 0 {
		vScroll = 0
	}
	return vScroll, maxVisible
}

func drawTablePanel(
	g *render.Grid,
	hm *HitMap,
	x, y, w, h int,
	rows []DisplayRow,
	lines []visualLine,
	pinnedCount int,
	selected, scroll int,
	filter string,
	filterActive bool,
	sortCol SortColumn,
	sortDesc bool,
	hideBalances bool,
	tr i18n.Strings,
	th render.Theme,
) {
	rightTitle := fmt.Sprintf(tr.CoinsCountFmt, len(rows), pinnedCount)
	borderCol := th.Border
	if filterActive {
		borderCol = th.Focus
	}
	g.Box(x, y, w, h, tr.TableTitle, rightTitle, borderCol, th.Text, th.Subtext)
	hm.Add(chart.Rect{X: x + 1, Y: y + 1, W: w - 2, H: h - 2}, ZoneTableArea, "", 0)

	innerW := w - 2
	if innerW < 34 || h < 6 {
		return
	}

	// Row 1 inside box: Filter bar + quick hints
	fy := y + 1
	filterBoxW := minInt(44, innerW-2)
	hm.Add(chart.Rect{X: x + 1, Y: fy, W: filterBoxW, H: 1}, ZoneFilter, "", 0)
	if filterActive {
		g.PutBg(x+2, fy, " / ", th.Bg, th.Hi, true)
		txt := filter + "█"
		g.PutTruncBg(x+6, fy, filterBoxW-6, txt, th.Text, th.Surface, false)
	} else if filter != "" {
		g.PutBg(x+2, fy, " / ", th.Hi, th.Surface, true)
		g.PutTrunc(x+6, fy, filterBoxW-6, filter+tr.FilterClearHint, th.Hi, false)
	} else {
		g.PutBg(x+2, fy, " / ", th.Hi, th.Surface, true)
		g.PutTrunc(x+6, fy, filterBoxW-6, tr.FilterPlaceholder, th.Dim, false)
	}

	hints := tr.TableHints
	hintsW := len([]rune(hints))
	if innerW-filterBoxW > hintsW+2 {
		g.Put(x+w-2-hintsW, fy, hints, th.Dim, false)
	}

	// Row 2: Column headers
	hy := y + 2
	showName, showHoldings, showPnL, showGas, colGas := tableGasColumnLayout(x, w)

	sortArrow := func(col SortColumn) string {
		if sortCol != col {
			return ""
		}
		if sortDesc {
			return "↓"
		}
		return "↑"
	}

	colPin := x + 2
	colOvl := x + 5
	colTick := x + 8
	colName := x + 16
	colPrice := colTick + 9
	if showName {
		colPrice = colName + 15
	}
	colChg := colPrice + 14
	colVol := colChg + 10
	colHold := colVol + 11
	colVal := colHold + 12
	colPnL := colVal + 11

	g.Put(colPin, hy, "★", th.Dim, false)
	g.Put(colOvl, hy, "●", th.Dim, false)

	tickHdr := tr.ColTicker + sortArrow(SortTicker)
	g.Put(colTick, hy, tickHdr, headerCol(sortCol == SortTicker, th), sortCol == SortTicker)
	hm.Add(chart.Rect{X: colTick, Y: hy, W: 8, H: 1}, ZoneSortCol, string(SortTicker), 0)

	if showName {
		g.Put(colName, hy, tr.ColName, th.Dim, false)
	}

	priceHdr := padLeftRunes(tr.ColPrice+sortArrow(SortPrice), 12)
	g.Put(colPrice, hy, priceHdr, headerCol(sortCol == SortPrice, th), sortCol == SortPrice)
	hm.Add(chart.Rect{X: colPrice, Y: hy, W: 12, H: 1}, ZoneSortCol, string(SortPrice), 0)

	chgHdr := padLeftRunes(tr.ColChg24h+sortArrow(SortChange), 8)
	g.Put(colChg, hy, chgHdr, headerCol(sortCol == SortChange, th), sortCol == SortChange)
	hm.Add(chart.Rect{X: colChg, Y: hy, W: 8, H: 1}, ZoneSortCol, string(SortChange), 0)

	volHdr := padLeftRunes(tr.ColVol24h+sortArrow(SortVolume), 9)
	g.Put(colVol, hy, volHdr, headerCol(sortCol == SortVolume, th), sortCol == SortVolume)
	hm.Add(chart.Rect{X: colVol, Y: hy, W: 9, H: 1}, ZoneSortCol, string(SortVolume), 0)

	if showHoldings && colVal+10 < x+w-1 {
		g.Put(colHold, hy, padLeftRunes(tr.ColHoldings, 10), th.Dim, false)
		g.Put(colVal, hy, padLeftRunes(tr.ColValue, 10), th.Dim, false)
	}
	if showPnL && colPnL+8 < x+w-1 {
		g.Put(colPnL, hy, padLeftRunes(tr.ColPnL, 8), th.Dim, false)
	}
	if showGas {
		gasHdr := padLeftRunes(tr.ColGas+sortArrow(SortGas), gasColW)
		g.Put(colGas, hy, gasHdr, headerCol(sortCol == SortGas, th), sortCol == SortGas)
		hm.Add(chart.Rect{X: colGas, Y: hy, W: gasColW, H: 1}, ZoneSortCol, string(SortGas), 0)
	}

	// Row 3: Separator
	g.Put(x+1, y+3, strings.Repeat("─", innerW), th.Div, false)

	if len(rows) == 0 {
		msg := tr.NoCoinsMatching
		if filter == "" {
			msg = tr.LoadingMarkets
		}
		g.Put(x+(w-len([]rune(msg)))/2, y+5, msg, th.Dim, false)
		return
	}

	vScroll, maxVisible := tableVisibleRange(len(lines), pinnedCount, selected, scroll, h)

	for i := 0; i < maxVisible && vScroll+i < len(lines); i++ {
		ry := y + 4 + i
		ln := lines[vScroll+i]
		if ln.isSection {
			col := th.Dim
			if ln.isPinSec {
				col = th.PinStar
			}
			g.PutTrunc(x+2, ry, innerW-2, ln.label, col, ln.isPinSec)
			continue
		}

		row := rows[ln.rowIdx]
		isSel := ln.rowIdx == selected
		hasBg := isSel || row.Pinned
		bg := th.PinBg
		if isSel {
			bg = th.SelBg
		}
		if hasBg {
			g.FillRect(x+1, ry, innerW, 1, th.Text, bg)
		}
		if isSel {
			g.PutRuneBg(x+1, ry, '▎', th.Hi, bg, true)
		}

		put := func(px int, s string, fg render.RGB, bold bool) {
			if hasBg {
				g.PutBg(px, ry, s, fg, bg, bold)
			} else {
				g.Put(px, ry, s, fg, bold)
			}
		}
		putTrunc := func(px, maxW int, s string, fg render.RGB, bold bool) {
			if hasBg {
				g.PutTruncBg(px, ry, maxW, s, fg, bg, bold)
			} else {
				g.PutTrunc(px, ry, maxW, s, fg, bold)
			}
		}

		if row.Pinned {
			put(colPin, "★", th.PinStar, true)
		} else {
			put(colPin, "☆", th.Dim, false)
		}

		if row.OverlayIdx >= 0 {
			put(colOvl, "●", th.SeriesColor(row.OverlayIdx), true)
		} else {
			put(colOvl, "○", th.Dim, false)
		}

		putTrunc(colTick, 7, row.Coin.Symbol, th.Text, true)
		if showName {
			putTrunc(colName, 14, row.Coin.Name, th.Subtext, false)
		}

		put(colPrice, fmt.Sprintf("%12s", chart.FormatPrice(row.Coin.Price)), th.Text, isSel)

		chgCol := th.Up
		if row.Coin.Change24h < 0 {
			chgCol = th.Down
		}
		put(colChg, fmt.Sprintf("%+7.2f%%", row.Coin.Change24h), chgCol, false)
		put(colVol, fmt.Sprintf("%9s", chart.FormatCompactUSD(row.Coin.Volume24h)), th.Subtext, false)

		if showHoldings && colVal+10 < x+w-1 {
			if row.HasHolding {
				if hideBalances {
					put(colHold, fmt.Sprintf("%10s", "••••"), th.Dim, false)
					put(colVal, fmt.Sprintf("%10s", "••••••"), th.Dim, false)
				} else {
					put(colHold, fmt.Sprintf("%10s", formatQty(row.Holding.Amount)), th.Subtext, false)
					put(colVal, fmt.Sprintf("%10s", chart.FormatPrice(row.ValueUSD)), th.Text, true)
				}
			} else {
				put(colHold, fmt.Sprintf("%10s", "—"), th.Dim, false)
				put(colVal, fmt.Sprintf("%10s", "—"), th.Dim, false)
			}
		}
		if showPnL && colPnL+8 < x+w-1 {
			if row.HasPnL {
				if hideBalances {
					put(colPnL, fmt.Sprintf("%8s", "••••"), th.Dim, false)
				} else {
					pCol := th.Up
					if row.PnLPct < 0 {
						pCol = th.Down
					}
					put(colPnL, fmt.Sprintf("%+7.2f%%", row.PnLPct), pCol, false)
				}
			} else {
				put(colPnL, fmt.Sprintf("%8s", "—"), th.Dim, false)
			}
		}
		if showGas {
			if row.HasGas {
				put(colGas, padLeftRunes(row.Gas.Format(), gasColW), gasColor(row.Gas.Level, th), false)
			} else {
				put(colGas, padLeftRunes("—", gasColW), th.Dim, false)
			}
		}

		hm.Add(chart.Rect{X: x + 1, Y: ry, W: innerW, H: 1}, ZoneRow, row.Coin.Symbol, ln.rowIdx)
		hm.Add(chart.Rect{X: colPin - 1, Y: ry, W: 3, H: 1}, ZoneRowPin, row.Coin.Symbol, ln.rowIdx)
		hm.Add(chart.Rect{X: colOvl - 1, Y: ry, W: 3, H: 1}, ZoneRowOverlay, row.Coin.Symbol, ln.rowIdx)
	}
}

func headerCol(active bool, th render.Theme) render.RGB {
	if active {
		return th.Hi
	}
	return th.Dim
}

func gasColor(level provider.GasLevel, th render.Theme) render.RGB {
	switch level {
	case provider.GasLevelLow:
		return th.Up
	case provider.GasLevelMedium:
		return th.Warn
	case provider.GasLevelHigh:
		return th.Down
	default:
		return th.Subtext
	}
}

func compareGas(a, b provider.GasInfo) int {
	if a.Level != b.Level {
		if a.Level < b.Level {
			return -1
		}
		return 1
	}
	if a.Value < b.Value {
		return -1
	}
	if a.Value > b.Value {
		return 1
	}
	return 0
}

func formatQty(q float64) string {
	switch {
	case q >= 1000:
		return fmt.Sprintf("%.1f", q)
	case q >= 10:
		return fmt.Sprintf("%.2f", q)
	case q >= 0.1:
		return fmt.Sprintf("%.3f", q)
	default:
		return fmt.Sprintf("%.5f", q)
	}
}

func padLeftRunes(s string, width int) string {
	n := len([]rune(s))
	if n >= width {
		return s
	}
	return strings.Repeat(" ", width-n) + s
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
