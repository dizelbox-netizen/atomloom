package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/openingrange"
	"tradertip/internal/portfoliorelease"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

const (
	orbReviewSchema     = "orbcf1-sandbox-review-candidate-v1"
	orbReviewProtocol   = "5189b02f2853f05b9342701d63f1d08e1b76fa8ab61b62b64c087d11c73f81c9"
	orbReviewMaxBytes   = 32 << 10
	orbReviewExitMinute = 17 * 60
)

var (
	orbReviewDevelopmentEnd   = time.Date(2026, 12, 26, 0, 0, 0, 0, risk.MSK)
	orbReviewIndependentFrom  = time.Date(2027, 1, 11, 0, 0, 0, 0, risk.MSK)
	orbReviewIndependentUntil = time.Date(2027, 1, 23, 0, 0, 0, 0, risk.MSK)
	orbReviewUniverse         = []string{"SBER", "GAZP", "LKOH"}
)

type orbReviewCandidate struct {
	Schema                string    `json:"schema"`
	ProtocolSHA256        string    `json:"protocolSHA256"`
	SelectionSHA256       string    `json:"selectionSHA256"`
	EvaluationSHA256      string    `json:"evaluationSHA256"`
	Selected              string    `json:"selected"`
	Universe              []string  `json:"universe"`
	SealedAt              time.Time `json:"sealedAt"`
	DevelopmentTapeSHA256 string    `json:"developmentTapeSHA256"`
	IndependentTapeSHA256 string    `json:"independentTapeSHA256"`
	IndependentFrom       time.Time `json:"independentFrom"`
	IndependentUntil      time.Time `json:"independentUntil"`
	InitialRub            float64   `json:"initialRub"`
	NetRub                float64   `json:"netRub"`
	FixedSmallNetRub      *float64  `json:"fixedSmallNetRub"`
	AnnualizedNetReturn   float64   `json:"annualizedNetReturn"`
	MaxDrawdown           *float64  `json:"maxDrawdown"`
	ProfitFactor          *float64  `json:"profitFactor"`
	ProfitFactorState     string    `json:"profitFactorState"`
	CompletedTrades       int       `json:"completedTrades"`
	ExecutionAuthorized   *bool     `json:"executionAuthorized"`
	LiveApproved          *bool     `json:"liveApproved"`
	ValidatedOOS          *bool     `json:"validatedOOS"`
}

func (c orbReviewCandidate) evidenceIDs() []string {
	return []string{c.SelectionSHA256, c.EvaluationSHA256, c.DevelopmentTapeSHA256, c.IndependentTapeSHA256}
}

func decodeORBReviewCandidate(raw []byte, at time.Time) (orbReviewCandidate, error) {
	var c orbReviewCandidate
	if len(raw) == 0 || len(raw) > orbReviewMaxBytes || decodeOptimizerRun(raw, &c) != nil ||
		c.Schema != orbReviewSchema || c.ProtocolSHA256 != orbReviewProtocol || !strategy.IsOpeningRange(c.Selected) ||
		!slices.Equal(c.Universe, orbReviewUniverse) || c.SealedAt.Before(orbReviewDevelopmentEnd) ||
		!c.SealedAt.Before(orbReviewIndependentFrom) || !c.IndependentFrom.Equal(orbReviewIndependentFrom) ||
		!c.IndependentUntil.Equal(orbReviewIndependentUntil) || at.Before(c.IndependentUntil) {
		return c, fmt.Errorf("кандидат ORB не соответствует зарегистрированному периоду и выбору")
	}
	for _, value := range []*bool{c.ExecutionAuthorized, c.LiveApproved, c.ValidatedOOS} {
		if value == nil || *value {
			return c, fmt.Errorf("результат ORB должен относиться к исследовательскому расчёту")
		}
	}
	ids := c.evidenceIDs()
	slices.Sort(ids)
	for _, id := range ids {
		if !decisionValidHash(id) {
			return c, fmt.Errorf("не подтверждён идентификатор исходных данных кандидата ORB")
		}
	}
	if len(slices.Compact(ids)) != len(ids) {
		return c, fmt.Errorf("квитанции подбора и проверки ORB должны различаться")
	}
	profitFactorOK := c.ProfitFactorState == "no_losses" && c.ProfitFactor == nil ||
		c.ProfitFactorState == "finite" && c.ProfitFactor != nil && *c.ProfitFactor >= 1.1
	annualized := 0.0
	if c.InitialRub == 1_000_000 && c.NetRub > 0 {
		annualized = math.Expm1(math.Log1p(c.NetRub/c.InitialRub) * 252 / 10)
	}
	if c.CompletedTrades < 15 || c.NetRub <= 0 || c.InitialRub != 1_000_000 || c.FixedSmallNetRub == nil ||
		c.MaxDrawdown == nil || *c.MaxDrawdown < 0 || *c.MaxDrawdown > 0.10 || !profitFactorOK ||
		math.IsInf(annualized, 0) || math.Abs(c.AnnualizedNetReturn-annualized) > 1e-8*math.Max(1, annualized) {
		return c, fmt.Errorf("кандидат ORB не прошёл зарегистрированные условия финансовой проверки")
	}
	return c, nil
}

func orbReviewCandidatePath(root, id string) (string, error) {
	if !decisionValidHash(id) {
		return "", fmt.Errorf("неверный идентификатор кандидата ORB")
	}
	return optimizerPath(root, filepath.Join("orb-review-candidates", id+".json"))
}

func registerORBReviewCandidate(root string, raw []byte, at time.Time) (string, error) {
	if _, err := decodeORBReviewCandidate(raw, at); err != nil {
		return "", err
	}
	id := researchstore.Hash(raw)
	path, err := orbReviewCandidatePath(root, id)
	if err != nil {
		return "", err
	}
	if err := researchstore.WriteNew(path, raw); err != nil {
		existing, readErr := researchstore.ReadFile(path, orbReviewMaxBytes)
		if readErr != nil || !bytes.Equal(existing, raw) {
			return "", err
		}
	}
	return id, nil
}

func readORBReviewCandidate(root, id string, at time.Time) (orbReviewCandidate, error) {
	path, err := orbReviewCandidatePath(root, id)
	if err != nil {
		return orbReviewCandidate{}, err
	}
	raw, err := researchstore.ReadFile(path, orbReviewMaxBytes)
	if err != nil {
		return orbReviewCandidate{}, fmt.Errorf("требуется зарегистрированный результат независимой проверки ORB: %w", err)
	}
	if researchstore.Hash(raw) != id {
		return orbReviewCandidate{}, fmt.Errorf("зарегистрированный результат независимой проверки ORB изменился")
	}
	return decodeORBReviewCandidate(raw, at)
}

func orbReviewLimits(positions int) optimizerSandboxLimits {
	return optimizerSandboxLimits{
		OrderCapitalShare: .005, PositionCapitalShare: .05, RiskPerTrade: .008, DailyLoss: .02, MaxDrawdown: .10,
		MinOrderRub: 1000, TurnoverShare: .10, MaxPositions: positions, EntriesPerDay: 8, MaxDailyLosingCloses: 8,
		UseVolStop: true, AdaptiveStreak: 2, AdaptiveScale: .02, AdaptiveBlockWR: .30, AdaptiveMinTrades: 7,
		AdaptiveTrialScore: .8, AdaptiveTrialSize: .25,
		Cost: execution.CostModel{CommissionPct: .0005, SpreadPct: .0005, SlippagePct: .0005},
	}
}

func orbReviewPresetFlags(selected string) map[string]string {
	rule := openingrange.DefaultConfig()
	exitLead := strconv.Itoa(intraday.DefaultCloseMinutes - orbReviewExitMinute)
	return map[string]string{
		"strategy": selected, "interval": "1",
		"exec-confirm": "0", "exec-hold": "0s", "intraday": "true",
		"no-entry-first":        strconv.Itoa(rule.EntryStartMinute - rule.SessionStartMinute),
		"last-entry":            strconv.Itoa(rule.LastEntryMinute),
		intradayEntryCutoffFlag: strconv.Itoa(intraday.DefaultCloseMinutes - rule.LastEntryMinute),
		intradayProfitExitFlag:  exitLead, intradayHardExitFlag: exitLead,
	}
}

func describeORBPortfolioCandidate(root, id string, at time.Time, out io.Writer) error {
	candidate, err := readORBReviewCandidate(root, id, at)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		ProposalID        string                 `json:"proposalID"`
		Source            string                 `json:"source"`
		Status            string                 `json:"status"`
		MinDevelopmentEnd time.Time              `json:"minDevelopmentEnd"`
		Candidate         orbReviewCandidate     `json:"candidate"`
		PresetDraft       profileSpec            `json:"presetDraft"`
		SandboxLimits     optimizerSandboxLimits `json:"sandboxLimits"`
	}{
		ProposalID: id, Source: "orb-research", Status: "independent_broker_evaluation_required",
		MinDevelopmentEnd: candidate.SealedAt, Candidate: candidate,
		PresetDraft:   profileSpec{Name: "orb-candidate", Description: "Вариант ORB для отдельной проверки Sandbox", Flags: orbReviewPresetFlags(candidate.Selected)},
		SandboxLimits: orbReviewLimits(len(candidate.Universe)),
	})
}

func (s portfolioReleaseStore) checkORBReview(grant *portfoliorelease.PortfolioGrant, at time.Time) error {
	selected, err := strategy.OpeningRangeSelection(grant.TechnicalStrategies())
	if err != nil || selected == "" {
		return err
	}
	return s.verifyORBApproval(grant, selected, at)
}

func (s portfolioReleaseStore) verifyORBApproval(grant *portfoliorelease.PortfolioGrant, selected string, at time.Time) error {
	review := grant.Review()
	candidate, err := readORBReviewCandidate(s.root, review.ProposalID, at)
	if err != nil {
		return err
	}
	if candidate.Selected != selected || !slices.Equal(candidate.Universe, grant.Universe()) ||
		review.InitialEquity != candidate.InitialRub || review.DevelopmentEnd.Before(candidate.SealedAt) {
		return fmt.Errorf("вариант ORB, список акций, капитал или дата денежной проверки отличаются от кандидата")
	}
	for _, id := range append([]string{review.DataSHA256, review.MarketTapeSHA256}, grant.LedgerSourceSHA256()...) {
		if slices.Contains(candidate.evidenceIDs(), id) {
			return fmt.Errorf("денежная проверка ORB повторно использует данные исследования")
		}
	}
	preset, err := decodePortfolioPreset(grant.Preset())
	if err != nil || preset.Flags["strategy"] != selected || preset.Flags["interval"] != "1" {
		return fmt.Errorf("стартовый пресет должен выбрать зарегистрированный вариант ORB и интервал M1")
	}
	required := orbReviewPresetFlags(selected)
	names := make([]string, 0, len(required))
	for name := range required {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if _, ok := preset.Flags[name]; !ok {
			return fmt.Errorf("в стартовом пресете ORB отсутствует --%s", name)
		}
	}
	if err := grant.CheckCandidateFlags(required); err != nil {
		return err
	}
	config, adaptive := grant.ReviewedInputs()
	var schedule struct {
		Intraday intraday.Config `json:"intraday"`
	}
	if err := json.Unmarshal(config, &schedule); err != nil || len(schedule.Intraday.HoldOvernight) != 0 {
		return fmt.Errorf("профиль ORB должен закрывать позиции в течение торгового дня")
	}
	actual, err := reviewedOptimizerSandboxLimits(config, adaptive)
	if err != nil {
		return err
	}
	expected := orbReviewLimits(len(candidate.Universe))
	expected.LossRecoverPct = actual.LossRecoverPct // Kept in the signed broker profile.
	if actual != expected {
		return fmt.Errorf("издержки, лимиты риска или правила размера профиля отличаются от зарегистрированного протокола ORB")
	}
	return nil
}
