package provider

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGasSchedulerPriorityOrderAndConcurrency(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		mu       sync.Mutex
		order    []string
		active   int32
		maxAct   int32
		launches int32
	)

	sched := NewGasScheduler(GasSchedulerOptions{
		StartupConc:       2,
		SteadyConc:        1,
		StartupSpacing:    10 * time.Millisecond,
		VisibleSpacing:    25 * time.Millisecond,
		BackgroundSpacing: 30 * time.Millisecond,
		DisableJitter:     true,
		Fetch: func(ctx context.Context, chain string) (GasInfo, error) {
			cur := atomic.AddInt32(&active, 1)
			for {
				prev := atomic.LoadInt32(&maxAct)
				if cur <= prev || atomic.CompareAndSwapInt32(&maxAct, prev, cur) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			atomic.AddInt32(&active, -1)
			atomic.AddInt32(&launches, 1)

			mu.Lock()
			order = append(order, chain)
			mu.Unlock()
			return makeGasInfo(chain, 10, "gwei", time.Now()), nil
		},
	})

	sched.SetTargets([]string{"ETH", "BTC", "SOL"}, []string{"ADA", "SUI"}, false)
	sched.Start(ctx)

	got := make(map[string]bool)
	deadline := time.After(3 * time.Second)
	for len(got) < 5 {
		select {
		case u := <-sched.Updates():
			got[u.Chain] = true
		case <-deadline:
			t.Fatalf("timed out waiting for 5 chains, got %v", got)
		}
	}
	cancel()

	if m := atomic.LoadInt32(&maxAct); m > 2 {
		t.Fatalf("expected max concurrency <= 2, got %d", m)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) < 5 {
		t.Fatalf("expected at least 5 fetches, got %v", order)
	}
	// First 3 fetches must all be from the visible set (ETH, BTC, SOL) before any background chain.
	visSet := map[string]bool{"ETH": true, "BTC": true, "SOL": true}
	for i := 0; i < 3; i++ {
		if !visSet[order[i]] {
			t.Fatalf("expected visible chain in first 3 fetches, got order %v", order)
		}
	}
}

func TestGasSchedulerTieredAndAdaptiveTTL(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	sched := NewGasScheduler(GasSchedulerOptions{
		Now:           func() time.Time { return now },
		DisableJitter: true,
	})

	// Check tier assignments
	if ChainGasTier("ETH") != GasTierHot || ChainGasTier("BTC") != GasTierHot {
		t.Fatalf("expected ETH/BTC to be Hot tier")
	}
	if ChainGasTier("NEAR") != GasTierWarm || ChainGasTier("APT") != GasTierWarm {
		t.Fatalf("expected NEAR/APT to be Warm tier")
	}
	if ChainGasTier("ADA") != GasTierCold || ChainGasTier("SUI") != GasTierCold || ChainGasTier("TRX") != GasTierCold || ChainGasTier("TON") != GasTierCold {
		t.Fatalf("expected ADA/SUI/TRX/TON to be Cold tier")
	}

	ctx := context.Background()
	sched.SetTargets([]string{"ETH", "ADA"}, nil, false)

	// 1st ETH reading (Low): baseline 2m
	sched.handleResult(ctx, "ETH", makeGasInfo("ETH", 1.0, "gwei", now), nil)
	sched.mu.Lock()
	eth := sched.entries["ETH"]
	if eth.currentTTL != 2*time.Minute {
		t.Fatalf("expected initial ETH TTL 2m, got %v", eth.currentTTL)
	}
	sched.mu.Unlock()

	// 3 consecutive stable readings (<3% delta, same level) -> TTL grows 1.5x (2m -> 3m)
	for i := 0; i < 3; i++ {
		now = now.Add(2 * time.Minute)
		sched.handleResult(ctx, "ETH", makeGasInfo("ETH", 1.01, "gwei", now), nil)
	}
	sched.mu.Lock()
	if eth.currentTTL != 3*time.Minute {
		t.Fatalf("expected adaptive ETH TTL to grow to 3m after 3 stable hits, got %v", eth.currentTTL)
	}
	sched.mu.Unlock()

	// Spike to High congestion -> TTL shrinks to base/2 = 1m (clamped by minTTL 45s)
	now = now.Add(3 * time.Minute)
	sched.handleResult(ctx, "ETH", makeGasInfo("ETH", 40.0, "gwei", now), nil)
	sched.mu.Lock()
	if eth.currentTTL != 1*time.Minute {
		t.Fatalf("expected High congestion ETH TTL to shrink to 1m, got %v", eth.currentTTL)
	}
	sched.mu.Unlock()

	// Cold tier ADA reading -> baseline 45m
	sched.handleResult(ctx, "ADA", makeGasInfo("ADA", 0.17, "ADA", now), nil)
	sched.mu.Lock()
	ada := sched.entries["ADA"]
	if ada.currentTTL != 45*time.Minute {
		t.Fatalf("expected Cold tier ADA TTL 45m, got %v", ada.currentTTL)
	}
	sched.mu.Unlock()
}

func TestGasSchedulerBackoffRetryAfterAndOfflineBreaker(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	sched := NewGasScheduler(GasSchedulerOptions{
		Now:           func() time.Time { return now },
		BaseBackoff:   2 * time.Minute,
		MaxBackoff:    30 * time.Minute,
		OfflinePause:  45 * time.Second,
		DisableJitter: true,
	})
	ctx := context.Background()
	sched.SetTargets([]string{"ETH", "BTC", "SOL"}, nil, false)

	// 1. HTTP 429 with Retry-After 7m overrides base 2m backoff.
	sched.handleResult(ctx, "ETH", GasInfo{}, &GasFetchError{
		StatusCode: 429,
		RetryAfter: 7 * time.Minute,
	})
	sched.mu.Lock()
	ethDelay := sched.entries["ETH"].nextRunAt.Sub(now)
	sched.mu.Unlock()
	if ethDelay != 7*time.Minute {
		t.Fatalf("expected Retry-After delay 7m, got %v", ethDelay)
	}

	// 2. Three consecutive network errors trigger global offline pause.
	netErr := &GasFetchError{Network: true, Err: errors.New("dial tcp: no such host")}
	sched.handleResult(ctx, "BTC", GasInfo{}, netErr)
	sched.handleResult(ctx, "SOL", GasInfo{}, netErr)
	sched.handleResult(ctx, "ETH", GasInfo{}, netErr)

	ch, wait := sched.nextAction()
	if ch != "" || wait != 45*time.Second {
		t.Fatalf("expected global offline pause of 45s with no launch, got chain=%q wait=%v", ch, wait)
	}

	// 3. RefreshNow clears offline pause and resets backoff for visible chains.
	sched.RefreshNow([]string{"BTC"})
	ch, wait = sched.nextAction()
	if ch != "BTC" || wait != 0 {
		t.Fatalf("expected immediate BTC launch after RefreshNow, got chain=%q wait=%v", ch, wait)
	}
}

func TestGasSchedulerSeedAndPause(t *testing.T) {
	now := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	sched := NewGasScheduler(GasSchedulerOptions{
		Now:           func() time.Time { return now },
		DisableJitter: true,
	})

	// Seed a fresh ADA reading from 5 minutes ago (Cold TTL is 45m -> due in 40m).
	sched.Seed(map[string]GasInfo{
		"ADA": makeGasInfo("ADA", 0.17, "ADA", now.Add(-5*time.Minute)),
	})
	sched.SetTargets([]string{"ADA"}, nil, false)

	ch, wait := sched.nextAction()
	if ch != "" {
		t.Fatalf("expected fresh seeded ADA not to launch immediately, got %q", ch)
	}
	if wait != 40*time.Minute {
		t.Fatalf("expected ADA next wait 40m, got %v", wait)
	}

	// Pausing suppresses all launches even when a chain is overdue.
	now = now.Add(50 * time.Minute)
	sched.SetTargets([]string{"ADA"}, nil, true)
	ch, wait = sched.nextAction()
	if ch != "" || wait != 0 {
		t.Fatalf("expected paused scheduler to return empty action, got chain=%q wait=%v", ch, wait)
	}
}
