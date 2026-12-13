package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/astro1961/coinwatch/internal/provider"
)

const maxStoredCandles = 10000

// StoredHistory is the on-disk representation of a coin's historical candle buffer.
type StoredHistory struct {
	Provider      string            `json:"provider"`
	Symbol        string            `json:"symbol"`
	Timeframe     string            `json:"timeframe"`
	ReachedOrigin bool              `json:"reached_origin"`
	UpdatedAt     time.Time         `json:"updated_at"`
	Candles       []provider.Candle `json:"candles"`
}

// HistoryStore persists closed historical candles on disk so scrolling back to TGE is instant across runs.
type HistoryStore struct {
	dir string
}

// NewHistoryStore initializes a history cache store in dir (defaults to ~/.cache/coinwatch/history).
func NewHistoryStore(dir string) *HistoryStore {
	if dir == "" {
		if base, err := os.UserCacheDir(); err == nil && base != "" {
			dir = filepath.Join(base, "coinwatch", "history")
		} else {
			home, _ := os.UserHomeDir()
			dir = filepath.Join(home, ".cache", "coinwatch", "history")
		}
	}
	return &HistoryStore{dir: dir}
}

func (s *HistoryStore) pathFor(provID, symbol, tf string) string {
	clean := func(v string) string {
		var b strings.Builder
		for _, r := range strings.ToLower(v) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
				b.WriteRune(r)
			} else {
				b.WriteByte('_')
			}
		}
		return b.String()
	}
	name := clean(provID) + "_" + clean(symbol) + "_" + clean(tf) + ".json"
	return filepath.Join(s.dir, name)
}

// Load reads cached historical candles if present.
func (s *HistoryStore) Load(provID, symbol, tf string) (StoredHistory, bool) {
	if s == nil || s.dir == "" {
		return StoredHistory{}, false
	}
	data, err := os.ReadFile(s.pathFor(provID, symbol, tf))
	if err != nil {
		return StoredHistory{}, false
	}
	var sh StoredHistory
	if err := json.Unmarshal(data, &sh); err != nil || len(sh.Candles) == 0 {
		return StoredHistory{}, false
	}
	return sh, true
}

// Save atomically persists historical candles to disk (best-effort; errors are non-fatal).
func (s *HistoryStore) Save(provID, symbol, tf string, candles []provider.Candle, reachedOrigin bool) error {
	if s == nil || s.dir == "" || len(candles) == 0 {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	toSave := candles
	if len(toSave) > maxStoredCandles {
		toSave = toSave[len(toSave)-maxStoredCandles:]
	}
	sh := StoredHistory{
		Provider:      provID,
		Symbol:        strings.ToUpper(symbol),
		Timeframe:     tf,
		ReachedOrigin: reachedOrigin,
		UpdatedAt:     time.Now().UTC(),
		Candles:       toSave,
	}
	data, err := json.Marshal(sh)
	if err != nil {
		return err
	}
	p := s.pathFor(provID, symbol, tf)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// MergeCandles merges existing and incoming candles chronologically, deduplicating by Unix timestamp
// (incoming overwrites existing for matching timestamps so live right-edge bars stay fresh).
// Returns the merged slice and the number of strictly older candles prepended before existing[0].
func MergeCandles(existing, incoming []provider.Candle) ([]provider.Candle, int) {
	if len(incoming) == 0 {
		return existing, 0
	}
	if len(existing) == 0 {
		out := make([]provider.Candle, len(incoming))
		copy(out, incoming)
		sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
		return out, 0
	}

	prevOldest := existing[0].Time.UnixMilli()
	byTs := make(map[int64]provider.Candle, len(existing)+len(incoming))
	for _, c := range existing {
		byTs[c.Time.UnixMilli()] = c
	}
	prepended := 0
	for _, c := range incoming {
		ts := c.Time.UnixMilli()
		if _, exists := byTs[ts]; !exists && ts < prevOldest {
			prepended++
		}
		byTs[ts] = c
	}

	merged := make([]provider.Candle, 0, len(byTs))
	for _, c := range byTs {
		merged = append(merged, c)
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].Time.Before(merged[j].Time)
	})
	if len(merged) > maxStoredCandles {
		trim := len(merged) - maxStoredCandles
		merged = merged[trim:]
		prepended -= trim
		if prepended < 0 {
			prepended = 0
		}
	}
	return merged, prepended
}
