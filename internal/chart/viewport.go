package chart

import "math"

// MinVisibleCandles is the tightest zoom level allowed.
const MinVisibleCandles = 10

// Viewport tracks the visible candle slice [Start, End] within a buffer of Total candles.
// DefaultSpan defines the 100% baseline window so users can zoom OUT (<100%, up to Total)
// and pan left into older history immediately without zooming in first.
type Viewport struct {
	Total       int
	DefaultSpan int
	Start       int
	End         int // inclusive
}

// NewViewport creates a viewport showing the entire series [0, total-1].
func NewViewport(total int) Viewport {
	if total <= 0 {
		return Viewport{}
	}
	return Viewport{Total: total, DefaultSpan: total, Start: 0, End: total - 1}
}

// Sync updates Total preserving existing DefaultSpan (or Total if unset).
func (v *Viewport) Sync(total int) {
	def := v.DefaultSpan
	if def <= 0 {
		def = total
	}
	v.SyncWithDefault(total, def)
}

// SyncWithDefault initializes or updates the viewport with a desired 100% default window size.
func (v *Viewport) SyncWithDefault(total, defaultSpan int) {
	if total <= 0 {
		v.Total, v.DefaultSpan, v.Start, v.End = 0, 0, 0, 0
		return
	}
	if defaultSpan <= 0 || defaultSpan > total {
		defaultSpan = total
	}
	if defaultSpan < MinVisibleCandles && total >= MinVisibleCandles {
		defaultSpan = MinVisibleCandles
	}

	// First initialization: anchor the default 100% window to the newest (right) edge.
	if v.Total <= 0 {
		v.Total = total
		v.DefaultSpan = defaultSpan
		v.End = total - 1
		v.Start = maxInt(0, v.End-defaultSpan+1)
		return
	}

	span := v.Span()
	if span < MinVisibleCandles && total >= MinVisibleCandles {
		span = MinVisibleCandles
	}
	if span > total {
		span = total
	}
	wasAtRightEdge := v.End >= v.Total-2
	v.Total = total
	v.DefaultSpan = defaultSpan
	if wasAtRightEdge {
		v.End = total - 1
		v.Start = maxInt(0, v.End-span+1)
	} else {
		v.End = v.Start + span - 1
		v.Clamp()
	}
}

// Span returns the number of currently visible candles.
func (v Viewport) Span() int {
	if v.Total <= 0 || v.End < v.Start {
		return 0
	}
	return v.End - v.Start + 1
}

// IsZoomed reports whether the visible window is a strict subset of the loaded history buffer
// (meaning horizontal panning / scrollbar is available).
func (v Viewport) IsZoomed() bool {
	return v.Total > 0 && v.Span() < v.Total
}

// ZoomPercent returns the zoom level relative to DefaultSpan (100% = default window,
// <100% = zoomed out into deeper history, >100% = zoomed in).
func (v Viewport) ZoomPercent() int {
	span := v.Span()
	if span <= 0 || v.Total <= 0 {
		return 100
	}
	base := v.DefaultSpan
	if base <= 0 || base > v.Total {
		base = v.Total
	}
	return int(math.Round(float64(base) / float64(span) * 100.0))
}

// Reset restores the 100% DefaultSpan window anchored to the latest candle.
func (v *Viewport) Reset() {
	if v.Total <= 0 {
		v.Start, v.End = 0, 0
		return
	}
	base := v.DefaultSpan
	if base <= 0 || base > v.Total {
		base = v.Total
	}
	v.End = v.Total - 1
	v.Start = maxInt(0, v.End-base+1)
}

// Zoom scales the visible window around anchorRatio in [0.0, 1.0] (0=left, 0.5=center, 1=right).
// factor < 1 zooms in (fewer candles), factor > 1 zooms out (more candles, down below 100% up to Total).
func (v *Viewport) Zoom(factor, anchorRatio float64) {
	if v.Total <= MinVisibleCandles {
		v.Reset()
		return
	}
	if anchorRatio < 0 {
		anchorRatio = 0
	} else if anchorRatio > 1 {
		anchorRatio = 1
	}
	curSpan := v.Span()
	newSpan := int(math.Round(float64(curSpan) * factor))
	if factor < 1 && newSpan >= curSpan {
		newSpan = curSpan - maxInt(2, curSpan/6)
	}
	if factor > 1 && newSpan <= curSpan {
		newSpan = curSpan + maxInt(2, curSpan/6)
	}
	if newSpan < MinVisibleCandles {
		newSpan = MinVisibleCandles
	}
	if newSpan > v.Total {
		newSpan = v.Total
	}
	anchorIdx := float64(v.Start) + anchorRatio*float64(maxInt(1, curSpan-1))
	newStart := int(math.Round(anchorIdx - anchorRatio*float64(newSpan-1)))
	newEnd := newStart + newSpan - 1
	if newStart < 0 {
		newStart = 0
		newEnd = newSpan - 1
	}
	if newEnd >= v.Total {
		newEnd = v.Total - 1
		newStart = maxInt(0, newEnd-newSpan+1)
	}
	v.Start = newStart
	v.End = newEnd
	v.Clamp()
}

// Pan shifts the visible window by deltaCandles (negative = older/left, positive = newer/right).
// Returns true if the viewport actually moved.
func (v *Viewport) Pan(deltaCandles int) bool {
	if v.Total <= 0 || deltaCandles == 0 {
		return false
	}
	span := v.Span()
	if span >= v.Total {
		return false
	}
	oldStart := v.Start
	newStart := v.Start + deltaCandles
	if newStart < 0 {
		newStart = 0
	}
	if newStart+span > v.Total {
		newStart = v.Total - span
	}
	v.Start = newStart
	v.End = newStart + span - 1
	return v.Start != oldStart
}

// JumpToFraction centers the current zoom window at frac in [0.0, 1.0] of total history.
func (v *Viewport) JumpToFraction(frac float64) {
	if v.Total <= 0 || !v.IsZoomed() {
		return
	}
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	span := v.Span()
	center := int(math.Round(frac * float64(v.Total-1)))
	newStart := center - span/2
	if newStart < 0 {
		newStart = 0
	}
	if newStart+span > v.Total {
		newStart = v.Total - span
	}
	v.Start = newStart
	v.End = newStart + span - 1
}

// ShiftBy adjusts Total, Start, and End when `n` strictly older candles are prepended
// at the beginning of the series buffer, keeping the exact visible window motionless on screen.
func (v *Viewport) ShiftBy(n int) {
	if n <= 0 {
		return
	}
	v.Total += n
	v.Start += n
	v.End += n
	v.Clamp()
}

// Clamp ensures Start and End stay within [0, Total-1].
func (v *Viewport) Clamp() {
	if v.Total <= 0 {
		v.Start, v.End = 0, 0
		return
	}
	if v.Start < 0 {
		v.Start = 0
	}
	if v.End >= v.Total {
		v.End = v.Total - 1
	}
	if v.Start > v.End {
		v.Start = maxInt(0, v.End-MinVisibleCandles+1)
	}
}

// ColToIndex maps a 0-based chart plot column to an absolute candle index in [Start, End].
func (v Viewport) ColToIndex(col, plotW int) int {
	if v.Total <= 0 || plotW <= 1 {
		return v.Start
	}
	if col < 0 {
		col = 0
	}
	if col >= plotW {
		col = plotW - 1
	}
	frac := float64(col) / float64(plotW-1)
	idx := v.Start + int(math.Round(frac*float64(v.End-v.Start)))
	if idx < v.Start {
		idx = v.Start
	}
	if idx > v.End {
		idx = v.End
	}
	return idx
}

// IndexToCol maps an absolute candle index to a 0-based chart plot column in [0, plotW-1].
func (v Viewport) IndexToCol(idx, plotW int) int {
	if v.Total <= 0 || plotW <= 1 || v.End <= v.Start {
		return 0
	}
	if idx < v.Start {
		return 0
	}
	if idx > v.End {
		return plotW - 1
	}
	frac := float64(idx-v.Start) / float64(v.End-v.Start)
	return int(math.Round(frac * float64(plotW-1)))
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
