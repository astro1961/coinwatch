package chart

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/astro1961/coinwatch/internal/provider"
	"github.com/astro1961/coinwatch/internal/render"
)

// Mode selects chart rendering style.
type Mode string

const (
	ModeSmooth  Mode = "smooth"
	ModeBraille Mode = "braille"
	ModeCandles Mode = "candles"
)

// Series represents one coin's candle series to plot.
type Series struct {
	Symbol  string
	Candles []provider.Candle
	Color   render.RGB
}

// Rect describes an inclusive-start, exclusive-end rectangle on the Grid.
type Rect struct {
	X, Y, W, H int
}

// Contains reports whether (px, py) lies inside r.
func (r Rect) Contains(px, py int) bool {
	return px >= r.X && px < r.X+r.W && py >= r.Y && py < r.Y+r.H
}

// Labels holds localized strings for chart rendering and inspector box.
type Labels struct {
	LoadingChart  string
	NotEnoughData string
	Open          string
	High          string
	Low           string
	Close         string
	Price         string
	Range         string
	NA            string
	OverlayTag    string
	LoadingOlder  string
	OriginPrefix  string
}

func defaultLabels(l Labels) Labels {
	if l.LoadingChart == "" {
		l.LoadingChart = "Loading chart data..."
	}
	if l.NotEnoughData == "" {
		l.NotEnoughData = "Not enough data for chart"
	}
	if l.Open == "" {
		l.Open = "Open"
	}
	if l.High == "" {
		l.High = "High"
	}
	if l.Low == "" {
		l.Low = "Low"
	}
	if l.Close == "" {
		l.Close = "Close"
	}
	if l.Price == "" {
		l.Price = "Price"
	}
	if l.Range == "" {
		l.Range = "Range"
	}
	if l.NA == "" {
		l.NA = "n/a"
	}
	if l.OverlayTag == "" {
		l.OverlayTag = "OVERLAY"
	}
	if l.LoadingOlder == "" {
		l.LoadingOlder = "◌ loading..."
	}
	if l.OriginPrefix == "" {
		l.OriginPrefix = "TGE"
	}
	return l
}

// Params configures one frame of chart + synchronized volume histogram rendering.
type Params struct {
	X, Y, W, H    int
	Series        []Series
	Mode          Mode
	SupportsOHLC  bool   // False for price-point providers like CoinGecko market_chart
	VolumeLabel   string // e.g. "VOL" or "24H VOL"
	Viewport      Viewport
	InspectIdx    int // -1 if no crosshair active
	LoadingOlder  bool
	ReachedOrigin bool
	Labels        Labels
	Theme         render.Theme
}

// Layout reports interactive plot and scrollbar bounds back to the UI for mouse hit-testing.
type Layout struct {
	PlotRect        Rect // Price + volume interactive column area
	ScrollLeftRect  Rect // Clickable ◄ pan-left button (when zoomed)
	ScrollTrackRect Rect // Clickable horizontal scrollbar track (when zoomed)
	ScrollRightRect Rect // Clickable ► pan-right button (when zoomed)
	PriceH          int
	VolH            int
}

var volBlocks = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// visSeries holds a single series aligned by timestamp onto the primary visible window.
type visSeries struct {
	sym     string
	color   render.RGB
	candles []provider.Candle
	valid   []bool    // false when this series has no sample matching baseTimes[i]
	values  []float64 // raw close (single) or % change from first valid visible point (multi); NaN when !valid[i]
}

// Render draws the price chart (Smooth rounded lines, Braille lines, OHLC candles, or multi-coin % overlay),
// synchronized volume histogram, axes, optional horizontal scrollbar when zoomed, crosshair, and inspector box.
func Render(g *render.Grid, p Params) Layout {
	if p.W < 24 || p.H < 8 {
		return Layout{}
	}
	lbls := defaultLabels(p.Labels)
	if len(p.Series) == 0 || len(p.Series[0].Candles) == 0 {
		msg := lbls.LoadingChart
		g.Put(p.X+(p.W-len([]rune(msg)))/2, p.Y+p.H/2, msg, p.Theme.Dim, false)
		return Layout{}
	}

	primary := p.Series[0]
	vp := p.Viewport
	vp.Sync(len(primary.Candles))
	if vp.Span() < 2 {
		msg := lbls.NotEnoughData
		g.Put(p.X+(p.W-len([]rune(msg)))/2, p.Y+p.H/2, msg, p.Theme.Dim, false)
		return Layout{}
	}

	volLabel := p.VolumeLabel
	if volLabel == "" {
		volLabel = "VOL"
	}

	isMulti := len(p.Series) > 1
	yAxisW := 10
	if isMulti && len(volLabel) <= 5 {
		yAxisW = 8
	}
	if len(volLabel)+1 > yAxisW {
		yAxisW = len(volLabel) + 1
	}
	plotX := p.X + yAxisW
	plotW := p.W - yAxisW - 1
	if plotW < 10 {
		return Layout{}
	}

	showScrollbar := (vp.IsZoomed() || p.LoadingOlder || p.ReachedOrigin) && p.H >= 10
	reservedRows := 2 // divider + x-axis
	if showScrollbar {
		reservedRows = 3 // + horizontal scrollbar row
	}
	usableH := p.H - reservedRows
	volH := maxInt(2, usableH*28/100)
	if volH > 8 {
		volH = 8
	}
	priceH := usableH - volH
	if priceH < 4 {
		priceH = 4
		volH = maxInt(1, usableH-priceH)
	}

	plotY := p.Y
	divY := plotY + priceH
	volY := divY + 1
	xAxisY := volY + volH
	scrollY := xAxisY + 1

	layout := Layout{
		PlotRect: Rect{X: plotX, Y: plotY, W: plotW, H: priceH + 1 + volH},
		PriceH:   priceH,
		VolH:     volH,
	}

	// Primary visible window defines the canonical time axis for all overlaid series.
	primarySlice := primary.Candles[vp.Start : vp.End+1]
	span := len(primarySlice)
	baseTimes := make([]time.Time, span)
	for i, c := range primarySlice {
		baseTimes[i] = c.Time
	}
	tol := inferTimestampTolerance(primarySlice)

	visList := make([]visSeries, 0, len(p.Series))
	minY, maxY := math.Inf(1), math.Inf(-1)

	effectiveMode := p.Mode
	if effectiveMode == ModeCandles && (!p.SupportsOHLC || isMulti) {
		effectiveMode = ModeSmooth
	}

	for sIdx, s := range p.Series {
		if len(s.Candles) == 0 {
			continue
		}
		var aligned []provider.Candle
		var valid []bool
		if sIdx == 0 {
			aligned = primarySlice
			valid = make([]bool, span)
			for i := range valid {
				valid[i] = true
			}
		} else {
			aligned, valid = alignSeriesByTimestamp(s.Candles, baseTimes, tol)
		}

		// Find first valid point inside the visible window as the % baseline.
		basePrice := 0.0
		for i := 0; i < span; i++ {
			if valid[i] && aligned[i].Close > 0 {
				basePrice = aligned[i].Close
				break
			}
		}
		if basePrice <= 0 {
			// Entire visible window has no matching timestamps for this overlay series.
			vals := make([]float64, span)
			for i := range vals {
				vals[i] = math.NaN()
			}
			visList = append(visList, visSeries{
				sym:     s.Symbol,
				color:   s.Color,
				candles: aligned,
				valid:   valid,
				values:  vals,
			})
			continue
		}

		vals := make([]float64, span)
		for i := 0; i < span; i++ {
			if !valid[i] || aligned[i].Close <= 0 {
				vals[i] = math.NaN()
				continue
			}
			if isMulti {
				vals[i] = ((aligned[i].Close - basePrice) / basePrice) * 100.0
			} else {
				vals[i] = aligned[i].Close
			}
			if !isMulti && effectiveMode == ModeCandles && sIdx == 0 {
				if aligned[i].Low < minY {
					minY = aligned[i].Low
				}
				if aligned[i].High > maxY {
					maxY = aligned[i].High
				}
			} else {
				if vals[i] < minY {
					minY = vals[i]
				}
				if vals[i] > maxY {
					maxY = vals[i]
				}
			}
		}
		visList = append(visList, visSeries{
			sym:     s.Symbol,
			color:   s.Color,
			candles: aligned,
			valid:   valid,
			values:  vals,
		})
	}

	if len(visList) == 0 || math.IsInf(minY, 1) {
		return layout
	}
	if maxY <= minY {
		pad := math.Abs(minY) * 0.02
		if pad == 0 {
			pad = 1
		}
		minY -= pad
		maxY += pad
	} else {
		pad := (maxY - minY) * 0.08
		minY -= pad
		maxY += pad
	}

	// Draw vertical Y-axis spine + ticks & subtle horizontal guide lines.
	for r := 0; r < priceH; r++ {
		g.PutRune(plotX-1, plotY+r, '│', p.Theme.Div, false)
	}
	tickRows := []int{0, priceH / 2, priceH - 1}
	if priceH >= 10 {
		tickRows = []int{0, priceH / 3, (priceH * 2) / 3, priceH - 1}
	}
	for _, r := range tickRows {
		t := 1.0 - float64(r)/float64(maxInt(1, priceH-1))
		val := minY + t*(maxY-minY)
		lbl := FormatPriceAxis(val)
		if isMulti {
			lbl = fmt.Sprintf("%+.1f%%", val)
		}
		g.Put(p.X, plotY+r, fmt.Sprintf("%*s", yAxisW-1, lbl), p.Theme.Dim, false)
		g.PutRune(plotX-1, plotY+r, '┤', p.Theme.Div, false)
		for c := 0; c < plotW; c += 3 {
			g.PutRune(plotX+c, plotY+r, '·', p.Theme.Div, false)
		}
	}

	// Draw 0.0% baseline in multi-coin overlay mode.
	if isMulti && minY < 0 && maxY > 0 {
		zeroFrac := 1.0 - (0-minY)/(maxY-minY)
		zeroRow := int(math.Round(zeroFrac * float64(priceH-1)))
		if zeroRow >= 0 && zeroRow < priceH {
			g.Put(p.X, plotY+zeroRow, fmt.Sprintf("%*s", yAxisW-1, "0.0%"), p.Theme.Subtext, false)
			g.PutRune(plotX-1, plotY+zeroRow, '┼', p.Theme.Div, false)
			g.Put(plotX, plotY+zeroRow, strings.Repeat("┄", plotW), p.Theme.Div, false)
		}
	}

	// Draw price curves or OHLC candlesticks.
	switch {
	case !isMulti && effectiveMode == ModeCandles:
		drawCandles(g, plotX, plotY, plotW, priceH, visList[0].candles, minY, maxY, p.Theme)
	case effectiveMode == ModeBraille:
		drawBrailleOverlay(g, plotX, plotY, plotW, priceH, visList, minY, maxY)
	default:
		drawSmoothOverlay(g, plotX, plotY, plotW, priceH, visList, minY, maxY)
	}

	// Divider between price plot and volume histogram.
	g.Put(p.X, divY, fmt.Sprintf("%*s", yAxisW-1, volLabel), p.Theme.Dim, false)
	g.PutRune(plotX-1, divY, '├', p.Theme.Div, false)
	g.Put(plotX, divY, strings.Repeat("─", plotW), p.Theme.Div, false)
	for r := 0; r < volH; r++ {
		g.PutRune(plotX-1, volY+r, '│', p.Theme.Div, false)
	}
	g.PutRune(plotX-1, xAxisY, '└', p.Theme.Div, false)

	// Draw synchronized volume histogram for primary coin.
	inspectCol := -1
	if p.InspectIdx >= vp.Start && p.InspectIdx <= vp.End {
		inspectCol = vp.IndexToCol(p.InspectIdx, plotW)
	}
	drawVolumeHistogram(g, plotX, volY, plotW, volH, visList[0].candles, p.SupportsOHLC, inspectCol, p.Theme)

	// Draw X-axis timestamps.
	drawXAxis(g, plotX, xAxisY, plotW, visList[0].candles, p.Theme)

	// Draw interactive horizontal scrollbar when zoomed in or showing TGE/backfill status.
	if showScrollbar {
		originDate := primary.Candles[0].Time.Local().Format("2006-01-02")
		layout.ScrollLeftRect, layout.ScrollTrackRect, layout.ScrollRightRect =
			drawHorizontalScrollbar(g, plotX, scrollY, plotW, vp, p.LoadingOlder, p.ReachedOrigin, originDate, lbls, p.Theme)
	}

	// Draw crosshair and floating inspector box when user clicked or stepped on a candle.
	if inspectCol >= 0 {
		localIdx := clampInt(p.InspectIdx-vp.Start, 0, len(visList[0].candles)-1)
		for r := 0; r < priceH; r++ {
			g.SetBg(plotX+inspectCol, plotY+r, p.Theme.SelBg)
		}
		g.PutRune(plotX+inspectCol, divY, '┼', p.Theme.Hi, true)
		for r := 0; r < volH; r++ {
			g.SetBg(plotX+inspectCol, volY+r, p.Theme.SelBg)
		}
		// Mark intersection points on valid price lines
		for i := len(visList) - 1; i >= 0; i-- {
			if localIdx >= len(visList[i].values) || !visList[i].valid[localIdx] || math.IsNaN(visList[i].values[localIdx]) {
				continue
			}
			v := visList[i].values[localIdx]
			r := int(math.Round((1.0 - (v-minY)/(maxY-minY)) * float64(priceH-1)))
			r = clampInt(r, 0, priceH-1)
			g.PutRuneBg(plotX+inspectCol, plotY+r, '◆', visList[i].color, p.Theme.SelBg, true)
		}

		// Build inspector lines
		c0 := visList[0].candles[localIdx]
		tsTitle := c0.Time.Local().Format("2006-01-02 15:04")
		var lines []inspectorLine
		if isMulti {
			for _, sv := range visList {
				if localIdx >= len(sv.candles) || !sv.valid[localIdx] || math.IsNaN(sv.values[localIdx]) {
					lines = append(lines, inspectorLine{
						dot:      true,
						dotCol:   sv.color,
						left:     fmt.Sprintf("%-5s —", sv.sym),
						right:    lbls.NA,
						rightCol: p.Theme.Dim,
					})
					continue
				}
				pt := sv.candles[localIdx]
				pct := sv.values[localIdx]
				pctCol := p.Theme.Up
				if pct < 0 {
					pctCol = p.Theme.Down
				}
				lines = append(lines, inspectorLine{
					dot:      true,
					dotCol:   sv.color,
					left:     fmt.Sprintf("%-5s %s", sv.sym, FormatPrice(pt.Close)),
					right:    fmt.Sprintf("%+.2f%%", pct),
					rightCol: pctCol,
				})
			}
		} else if !p.SupportsOHLC {
			winPct := 0.0
			if visList[0].candles[0].Close > 0 {
				winPct = ((c0.Close - visList[0].candles[0].Close) / visList[0].candles[0].Close) * 100.0
			}
			winCol := p.Theme.Up
			if winPct < 0 {
				winCol = p.Theme.Down
			}
			lines = append(lines,
				inspectorLine{left: lbls.Price, right: FormatPrice(c0.Close), rightCol: p.Theme.Text},
				inspectorLine{left: lbls.Range, right: fmt.Sprintf("%+.2f%%", winPct), rightCol: winCol},
			)
		} else {
			ch := 0.0
			if c0.Open > 0 {
				ch = ((c0.Close - c0.Open) / c0.Open) * 100.0
			}
			chCol := p.Theme.Up
			if ch < 0 {
				chCol = p.Theme.Down
			}
			winPct := 0.0
			if visList[0].candles[0].Close > 0 {
				winPct = ((c0.Close - visList[0].candles[0].Close) / visList[0].candles[0].Close) * 100.0
			}
			winCol := p.Theme.Up
			if winPct < 0 {
				winCol = p.Theme.Down
			}
			lines = append(lines,
				inspectorLine{left: lbls.Open, right: FormatPrice(c0.Open), rightCol: p.Theme.Text},
				inspectorLine{left: lbls.High, right: FormatPrice(c0.High), rightCol: p.Theme.Up},
				inspectorLine{left: lbls.Low, right: FormatPrice(c0.Low), rightCol: p.Theme.Down},
				inspectorLine{left: lbls.Close, right: fmt.Sprintf("%s (%+.2f%%)", FormatPrice(c0.Close), ch), rightCol: chCol},
				inspectorLine{left: lbls.Range, right: fmt.Sprintf("%+.2f%%", winPct), rightCol: winCol},
			)
		}
		lines = append(lines, inspectorLine{
			left:     fmt.Sprintf("%s (%s)", volLabel, visList[0].sym),
			right:    FormatCompactUSD(c0.Volume),
			rightCol: p.Theme.Subtext,
		})

		drawInspectorBox(g, plotX, plotY, plotW, priceH, inspectCol, tsTitle, isMulti, visList[0].sym, lbls.OverlayTag, lines, p.Theme)
	}

	return layout
}

// inferTimestampTolerance computes half the median interval between consecutive primary candles.
func inferTimestampTolerance(candles []provider.Candle) time.Duration {
	if len(candles) < 2 {
		return time.Minute
	}
	// Take minimum positive step among first ~12 pairs to stay tight even with gaps.
	minStep := time.Duration(0)
	limit := len(candles) - 1
	if limit > 12 {
		limit = 12
	}
	for i := 0; i < limit; i++ {
		d := candles[i+1].Time.Sub(candles[i].Time)
		if d > 0 && (minStep == 0 || d < minStep) {
			minStep = d
		}
	}
	if minStep <= 0 {
		return time.Minute
	}
	tol := minStep / 2
	if tol < time.Minute {
		tol = time.Minute
	}
	return tol
}

// alignSeriesByTimestamp aligns chronologically sorted candles onto baseTimes within tolerance tol.
// Unmatched timestamps have valid[i] == false (never repeating stale/clamped candles).
func alignSeriesByTimestamp(candles []provider.Candle, baseTimes []time.Time, tol time.Duration) ([]provider.Candle, []bool) {
	n := len(baseTimes)
	out := make([]provider.Candle, n)
	valid := make([]bool, n)
	if len(candles) == 0 || n == 0 {
		return out, valid
	}
	j := 0
	for i, bt := range baseTimes {
		for j+1 < len(candles) && absDur(candles[j+1].Time.Sub(bt)) <= absDur(candles[j].Time.Sub(bt)) {
			j++
		}
		if absDur(candles[j].Time.Sub(bt)) <= tol {
			out[i] = candles[j]
			valid[i] = true
		}
	}
	return out, valid
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// Directional connection bitmask for smooth rounded curves (─ │ ╭ ╮ ╰ ╯ ┼ ┬ ┴ ├ ┤).
const (
	dirLeft uint8 = 1 << iota
	dirRight
	dirUp
	dirDown
)

func maskToBoxRune(m uint8) rune {
	switch m {
	case dirLeft | dirRight, dirLeft, dirRight:
		return '─'
	case dirUp | dirDown, dirUp, dirDown:
		return '│'
	case dirRight | dirDown:
		return '╭'
	case dirLeft | dirDown:
		return '╮'
	case dirRight | dirUp:
		return '╰'
	case dirLeft | dirUp:
		return '╯'
	case dirLeft | dirRight | dirDown:
		return '┬'
	case dirLeft | dirRight | dirUp:
		return '┴'
	case dirUp | dirDown | dirRight:
		return '├'
	case dirUp | dirDown | dirLeft:
		return '┤'
	case dirLeft | dirRight | dirUp | dirDown:
		return '┼'
	default:
		return ' '
	}
}

// drawSmoothOverlay composites 1..N smooth rounded curves via a 4-direction connection bitmask so
// zooming and multi-coin crossings remain geometrically intact (never shattering into broken stubs).
func drawSmoothOverlay(g *render.Grid, plotX, plotY, plotW, priceH int, visList []visSeries, minY, maxY float64) {
	if plotW < 2 || priceH < 2 || len(visList) == 0 {
		return
	}
	totalCells := plotW * priceH
	compMask := make([]uint8, totalCells)
	compCol := make([]render.RGB, totalCells)

	// Composite from lowest priority (last) to primary (0) so primary series color wins shared cells,
	// while directional masks are OR-merged so crossing lines stay visually connected (┼ ┬ ┴ ├ ┤).
	for sIdx := len(visList) - 1; sIdx >= 0; sIdx-- {
		sv := visList[sIdx]
		rows, okCol := sampleSeriesRows(sv.values, plotW, priceH, minY, maxY)

		seriesMask := make([]uint8, totalCells)
		addMask := func(cx, r int, bits uint8) {
			if cx < 0 || cx >= plotW || r < 0 || r >= priceH {
				return
			}
			seriesMask[r*plotW+cx] |= bits
		}

		for cx := 0; cx < plotW; cx++ {
			if !okCol[cx] {
				continue
			}
			y0 := rows[cx]
			hasPrev := cx > 0 && okCol[cx-1]
			hasNext := cx+1 < plotW && okCol[cx+1]

			if !hasPrev && !hasNext {
				addMask(cx, y0, dirLeft|dirRight)
				continue
			}
			if !hasPrev && hasNext {
				addMask(cx, y0, dirLeft|dirRight)
			}
			if hasNext {
				y1 := rows[cx+1]
				switch {
				case y0 == y1:
					addMask(cx, y0, dirRight)
					addMask(cx+1, y1, dirLeft)
					if cx+1 == plotW-1 || (cx+2 < plotW && !okCol[cx+2]) {
						addMask(cx+1, y1, dirRight)
					}
				case y1 < y0:
					// Going up at column cx+1
					addMask(cx, y0, dirRight)
					addMask(cx+1, y0, dirLeft|dirUp)
					for r := y1 + 1; r < y0; r++ {
						addMask(cx+1, r, dirUp|dirDown)
					}
					addMask(cx+1, y1, dirDown|dirRight)
				default:
					// Going down at column cx+1
					addMask(cx, y0, dirRight)
					addMask(cx+1, y0, dirLeft|dirDown)
					for r := y0 + 1; r < y1; r++ {
						addMask(cx+1, r, dirUp|dirDown)
					}
					addMask(cx+1, y1, dirUp|dirRight)
				}
			}
		}

		for idx := 0; idx < totalCells; idx++ {
			if seriesMask[idx] != 0 {
				compMask[idx] |= seriesMask[idx]
				compCol[idx] = sv.color
			}
		}
	}

	for r := 0; r < priceH; r++ {
		for cx := 0; cx < plotW; cx++ {
			idx := r*plotW + cx
			if compMask[idx] != 0 {
				g.PutRune(plotX+cx, plotY+r, maskToBoxRune(compMask[idx]), compCol[idx], false)
			}
		}
	}
}

// sampleSeriesRows maps values (possibly containing NaN gaps) onto plotW screen columns cleanly
// for both zoomed-out (many candles per column) and zoomed-in (many columns per candle) states.
func sampleSeriesRows(values []float64, plotW, priceH int, minY, maxY float64) ([]int, []bool) {
	rows := make([]int, plotW)
	okCol := make([]bool, plotW)
	n := len(values)
	if n < 2 || plotW < 2 {
		return rows, okCol
	}
	for cx := 0; cx < plotW; cx++ {
		pos := float64(cx) / float64(plotW-1) * float64(n-1)
		lo := int(math.Floor(pos))
		hi := lo + 1
		if hi >= n {
			hi = n - 1
		}
		vLo, vHi := values[lo], values[hi]
		if math.IsNaN(vLo) && math.IsNaN(vHi) {
			continue
		}
		var val float64
		if math.IsNaN(vLo) {
			if pos-float64(lo) < 0.5 {
				continue
			}
			val = vHi
		} else if math.IsNaN(vHi) {
			if pos-float64(lo) > 0.5 {
				continue
			}
			val = vLo
		} else {
			f := pos - float64(lo)
			val = vLo*(1-f) + vHi*f
		}
		norm := (val - minY) / (maxY - minY)
		r := int(math.Round((1.0 - norm) * float64(priceH-1)))
		rows[cx] = clampInt(r, 0, priceH-1)
		okCol[cx] = true
	}
	return rows, okCol
}

// drawBrailleOverlay composites 1..N high-resolution Braille curves, breaking cleanly at NaN gaps
// and merging subpixel dots where overlaid series cross inside the same character cell.
func drawBrailleOverlay(g *render.Grid, plotX, plotY, plotW, priceH int, visList []visSeries, minY, maxY float64) {
	subW := plotW * 2
	subH := priceH * 4
	if subW < 2 || subH < 4 || len(visList) == 0 {
		return
	}
	totalCells := plotW * priceH
	compDots := make([][4][2]bool, totalCells)
	compCol := make([]render.RGB, totalCells)
	touched := make([]bool, totalCells)

	for sIdx := len(visList) - 1; sIdx >= 0; sIdx-- {
		sv := visList[sIdx]
		n := len(sv.values)
		if n < 2 {
			continue
		}
		setDot := func(sx, sy int) {
			if sx < 0 || sx >= subW || sy < 0 || sy >= subH {
				return
			}
			cx := sx / 2
			cy := sy / 4
			idx := cy*plotW + cx
			compDots[idx][sy%4][sx%2] = true
			compCol[idx] = sv.color
			touched[idx] = true
		}

		prevSY := -1
		for sx := 0; sx < subW; sx++ {
			pos := float64(sx) / float64(subW-1) * float64(n-1)
			lo := int(math.Floor(pos))
			hi := lo + 1
			if hi >= n {
				hi = n - 1
			}
			vLo, vHi := sv.values[lo], sv.values[hi]
			if math.IsNaN(vLo) || math.IsNaN(vHi) {
				prevSY = -1
				continue
			}
			f := pos - float64(lo)
			val := vLo*(1-f) + vHi*f
			norm := (val - minY) / (maxY - minY)
			sy := int(math.Round((1.0 - norm) * float64(subH-1)))
			sy = clampInt(sy, 0, subH-1)
			if prevSY >= 0 {
				y0, y1 := prevSY, sy
				if y0 > y1 {
					y0, y1 = y1, y0
				}
				for y := y0; y <= y1; y++ {
					setDot(sx, y)
				}
			} else {
				setDot(sx, sy)
			}
			prevSY = sy
		}
	}

	for r := 0; r < priceH; r++ {
		for cx := 0; cx < plotW; cx++ {
			idx := r*plotW + cx
			if touched[idx] {
				g.PutRune(plotX+cx, plotY+r, brailleRune(compDots[idx]), compCol[idx], false)
			}
		}
	}
}

func drawHorizontalScrollbar(g *render.Grid, plotX, scrollY, plotW int, vp Viewport, loadingOlder, reachedOrigin bool, originDate string, lbls Labels, th render.Theme) (leftBtn, track, rightBtn Rect) {
	if plotW < 14 || vp.Total <= 0 {
		return
	}
	info := fmt.Sprintf(" %d–%d/%d", vp.Start+1, vp.End+1, vp.Total)
	infoCol := th.Dim
	if loadingOlder {
		info = " " + lbls.LoadingOlder
		infoCol = th.PinStar
	} else if reachedOrigin && vp.Start <= 2 {
		info = fmt.Sprintf(" ● %s: %s", lbls.OriginPrefix, originDate)
		infoCol = th.Up
	}
	infoW := len([]rune(info))
	barTotal := plotW - infoW - 1
	if barTotal < 10 {
		barTotal = plotW
		info = ""
	}

	g.PutBg(plotX, scrollY, " ◄ ", th.Hi, th.Surface, true)
	leftBtn = Rect{X: plotX, Y: scrollY, W: 3, H: 1}

	rightX := plotX + barTotal - 3
	g.PutBg(rightX, scrollY, " ► ", th.Hi, th.Surface, true)
	rightBtn = Rect{X: rightX, Y: scrollY, W: 3, H: 1}

	trackX := plotX + 4
	trackW := rightX - trackX - 1
	if trackW >= 4 {
		track = Rect{X: trackX, Y: scrollY, W: trackW, H: 1}
		g.Put(trackX, scrollY, strings.Repeat("─", trackW), th.Div, false)

		thumbW := int(math.Round(float64(vp.Span()) / float64(vp.Total) * float64(trackW)))
		if thumbW < 2 {
			thumbW = 2
		}
		if thumbW > trackW {
			thumbW = trackW
		}
		maxShift := vp.Total - vp.Span()
		thumbOff := 0
		if maxShift > 0 {
			thumbOff = int(math.Round(float64(vp.Start) / float64(maxShift) * float64(trackW-thumbW)))
		}
		thumbOff = clampInt(thumbOff, 0, trackW-thumbW)
		g.Put(trackX+thumbOff, scrollY, strings.Repeat("━", thumbW), th.Hi, true)
	}

	if info != "" {
		g.Put(rightX+3, scrollY, info, infoCol, loadingOlder)
	}
	return leftBtn, track, rightBtn
}

type inspectorLine struct {
	dot      bool
	dotCol   render.RGB
	left     string
	right    string
	rightCol render.RGB
}

func drawInspectorBox(g *render.Grid, plotX, plotY, plotW, priceH, inspectCol int, tsTitle string, isMulti bool, sym, ovlTag string, lines []inspectorLine, th render.Theme) {
	boxW := 30
	if isMulti {
		boxW = 32
	}
	if boxW > plotW-2 {
		boxW = plotW - 2
	}
	boxH := len(lines) + 2
	if boxH > priceH {
		boxH = priceH
	}
	if boxW < 18 || boxH < 4 {
		return
	}

	bx := plotX + inspectCol + 2
	if inspectCol > plotW/2 {
		bx = plotX + inspectCol - boxW - 1
	}
	if bx < plotX {
		bx = plotX
	}
	if bx+boxW > plotX+plotW {
		bx = plotX + plotW - boxW
	}
	by := plotY

	tag := sym
	if isMulti {
		tag = ovlTag
	}
	g.BoxFilled(bx, by, boxW, boxH, tsTitle, tag, th.Focus, th.Hi, th.Subtext, th.Surface)

	innerW := boxW - 4
	maxLines := boxH - 2
	for i := 0; i < len(lines) && i < maxLines; i++ {
		ln := lines[i]
		ry := by + 1 + i
		lx := bx + 2
		if ln.dot {
			g.PutRuneBg(lx, ry, '●', ln.dotCol, th.Surface, true)
			lx += 2
		}
		g.PutTruncBg(lx, ry, innerW-len(ln.right)-1, ln.left, th.Subtext, th.Surface, false)
		rx := bx + boxW - 2 - len([]rune(ln.right))
		if rx > lx {
			g.PutBg(rx, ry, ln.right, ln.rightCol, th.Surface, i == 3 && !isMulti)
		}
	}
}

func drawCandles(g *render.Grid, plotX, plotY, plotW, priceH int, candles []provider.Candle, minY, maxY float64, th render.Theme) {
	n := len(candles)
	if n == 0 || plotW <= 0 || priceH <= 0 {
		return
	}
	subH := priceH * 2 // half-block resolution for bodies
	toSubY := func(v float64) int {
		norm := (v - minY) / (maxY - minY)
		y := int(math.Round((1.0 - norm) * float64(subH-1)))
		return clampInt(y, 0, subH-1)
	}

	for cx := 0; cx < plotW; cx++ {
		i0 := (cx * n) / plotW
		i1 := ((cx + 1) * n) / plotW
		if i1 <= i0 {
			i1 = i0 + 1
		}
		if i1 > n {
			i1 = n
		}
		op := candles[i0].Open
		cl := candles[i1-1].Close
		hi := candles[i0].High
		lo := candles[i0].Low
		for k := i0 + 1; k < i1; k++ {
			if candles[k].High > hi {
				hi = candles[k].High
			}
			if candles[k].Low < lo {
				lo = candles[k].Low
			}
		}
		col := th.Up
		if cl < op {
			col = th.Down
		}

		hiY := toSubY(hi)
		loY := toSubY(lo)
		bodyTop := toSubY(math.Max(op, cl))
		bodyBot := toSubY(math.Min(op, cl))

		for row := 0; row < priceH; row++ {
			topHalf := row * 2
			botHalf := row*2 + 1
			inBodyTop := topHalf >= bodyTop && topHalf <= bodyBot
			inBodyBot := botHalf >= bodyTop && botHalf <= bodyBot
			inWickTop := topHalf >= hiY && topHalf <= loY
			inWickBot := botHalf >= hiY && botHalf <= loY

			switch {
			case inBodyTop && inBodyBot:
				g.PutRune(plotX+cx, plotY+row, '█', col, false)
			case inBodyTop:
				g.PutRune(plotX+cx, plotY+row, '▀', col, false)
			case inBodyBot:
				g.PutRune(plotX+cx, plotY+row, '▄', col, false)
			case inWickTop || inWickBot:
				g.PutRune(plotX+cx, plotY+row, '│', col, false)
			}
		}
	}
}

func drawVolumeHistogram(g *render.Grid, plotX, volY, plotW, volH int, candles []provider.Candle, supportsOHLC bool, inspectCol int, th render.Theme) {
	n := len(candles)
	if n == 0 || plotW <= 0 || volH <= 0 {
		return
	}
	vols := make([]float64, plotW)
	ups := make([]bool, plotW)
	maxVol := 0.0
	for cx := 0; cx < plotW; cx++ {
		i0 := (cx * n) / plotW
		i1 := ((cx + 1) * n) / plotW
		if i1 <= i0 {
			i1 = i0 + 1
		}
		if i1 > n {
			i1 = n
		}
		// For rolling 24h volume (non-OHLC), take average/last instead of summing overlapping windows.
		if !supportsOHLC {
			vols[cx] = candles[i1-1].Volume
			prevClose := candles[i0].Close
			if i0 > 0 {
				prevClose = candles[i0-1].Close
			}
			ups[cx] = candles[i1-1].Close >= prevClose
		} else {
			sum := 0.0
			for k := i0; k < i1; k++ {
				sum += candles[k].Volume
			}
			vols[cx] = sum
			ups[cx] = candles[i1-1].Close >= candles[i0].Open
		}
		if vols[cx] > maxVol {
			maxVol = vols[cx]
		}
	}
	if maxVol <= 0 {
		return
	}

	maxSteps := volH * 8
	for cx := 0; cx < plotW; cx++ {
		steps := int(math.Round((vols[cx] / maxVol) * float64(maxSteps)))
		if vols[cx] > 0 && steps == 0 {
			steps = 1
		}
		col := th.VolUp
		if !ups[cx] {
			col = th.VolDown
		}
		if cx == inspectCol {
			if ups[cx] {
				col = th.Up
			} else {
				col = th.Down
			}
		}
		for r := 0; r < volH; r++ {
			rowFromBottom := volH - 1 - r
			rowBase := rowFromBottom * 8
			rem := steps - rowBase
			if rem <= 0 {
				continue
			}
			if rem >= 8 {
				g.PutRune(plotX+cx, volY+r, '█', col, false)
			} else {
				g.PutRune(plotX+cx, volY+r, volBlocks[rem], col, false)
			}
		}
	}
}

func drawXAxis(g *render.Grid, plotX, axisY, plotW int, candles []provider.Candle, th render.Theme) {
	n := len(candles)
	if n < 2 || plotW < 14 {
		return
	}
	spanDur := candles[n-1].Time.Sub(candles[0].Time)
	format := "Jan 02 15:04"
	if spanDur.Hours() > 24*45 {
		format = "2006-01-02"
	} else if spanDur.Hours() <= 36 {
		format = "15:04"
	}
	ticks := clampInt(plotW/18, 2, 6)
	for i := 0; i < ticks; i++ {
		idx := (i * (n - 1)) / (ticks - 1)
		lbl := candles[idx].Time.Local().Format(format)
		cx := (i * (plotW - 1)) / (ticks - 1)
		px := plotX + cx - len(lbl)/2
		if px < plotX {
			px = plotX
		}
		if px+len(lbl) > plotX+plotW {
			px = plotX + plotW - len(lbl)
		}
		g.Put(px, axisY, lbl, th.Dim, false)
	}
}

func brailleRune(dots [4][2]bool) rune {
	code := rune(0x2800)
	if dots[0][0] {
		code |= 0x01
	}
	if dots[1][0] {
		code |= 0x02
	}
	if dots[2][0] {
		code |= 0x04
	}
	if dots[3][0] {
		code |= 0x40
	}
	if dots[0][1] {
		code |= 0x08
	}
	if dots[1][1] {
		code |= 0x10
	}
	if dots[2][1] {
		code |= 0x20
	}
	if dots[3][1] {
		code |= 0x80
	}
	return code
}

// FormatPrice formats a USD price cleanly across BTC-scale and micro-cap coins.
func FormatPrice(v float64) string {
	switch {
	case v >= 1000:
		return formatWithCommas(v, 2)
	case v >= 1:
		return fmt.Sprintf("$%.2f", v)
	case v >= 0.01:
		return fmt.Sprintf("$%.4f", v)
	case v > 0:
		return fmt.Sprintf("$%.6f", v)
	default:
		return "$0.00"
	}
}

// FormatPriceAxis returns a compact Y-axis price string fitting 9 chars.
func FormatPriceAxis(v float64) string {
	switch {
	case v >= 100_000:
		return fmt.Sprintf("$%.0f", v)
	case v >= 1000:
		return fmt.Sprintf("$%.0f", v)
	case v >= 10:
		return fmt.Sprintf("$%.2f", v)
	case v >= 0.1:
		return fmt.Sprintf("$%.3f", v)
	default:
		return fmt.Sprintf("$%.5f", v)
	}
}

// FormatCompactUSD formats large volumes or market caps as $38.4B / $620M / $12.3K.
func FormatCompactUSD(v float64) string {
	abs := math.Abs(v)
	sign := ""
	if v < 0 {
		sign = "-"
	}
	switch {
	case abs >= 1e12:
		return fmt.Sprintf("%s$%.2fT", sign, abs/1e12)
	case abs >= 1e9:
		return fmt.Sprintf("%s$%.2fB", sign, abs/1e9)
	case abs >= 1e6:
		return fmt.Sprintf("%s$%.1fM", sign, abs/1e6)
	case abs >= 1e3:
		return fmt.Sprintf("%s$%.1fK", sign, abs/1e3)
	default:
		return fmt.Sprintf("%s$%.0f", sign, abs)
	}
}

func formatWithCommas(v float64, decimals int) string {
	s := fmt.Sprintf("%.*f", decimals, v)
	parts := strings.SplitN(s, ".", 2)
	intPart := parts[0]
	neg := ""
	if strings.HasPrefix(intPart, "-") {
		neg = "-"
		intPart = intPart[1:]
	}
	n := len(intPart)
	if n <= 3 {
		if len(parts) == 2 {
			return neg + "$" + intPart + "." + parts[1]
		}
		return neg + "$" + intPart
	}
	var b strings.Builder
	rem := n % 3
	if rem > 0 {
		b.WriteString(intPart[:rem])
		if n > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < n; i += 3 {
		b.WriteString(intPart[i : i+3])
		if i+3 < n {
			b.WriteByte(',')
		}
	}
	if len(parts) == 2 {
		return neg + "$" + b.String() + "." + parts[1]
	}
	return neg + "$" + b.String()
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
