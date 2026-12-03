package backtest

// A causal volume allowance is independent of a strategy, price, account or AI.
// It describes an explicit historical scenario, not executable exchange depth.
import (
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"
)

const basketParticipationModel = "basket-aligned-participation-v1"
const participationMaxVolume int64 = 1 << 53

var participationMSK = time.FixedZone("MSK", 3*3600)

type BasketParticipationConfig struct {
	SourceMinutes, WindowMinutes int
	Participation, Availability  float64
	Lots                         map[string]int
	Journal                      bool
	CompactJournal               bool `json:",omitempty"`
}

// Each row is [ticker index, source Begin Unix seconds, volume or shares].
// AvailableAt, MSK period boundaries and all capacities are deterministic
// functions of Config plus these complete ordered observations/consumptions.
type BasketParticipationPacked struct {
	Schema       string
	Tickers      []string
	Windows      [][3]int64
	Consumptions [][3]int64
}
type BasketParticipationWindow struct {
	Ticker                                                   string
	Begin, AvailableAt, PeriodBegin                          time.Time
	ObservedVolume, KnownPeriodVolume                        int64
	PeriodQuota, PeriodUsedBefore, PhysicalCapacity, Offered int
}
type BasketParticipationConsumption struct {
	Ticker                         string
	Begin                          time.Time
	Shares, WindowUsed, PeriodUsed int
}
type BasketParticipationAudit struct {
	Model, Scope, ConfigID                            string
	Config                                            BasketParticipationConfig
	ObservedWindows, ConsumptionCalls, ConsumedShares int
	Invalid                                           map[string]int
	Windows                                           []BasketParticipationWindow      `json:",omitempty"`
	Consumptions                                      []BasketParticipationConsumption `json:",omitempty"`
	Packed                                            *BasketParticipationPacked       `json:",omitempty"`
	EconomicsValidated, LiveAuthorized                bool
}
type participationSource struct {
	begin  time.Time
	volume int64
}
type participationState struct {
	current          BasketParticipationWindow
	known            int64
	used, windowUsed int
	history          []participationSource
}
type BasketParticipationBudget struct {
	mu                         sync.Mutex
	cfg                        BasketParticipationConfig
	periodLimit, physicalLimit basketVolumeLimit
	states                     map[string]*participationState
	tickerIndex                map[string]int64
	audit                      BasketParticipationAudit
}

func copyParticipationConfig(c BasketParticipationConfig) BasketParticipationConfig {
	copy := c
	copy.Lots = map[string]int{}
	for k, v := range c.Lots {
		copy.Lots[k] = v
	}
	return copy
}
func participationTicker(t string) bool {
	if len(t) == 0 || len(t) > 32 {
		return false
	}
	for _, r := range t {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}
func NewBasketParticipationBudget(c BasketParticipationConfig) (*BasketParticipationBudget, error) {
	if c.CompactJournal && !c.Journal {
		return nil, fmt.Errorf("compact participation journal requires journaling")
	}
	if c.SourceMinutes <= 0 || c.SourceMinutes > 1440 || c.WindowMinutes < c.SourceMinutes || c.WindowMinutes > 1440 || c.WindowMinutes%c.SourceMinutes != 0 || 1440%c.WindowMinutes != 0 || 1440%c.SourceMinutes != 0 || len(c.Lots) == 0 || len(c.Lots) > 10000 {
		return nil, fmt.Errorf("explicit aligned source/participation intervals and lots required")
	}
	for _, v := range []float64{c.Participation, c.Availability} {
		if !finiteBasketValue(v) || v <= 0 || v > 1 {
			return nil, fmt.Errorf("valid immutable participation fractions required")
		}
	}
	for ticker, lot := range c.Lots {
		if !participationTicker(ticker) || lot <= 0 || int64(lot) > participationMaxVolume {
			return nil, fmt.Errorf("known valid ticker lot required")
		}
	}
	c = copyParticipationConfig(c)
	raw, e := json.Marshal(c)
	if e != nil {
		return nil, e
	}
	b := &BasketParticipationBudget{cfg: c,
		periodLimit: newBasketVolumeLimit(c.Participation, c.Availability), physicalLimit: newBasketVolumeLimit(1, c.Availability),
		states: map[string]*participationState{}, tickerIndex: map[string]int64{},
		audit: BasketParticipationAudit{Model: basketParticipationModel, Scope: "closed_observation_volume_allowance_not_exchange_liquidity", ConfigID: basketDigest(raw), Config: copyParticipationConfig(c), Invalid: map[string]int{}}}
	if c.CompactJournal {
		var names []string
		for ticker := range c.Lots {
			names = append(names, ticker)
		}
		sort.Strings(names)
		b.audit.Packed = &BasketParticipationPacked{Schema: "basket-participation-packed-v1", Tickers: names}
		for i, ticker := range names {
			b.tickerIndex[ticker] = int64(i)
		}
	}
	return b, nil
}
func (b *BasketParticipationBudget) failure(code string) error {
	b.audit.Invalid[code]++
	return fmt.Errorf("participation budget: %s", code)
}
func participationBucket(at time.Time, minutes int) time.Time {
	t := at.In(participationMSK)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, participationMSK)
	return day.Add(time.Duration((t.Hour()*60+t.Minute())/minutes*minutes) * time.Minute)
}

// Observe consumes no shares. Future, late, duplicate and reordered observations
// cannot create reusable past liquidity. This synchronous bar model requires
// the explicit observation clock to equal this source candle's close.
func (b *BasketParticipationBudget) Observe(ticker string, begin time.Time, volume int, availableAt time.Time) (BasketParticipationWindow, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var none BasketParticipationWindow
	lot, ok := b.cfg.Lots[ticker]
	if !ok {
		return none, b.failure("unknown_ticker_lot")
	}
	step := time.Duration(b.cfg.SourceMinutes) * time.Minute
	if begin.IsZero() || !begin.Equal(participationBucket(begin, b.cfg.SourceMinutes)) || !availableAt.Equal(begin.Add(step)) {
		return none, b.failure("unsupported_observation_clock")
	}
	if volume < 0 || int64(volume) > participationMaxVolume {
		return none, b.failure("invalid_observed_volume")
	}
	previous := b.states[ticker]
	if previous != nil && !begin.After(previous.current.Begin) {
		return none, b.failure("duplicate_or_reordered_observation")
	}
	period := participationBucket(begin, b.cfg.WindowMinutes)
	known := int64(volume)
	used := 0
	if previous != nil && previous.current.PeriodBegin.Equal(period) {
		if known > participationMaxVolume-previous.known {
			return none, b.failure("period_volume_overflow")
		}
		known += previous.known
		used = previous.used
	}
	quota := b.periodLimit.shares(float64(known), lot)
	physical := b.physicalLimit.shares(float64(volume), lot)
	offered := quota - used
	if offered < 0 {
		return none, b.failure("consumption_exceeds_known_quota")
	}
	if offered > physical {
		offered = physical
	}
	window := BasketParticipationWindow{Ticker: ticker, Begin: begin, AvailableAt: availableAt, PeriodBegin: period, ObservedVolume: int64(volume), KnownPeriodVolume: known, PeriodQuota: quota, PeriodUsedBefore: used, PhysicalCapacity: physical, Offered: offered}
	state := &participationState{current: window, known: known, used: used}
	if previous != nil {
		state.history = append(state.history, previous.history...)
	}
	state.history = append(state.history, participationSource{begin, int64(volume)})
	keep := b.cfg.WindowMinutes / b.cfg.SourceMinutes
	if len(state.history) > keep {
		state.history = append([]participationSource(nil), state.history[len(state.history)-keep:]...)
	}
	b.states[ticker] = state
	b.audit.ObservedWindows++
	if b.cfg.Journal {
		if b.audit.Packed != nil {
			b.audit.Packed.Windows = append(b.audit.Packed.Windows, [3]int64{b.tickerIndex[ticker], begin.Unix(), int64(volume)})
		} else {
			b.audit.Windows = append(b.audit.Windows, window)
		}
	}
	return window, nil
}

// Consume shares across every order side, including protective reductions.
// A later observation expires the previous physical window; no side has its
// own independent copy of market volume. Rejected calls leave allowance intact.
func (b *BasketParticipationBudget) Consume(ticker string, begin time.Time, shares int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	lot, ok := b.cfg.Lots[ticker]
	if !ok {
		return b.failure("unknown_ticker_lot")
	}
	state := b.states[ticker]
	if state == nil || !state.current.Begin.Equal(begin) {
		return b.failure("stale_or_unobserved_window")
	}
	if shares <= 0 || shares%lot != 0 {
		return b.failure("invalid_consumption_quantity")
	}
	if shares > state.current.Offered-state.windowUsed || shares > state.current.PeriodQuota-state.used {
		return b.failure("capacity_exhausted")
	}
	if shares > int(^uint(0)>>1)-b.audit.ConsumedShares {
		return b.failure("total_consumption_overflow")
	}
	state.used += shares
	state.windowUsed += shares
	b.audit.ConsumptionCalls++
	b.audit.ConsumedShares += shares
	if b.cfg.Journal {
		if b.audit.Packed != nil {
			b.audit.Packed.Consumptions = append(b.audit.Packed.Consumptions, [3]int64{b.tickerIndex[ticker], begin.Unix(), int64(shares)})
		} else {
			b.audit.Consumptions = append(b.audit.Consumptions, BasketParticipationConsumption{Ticker: ticker, Begin: begin, Shares: shares, WindowUsed: state.windowUsed, PeriodUsed: state.used})
		}
	}
	return nil
}

// ForecastCapacity uses only a complete previous rolling period. Missing or
// stale history gives no new-risk capacity. It never admits a request using
// the volume that will become known in its execution window.
func (b *BasketParticipationBudget) ForecastCapacity(ticker string, at time.Time) (int, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	lot, ok := b.cfg.Lots[ticker]
	if !ok {
		return 0, "unknown_ticker_lot"
	}
	state := b.states[ticker]
	if state == nil {
		return 0, "missing_prior_window"
	}
	if at.Before(state.current.AvailableAt) {
		return 0, "forecast_precedes_observation"
	}
	step := time.Duration(b.cfg.SourceMinutes) * time.Minute
	if !at.Equal(state.current.AvailableAt) || len(state.history) != b.cfg.WindowMinutes/b.cfg.SourceMinutes {
		return 0, "incomplete_or_stale_prior_window"
	}
	begin := at.Add(-time.Duration(b.cfg.WindowMinutes) * time.Minute)
	total := int64(0)
	for i, s := range state.history {
		if !s.begin.Equal(begin.Add(time.Duration(i) * step)) {
			return 0, "incomplete_or_stale_prior_window"
		}
		if s.volume > participationMaxVolume-total {
			return 0, "prior_volume_overflow"
		}
		total += s.volume
	}
	return b.periodLimit.shares(float64(total), lot), ""
}

func (b *BasketParticipationBudget) Snapshot() BasketParticipationAudit {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.audit
	a.Config = copyParticipationConfig(b.cfg)
	a.Invalid = map[string]int{}
	for k, v := range b.audit.Invalid {
		a.Invalid[k] = v
	}
	a.Windows = append([]BasketParticipationWindow(nil), b.audit.Windows...)
	a.Consumptions = append([]BasketParticipationConsumption(nil), b.audit.Consumptions...)
	if b.audit.Packed != nil {
		p := *b.audit.Packed
		p.Tickers = append([]string(nil), p.Tickers...)
		p.Windows = append([][3]int64(nil), p.Windows...)
		p.Consumptions = append([][3]int64(nil), p.Consumptions...)
		a.Packed = &p
	}
	return a
}
