package cache

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/astro1961/coinwatch/internal/provider"
)

func TestGasStoreRoundtripAndExpiry(t *testing.T) {
	dir := t.TempDir()
	store := NewGasStore(filepath.Join(dir, "gas.json"))

	if got := store.Load(); got != nil {
		t.Fatalf("expected nil on missing cache file, got %v", got)
	}

	now := time.Now().UTC().Truncate(time.Second)
	input := map[string]provider.GasInfo{
		"ETH": {
			Chain:     "ETH",
			Value:     2.4,
			Unit:      "gwei",
			Level:     provider.GasLevelLow,
			UpdatedAt: now.Add(-10 * time.Minute),
		},
		"ADA": {
			Chain:     "ADA",
			Value:     0.17,
			Unit:      "ADA",
			Level:     provider.GasLevelLow,
			UpdatedAt: now.Add(-5 * time.Minute),
		},
		"STALE": {
			Chain:     "STALE",
			Value:     10,
			Unit:      "gwei",
			Level:     provider.GasLevelMedium,
			UpdatedAt: now.Add(-30 * time.Hour), // expired (> 24h)
		},
	}

	if err := store.Save(input); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded := store.Load()
	if len(loaded) != 2 {
		t.Fatalf("expected 2 fresh chains, got %d (%v)", len(loaded), loaded)
	}
	if _, ok := loaded["STALE"]; ok {
		t.Fatalf("expected expired STALE chain to be filtered out")
	}
	if loaded["ETH"].Value != 2.4 || loaded["ETH"].Level != provider.GasLevelLow {
		t.Fatalf("unexpected ETH entry: %+v", loaded["ETH"])
	}
	if loaded["ADA"].Value != 0.17 || loaded["ADA"].Unit != "ADA" {
		t.Fatalf("unexpected ADA entry: %+v", loaded["ADA"])
	}
}
