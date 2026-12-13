package provider

import (
	"container/heap"
	"context"
	"errors"
	"math"
	"math/rand"
	"strings"
	"sync"
	"time"
)

// GasTier classifies how frequently a blockchain's fee market changes.
type GasTier uint8

const (
	GasTierHot  GasTier = iota // Block-by-block fee market (ETH, BTC, SOL, etc.)
	GasTierWarm                // Moderately stable L2s and alt-L1s
	GasTierCold                // Epoch / governance fee schedules (ADA, SUI, TRX, TON)
)

type gasTierSpec struct {
	baseTTL time.Duration
	minTTL  time.Duration
	maxTTL  time.Duration
}

var gasTierSpecs = map[GasTier]gasTierSpec{
	GasTierHot: {
		baseTTL: 2 * time.Minute,
		minTTL:  45 * time.Second,
		maxTTL:  6 * time.Minute,
	},
	GasTierWarm: {
		baseTTL: 10 * time.Minute,
		minTTL:  3 * time.Minute,
		maxTTL:  30 * time.Minute,
	},
	GasTierCold: {
		baseTTL: 45 * time.Minute,
		minTTL:  15 * time.Minute,
		maxTTL:  2 * time.Hour,
	},
}

// ChainGasTier returns the polling cadence tier for a canonical chain key.
func ChainGasTier(chain string) GasTier {
	switch strings.ToUpper(strings.TrimSpace(chain)) {
	case "ADA", "SUI", "TRX", "TON":
		return GasTierCold
	case "ZK", "SEI", "MNT", "S", "ETC", "XLM", "NEAR", "ATOM", "APT":
		return GasTierWarm
	default:
		return GasTierHot
	}
}

// ChainBaseTTL returns the default refresh interval for chain.
func ChainBaseTTL(chain string) time.Duration {
	return gasTierSpecs[ChainGasTier(chain)].baseTTL
}

// GasUpdate is emitted by GasScheduler whenever a chain's gas reading refreshes.
type GasUpdate struct {
	Chain string
	Info  GasInfo
}

// GasSchedulerOptions tunes GasScheduler timing and allows deterministic tests.
type GasSchedulerOptions struct {
	Fetch            func(ctx context.Context, chain string) (GasInfo, error)
	Now              func() time.Time
	StartupConc      int           // max concurrent requests during cold startup of visible chains (default 2)
	SteadyConc       int           // max concurrent requests in steady-state polling (default 1)
	StartupSpacing   time.Duration // min spacing between cold-start launches (default 200ms)
	VisibleSpacing   time.Duration // min spacing between steady visible launches (default 2.5s)
	BackgroundSpacing time.Duration // min spacing between background launches (default 6s)
	RequestTimeout   time.Duration // per-RPC request timeout (default 4s)
	BaseBackoff      time.Duration // initial backoff on RPC failure (default 2m)
	MaxBackoff       time.Duration // backoff cap on repeated failures (default 30m)
	OfflinePause     time.Duration // global pause after 3 consecutive network errors (default 45s)
	DisableJitter    bool          // disable ±15% TTL jitter for deterministic unit tests
}

type gasPriority uint8

const (
	gasPrioVisible gasPriority = iota
	gasPrioBackground
)

type chainEntry struct {
	chain       string
	tier        GasTier
	priority    gasPriority
	active      bool
	inFlight    bool
	nextRunAt   time.Time
	currentTTL  time.Duration
	stableCount int
	failCount   int
	hasValue    bool
	lastInfo    GasInfo

	heapKind gasPriority
	heapIdx  int // -1 when not queued in any heap
}

// chainHeap is a Min-Heap ordered by earliest nextRunAt (ties broken by chain name).
type chainHeap []*chainEntry

func (h chainHeap) Len() int { return len(h) }
func (h chainHeap) Less(i, j int) bool {
	if !h[i].nextRunAt.Equal(h[j].nextRunAt) {
		return h[i].nextRunAt.Before(h[j].nextRunAt)
	}
	return h[i].chain < h[j].chain
}
func (h chainHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].heapIdx = i
	h[j].heapIdx = j
}
func (h *chainHeap) Push(x any) {
	e := x.(*chainEntry)
	e.heapIdx = len(*h)
	*h = append(*h, e)
}
func (h *chainHeap) Pop() any {
	old := *h
	n := len(old)
	e := old[n-1]
	old[n-1] = nil
	e.heapIdx = -1
	*h = old[:n-1]
	return e
}

// GasScheduler coordinates staggered, priority-ordered, adaptive gas polling
// across chains using two Min-Heaps (visible vs background) and bounded concurrency.
type GasScheduler struct {
	opts GasSchedulerOptions
	now  func() time.Time

	mu           sync.Mutex
	rng          *rand.Rand
	entries      map[string]*chainEntry
	visHeap      chainHeap
	bgHeap       chainHeap
	inFlight     int
	paused       bool
	lastLaunch   time.Time
	consecNetErr int
	offlineUntil time.Time
	started      bool

	wake    chan struct{}
	updates chan GasUpdate
}

// NewGasScheduler builds a smart gas scheduler with production defaults.
func NewGasScheduler(opts GasSchedulerOptions) *GasScheduler {
	if opts.Fetch == nil {
		opts.Fetch = FetchChainGas
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.StartupConc <= 0 {
		opts.StartupConc = 2
	}
	if opts.SteadyConc <= 0 {
		opts.SteadyConc = 1
	}
	if opts.StartupSpacing <= 0 {
		opts.StartupSpacing = 200 * time.Millisecond
	}
	if opts.VisibleSpacing <= 0 {
		opts.VisibleSpacing = 2500 * time.Millisecond
	}
	if opts.BackgroundSpacing <= 0 {
		opts.BackgroundSpacing = 6 * time.Second
	}
	if opts.RequestTimeout <= 0 {
		opts.RequestTimeout = 4 * time.Second
	}
	if opts.BaseBackoff <= 0 {
		opts.BaseBackoff = 2 * time.Minute
	}
	if opts.MaxBackoff <= 0 {
		opts.MaxBackoff = 30 * time.Minute
	}
	if opts.OfflinePause <= 0 {
		opts.OfflinePause = 45 * time.Second
	}

	return &GasScheduler{
		opts:    opts,
		now:     opts.Now,
		rng:     rand.New(rand.NewSource(time.Now().UnixNano())),
		entries: make(map[string]*chainEntry, 32),
		wake:    make(chan struct{}, 1),
		updates: make(chan GasUpdate, 64),
	}
}

// Updates returns the stream of fresh gas readings. Closed when the scheduler stops.
func (s *GasScheduler) Updates() <-chan GasUpdate {
	return s.updates
}

// Seed pre-populates cached gas readings (e.g. from disk) so fresh entries skip
// immediate RPC fetches on startup while stale ones are scheduled normally.
func (s *GasScheduler) Seed(cached map[string]GasInfo) {
	if len(cached) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for rawChain, info := range cached {
		ch := strings.ToUpper(strings.TrimSpace(rawChain))
		if ch == "" || info.Unit == "" {
			continue
		}
		e := s.getOrCreateLocked(ch, now)
		if !e.hasValue || info.UpdatedAt.After(e.lastInfo.UpdatedAt) {
			e.hasValue = true
			e.lastInfo = info
			e.lastInfo.Chain = ch
			next := info.UpdatedAt.Add(e.currentTTL)
			if e.priority == gasPrioBackground {
				next = info.UpdatedAt.Add(s.backgroundTTL(e))
			}
			e.nextRunAt = next
			if e.active && !e.inFlight {
				s.requeueLocked(e)
			}
		}
	}
	s.signalWake()
}

// SetTargets updates which chains are currently visible (high priority) and
// which are off-screen background chains (low priority, infrequent refresh).
// When paused is true (e.g. gas column hidden or fullscreen chart), no RPCs run.
func (s *GasScheduler) SetTargets(visible, background []string, paused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	s.paused = paused

	want := make(map[string]gasPriority, len(visible)+len(background))
	for _, ch := range background {
		u := strings.ToUpper(strings.TrimSpace(ch))
		if u != "" {
			want[u] = gasPrioBackground
		}
	}
	for _, ch := range visible {
		u := strings.ToUpper(strings.TrimSpace(ch))
		if u != "" {
			want[u] = gasPrioVisible
		}
	}

	// Remove entries no longer in the active market set.
	for ch, e := range s.entries {
		if _, ok := want[ch]; !ok {
			e.active = false
			s.removeFromHeapLocked(e)
		}
	}

	// Insert or update active entries.
	visOrder := 0
	bgOrder := 0
	for _, ch := range visible {
		u := strings.ToUpper(strings.TrimSpace(ch))
		if u == "" || want[u] != gasPrioVisible {
			continue
		}
		s.upsertTargetLocked(u, gasPrioVisible, visOrder, now)
		visOrder++
	}
	for _, ch := range background {
		u := strings.ToUpper(strings.TrimSpace(ch))
		if u == "" || want[u] != gasPrioBackground {
			continue
		}
		s.upsertTargetLocked(u, gasPrioBackground, bgOrder, now)
		bgOrder++
	}

	s.signalWake()
}

func (s *GasScheduler) upsertTargetLocked(chain string, prio gasPriority, order int, now time.Time) {
	e := s.getOrCreateLocked(chain, now)
	wasActive := e.active
	prevPrio := e.priority
	e.active = true
	e.priority = prio

	if !wasActive {
		if !e.hasValue {
			if prio == gasPrioVisible {
				e.nextRunAt = now.Add(time.Duration(order) * 20 * time.Millisecond)
			} else {
				e.nextRunAt = now.Add(s.opts.BackgroundSpacing + time.Duration(order)*250*time.Millisecond)
			}
		} else {
			ttl := e.currentTTL
			if prio == gasPrioBackground {
				ttl = s.backgroundTTL(e)
			}
			due := e.lastInfo.UpdatedAt.Add(ttl)
			if due.Before(now) {
				e.nextRunAt = now.Add(time.Duration(order) * 50 * time.Millisecond)
			} else {
				e.nextRunAt = due
			}
		}
	} else if prevPrio != prio {
		if prio == gasPrioVisible {
			// Promoted to visible: check freshness against visible TTL (unless in failure backoff).
			if e.failCount == 0 {
				if !e.hasValue {
					e.nextRunAt = now
				} else {
					due := e.lastInfo.UpdatedAt.Add(e.currentTTL)
					if due.Before(e.nextRunAt) {
						e.nextRunAt = due
					}
				}
			}
		} else if e.hasValue && e.failCount == 0 {
			// Demoted to background: stretch next refresh to infrequent background cadence.
			bgDue := e.lastInfo.UpdatedAt.Add(s.backgroundTTL(e))
			if bgDue.After(e.nextRunAt) {
				e.nextRunAt = bgDue
			}
		}
	}

	if !e.inFlight {
		s.requeueLocked(e)
	}
}

// RefreshNow resets offline/backoff pauses and prioritizes the given visible chains
// (or all active visible chains if nil) for immediate paced refresh.
func (s *GasScheduler) RefreshNow(visible []string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	s.offlineUntil = time.Time{}
	s.consecNetErr = 0

	var targets map[string]bool
	if len(visible) > 0 {
		targets = make(map[string]bool, len(visible))
		for _, ch := range visible {
			targets[strings.ToUpper(strings.TrimSpace(ch))] = true
		}
	}

	idx := 0
	for _, e := range s.entries {
		if !e.active {
			continue
		}
		if targets != nil && !targets[e.chain] {
			continue
		}
		if targets == nil && e.priority != gasPrioVisible {
			continue
		}
		e.failCount = 0
		e.nextRunAt = now.Add(time.Duration(idx) * 20 * time.Millisecond)
		idx++
		if !e.inFlight {
			s.requeueLocked(e)
		}
	}
	s.signalWake()
}

// Start launches the background scheduling loop until ctx is canceled.
func (s *GasScheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()

	go s.run(ctx)
}

func (s *GasScheduler) run(ctx context.Context) {
	var wg sync.WaitGroup
	defer func() {
		wg.Wait()
		close(s.updates)
	}()

	var timer *time.Timer
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
	}
	defer stopTimer()

	for {
		if ctx.Err() != nil {
			return
		}

		chain, waitDur := s.nextAction()
		if chain != "" {
			wg.Add(1)
			go func(ch string) {
				defer wg.Done()
				reqCtx, cancel := context.WithTimeout(ctx, s.opts.RequestTimeout)
				info, err := s.opts.Fetch(reqCtx, ch)
				cancel()
				s.handleResult(ctx, ch, info, err)
			}(chain)
			continue
		}

		var timerCh <-chan time.Time
		if waitDur > 0 {
			if timer == nil {
				timer = time.NewTimer(waitDur)
			} else {
				stopTimer()
				timer.Reset(waitDur)
			}
			timerCh = timer.C
		}

		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-timerCh:
		}
	}
}

func (s *GasScheduler) nextAction() (string, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.paused {
		return "", 0
	}

	now := s.now()
	if now.Before(s.offlineUntil) {
		return "", s.offlineUntil.Sub(now)
	}

	// Determine whether we are in cold startup (any ready visible chain has no value yet).
	coldVisibleReady := len(s.visHeap) > 0 && !s.visHeap[0].hasValue && !s.visHeap[0].nextRunAt.After(now)

	maxConc := s.opts.SteadyConc
	if coldVisibleReady {
		maxConc = s.opts.StartupConc
	}
	if s.inFlight >= maxConc {
		// Wait until a worker finishes and wakes us.
		return "", 0
	}

	// 1. Check highest-priority visible heap first.
	if len(s.visHeap) > 0 {
		top := s.visHeap[0]
		if !top.nextRunAt.After(now) {
			spacing := s.opts.VisibleSpacing
			if !top.hasValue {
				spacing = s.opts.StartupSpacing
			}
			if !s.lastLaunch.IsZero() {
				earliest := s.lastLaunch.Add(spacing)
				if now.Before(earliest) {
					return "", earliest.Sub(now)
				}
			}
			heap.Pop(&s.visHeap)
			top.inFlight = true
			s.inFlight++
			s.lastLaunch = now
			return top.chain, 0
		}
	}

	// 2. If no visible chain is ready right now, allow background polling (strictly steady concurrency).
	if len(s.bgHeap) > 0 && s.inFlight < s.opts.SteadyConc {
		top := s.bgHeap[0]
		if !top.nextRunAt.After(now) {
			spacing := s.opts.BackgroundSpacing
			if !s.lastLaunch.IsZero() {
				earliest := s.lastLaunch.Add(spacing)
				if now.Before(earliest) {
					return "", s.earliestWaitLocked(now, earliest.Sub(now))
				}
			}
			heap.Pop(&s.bgHeap)
			top.inFlight = true
			s.inFlight++
			s.lastLaunch = now
			return top.chain, 0
		}
	}

	return "", s.earliestWaitLocked(now, 0)
}

func (s *GasScheduler) earliestWaitLocked(now time.Time, capWait time.Duration) time.Duration {
	best := capWait
	consider := func(t time.Time) {
		// Only future deadlines can wake us earlier; already-overdue entries are
		// gated by pacing (represented by capWait) and must never zero out best.
		if !t.After(now) {
			return
		}
		d := t.Sub(now)
		if best == 0 || d < best {
			best = d
		}
	}
	if len(s.visHeap) > 0 {
		consider(s.visHeap[0].nextRunAt)
	}
	if len(s.bgHeap) > 0 {
		consider(s.bgHeap[0].nextRunAt)
	}
	return best
}

func (s *GasScheduler) handleResult(ctx context.Context, chain string, info GasInfo, err error) {
	var emit *GasUpdate

	s.mu.Lock()
	now := s.now()
	if s.inFlight > 0 {
		s.inFlight--
	}
	e, ok := s.entries[chain]
	if ok {
		e.inFlight = false
		if err == nil && info.Unit != "" {
			s.consecNetErr = 0
			s.offlineUntil = time.Time{}
			e.failCount = 0

			if info.Chain == "" {
				info.Chain = chain
			}
			if info.UpdatedAt.IsZero() {
				info.UpdatedAt = now
			}
			s.updateAdaptiveTTLLocked(e, info)
			e.hasValue = true
			e.lastInfo = info

			delay := e.currentTTL
			if e.priority == gasPrioBackground {
				delay = s.backgroundTTL(e)
			}
			e.nextRunAt = now.Add(s.applyJitterLocked(delay))
			emit = &GasUpdate{Chain: chain, Info: info}
		} else if ctx.Err() == nil {
			s.handleFailureLocked(e, err, now)
		}

		if e.active {
			s.requeueLocked(e)
		}
	}
	s.mu.Unlock()

	if emit != nil {
		select {
		case s.updates <- *emit:
		case <-ctx.Done():
		}
	}
	s.signalWake()
}

func (s *GasScheduler) updateAdaptiveTTLLocked(e *chainEntry, next GasInfo) {
	spec := gasTierSpecs[e.tier]
	if !e.hasValue {
		e.stableCount = 0
		if next.Level == GasLevelHigh {
			e.currentTTL = maxDur(spec.baseTTL/2, spec.minTTL)
		} else {
			e.currentTTL = spec.baseTTL
		}
		return
	}

	prev := e.lastInfo
	denom := math.Abs(prev.Value)
	if denom < 1e-9 {
		denom = 1e-9
	}
	relDelta := math.Abs(next.Value-prev.Value) / denom

	// Spike or High congestion: shorten interval so the user sees changes faster.
	if next.Level == GasLevelHigh || relDelta >= 0.25 {
		e.stableCount = 0
		e.currentTTL = maxDur(spec.baseTTL/2, spec.minTTL)
		return
	}

	// Stable reading (<3% change and same congestion band): gradually back off TTL after 3 stable hits.
	if next.Level == prev.Level && relDelta < 0.03 {
		e.stableCount++
		if e.stableCount >= 3 {
			grown := e.currentTTL * 3 / 2
			if grown > spec.maxTTL {
				grown = spec.maxTTL
			}
			e.currentTTL = grown
			e.stableCount = 0
		}
		return
	}

	// Normal moderate change: reset to tier baseline.
	e.stableCount = 0
	e.currentTTL = spec.baseTTL
}

func (s *GasScheduler) handleFailureLocked(e *chainEntry, err error, now time.Time) {
	e.failCount++
	shift := e.failCount - 1
	if shift > 6 {
		shift = 6
	}
	backoff := s.opts.BaseBackoff << shift
	if backoff > s.opts.MaxBackoff {
		backoff = s.opts.MaxBackoff
	}

	var gfe *GasFetchError
	if errors.As(err, &gfe) {
		if gfe.RetryAfter > backoff {
			backoff = gfe.RetryAfter
		}
		if gfe.Network {
			s.consecNetErr++
			if s.consecNetErr >= 3 {
				s.offlineUntil = now.Add(s.opts.OfflinePause)
				s.consecNetErr = 0
			}
		} else {
			// HTTP response received -> host is online, only this endpoint failed.
			s.consecNetErr = 0
		}
	}

	e.nextRunAt = now.Add(s.applyJitterLocked(backoff))
}

func (s *GasScheduler) backgroundTTL(e *chainEntry) time.Duration {
	spec := gasTierSpecs[e.tier]
	bg := e.currentTTL * 3
	if bg < 10*time.Minute {
		bg = 10 * time.Minute
	}
	capTTL := spec.maxTTL * 2
	if capTTL < 2*time.Hour && e.tier == GasTierCold {
		capTTL = 2 * time.Hour
	}
	if bg > capTTL {
		bg = capTTL
	}
	return bg
}

func (s *GasScheduler) applyJitterLocked(d time.Duration) time.Duration {
	if s.opts.DisableJitter || d <= 0 {
		return d
	}
	// Uniform jitter in [0.85, 1.15].
	factor := 0.85 + s.rng.Float64()*0.30
	return time.Duration(float64(d) * factor)
}

func (s *GasScheduler) getOrCreateLocked(chain string, now time.Time) *chainEntry {
	if e, ok := s.entries[chain]; ok {
		return e
	}
	tier := ChainGasTier(chain)
	e := &chainEntry{
		chain:      chain,
		tier:       tier,
		currentTTL: gasTierSpecs[tier].baseTTL,
		nextRunAt:  now,
		heapIdx:    -1,
	}
	s.entries[chain] = e
	return e
}

func (s *GasScheduler) removeFromHeapLocked(e *chainEntry) {
	if e.heapIdx < 0 {
		return
	}
	if e.heapKind == gasPrioVisible {
		heap.Remove(&s.visHeap, e.heapIdx)
	} else {
		heap.Remove(&s.bgHeap, e.heapIdx)
	}
}

func (s *GasScheduler) requeueLocked(e *chainEntry) {
	if e.heapIdx >= 0 {
		if e.heapKind == e.priority {
			if e.heapKind == gasPrioVisible {
				heap.Fix(&s.visHeap, e.heapIdx)
			} else {
				heap.Fix(&s.bgHeap, e.heapIdx)
			}
			return
		}
		s.removeFromHeapLocked(e)
	}
	e.heapKind = e.priority
	if e.priority == gasPrioVisible {
		heap.Push(&s.visHeap, e)
	} else {
		heap.Push(&s.bgHeap, e)
	}
}

func (s *GasScheduler) signalWake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func maxDur(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
