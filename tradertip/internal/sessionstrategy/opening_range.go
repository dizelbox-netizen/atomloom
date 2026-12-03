package sessionstrategy

import (
	"math"

	"tradertip/internal/moex"
	"tradertip/internal/openingrange"
	"tradertip/internal/strategy"
)

type OpeningRangeConfig = openingrange.Config

func DefaultOpeningRangeConfig() OpeningRangeConfig { return openingrange.DefaultConfig() }

type OpeningRange struct{ rule *openingrange.Rule }

func NewOpeningRange(cfg OpeningRangeConfig) (*OpeningRange, error) {
	rule, err := openingrange.New(cfg)
	if err != nil {
		return nil, err
	}
	return &OpeningRange{rule: rule}, nil
}

func (s *OpeningRange) ResearchDefinition() ([]byte, error) {
	var rule *openingrange.Rule
	if s != nil {
		rule = s.rule
	}
	return rule.ResearchDefinition()
}

func (s *OpeningRange) EvaluateClosed(cs []moex.Candle, interval int) Decision {
	var rule *openingrange.Rule
	if s != nil {
		rule = s.rule
	}
	result := rule.EvaluateClosed(cs, interval)
	d := Decision{Schema: DecisionSchema, At: result.At, SessionDay: result.SessionDay, Signal: strategy.Hold,
		Reason: result.Reason, SourceBars: result.SourceBars, OpeningHigh: result.OpeningHigh, OpeningLow: result.OpeningLow,
		VWAPProxy: result.VWAPProxy, RelativeVolume: result.RelativeVolume}
	if result.Buy {
		d.Signal, d.Score = strategy.Buy, 1
	}
	return d
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func validBar(c moex.Candle) bool {
	return !c.Begin.IsZero() && c.Begin.Second() == 0 && c.Begin.Nanosecond() == 0 &&
		finite(c.Open) && finite(c.High) && finite(c.Low) && finite(c.Close) && c.Open > 0 && c.Low > 0 &&
		c.Low <= c.Open && c.Open <= c.High && c.Low <= c.Close && c.Close <= c.High && c.Volume > 0
}
