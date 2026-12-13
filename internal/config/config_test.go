package config

import (
	"path/filepath"
	"testing"
)

func TestConfigPinReorderAndPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load default failed: %v", err)
	}
	if !cfg.IsPinned("BTC") || !cfg.IsPinned("ETH") || !cfg.IsPinned("SOL") {
		t.Fatalf("expected default pins BTC/ETH/SOL, got %v", cfg.Pinned)
	}

	// Move SOL up to index 1
	if !cfg.MovePin("SOL", -1) {
		t.Fatalf("expected MovePin SOL up to succeed")
	}
	if cfg.Pinned[1] != "SOL" || cfg.Pinned[2] != "ETH" {
		t.Fatalf("unexpected pin order: %v", cfg.Pinned)
	}

	// Setting holding auto-pins AVAX
	cfg.SetHolding("AVAX", 12.5, 38.0)
	if !cfg.IsPinned("AVAX") {
		t.Fatalf("expected AVAX to be auto-pinned when holding is set")
	}

	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
	if len(reloaded.Pinned) != 4 || reloaded.Pinned[1] != "SOL" || reloaded.Holdings["AVAX"].Amount != 12.5 {
		t.Fatalf("reloaded mismatch: %+v", reloaded)
	}

	// Removing holding works
	reloaded.SetHolding("AVAX", 0, 0)
	if _, ok := reloaded.Holdings["AVAX"]; ok {
		t.Fatalf("expected AVAX holding to be deleted")
	}

	// Language, API keys, and custom sources persist cleanly
	reloaded.Language = "en"
	reloaded.Providers.CoinGeckoDemoKey = "CG-demo-123456"
	srcID := reloaded.AddCustomSource("My Mirror", "binance", "https://data-api.binance.vision/", "")
	if srcID != "custom-my-mirror" {
		t.Fatalf("unexpected custom source ID: %s", srcID)
	}
	if err := Save(path, reloaded); err != nil {
		t.Fatalf("Save with providers failed: %v", err)
	}
	reloaded2, err := Load(path)
	if err != nil {
		t.Fatalf("Reload 2 failed: %v", err)
	}
	if reloaded2.Language != "en" || reloaded2.Providers.CoinGeckoDemoKey != "CG-demo-123456" || len(reloaded2.Providers.CustomSources) != 1 {
		t.Fatalf("provider settings did not persist: %+v", reloaded2)
	}
	if MaskKey("CG-demo-123456") != "CG-••••456" {
		t.Fatalf("unexpected masked key: %s", MaskKey("CG-demo-123456"))
	}
}
