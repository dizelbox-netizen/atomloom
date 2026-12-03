package backtest

import (
	"tradertip/internal/marketstrategy"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
)

// BasketCompatibility is a static preflight, available before any financial
// simulation. Warnings require research review, not automatic gate removal.
// It does not certify data, economics, risk completeness or trading admission.
type BasketCompatibility struct {
	Schema         string
	Scope          string
	Blocked        bool
	ReviewRequired bool
	Profile        *sessionstrategy.AdmissionProfile `json:",omitempty"`
	Issues         []BasketCompatibilityIssue        `json:",omitempty"`
}

type BasketCompatibilityIssue struct {
	Code, Severity string
	Fields         []string
}

// AssessBasketCompatibility never changes parameters or grants execution.
// Existing hard strategy contracts remain enforced by RunBasket/cache checks.
func AssessBasketCompatibility(ind interface{}, p BasketParams) *BasketCompatibility {
	a := &BasketCompatibility{Schema: "basket-preset-compatibility-v1",
		Scope: "static_strategy_preset_review_not_execution_or_economics_authorization"}
	if p.MinTechnicalBuyVotes != 0 {
		set, ok := ind.(*strategy.Set)
		if !ok || set == nil || p.Short || p.AIScoreMin != 0 ||
			p.MinTechnicalBuyVotes < 0 || p.MinTechnicalBuyVotes > len(set.Names()) {
			a.Blocked = true
			a.Issues = append(a.Issues, BasketCompatibilityIssue{Code: "invalid_technical_buy_votes",
				Severity: "block", Fields: []string{"MinTechnicalBuyVotes"}})
		}
	}
	if _, market := ind.(marketstrategy.Evaluator); market {
		if !p.Intraday {
			a.Blocked = true
			a.Issues = append(a.Issues, BasketCompatibilityIssue{Code: "market_strategy_requires_intraday", Severity: "block"})
		}
		if p.ReversalExitMode != "" {
			a.Blocked = true
			a.Issues = append(a.Issues, BasketCompatibilityIssue{Code: "reversal_exit_not_applicable_to_market_strategy", Severity: "block"})
		}
	}
	if _, timed := ind.(sessionstrategy.Evaluator); timed && p.ReversalExitMode != "" {
		a.Blocked = true
		a.Issues = append(a.Issues, BasketCompatibilityIssue{Code: "reversal_exit_not_applicable_to_session_strategy", Severity: "block"})
	}
	if reason := sessionExecutionFailure(ind, p); reason != "" {
		a.Blocked = true
		a.Issues = append(a.Issues, BasketCompatibilityIssue{Code: reason, Severity: "block"})
	}
	provider, ok := ind.(interface {
		ResearchAdmissionProfile() sessionstrategy.AdmissionProfile
	})
	if !ok {
		return a
	}
	profile := provider.ResearchAdmissionProfile()
	a.Profile = &profile
	warn := func(code string, fields ...string) {
		a.ReviewRequired = true
		a.Issues = append(a.Issues, BasketCompatibilityIssue{Code: code, Severity: "review", Fields: fields})
	}
	if profile.CountertrendLong {
		if p.TrendBars > 0 && profile.LongSMAReclaimBars != p.TrendBars {
			warn("countertrend_long_with_sma_direction_gate", "TrendBars")
		}
		if p.MomentumGate {
			warn("countertrend_long_with_momentum_gate", "MomentumGate")
		}
		if p.VWAPFilter {
			// Legacy execution VWAP spans its supplied history; it need not be
			// the same session VWAP used by the strategy. Flag for review, not
			// a mathematical claim that every possible entry is contradictory.
			warn("countertrend_long_with_vwap_direction_gate", "VWAPFilter")
		}
		if p.MarketRegimeGate == 1 {
			warn("countertrend_long_with_market_uptrend_only", "MarketRegimeGate")
		}
	}
	if profile.NonTrendingEntry && p.AvoidSideways {
		warn("nontrending_entry_with_sideways_veto", "AvoidSideways")
	}
	if profile.RelativeVolume != "" && profile.RelativeVolume != "last_five_volume_over_previous_five" && p.RVOLMin > 0 {
		warn("strategy_and_engine_rvol_definitions_differ", "RVOLMin")
	}
	return a
}
