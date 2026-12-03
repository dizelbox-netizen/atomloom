package main

import (
	"errors"
	"fmt"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/executionprofile"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

var (
	errPortfolioEntryScope       = errors.New("вход не совпадает с проверенным торговым профилем")
	errOpeningRangeProfile       = errors.New("для входа ORB требуется сигнал выбранного профиля и подтверждённая сессия")
	errResearchForecastRelease   = errors.New("research forecast cannot authorize entry: independent full-profile release is not available")
	errResearchBehaviorRelease   = errors.New("research behavior rules cannot authorize entry: independent full-profile release is not available")
	errResearchExperienceRelease = errors.New("research experience model cannot authorize entry: independent full-profile release is not available")
)

func (e *Engine) checkEntryRelease(at time.Time, a Action) error {
	definition, err := e.verifiedPortfolioDefinition(at)
	if err != nil {
		return err
	}
	var orb string
	if definition != nil {
		orb, err = strategy.OpeningRangeSelection(definition.TechnicalOnly())
		if err != nil {
			return err
		}
	}
	decision := a.EntryDecision
	if orb != "" || (decision != nil && strategy.IsOpeningRange(decision.Strategy)) {
		if orb == "" || decision == nil || decision.Strategy != orb || !a.IsBuy || a.Short ||
			!e.sessionSchedule.openingRangePhaseAllowed(a.Ticker, decision.Market, at) {
			return errOpeningRangeProfile
		}
	}
	if definition != nil {
		interval := e.portfolioProfile.pipeline.IntervalMinutes
		if decision := a.EntryDecision; decision != nil {
			if decision.Ticker != a.Ticker || decision.Buy != a.IsBuy {
				return fmt.Errorf("%w: бумага или направление отличаются от исходного сигнала", errPortfolioEntryScope)
			}
			if decision.Market != nil {
				interval = decision.Market.IntervalMinutes
			}
		}
		if !definition.UsesMarket(a.Ticker, interval) {
			return fmt.Errorf("%w: бумага или интервал свечей вне допуска", errPortfolioEntryScope)
		}
	}
	if err := e.checkResearchRelease(at, a, definition); err != nil {
		return err
	}
	if _, backed := e.br.(broker.AccountSnapshotter); backed && a.EntryDecision != nil && a.EntryDecision.ExperienceModelID != "" {
		d := a.EntryDecision
		e.mu.Lock()
		_, observed := e.experienceDecisions[d.ID]
		e.mu.Unlock()
		if !observed || d.Ticker != a.Ticker || d.Buy != a.IsBuy || d.ValidateFreshness(at, true) != nil {
			return fmt.Errorf("%w: original decision from the current cycle is missing or expired", errResearchExperienceRelease)
		}
		if !definition.UsesMarket(a.Ticker, d.Market.IntervalMinutes) {
			return fmt.Errorf("%w: ticker or interval outside the reviewed profile", errResearchExperienceRelease)
		}
	}
	return nil
}

// The behavior rule must agree with both the signed Sandbox parameters and the
// current context consumed by the action. The experience result must refer to
// the frozen model in that same profile. AI signals are checked against both
// the original provider reads and the current verified profile.
func (e *Engine) checkResearchRelease(at time.Time, a Action, definition *executionprofile.Definition) error {
	if _, accountBacked := e.br.(broker.AccountSnapshotter); accountBacked {
		e.mu.Lock()
		covered := e.behCovered[a.Ticker]
		e.mu.Unlock()
		var evidence *trades.EntryBehavior
		if a.EntryDecision != nil {
			evidence = a.EntryDecision.Behavior
		}
		if covered || evidence != nil {
			if definition == nil {
				return errResearchBehaviorRelease
			}
			if err := definition.CheckBehaviorEvidence(a.Ticker, evidence, at); err != nil {
				return err
			}
			if err := e.checkBehaviorEntry(a, at); err != nil {
				return err
			}
		}
		e.modelMu.RLock()
		configured, snapshot := e.modelConfigured, e.modelSnapshot
		e.modelMu.RUnlock()
		var consumedModelID string
		if a.EntryDecision != nil {
			consumedModelID = a.EntryDecision.ExperienceModelID
		}
		if configured || consumedModelID != "" {
			info := snapshot.Info()
			if consumedModelID != info.ID || !e.portfolioProfile.matchesExperience(definition, info, at) {
				return errResearchExperienceRelease
			}
		}
		return e.checkEntryAI(at, a, definition)
	}
	return nil
}
