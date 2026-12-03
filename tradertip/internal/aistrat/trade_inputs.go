package aistrat

import (
	"errors"
	"fmt"
	"time"
)

// Busy is an unavailable observation, never a cached signal or entry authority.
var ErrTradeInputsBusy = errors.New("AI trade source busy")

// Owned auxiliary trading inputs. Accuracy is an observed decayed counter,
// not an independently validated OOS result.
type TradeInputs struct {
	Recommendation  *Recommendation
	Observation     *RecommendationObservation
	Accuracy        TickerAccStat
	AccuracyPresent bool
	Config          Config
}

// Reuse an original recommendation already consumed by this Cycle rather than
// mixing its score with a newer target. Read the accuracy counter exactly once.
func (s *AIStrategy) ReadResearchInputs(ticker string, original *RecommendationObservation) (TradeInputs, error) {
	if s == nil || shapeTicker(ticker) == "" {
		return TradeInputs{}, fmt.Errorf("AI trade source unavailable")
	}
	// Catch-up labeling/persistence can hold the writer for minutes. The
	// execution loop must keep servicing risk and exits during that work.
	if !s.mu.TryRLock() {
		return TradeInputs{}, ErrTradeInputsBusy
	}
	defer s.mu.RUnlock()
	out := TradeInputs{Config: s.cfg.Clone()}
	if original != nil {
		configuration, err := parameterConfigJSON(s.cfg)
		if err != nil || original.doc.Recommendation.Ticker != ticker || original.doc.Configuration != string(configuration) {
			return TradeInputs{}, fmt.Errorf("original recommendation configuration differs")
		}
		r := original.Recommendation()
		out.Recommendation = &r
		out.Observation = original
	} else if r, ok := s.recs[ticker]; ok {
		out.Recommendation = &r
		if s.recommendationAudit != nil {
			out.Observation = s.recommendationAudit.records[ticker]
		}
	}
	if s.accStore != nil {
		s.accStore.mu.RLock()
		if err := s.accStore.integrityError(); err != nil {
			s.accStore.mu.RUnlock()
			return TradeInputs{}, err
		}
		out.Accuracy, out.AccuracyPresent = s.accStore.stats[ticker]
		s.accStore.mu.RUnlock()
	}
	if out.Recommendation != nil && out.Recommendation.Ticker != ticker {
		return TradeInputs{}, fmt.Errorf("AI recommendation ticker differs from requested input")
	}
	if out.Accuracy.Hits < 0 || out.Accuracy.Total < 0 || out.Accuracy.Hits > out.Accuracy.Total {
		return TradeInputs{}, fmt.Errorf("invalid AI accuracy observation")
	}
	return out, nil
}

// Timestamp-free or expired recommendations cannot authorize a bypass.
// This is the original receipt's completed-analysis-bar lifetime.
func RecommendationFreshAt(r *Recommendation, cfg Config, at time.Time) bool {
	if r == nil || at.IsZero() || cfg.AnalysisIntervalMin <= 0 || cfg.AnalysisIntervalMin > 1440 || 1440%cfg.AnalysisIntervalMin != 0 || r.Ticker == "" ||
		!coreFinite(r.Price) || r.Price <= 0 || !coreFinite(r.Confidence) || r.Confidence < 0 || r.Confidence > 1 || !coreFinite(r.TargetPrice) || !coreFinite(r.StopLoss) {
		return false
	}
	if r.Action != "BUY" && r.Action != "SELL" && r.Action != "HOLD" {
		return false
	}
	step := time.Duration(cfg.AnalysisIntervalMin) * time.Minute
	return !r.BarBegin.IsZero() && !r.Time.IsZero() && r.DataAvailableAt.Equal(r.BarBegin.Add(step)) &&
		!r.Time.Before(r.DataAvailableAt) && !r.Time.After(at) && at.Before(r.BarBegin.Add(2*step))
}

func (s *ParametersSnapshot) AccuracyStat(ticker string) (TickerAccStat, bool) {
	if s == nil {
		return TickerAccStat{}, false
	}
	stat, ok := s.document.Accuracy[ticker]
	return stat, ok
}

func (in TradeInputs) ConfigurationText() (string, error) {
	raw, err := parameterConfigJSON(in.Config)
	return string(raw), err
}
func (in TradeInputs) ConfigurationArtifact() []byte {
	raw, _ := parameterConfigurationJSON(in.Config, false)
	return raw
}

func (s *ParametersSnapshot) CheckTradeAccuracy(ticker string, stat TickerAccStat, present bool) error {
	expected, ok := s.AccuracyStat(ticker)
	if s == nil || ok != present || expected != stat {
		return fmt.Errorf("consumed accuracy differs from frozen parameters")
	}
	return nil
}
