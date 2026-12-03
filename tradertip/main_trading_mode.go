package main

import (
	"flag"
	"fmt"
	"math"
	"time"
)

func explicitStartupFlags(set *flag.FlagSet) map[string]bool {
	result := map[string]bool{}
	set.Visit(func(f *flag.Flag) { result[f.Name] = true })
	return result
}

// Capture supplied before applyProfile: flag.Set also marks a flag visited,
// so a later Visit cannot distinguish a preset/default from the owner's CLI.
func validateLiveFlagProvenance(production bool, supplied map[string]bool) error {
	if !production {
		return nil
	}
	for _, name := range []string{"live", "live-confirm", "live-capital-limit",
		"risk-max-daily-loss", "risk-max-drawdown", "risk-max-pos-share", "risk-per-trade",
		"max-entries-day", "max-entry-attempts-day", "min-entry-interval"} {
		if !supplied[name] {
			return fmt.Errorf("LIVE blocked: owner must explicitly supply --%s on the command line; defaults/presets are insufficient", name)
		}
	}
	return nil
}

func validFractionFlag(value float64, allowZero bool) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && (allowZero || value > 0) && value <= 1
}

type liveRiskLimits struct {
	DailyLoss, Drawdown, PositionShare, PerTradeRisk float64
	EntriesDay, AttemptsDay                          int
	MinInterval                                      time.Duration
}

// Missing owner limits deny production access. Research and broker sandbox
// preserve their existing configuration; this gate cannot authorise LIVE.
func validateLiveRiskLimits(production bool, cfg liveRiskLimits) error {
	if !production {
		return nil
	}
	for _, limit := range []struct {
		name  string
		value float64
	}{
		{"risk-max-daily-loss", cfg.DailyLoss}, {"risk-max-drawdown", cfg.Drawdown},
		{"risk-max-pos-share", cfg.PositionShare}, {"risk-per-trade", cfg.PerTradeRisk},
	} {
		if !validFractionFlag(limit.value, false) {
			return fmt.Errorf("LIVE blocked: finite positive --%s is required", limit.name)
		}
	}
	if cfg.EntriesDay <= 0 || cfg.AttemptsDay <= 0 || cfg.MinInterval <= 0 {
		return fmt.Errorf("LIVE blocked: positive --max-entries-day, --max-entry-attempts-day and --min-entry-interval are required")
	}
	return nil
}

func validateTradingMode(kind string, live, sandbox, confirmed bool, capital float64) error {
	if kind == "paper" {
		return fmt.Errorf("локальный PAPER удалён: используйте BACKTEST или --broker tinkoff --sandbox; LIVE автоматически не включается")
	}
	if kind != "tinkoff" {
		return fmt.Errorf("неизвестный брокер %q: допустимо tinkoff", kind)
	}
	if live || !sandbox {
		if !live || !confirmed {
			return fmt.Errorf("production access requires both --live and --live-confirm; --sandbox=false cannot bypass authorisation")
		}
		if !(capital > 0) || math.IsInf(capital, 0) {
			return fmt.Errorf("LIVE requires a finite positive --live-capital-limit")
		}
	}
	return nil
}
