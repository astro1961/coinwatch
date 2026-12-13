package cache

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/astro1961/coinwatch/internal/provider"
)

const maxGasCacheAge = 24 * time.Hour

type storedGasSnapshot struct {
	SavedAt time.Time                   `json:"saved_at"`
	Chains  map[string]provider.GasInfo `json:"chains"`
}

// GasStore persists the latest per-chain gas readings on disk so coinwatch starts
// with instant cached values (SWR) and avoids re-querying fresh epoch/cold chains across restarts.
type GasStore struct {
	path string
}

// NewGasStore initializes a gas cache store at filePath (defaults to ~/.cache/coinwatch/gas.json).
func NewGasStore(filePath string) *GasStore {
	if filePath == "" {
		if base, err := os.UserCacheDir(); err == nil && base != "" {
			filePath = filepath.Join(base, "coinwatch", "gas.json")
		} else {
			home, _ := os.UserHomeDir()
			filePath = filepath.Join(home, ".cache", "coinwatch", "gas.json")
		}
	}
	return &GasStore{path: filePath}
}

// Load reads non-expired cached gas readings from disk. Missing or corrupt files return nil.
func (s *GasStore) Load() map[string]provider.GasInfo {
	if s == nil || s.path == "" {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil
	}
	var snap storedGasSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || len(snap.Chains) == 0 {
		return nil
	}
	now := time.Now()
	out := make(map[string]provider.GasInfo, len(snap.Chains))
	for rawKey, gi := range snap.Chains {
		ch := strings.ToUpper(strings.TrimSpace(rawKey))
		if ch == "" || gi.Unit == "" || math.IsNaN(gi.Value) || math.IsInf(gi.Value, 0) || gi.Value < 0 {
			continue
		}
		if gi.UpdatedAt.IsZero() || now.Sub(gi.UpdatedAt) > maxGasCacheAge {
			continue
		}
		gi.Chain = ch
		gi.Level = provider.ClassifyGas(ch, gi.Value)
		out[ch] = gi
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Save atomically persists per-chain gas readings to disk (best-effort).
func (s *GasStore) Save(chains map[string]provider.GasInfo) error {
	if s == nil || s.path == "" || len(chains) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	clean := make(map[string]provider.GasInfo, len(chains))
	for k, v := range chains {
		ch := strings.ToUpper(strings.TrimSpace(k))
		if ch == "" || v.Unit == "" || math.IsNaN(v.Value) || math.IsInf(v.Value, 0) || v.Value < 0 {
			continue
		}
		v.Chain = ch
		clean[ch] = v
	}
	if len(clean) == 0 {
		return nil
	}
	snap := storedGasSnapshot{
		SavedAt: time.Now().UTC(),
		Chains:  clean,
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
