package main

import (
	"errors"
	"fmt"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/model"
	"tradertip/internal/portfoliorelease"
	"tradertip/internal/strategy"
)

const stalePortfolioProposal = "версия торгового профиля сменилась, требуется новое решение"

const (
	portfolioEntryScopeMismatch     = "portfolio_entry_scope_mismatch"
	portfolioCycleStrategyMismatch  = "portfolio_cycle_strategy_mismatch"
	portfolioCycleHistoryMismatch   = "portfolio_cycle_history_mismatch"
	portfolioCycleThresholdMismatch = "portfolio_cycle_threshold_mismatch"
	portfolioCycleUniverseMismatch  = "portfolio_cycle_universe_mismatch"
)

var errPortfolioSelectionChanged = errors.New("выбрана другая версия торгового профиля, перезапустите движок")
var errPortfolioProfileNotLoaded = errors.New("выбранный торговый профиль ещё не загружен, перезапустите движок с этим профилем")

type activePortfolioProfile struct {
	grant    *selectedPortfolioProfile
	strategy *strategy.Set
	pipeline executionprofile.Pipeline
	startup  *executionprofile.Definition
}

type portfolioRuntimeStatus struct {
	ID          string                                `json:"id"`
	Definition  string                                `json:"definitionID"`
	ExpiresAt   time.Time                             `json:"expiresAt"`
	Matches     bool                                  `json:"matches"`
	Issue       string                                `json:"issue,omitempty"`
	Performance portfoliorelease.PortfolioPerformance `json:"performance"`
}

type portfolioSelectionStatus struct {
	State       string `json:"state"`
	SelectionID string `json:"selectionID,omitempty"`
	Generation  uint64 `json:"generation,omitempty"`
	Selected    string `json:"selected,omitempty"`
	Previous    string `json:"previous,omitempty"`
}

func portfolioPipeline(stocks []Stock, interval, days int, buy, sell float64) executionprofile.Pipeline {
	universe := make([]string, len(stocks))
	for i, stock := range stocks {
		universe[i] = stock.Ticker
	}
	return executionprofile.Pipeline{IntervalMinutes: interval, HistoryDays: days, BuyBuffer: buy, SellBuffer: sell, Universe: universe}
}

func portfolioStocks(stocks []Stock, universe []string) ([]Stock, error) {
	byTicker := make(map[string]Stock, len(stocks))
	for _, stock := range stocks {
		byTicker[stock.Ticker] = stock
	}
	selected := make([]Stock, 0, len(universe))
	for _, ticker := range universe {
		stock, ok := byTicker[ticker]
		if !ok {
			return nil, fmt.Errorf("бумага %s из проверенного профиля отсутствует в рабочем списке", ticker)
		}
		selected = append(selected, stock)
	}
	return selected, nil
}

// Check the inputs passed to this cycle. Submission separately verifies the
// current signed profile and the market receipt for the individual action.
func (p *activePortfolioProfile) cycleEntryRestriction(ind any, stocks []Stock, interval, days int, buy, sell float64) string {
	if p == nil {
		return ""
	}
	set, ok := ind.(*strategy.Set)
	switch {
	case !ok || set == nil || set != p.strategy:
		return portfolioCycleStrategyMismatch
	case interval != p.pipeline.IntervalMinutes:
		return portfolioEntryScopeMismatch
	case days != p.pipeline.HistoryDays:
		return portfolioCycleHistoryMismatch
	case buy != p.pipeline.BuyBuffer || sell != p.pipeline.SellBuffer:
		return portfolioCycleThresholdMismatch
	case len(stocks) != len(p.pipeline.Universe):
		return portfolioCycleUniverseMismatch
	}
	for i, stock := range stocks {
		if stock.Ticker != p.pipeline.Universe[i] {
			return portfolioCycleUniverseMismatch
		}
	}
	return ""
}

func (e *Engine) bindPortfolioProfile(root string, grant *selectedPortfolioProfile, indicators *strategy.Set, pipeline executionprofile.Pipeline) error {
	if indicators != nil {
		orb, err := strategy.OpeningRangeSelection(indicators.Names())
		if err != nil {
			return err
		}
		if orb != "" && (grant == nil || pipeline.IntervalMinutes != 1 || e.execLayerEnabled()) {
			return errOpeningRangeProfile
		}
	}
	if grant == nil {
		if executionEnvironment(e.br) == "SANDBOX" {
			e.portfolioRoot = root
		}
		return nil
	}
	at := time.Now()
	if !at.Before(grant.Review().ExpiresAt) && !grant.RecoveryOnly() {
		restricted := *grant
		restricted.PortfolioGrant = grant.ForRecovery()
		grant = &restricted
	}
	e.portfolioRoot = grant.root
	profile := &activePortfolioProfile{grant: grant, strategy: indicators, pipeline: pipeline}
	e.portfolioProfile = profile
	if grant.RecoveryOnly() {
		// Cached model and policy snapshots may expire while the process is
		// down. Recovery still needs the exact selected account and package.
		if err := e.checkPortfolioSelection(); err != nil {
			return err
		}
		return e.checkPortfolioAccount(profile)
	}
	definition, err := e.verifiedPortfolioDefinition(at)
	profile.startup = definition
	return err
}

func (p *activePortfolioProfile) matchesExperience(definition *executionprofile.Definition, snapshot model.SnapshotInfo, at time.Time) bool {
	if p == nil || !snapshot.Usable || snapshot.LatestOutcomeAt.IsZero() || at.Before(snapshot.LatestOutcomeAt) {
		return false
	}
	return snapshot.ID == definition.ExperienceModel().ID && !snapshot.LatestOutcomeAt.After(p.grant.Review().DevelopmentEnd)
}

func (e *Engine) portfolioSelectionID() string {
	if e.portfolioProfile == nil {
		return ""
	}
	return e.portfolioProfile.grant.selectionID
}

func (e *Engine) checkPortfolioSelection() error {
	if e.portfolioRoot == "" {
		return nil
	}
	current, err := readPortfolioSelection(e.portfolioRoot)
	if e.portfolioProfile == nil {
		if err != nil {
			return fmt.Errorf("не удалось подтвердить выбор торгового профиля: %w", err)
		}
		if current.Active != "" {
			return errPortfolioProfileNotLoaded
		}
		return nil
	}
	return checkPortfolioSelectionHead(current, err, e.portfolioProfile.grant.selectionID)
}

func checkPortfolioSelectionHead(current portfolioSelection, err error, expected string) error {
	if err != nil {
		return fmt.Errorf("не удалось подтвердить выбор торгового профиля: %w", err)
	}
	if current.Active == "" {
		return fmt.Errorf("запись выбора торгового профиля отсутствует")
	}
	if current.id() != expected {
		return errPortfolioSelectionChanged
	}
	return nil
}

func (e *Engine) checkPortfolioAccount(profile *activePortfolioProfile) error {
	identity, ok := e.br.(interface {
		Live() bool
		SelectedAccountID() string
	})
	if !ok || identity.Live() || portfoliorelease.PortfolioAccountID(identity.SelectedAccountID()) != profile.grant.Review().AccountSHA256 {
		return fmt.Errorf("выбранный счёт песочницы не совпадает с допуском профиля")
	}
	return nil
}

// The chosen and loaded versions must refer to the same read of the selection
// file. An identical package selected again still requires a new generation.
func (e *Engine) observePortfolioProfile(root string, def *executionprofile.Definition, at time.Time) (portfolioSelectionStatus, *portfolioRuntimeStatus) {
	var profile *activePortfolioProfile
	if e != nil {
		profile = e.portfolioProfile
		if e.portfolioRoot != "" {
			root = e.portfolioRoot
		}
	}
	selection := portfolioSelectionStatus{State: "unavailable"}
	if root == "" {
		return selection, nil
	}
	head, readErr := readPortfolioSelection(root)
	if readErr == nil {
		selection.SelectionID, selection.Generation = head.id(), head.Generation
		selection.Selected, selection.Previous = head.Active, head.Previous
	}
	if profile == nil {
		if readErr == nil {
			selection.State = "unselected"
			if head.Active != "" {
				selection.State = "startup_required"
			}
		}
		return selection, nil
	}
	review := profile.grant.Review()
	s := &portfolioRuntimeStatus{ID: profile.grant.ID(), Definition: review.DefinitionSHA256, ExpiresAt: review.ExpiresAt, Performance: profile.grant.Performance()}
	if readErr == nil {
		selection.State = "verification_failed"
	}
	err := checkPortfolioSelectionHead(head, readErr, profile.grant.selectionID)
	if err == nil {
		err = e.checkPortfolioAccount(profile)
	} else if errors.Is(err, errPortfolioSelectionChanged) {
		selection.State = "restart_required"
	}
	if err == nil {
		err = profile.grant.CheckDefinition(def, at)
		if profile.grant.RecoveryOnly() {
			selection.State = "recovery_only"
		}
	}
	if err != nil {
		s.Issue = err.Error()
	} else {
		s.Matches = true
		selection.State = "active"
	}
	return selection, s
}

// Called only for an increase in exposure, including manual confirmation.
// Pinned startup parameters are insufficient if a model, tuning layer,
// strategy definition or effective owner risk input later differs.
func (e *Engine) checkPortfolioProfile(at time.Time) error {
	_, err := e.verifiedPortfolioDefinition(at)
	return err
}

func (e *Engine) verifiedPortfolioDefinition(at time.Time) (*executionprofile.Definition, error) {
	if err := e.checkPortfolioSelection(); err != nil {
		return nil, err
	}
	profile := e.portfolioProfile
	if profile == nil {
		return nil, nil
	}
	if err := e.checkPortfolioAccount(profile); err != nil {
		return nil, err
	}
	if err := profile.grant.CheckApproval(at); err != nil {
		return nil, err
	}
	source, err := e.captureProfileComponentsAt(at)
	if err != nil {
		return nil, fmt.Errorf("параметры движка не подтверждены: %w", err)
	}
	indicators, err := profile.strategy.SnapshotDefinition()
	if err != nil {
		return nil, fmt.Errorf("состав стратегий не подтверждён: %w", err)
	}
	definition, err := executionprofile.CaptureDefinition(source, indicators, profile.pipeline)
	if err != nil {
		return nil, fmt.Errorf("полный профиль движка не подтверждён: %w", err)
	}
	if err := profile.grant.CheckDefinition(definition, at); err != nil {
		return nil, err
	}
	return definition, nil
}
