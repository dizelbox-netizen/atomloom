package portfoliorelease

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/strategy"
)

type presetBinding struct {
	section string
	field   string
	kind    byte
}

var presetBindings = map[string]presetBinding{
	"momentum-gate":                   {"engine", "MomentumGate", 'b'},
	"vwap-filter":                     {"engine", "VWAPFilter", 'b'},
	"rvol-comp-gate":                  {"engine", "RvolCompGate", 'b'},
	"takeprofit":                      {"engine", "TakeProfit", 'b'},
	"trail":                           {"engine", "Trailing", 'b'},
	"manage-winners":                  {"engine", "ManageWinners", 'b'},
	"scale-out":                       {"engine", "ScaleOut", 'b'},
	"rebalance":                       {"engine", "Rebalance", 'b'},
	"intraday":                        {"intraday", "Enabled", 'b'},
	"max-positions":                   {"engine", "MaxPositions", 'i'},
	"cooldown":                        {"engine", "Cooldown", 'd'},
	"after-loss-cooldown":             {"engine", "AfterLossCooldown", 'd'},
	"loss-recover-pct":                {"engine", "LossRecoverPct", 'f'},
	"panic-stop":                      {"engine", "PanicStopPct", 'f'},
	"trend-filter":                    {"engine", "TrendBars", 'i'},
	"no-entry-first":                  {"engine", "NoEntryFirstMin", 'i'},
	"last-entry":                      {"engine", "LastEntryMinute", 'i'},
	"grind-mins":                      {"engine", "GrindMins", 'i'},
	"min-score":                       {"engine", "MinEntryScore", 'f'},
	"rvol":                            {"engine", "RVOLMin", 'f'},
	"composite-gate":                  {"engine", "CompositeGate", 'f'},
	"breadth-min":                     {"engine", "BreadthMin", 'f'},
	"max-vol":                         {"engine", "MaxVol", 'f'},
	"peak-pct":                        {"engine", "PeakPct", 'f'},
	"knife-pct":                       {"engine", "KnifePct", 'f'},
	"min-turnover":                    {"engine", "MinTurnover", 'f'},
	"min-price":                       {"engine", "MinEntryPrice", 'f'},
	"conflict-thr":                    {"engine", "ContradictThr", 'f'},
	"min-stop-pct":                    {"engine", "MinStopPct", 'f'},
	"manage-win-pct":                  {"engine", "ManageWinPct", 'f'},
	"scale-first":                     {"engine", "ScaleFirst", 'f'},
	"grind-pct":                       {"engine", "GrindPct", 'f'},
	"min-exit-profit":                 {"engine", "MinExitProfit", 'f'},
	"early-exit-loss":                 {"engine", "EarlyExitLoss", 'f'},
	"adv-trial-score":                 {"engine", "AdvTrialScore", 'f'},
	"adv-trial-size":                  {"engine", "AdvTrialSize", 'f'},
	"ai-min-rvol":                     {"engine", "AIMinRvol", 'f'},
	"ai-early-min-rvol":               {"engine", "AIEarlyMinRvol", 'f'},
	"ai-early-relax-gate":             {"engine", "AIEarlyRelaxSize", 'f'},
	"exit-signal-strong":              {"engine", "ExitSignalStrong", 'f'},
	"exit-signal-profit":              {"engine", "ExitSignalProfit", 'f'},
	"exec-confirm":                    {"engine", "ExecConfirm", 'i'},
	"exec-hold":                       {"engine", "ExecHold", 'd'},
	"time-stop":                       {"engine", "TimeStop", 'd'},
	"adv-streak":                      {"adaptive", "streak", 'i'},
	"adv-min-trades":                  {"adaptive", "minTrades", 'i'},
	"adv-scale":                       {"adaptive", "scale", 'f'},
	"adv-block-wr":                    {"adaptive", "blockWR", 'f'},
	"intraday-entry-cutoff-min":       {"intraday", "EntryCutoff", 'm'},
	"intraday-profit-exit-before-min": {"intraday", "ProfitExitBefore", 'm'},
	"intraday-exit-before-min":        {"intraday", "ExitBefore", 'm'},
}

func presetScalar(kind byte, value string) (any, error) {
	switch kind {
	case 'b':
		return strconv.ParseBool(value)
	case 'i':
		return strconv.ParseInt(value, 0, strconv.IntSize)
	case 'm':
		n, err := strconv.ParseInt(value, 0, strconv.IntSize)
		if err != nil || n < 0 || n > intraday.DefaultCloseMinutes {
			return nil, fmt.Errorf("invalid number of minutes")
		}
		return int64(time.Duration(n) * time.Minute), nil
	case 'd':
		interval, err := time.ParseDuration(value)
		if err != nil || interval < 0 {
			return nil, fmt.Errorf("invalid cooldown duration")
		}
		return int64(interval), nil
	case 'f':
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, fmt.Errorf("invalid numeric value")
		}
		return n, nil
	}
	return nil, fmt.Errorf("unsupported flag type")
}

func presetFlagNames(flags map[string]string) []string {
	names := make([]string, 0, len(flags))
	for name := range flags {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// ValidatePresetFlags checks the flags shared by the verifier and startup.
func ValidatePresetFlags(flags map[string]string) error {
	for _, name := range presetFlagNames(flags) {
		if name == "strategy" {
			if _, err := strategy.TechnicalNames(strings.Split(flags[name], ",")); err != nil {
				return err
			}
			continue
		}
		if name == "interval" {
			minutes, err := strconv.ParseInt(flags[name], 0, strconv.IntSize)
			if err != nil || minutes <= 0 {
				return fmt.Errorf("неверное значение --interval в проверенном пресете")
			}
			continue
		}
		binding, ok := presetBindings[name]
		if !ok {
			return fmt.Errorf("параметр --%s вне торгового пресета", name)
		}
		if _, err := presetScalar(binding.kind, flags[name]); err != nil {
			return fmt.Errorf("неверное значение --%s в проверенном пресете", name)
		}
	}
	return nil
}

func verifyPreset(raw, config, adaptive []byte, technical []string, interval int) error {
	var preset struct {
		Name        string            `json:"name"`
		Description string            `json:"description"`
		Flags       map[string]string `json:"flags"`
	}
	if decodePortfolio(raw, &preset) != nil || preset.Flags == nil {
		return fmt.Errorf("некорректный формат проверенного пресета")
	}
	return verifyPresetFlags(preset.Flags, config, adaptive, technical, interval)
}

// CheckCandidateFlags compares optimizer settings with the verified effective
// configuration, including values supplied by startup defaults.
func (g *PortfolioGrant) CheckCandidateFlags(flags map[string]string) error {
	config, adaptive := g.ReviewedInputs()
	return verifyPresetFlags(flags, config, adaptive, g.technicalOnly, g.intervalMinutes)
}

func verifyPresetFlags(flags map[string]string, config, adaptive []byte, technical []string, interval int) error {
	if err := ValidatePresetFlags(flags); err != nil {
		return err
	}
	if len(flags) == 0 {
		return nil
	}
	var configuration struct {
		Engine   map[string]json.RawMessage `json:"engine"`
		Intraday map[string]json.RawMessage `json:"intraday"`
	}
	var rule struct {
		Config map[string]json.RawMessage `json:"config"`
	}
	if json.Unmarshal(config, &configuration) != nil || len(adaptive) != 0 && json.Unmarshal(adaptive, &rule) != nil {
		return fmt.Errorf("параметры проверенной конфигурации недоступны")
	}
	sections := map[string]map[string]json.RawMessage{"engine": configuration.Engine, "intraday": configuration.Intraday, "adaptive": rule.Config}
	for _, name := range presetFlagNames(flags) {
		if name == "strategy" {
			ordered, _ := strategy.TechnicalNames(strings.Split(flags[name], ","))
			if !slices.Equal(ordered, technical) {
				return fmt.Errorf("набор --strategy отличается от свечных стратегий подписанного профиля")
			}
			continue
		}
		if name == "interval" {
			minutes, _ := strconv.ParseInt(flags[name], 0, strconv.IntSize)
			if minutes != int64(interval) {
				return fmt.Errorf("параметр --interval отличается от проверенного интервала свечей")
			}
			continue
		}
		binding := presetBindings[name]
		want, _ := presetScalar(binding.kind, flags[name])
		if name == "intraday" && configuration.Intraday == nil && want == false {
			continue // Startup with --intraday=false has no intraday session.
		}
		value := string(sections[binding.section][binding.field])
		var actual any
		var err error
		if binding.kind == 'm' || binding.kind == 'd' {
			actual, err = strconv.ParseInt(value, 10, 64) // the snapshot stores nanoseconds
		} else {
			actual, err = presetScalar(binding.kind, value)
		}
		if err != nil || actual != want {
			return fmt.Errorf("параметр --%s в стартовом пресете отличается от проверенной конфигурации", name)
		}
	}
	return nil
}
