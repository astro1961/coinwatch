package cache

import (
	"testing"
	"time"

	"github.com/astro1961/coinwatch/internal/provider"
)

func TestMergeCandlesPrependAndDiskStore(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	existing := []provider.Candle{
		{Time: t0.Add(2 * time.Hour), Close: 102},
		{Time: t0.Add(3 * time.Hour), Close: 103},
	}
	older := []provider.Candle{
		{Time: t0, Close: 100},
		{Time: t0.Add(1 * time.Hour), Close: 101},
		{Time: t0.Add(2 * time.Hour), Close: 102.5}, // overlap updates cleanly
	}

	merged, prepended := MergeCandles(existing, older)
	if len(merged) != 4 || prepended != 2 {
		t.Fatalf("expected 4 merged candles with 2 prepended, got len=%d prepended=%d", len(merged), prepended)
	}
	if merged[0].Close != 100 || merged[2].Close != 102.5 || merged[3].Close != 103 {
		t.Fatalf("unexpected merged order/values: %+v", merged)
	}

	store := NewHistoryStore(t.TempDir())
	if err := store.Save("binance", "BTC", "1h", merged, true); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	loaded, ok := store.Load("binance", "BTC", "1h")
	if !ok || !loaded.ReachedOrigin || len(loaded.Candles) != 4 {
		t.Fatalf("Load mismatch: ok=%v loaded=%+v", ok, loaded)
	}
}
