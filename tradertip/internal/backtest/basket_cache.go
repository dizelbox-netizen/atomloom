package backtest

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"math"
	"sort"

	"tradertip/internal/marketstrategy"
	"tradertip/internal/moex"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
)

const signalCacheSchema = "basket-signal-cache-binding-v3"

// These hashes check declared consistency. They are not signatures and cannot
// authenticate an author who fabricates both content and its hashes. Source
// code identity is recorded separately by the research experiment artifact.
type SignalCacheBinding struct {
	DecisionID   string `json:",omitempty"`
	Schema       string
	DataID       string
	DefinitionID string
	ValuesID     string
	EvalWindow   int
}

type SignalCacheCheck struct {
	Binding                     SignalCacheBinding
	DeclaredBindingsConsistent  bool
	SourceIndependentlyAttested bool
}

type signalCacheHasher struct{ h hash.Hash }

func newSignalCacheHasher(domain string) *signalCacheHasher {
	w := &signalCacheHasher{sha256.New()}
	w.str(domain)
	return w
}

func (w *signalCacheHasher) integer(v uint64) {
	var raw [8]byte
	binary.LittleEndian.PutUint64(raw[:], v)
	w.h.Write(raw[:])
}
func (w *signalCacheHasher) str(v string) {
	w.integer(uint64(len(v)))
	w.h.Write([]byte(v))
}
func (w *signalCacheHasher) id() string { return hex.EncodeToString(w.h.Sum(nil)) }

func signalCacheDataID(stocks []BasketStock) string {
	domain := "basket-candle-observations-v2-with-metadata"
	hasExecution, hasVolumeUnits, hasTradedValue := false, false, false
	for _, s := range stocks {
		if len(s.ExecutionCandles) > 0 {
			domain = "basket-candle-observations-v3-with-execution-tape"
			hasExecution = true
		}
		for _, tape := range [][]moex.Candle{s.Candles, s.ExecutionCandles} {
			for _, c := range tape {
				hasVolumeUnits = hasVolumeUnits || c.VolumeUnit != ""
				hasTradedValue = hasTradedValue || c.TradedValue != 0
			}
		}
	}
	if hasVolumeUnits {
		domain += "-explicit-volume-units-v1"
	}
	if hasTradedValue {
		domain += "-traded-value-v1"
	}
	w := newSignalCacheHasher(domain)
	writeCandle := func(c moex.Candle) {
		w.integer(uint64(c.Begin.Unix()))
		w.integer(uint64(c.Begin.Nanosecond()))
		for _, v := range []float64{c.Open, c.High, c.Low, c.Close} {
			w.integer(math.Float64bits(v))
		}
		w.integer(uint64(c.Volume))
		if hasVolumeUnits {
			w.str(c.VolumeUnit)
		}
		if hasTradedValue {
			w.integer(math.Float64bits(c.TradedValue))
		}
	}
	ordered := append([]BasketStock(nil), stocks...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Ticker < ordered[j].Ticker })
	w.integer(uint64(len(ordered)))
	for _, s := range ordered {
		w.str(s.Ticker)
		w.integer(uint64(s.Lot))
		w.integer(uint64(s.IntervalMinutes))
		w.integer(uint64(s.WarmupBars))
		metadataIDs := make([]string, 0, len(s.Metadata))
		for _, snapshot := range s.Metadata {
			metadataIDs = append(metadataIDs, snapshot.Info().ID)
		}
		sort.Strings(metadataIDs)
		w.integer(uint64(len(metadataIDs)))
		for _, id := range metadataIDs {
			w.str(id)
		}
		w.integer(uint64(len(s.Candles)))
		for _, c := range s.Candles {
			writeCandle(c)
		}
		if hasExecution {
			w.integer(uint64(len(s.ExecutionCandles)))
			for _, c := range s.ExecutionCandles {
				writeCandle(c)
			}
		}
	}
	return w.id()
}

func signalCacheValuesID(byTicker map[string][]CachedBar) (string, bool) {
	w := newSignalCacheHasher("basket-cached-values-v2-float64")
	keys := make([]string, 0, len(byTicker))
	for key := range byTicker {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	w.integer(uint64(len(keys)))
	for _, key := range keys {
		w.str(key)
		rows := byTicker[key]
		w.integer(uint64(len(rows)))
		for _, c := range rows {
			if c.Sig > 2 {
				return "", false
			}
			w.integer(uint64(c.Sig))
			for _, v := range []float64{c.Score, c.MinOppSell, c.MaxOppBuy} {
				if !finiteBasketValue(float64(v)) || v < -1 || v > 1 {
					return "", false
				}
				w.integer(math.Float64bits(v))
			}
			w.integer(uint64(c.NStrongBuy))
			w.integer(uint64(c.NStrongSell))
			if c.Bounce {
				w.integer(1)
			} else {
				w.integer(0)
			}
		}
	}
	return w.id(), true
}

func signalDefinitionID(ind interface{}) (string, bool) {
	var raw []byte
	var err error
	switch value := ind.(type) {
	case *strategy.Set:
		raw, err = value.ResearchDefinition()
	case sessionstrategy.Evaluator:
		raw, err = value.ResearchDefinition()
	case marketstrategy.Evaluator:
		raw, err = value.ResearchDefinition()
	default:
		return "", false
	}
	if err != nil || !validSessionDefinition(raw) {
		return "", false
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), true
}

func validCacheID(id string) bool {
	raw, err := hex.DecodeString(id)
	return err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == id
}

// Input structure is checked before hashing. A mismatch is fatal; it must not
// silently fall back to a different evaluation path or certify a zero return.
func signalCacheInputFailure(stocks []BasketStock, p BasketParams) string {
	c := p.Signals
	if c == nil {
		return ""
	}
	b := c.Binding
	if b == nil || b.Schema != signalCacheSchema || !validCacheID(b.DataID) || !validCacheID(b.DefinitionID) || !validCacheID(b.ValuesID) {
		return "cache_binding_missing_or_invalid"
	}
	if b.EvalWindow != p.EvalWindow {
		return "cache_window_mismatch"
	}
	if len(c.ByTk) != len(stocks) {
		return "cache_universe_mismatch"
	}
	for _, s := range stocks {
		if _, ok := c.ByTk[s.Ticker]; !ok {
			return "cache_universe_mismatch"
		}
	}
	if b.DataID != signalCacheDataID(stocks) {
		return "cache_data_mismatch"
	}
	valuesID, ok := signalCacheValuesID(c.ByTk)
	if !ok || b.ValuesID != valuesID {
		return "cache_values_mismatch"
	}
	if reason := sessionCacheInputFailure(stocks, p); reason != "" {
		return reason
	}
	return ""
}

func signalCacheStrategyFailure(ind interface{}, c *SignalCache) string {
	_, timed := ind.(sessionstrategy.Evaluator)
	_, market := ind.(marketstrategy.Evaluator)
	if timed || market {
		if c.Binding == nil || c.Binding.DecisionID == "" || c.Decisions == nil {
			return "cache_session_decisions_missing"
		}
	} else if c.Decisions != nil || (c.Binding != nil && c.Binding.DecisionID != "") {
		return "cache_strategy_mismatch"
	}
	for _, rows := range c.Decisions {
		for _, d := range rows {
			if (!market && d.Market != nil) || (market && d.Signal == strategy.Buy && d.Market == nil) {
				return "cache_market_strategy_mismatch"
			}
		}
	}
	id, ok := signalDefinitionID(ind)
	if !ok {
		return "cache_strategy_definition_unavailable"
	}
	if c.Binding == nil || id != c.Binding.DefinitionID {
		return "cache_strategy_mismatch"
	}
	return ""
}
