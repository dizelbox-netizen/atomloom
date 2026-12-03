package main

import (
	"errors"
	"sort"
	"time"

	"tradertip/internal/strategy"
)

// Captured by the trading cycle. The dashboard has no need to rerun the
// strategy, model, sizing or broker preflight to explain these decisions.
type cycleDecisionReport struct {
	At          time.Time             `json:"at"`
	CompletedAt time.Time             `json:"completedAt"`
	Observation *cycleObservation     `json:"observation,omitempty"`
	Symbols     []cycleSymbolDecision `json:"symbols"`
	Restored    bool                  `json:"restored,omitempty"`
	PlanChecks  *[]cyclePlanCheck     `json:"planChecks,omitempty"`
}

type cyclePlanCheck struct {
	Ticker     string  `json:"ticker"`
	Direction  int     `json:"direction"`
	Allowed    bool    `json:"allowed"`
	Branch     string  `json:"branch,omitempty"`
	BranchKind string  `json:"branchKind,omitempty"`
	Multiplier float64 `json:"multiplier,omitempty"`
	Reason     string  `json:"reason,omitempty"`
}

type cycleSymbolDecision struct {
	Ticker           string                 `json:"ticker"`
	Strategy         string                 `json:"strategy,omitempty"`
	Regime           string                 `json:"regime,omitempty"`
	Signal           strategy.Signal        `json:"signal,omitempty"`
	Score            float64                `json:"score"`
	AdjustedSignal   strategy.Signal        `json:"adjustedSignal,omitempty"`
	AdjustedScore    float64                `json:"adjustedScore"`
	CountedBuy       *bool                  `json:"countedBuy,omitempty"`
	InputsIssue      string                 `json:"inputsIssue,omitempty"`
	MarketBars       []cycleMarketBar       `json:"marketBars,omitempty"`
	FreshM5ExpiredAt *time.Time             `json:"freshM5ExpiredAt,omitempty"`
	AIComponents     []cycleAIComponent     `json:"aiComponents,omitempty"`
	Rejections       []cycleGateRefusal     `json:"rejections,omitempty"`
	StrategyActions  []cycleActionView      `json:"strategyActions,omitempty"`
	Execution        []cycleActionView      `json:"execution,omitempty"`
	Awaiting         []obsInfo              `json:"awaiting,omitempty"`
	ConfirmationEnds []cycleConfirmationEnd `json:"confirmationEnds,omitempty"`
}

type cycleAIComponent struct {
	Name   string          `json:"name"`
	Status string          `json:"status"`
	Signal strategy.Signal `json:"signal,omitempty"`
	Score  *float64        `json:"score,omitempty"`
	Issue  string          `json:"issue,omitempty"`
}

type cycleConfirmationEnd struct {
	Strategy      string     `json:"strategy"`
	KindRu        string     `json:"kindRu"`
	Streak        int        `json:"streak"`
	Need          int        `json:"need"`
	LastBar       time.Time  `json:"lastBar"`
	Outcome       string     `json:"outcome"`
	EntryDeadline *time.Time `json:"entryDeadline,omitempty"`
}

const (
	confirmationAfterEntryCutoff  = "confirmation_after_entry_cutoff"
	confirmationEntryWindowClosed = "confirmation_entry_window_closed"
)

type cycleMarketBar struct {
	BarBegin        time.Time `json:"barBegin"`
	ObservedAt      time.Time `json:"observedAt"`
	IntervalMinutes int       `json:"intervalMinutes"`
}

type cycleGateRefusal struct {
	Direction string `json:"direction"`
	Gate      string `json:"gate,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type cycleActionView struct {
	IsBuy           bool                `json:"isBuy"`
	Entry           bool                `json:"entry"`
	Shares          int                 `json:"shares"`
	Reason          string              `json:"reason,omitempty"`
	Outcome         string              `json:"outcome,omitempty"`
	AdaptiveLimit   *adaptiveOrderLimit `json:"adaptiveLimit,omitempty"`
	EntryDecisionID string              `json:"entryDecisionId,omitempty"`
	EntryDeadline   *time.Time          `json:"entryDeadline,omitempty"`
}

type cycleDecisionBuilder struct {
	at                    time.Time
	configuredEntryCutoff time.Time
	symbols               map[string]*cycleSymbolDecision
	planChecks            *[]cyclePlanCheck
	confirmedEntries      []candidateBookConfirmation
	windowBlockedEntries  []candidateBookConfirmation
}

func newCycleDecisionBuilder(quotes []Quote, at time.Time, providers ...string) *cycleDecisionBuilder {
	b := &cycleDecisionBuilder{at: at, symbols: make(map[string]*cycleSymbolDecision, len(quotes))}
	active := make(map[string]bool, len(providers))
	for _, name := range providers {
		active[name] = true
	}
	for _, q := range quotes {
		if old, ok := b.symbols[q.Ticker]; ok {
			old.InputsIssue = "duplicate_ticker_observation"
			old.MarketBars = nil
			old.FreshM5ExpiredAt = nil
			old.AIComponents = nil
			continue
		}
		issue := q.PriceDataIssue
		if issue == "" {
			issue = q.EntryDataIssue
		}
		if issue == "" {
			issue = q.DerivedDataIssue
		}
		if issue == "" && (q.Error != "" || q.SanityBad || q.Price <= 0) {
			issue = "market_observation_unavailable"
		}
		if issue == "" && (!fillNumber(q.traceScore) || !fillNumber(q.Score)) {
			issue = "invalid_strategy_score"
		}
		b.symbols[q.Ticker] = &cycleSymbolDecision{Ticker: q.Ticker, Strategy: q.Strategy, Regime: q.Regime,
			Signal: q.traceSignal, Score: safeDecisionScore(q.traceScore), AdjustedSignal: q.Raw, AdjustedScore: safeDecisionScore(q.Score),
			InputsIssue: issue, AIComponents: cycleAIComponents(q, active)}
		if q.PriceDataIssue == "entry_source_bar_expired" {
			if until := sandboxM5FreshReceiptUntil(q.EntryMarket); !until.IsZero() {
				b.symbols[q.Ticker].FreshM5ExpiredAt = &until
			}
		}
		// Preserve the receipt for an expired bar so the refusal can be
		// explained from the original observation.
		if market := q.EntryMarket; market != nil && market.Validate() == nil {
			bars := make([]cycleMarketBar, 1, 1+len(market.Dependencies))
			bars[0] = cycleMarketBar{market.BarBegin, market.ObservedAt, market.IntervalMinutes}
			for _, dep := range market.Dependencies {
				bars = append(bars, cycleMarketBar{dep.BarBegin, dep.ObservedAt, dep.IntervalMinutes})
			}
			b.symbols[q.Ticker].MarketBars = bars
		}
	}
	return b
}

func cycleAIComponents(q Quote, active map[string]bool) []cycleAIComponent {
	names := [...]string{strategy.AIStrategyName, strategy.AIProgName, strategy.AI2StrategyName, strategy.AI2ProgName}
	rows := make([]cycleAIComponent, 0, len(names))
	for _, name := range names {
		row := cycleAIComponent{Name: name, Status: "not_configured"}
		if active[name] {
			row.Status = "not_evaluated"
		}
		if score, ok := q.StratsMap[name]; ok && fillNumber(score) {
			row.Status, row.Signal, row.Score = "evaluated", strategy.Hold, &score
			if q.StratsFired[name] {
				if score > 0 {
					row.Signal = strategy.Buy
				} else if score < 0 {
					row.Signal = strategy.Sell
				}
			}
			for _, issue := range q.ProviderIssues {
				if issue.Source == name {
					row.Status, row.Signal, row.Score, row.Issue = "unavailable", "", nil, issue.Detail
					break
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func safeDecisionScore(score float64) float64 {
	if !fillNumber(score) {
		return 0
	}
	return score
}

func (b *cycleDecisionBuilder) symbol(ticker string) *cycleSymbolDecision {
	symbol, ok := b.symbols[ticker]
	if !ok {
		symbol = &cycleSymbolDecision{Ticker: ticker, InputsIssue: "no_strategy_observation"}
		b.symbols[ticker] = symbol
	}
	return symbol
}

func (b *cycleDecisionBuilder) reject(ticker, direction, reason string) {
	symbol := b.symbol(ticker)
	symbol.Rejections = append(symbol.Rejections, cycleGateRefusal{Direction: direction, Reason: reason})
}

func (b *cycleDecisionBuilder) candidate(q *Quote, direction, gate string) {
	symbol := b.symbol(q.Ticker)
	switch direction {
	case "long":
		direction = "лонг"
	case "short":
		direction = "шорт"
	}
	if n := len(symbol.Rejections); n > 0 {
		last := &symbol.Rejections[n-1]
		if last.Direction == direction && last.Gate == "" {
			last.Gate = gate
			return
		}
	}
	refusal := cycleGateRefusal{Direction: direction, Gate: gate}
	if gate == "дедлайн" && !b.configuredEntryCutoff.IsZero() && !b.at.Before(b.configuredEntryCutoff) {
		refusal.Reason = "Окно новых входов закрылось в " + b.configuredEntryCutoff.Format("15:04") + " МСК"
	}
	symbol.Rejections = append(symbol.Rejections, refusal)
}

func (b *cycleDecisionBuilder) strategyActions(actions []Action, positions map[string]int) {
	for _, a := range actions {
		symbol := b.symbol(a.Ticker)
		symbol.StrategyActions = append(symbol.StrategyActions,
			cycleActionView{IsBuy: a.IsBuy, Shares: a.Shares, Entry: manualEntry(a, positions[a.Ticker]), Reason: a.Reason,
				EntryDecisionID: entryDecisionID(a.EntryDecision)})
	}
}

func (b *cycleDecisionBuilder) execution(a Action, held int, outcome string, limit *adaptiveOrderLimit) *cycleActionView {
	symbol := b.symbol(a.Ticker)
	symbol.Execution = append(symbol.Execution,
		cycleActionView{IsBuy: a.IsBuy, Shares: a.Shares, Entry: manualEntry(a, held), Reason: a.Reason, Outcome: outcome, AdaptiveLimit: limit,
			EntryDecisionID: entryDecisionID(a.EntryDecision)})
	return &symbol.Execution[len(symbol.Execution)-1]
}

func (b *cycleDecisionBuilder) confirmationEnded(ticker, kind, reason string, candidate *obsCandidate, need int, entryDeadline *time.Time) {
	if b == nil || candidate == nil || candidate.lastBar.IsZero() {
		return
	}
	symbol := b.symbol(ticker)
	if reason == "confirmation_entry_not_proposed" && symbol.InputsIssue == "" &&
		(kind == "enterLong" && symbol.AdjustedSignal == strategy.Sell || kind == "enterShort" && symbol.AdjustedSignal == strategy.Buy) {
		reason = "confirmation_signal_reversed"
	}
	symbol.ConfirmationEnds = append(symbol.ConfirmationEnds, cycleConfirmationEnd{
		Strategy: candidate.strategy, KindRu: obsKindRu[kind], Streak: candidate.streak, Need: need,
		LastBar: candidate.lastBar, Outcome: reason, EntryDeadline: entryDeadline,
	})
}

func (b *cycleDecisionBuilder) executionFailure(a Action, held int, err error, fallback string) {
	var limit *adaptiveOrderLimit
	if errors.As(err, &limit) {
		b.execution(a, held, "adaptive_cap_exceeded", limit)
		return
	}
	b.execution(a, held, cycleExecutionFailure(err, fallback), nil)
}

func cycleExecutionFailure(err error, fallback string) string {
	switch {
	case errors.Is(err, errEntryCandleOutsideConfirmedSession):
		return entrySourceOutsideConfirmedSession
	case errors.Is(err, errReductionVenueUnavailable):
		return "reduce_venue_unavailable"
	case errors.Is(err, errReductionReadUnavailable):
		return "reduce_read_unavailable"
	case errors.Is(err, errReductionOrderSettled):
		return "reduce_order_settled"
	case errors.Is(err, errReductionNotSent):
		return "reduce_not_sent"
	case errors.Is(err, errResearchForecastRelease):
		return "ai_entry_review_failed"
	case errors.Is(err, errAIEntryTargetCosts):
		return "ai_entry_target_costs"
	case errors.Is(err, errResearchBehaviorRelease):
		return "behavior_entry_review_failed"
	case errors.Is(err, errResearchExperienceRelease):
		return "experience_entry_review_failed"
	case errors.Is(err, errPortfolioSelectionChanged), errors.Is(err, errPortfolioProfileNotLoaded):
		return "portfolio_profile_restart_required"
	case errors.Is(err, errPortfolioEntryScope):
		return portfolioEntryScopeMismatch
	case errors.Is(err, errOpeningRangeProfile):
		return "orb_profile_or_session_unconfirmed"
	case errors.Is(err, errOpeningRangeAlreadySubmitted):
		return "orb_already_submitted"
	case errors.Is(err, errOpeningRangeNotSent):
		return "orb_not_sent"
	default:
		return fallback
	}
}

func (b *cycleDecisionBuilder) complete(at time.Time) *cycleDecisionReport {
	if b == nil {
		return nil
	}
	report := &cycleDecisionReport{At: b.at, CompletedAt: at, Symbols: make([]cycleSymbolDecision, 0, len(b.symbols)), PlanChecks: b.planChecks}
	for _, symbol := range b.symbols {
		report.Symbols = append(report.Symbols, *symbol)
	}
	sort.Slice(report.Symbols, func(i, j int) bool { return report.Symbols[i].Ticker < report.Symbols[j].Ticker })
	return report
}
