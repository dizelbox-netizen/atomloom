package main

import (
	"encoding/json"
	"math"
	"path/filepath"
	"time"

	"tradertip/internal/openingrange"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

const orbEvaluationPath = "research/orb-confirmation-sandbox-2026-11-27/evaluation"

var orbDevelopmentCandidates = append(openingrange.Names(), "CASH")

type orbEvaluationScope struct {
	ProtocolSHA256      string `json:"protocolSHA256"`
	ExecutionAuthorized *bool  `json:"executionAuthorized"`
	LiveApproved        *bool  `json:"liveApproved"`
	ValidatedOOS        *bool  `json:"validatedOOS"`
}

func (s orbEvaluationScope) valid() bool {
	return s.ProtocolSHA256 == orbReviewProtocol && s.ExecutionAuthorized != nil && !*s.ExecutionAuthorized &&
		s.LiveApproved != nil && !*s.LiveApproved && s.ValidatedOOS != nil && !*s.ValidatedOOS
}

type orbEvaluationPeriod struct {
	Date   string   `json:"date,omitempty"`
	Month  string   `json:"month,omitempty"`
	NetRub *float64 `json:"netRub"`
}

type orbEvaluationMetrics struct {
	Status              string               `json:"status"`
	Sessions            int                  `json:"sessions"`
	InitialRub          float64              `json:"initialRub"`
	NetRub              *float64             `json:"netRub"`
	AnnualizedNetReturn *float64             `json:"annualizedNetReturn"`
	MaxDrawdown         *float64             `json:"maxDrawdown"`
	CompletedTrades     *int                 `json:"completedTrades"`
	ProfitFactor        *float64             `json:"profitFactor"`
	ProfitFactorState   string               `json:"profitFactorState"`
	WorstSession        *orbEvaluationPeriod `json:"worstSession,omitempty"`
	WorstMonth          *orbEvaluationPeriod `json:"worstMonth,omitempty"`
}

type orbEvaluationResult struct {
	Candidate    string               `json:"candidate"`
	ResultSHA256 string               `json:"resultSHA256"`
	Metrics      orbEvaluationMetrics `json:"metrics"`
	Rejections   []string             `json:"rejections"`
}

type orbEvaluationView struct {
	Status             string                `json:"status"`
	Phase              string                `json:"phase,omitempty"`
	ObservedAt         *time.Time            `json:"observedAt,omitempty"`
	Stale              bool                  `json:"stale"`
	Selected           string                `json:"selected,omitempty"`
	Completed          *int                  `json:"completed,omitempty"`
	DevelopmentFrom    string                `json:"developmentFrom"`
	DevelopmentThrough string                `json:"developmentThrough"`
	IndependentFrom    string                `json:"independentFrom"`
	IndependentThrough string                `json:"independentThrough"`
	PassesScreen       *bool                 `json:"passesScreen,omitempty"`
	DevelopmentResults []orbEvaluationResult `json:"developmentResults,omitempty"`
	Results            []orbEvaluationResult `json:"results,omitempty"`
}

type orbEvaluationRules struct {
	dates     pqDateRange
	sessions  int
	minTrades int
}

func readORBEvaluationView(root string, at time.Time) orbEvaluationView {
	window := pqORBCurrentWindow.ranges
	view := orbEvaluationView{Status: "UNAVAILABLE", DevelopmentFrom: window[0].first, DevelopmentThrough: window[0].last,
		IndependentFrom: window[1].first, IndependentThrough: window[1].last}
	var status struct {
		orbEvaluationScope
		Schema     string    `json:"schema"`
		Status     string    `json:"status"`
		Phase      string    `json:"phase"`
		Selected   string    `json:"selected"`
		ObservedAt time.Time `json:"observedAt"`
		Completed  *int      `json:"completed"`
		Reason     string    `json:"reason"`
	}
	dir := filepath.Join(root, orbEvaluationPath)
	raw, err := researchstore.ReadFile(filepath.Join(dir, "status.json"), 8<<10)
	if err != nil {
		return view
	}
	view.Status = "INVALID_REPORT"
	if decodeOptimizerRun(raw, &status) != nil || status.Schema != "orbcf1-sandbox-evaluation-status-v1" ||
		!status.valid() || status.ObservedAt.IsZero() || status.ObservedAt.After(at) ||
		(status.Selected != "" && status.Selected != "CASH" && !strategy.IsOpeningRange(status.Selected)) ||
		(status.Phase != "" && status.Phase != "development" && status.Phase != "independent") ||
		(status.Completed != nil && (*status.Completed < 0 || *status.Completed > 4)) {
		return view
	}
	needsSelection := false
	switch status.Status {
	case "DEVELOPMENT_REJECTED":
		if status.ObservedAt.Before(orbReviewDevelopmentEnd) || status.Selected != "CASH" ||
			status.Completed == nil || *status.Completed != len(orbDevelopmentCandidates) {
			return view
		}
		needsSelection = true
	case "WAITING_FOR_INDEPENDENT_DATES", "EVALUATING_INDEPENDENT":
		if status.ObservedAt.Before(orbReviewDevelopmentEnd) || !strategy.IsOpeningRange(status.Selected) {
			return view
		}
		needsSelection = true
	case "WAITING_FOR_DEVELOPMENT_DATES", "EVALUATING_DEVELOPMENT", "SELECTION_WINDOW_MISSED",
		"WAITING_FOR_CAPTURE", "INPUT_REVIEW_REQUIRED", "EVALUATION_REVIEW_REQUIRED":
	case "INDEPENDENT_EVALUATION_COMPLETE":
		if status.ObservedAt.Before(orbReviewIndependentUntil) || !strategy.IsOpeningRange(status.Selected) ||
			status.Completed == nil || *status.Completed != 3 {
			return view
		}
		needsSelection = true
	default:
		return view
	}
	if needsSelection {
		rules := orbEvaluationRules{dates: window[0], sessions: 20, minTrades: 30}
		development, selectionID := readORBDevelopmentResults(dir, status.Selected, at, rules)
		if development == nil {
			return view
		}
		if status.Status == "INDEPENDENT_EVALUATION_COMPLETE" {
			rules := orbEvaluationRules{dates: window[1], sessions: 10, minTrades: 15}
			view.Results, view.PassesScreen = readORBEvaluationResults(dir, status.Selected, selectionID, rules)
			if view.PassesScreen == nil {
				return view
			}
		}
		view.DevelopmentResults = development
	}
	view.Status, view.Phase, view.Selected, view.Completed = status.Status, status.Phase, status.Selected, status.Completed
	view.ObservedAt = &status.ObservedAt
	view.Stale = at.Sub(status.ObservedAt) > pqStaleSeconds*time.Second
	return view
}

func readORBEvaluationFile(dir, name string, target any) ([]byte, bool) {
	raw, err := researchstore.ReadFile(filepath.Join(dir, name), 64<<10)
	return raw, err == nil && strictjson.Check(raw) == nil && json.Unmarshal(raw, target) == nil
}

func readORBDevelopmentResults(dir, selected string, now time.Time, rules orbEvaluationRules) ([]orbEvaluationResult, string) {
	var selection struct {
		orbEvaluationScope
		DevelopmentPlanSHA256 string                `json:"developmentPlanSHA256"`
		Selected              string                `json:"selected"`
		SealedAt              time.Time             `json:"sealedAt"`
		Development           []orbEvaluationResult `json:"development"`
	}
	raw, ok := readORBEvaluationFile(dir, "selection.json", &selection)
	if !ok || !selection.valid() || selection.Selected != selected ||
		!decisionValidHash(selection.DevelopmentPlanSHA256) || selection.SealedAt.Before(orbReviewDevelopmentEnd) ||
		!selection.SealedAt.Before(orbReviewIndependentFrom) || selection.SealedAt.After(now) ||
		len(selection.Development) != len(orbDevelopmentCandidates) {
		return nil, ""
	}
	var best *orbEvaluationResult
	for i, candidate := range orbDevelopmentCandidates {
		row := &selection.Development[i]
		if !rules.validResult(*row, candidate) {
			return nil, ""
		}
		if candidate == "CASH" || len(row.Rejections) != 0 {
			continue
		}
		if best == nil || *row.Metrics.NetRub > *best.Metrics.NetRub ||
			*row.Metrics.NetRub == *best.Metrics.NetRub && *row.Metrics.CompletedTrades < *best.Metrics.CompletedTrades {
			best = row
		}
	}
	winner := "CASH"
	if best != nil {
		winner = best.Candidate
	}
	if winner != selected {
		return nil, ""
	}
	return selection.Development, researchstore.Hash(raw)
}

func readORBEvaluationResults(dir, selected, selectionID string, rules orbEvaluationRules) ([]orbEvaluationResult, *bool) {
	var report struct {
		orbEvaluationScope
		IndependentPlanSHA256 string                `json:"independentPlanSHA256"`
		SelectionSHA256       string                `json:"selectionSHA256"`
		Selected              string                `json:"selected"`
		Independent           []orbEvaluationResult `json:"independent"`
		Summary               struct {
			PassesIndependentScreen *bool `json:"passesIndependentScreen"`
		} `json:"summary"`
	}
	if _, ok := readORBEvaluationFile(dir, "evaluation.json", &report); !ok || !report.valid() ||
		report.Selected != selected || report.SelectionSHA256 != selectionID ||
		!decisionValidHash(report.IndependentPlanSHA256) || len(report.Independent) != 3 || report.Summary.PassesIndependentScreen == nil {
		return nil, nil
	}
	for i, name := range []string{selected, "ORB_FIXED_2_PERCENT", "CASH"} {
		if !rules.validResult(report.Independent[i], name) {
			return nil, nil
		}
	}
	if *report.Summary.PassesIndependentScreen != (len(report.Independent[0].Rejections) == 0) {
		return nil, nil
	}
	return report.Independent, report.Summary.PassesIndependentScreen
}

func (rules orbEvaluationRules) validResult(row orbEvaluationResult, candidate string) bool {
	m := row.Metrics
	if row.Candidate != candidate || !decisionValidHash(row.ResultSHA256) || row.Rejections == nil ||
		m.InitialRub != 1_000_000 || m.Sessions != rules.sessions || m.CompletedTrades == nil || *m.CompletedTrades < 0 {
		return false
	}
	switch m.Status {
	case "UNSETTLED_PORTFOLIO", "CARRIED_OVER_SESSION":
		return candidate != "CASH" && len(row.Rejections) > 0 &&
			m.NetRub == nil && m.AnnualizedNetReturn == nil && m.WorstSession == nil && m.WorstMonth == nil
	case "SETTLED":
		if !rules.validSettlement(m) {
			return false
		}
		if candidate == "CASH" {
			return len(row.Rejections) == 0 && *m.NetRub == 0 && *m.CompletedTrades == 0 && *m.MaxDrawdown == 0 &&
				*m.WorstSession.NetRub == 0 && *m.WorstMonth.NetRub == 0
		}
		factorPassed := m.ProfitFactorState == "no_losses" || m.ProfitFactor != nil && *m.ProfitFactor >= 1.1
		passed := *m.NetRub > 0 && *m.CompletedTrades >= rules.minTrades && *m.MaxDrawdown <= .1 && factorPassed
		return passed == (len(row.Rejections) == 0)
	default:
		return false
	}
}

func (rules orbEvaluationRules) validSettlement(m orbEvaluationMetrics) bool {
	if m.NetRub == nil || *m.NetRub <= -m.InitialRub || m.AnnualizedNetReturn == nil ||
		m.MaxDrawdown == nil || *m.MaxDrawdown < 0 || *m.MaxDrawdown > 1 ||
		m.WorstSession == nil || m.WorstSession.NetRub == nil || m.WorstMonth == nil || m.WorstMonth.NetRub == nil {
		return false
	}
	annualized := math.Expm1(math.Log1p(*m.NetRub/m.InitialRub) * 252 / float64(rules.sessions))
	if !fillNumber(annualized) || math.Abs(annualized-*m.AnnualizedNetReturn) > 1e-9*math.Max(1, math.Abs(annualized)) {
		return false
	}
	date := m.WorstSession.Date
	tradingDay, err := time.Parse(time.DateOnly, date)
	if err != nil || date < rules.dates.first || date > rules.dates.last || tradingDay.Weekday() == time.Saturday || tradingDay.Weekday() == time.Sunday {
		return false
	}
	month := m.WorstMonth.Month
	_, err = time.Parse("2006-01", month)
	if err != nil || month < rules.dates.first[:7] || month > rules.dates.last[:7] {
		return false
	}
	switch m.ProfitFactorState {
	case "finite":
		return *m.CompletedTrades > 0 && m.ProfitFactor != nil && *m.ProfitFactor >= 0
	case "no_losses", "no_nonzero_outcomes":
		return *m.CompletedTrades > 0 && m.ProfitFactor == nil
	case "no_closed_trades":
		return *m.CompletedTrades == 0 && m.ProfitFactor == nil
	}
	return false
}
