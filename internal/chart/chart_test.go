package chart

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/astro1961/coinwatch/internal/provider"
	"github.com/astro1961/coinwatch/internal/render"
)

func TestViewportZoomPanAndScrollbarJump(t *testing.T) {
	vp := NewViewport(200)
	if vp.Span() != 200 || vp.ZoomPercent() != 100 || vp.IsZoomed() {
		t.Fatalf("unexpected initial viewport: %+v", vp)
	}

	vp.Zoom(0.5, 0.5)
	if vp.Span() != 100 || !vp.IsZoomed() {
		t.Fatalf("expected zoomed span 100, got %+v", vp)
	}
	if vp.ZoomPercent() != 200 {
		t.Fatalf("expected 200%% zoom, got %d%%", vp.ZoomPercent())
	}

	startBefore := vp.Start
	if !vp.Pan(-10) || vp.Start != startBefore-10 {
		t.Fatalf("expected pan left by 10, got %d -> %d", startBefore, vp.Start)
	}

	vp.JumpToFraction(0.0)
	if vp.Start != 0 || vp.End != 99 {
		t.Fatalf("expected jump to start [0,99], got [%d,%d]", vp.Start, vp.End)
	}
	vp.JumpToFraction(1.0)
	if vp.End != 199 || vp.Start != 100 {
		t.Fatalf("expected jump to end [100,199], got [%d,%d]", vp.Start, vp.End)
	}

	idx := vp.ColToIndex(40, 80)
	col := vp.IndexToCol(idx, 80)
	if col < 38 || col > 42 {
		t.Fatalf("col->idx->col drifted too far: 40 -> %d -> %d", idx, col)
	}

	vp.Reset()
	if vp.Start != 0 || vp.End != 199 || vp.IsZoomed() {
		t.Fatalf("expected reset to [0,199], got [%d,%d]", vp.Start, vp.End)
	}

	// DefaultSpan smaller than Total allows immediate zoom-out (<100%) and Shift+Left panning!
	var vpDeep Viewport
	vpDeep.SyncWithDefault(360, 180)
	if vpDeep.Span() != 180 || vpDeep.ZoomPercent() != 100 || vpDeep.Start != 180 || vpDeep.End != 359 {
		t.Fatalf("unexpected default deep viewport: %+v", vpDeep)
	}
	vpDeep.Zoom(2.0, 1.0)
	if vpDeep.Span() != 360 || vpDeep.ZoomPercent() != 50 {
		t.Fatalf("expected zoom out to 50%% (360 bars), got span=%d zoom=%d%%", vpDeep.Span(), vpDeep.ZoomPercent())
	}
	vpDeep.Reset()
	if vpDeep.Span() != 180 || vpDeep.ZoomPercent() != 100 || vpDeep.End != 359 {
		t.Fatalf("expected reset back to 100%% [180..359], got %+v", vpDeep)
	}
}

func TestOverlayAlignsByTimestampAndShowsGaps(t *testing.T) {
	base := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	// Primary has hourly candles at 10:00, 11:00, 12:00, 13:00
	primary := []provider.Candle{
		{Time: base, Open: 100, High: 102, Low: 99, Close: 100, Volume: 1000},
		{Time: base.Add(1 * time.Hour), Open: 100, High: 105, Low: 100, Close: 105, Volume: 1200},
		{Time: base.Add(2 * time.Hour), Open: 105, High: 110, Low: 104, Close: 110, Volume: 1500},
		{Time: base.Add(3 * time.Hour), Open: 110, High: 112, Low: 108, Close: 112, Volume: 1100},
	}
	// Secondary is MISSING 12:00 and stops before 13:00 (only 10:00 and 11:00)!
	secondary := []provider.Candle{
		{Time: base, Open: 50, High: 51, Low: 49, Close: 50, Volume: 500},
		{Time: base.Add(1 * time.Hour), Open: 50, High: 56, Low: 50, Close: 55, Volume: 600},
	}

	th := render.DefaultTheme()
	g := render.NewGrid(100, 18, th.Text)
	vp := NewViewport(len(primary))

	// Inspect index 2 (12:00) where secondary has NO data -> must show "n/a" / "—", NOT 11:00's $55!
	Render(g, Params{
		X: 1, Y: 1, W: 98, H: 16,
		Series: []Series{
			{Symbol: "BTC", Candles: primary, Color: th.SeriesColor(0)},
			{Symbol: "ETH", Candles: secondary, Color: th.SeriesColor(1)},
		},
		Mode:         ModeSmooth,
		SupportsOHLC: true,
		VolumeLabel:  "VOL",
		Viewport:     vp,
		InspectIdx:   2,
		Theme:        th,
	})
	out := g.Render(true)
	if !strings.Contains(out, "n/a") {
		t.Fatalf("expected missing timestamp in overlay inspector to show n/a:\n%s", out)
	}
	if strings.Contains(out, "$55.00") {
		t.Fatalf("must NOT repeat 11:00 price ($55.00) under 12:00 timestamp:\n%s", out)
	}
}

func TestRenderSmoothZoomedScrollbarAndNonOHLC(t *testing.T) {
	demo := provider.NewDemoProvider()
	coins, _ := demo.ListMarkets(context.Background(), 3)
	cBTC, _ := demo.GetOHLCV(context.Background(), coins[0], provider.TF4h, 120)
	cETH, _ := demo.GetOHLCV(context.Background(), coins[1], provider.TF4h, 120)

	th := render.DefaultTheme()

	// 1. Zoomed multi-coin overlay shows horizontal scrollbar (◄ ... ►) + smooth curves
	g1 := render.NewGrid(100, 20, th.Text)
	vp := NewViewport(len(cBTC))
	vp.Zoom(0.35, 0.5)
	lay := Render(g1, Params{
		X: 1, Y: 1, W: 98, H: 18,
		Series: []Series{
			{Symbol: "BTC", Candles: cBTC, Color: th.SeriesColor(0)},
			{Symbol: "ETH", Candles: cETH, Color: th.SeriesColor(1)},
		},
		Mode:         ModeSmooth,
		SupportsOHLC: true,
		VolumeLabel:  "VOL",
		Viewport:     vp,
		InspectIdx:   vp.Start + 10,
		Theme:        th,
	})
	if lay.ScrollLeftRect.W == 0 || lay.ScrollTrackRect.W == 0 || lay.ScrollRightRect.W == 0 {
		t.Fatalf("expected horizontal scrollbar hit rects when zoomed: %+v", lay)
	}
	out1 := g1.Render(true)
	if !strings.Contains(out1, "◄") || !strings.Contains(out1, "►") || !strings.ContainsAny(out1, "╭╮╰╯─") {
		t.Fatalf("expected scrollbar and smooth curve glyphs:\n%s", out1)
	}

	// 2. Non-OHLC provider (CoinGecko): VolumeLabel="24H VOL", Candles falls back to Smooth, Inspector shows Price not fake Open/High/Low
	g2 := render.NewGrid(100, 20, th.Text)
	vpFull := NewViewport(len(cBTC))
	Render(g2, Params{
		X: 1, Y: 1, W: 98, H: 18,
		Series:       []Series{{Symbol: "BTC", Candles: cBTC, Color: th.SeriesColor(0)}},
		Mode:         ModeCandles,
		SupportsOHLC: false,
		VolumeLabel:  "24H VOL",
		Viewport:     vpFull,
		InspectIdx:   60,
		Theme:        th,
	})
	out2 := g2.Render(true)
	if !strings.Contains(out2, "24H VOL") || !strings.Contains(out2, "Price") {
		t.Fatalf("expected 24H VOL and Price in non-OHLC mode:\n%s", out2)
	}
	if strings.Contains(out2, "Open") || strings.Contains(out2, "High") {
		t.Fatalf("must NOT show fake Open/High in non-OHLC inspector:\n%s", out2)
	}
}
