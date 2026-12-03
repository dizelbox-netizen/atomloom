package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tradertip/internal/researchstore"
)

const (
	rejectedLearningLookbackDays = 45
	rejectedLearningTrainingDays = 5
	rejectedLearningTrainingMin  = 20
	rejectedLearningTestDays     = 5
	rejectedLearningTestMin      = 12
)

// Each M5 window contributes at most one independent scenario, including
// across process restarts and decision-journal rotations.
type rejectedEntryLearning struct {
	mu     sync.Mutex
	dir    string
	rows   map[int64]rejectedBookOutcome
	failed bool
}

type rejectedLearningMetrics struct {
	Days              int     `json:"days"`
	PositiveDays      int     `json:"positiveDays"`
	Closed            int     `json:"closed"`
	Positive          int     `json:"positive"`
	Negative          int     `json:"negative"`
	NoEntry           int     `json:"noEntry"`
	Unresolved        int     `json:"unresolved"`
	UnverifiedReplays int     `json:"unverifiedReplays"`
	GainRub           float64 `json:"gainRub"`
	LossRub           float64 `json:"lossRub"`
	NetRub            float64 `json:"netRub"`
}

type rejectedLearningStatus struct {
	Status             string                  `json:"status"`
	Samples            int                     `json:"samples"`
	Closed             int                     `json:"closed"`
	TrainingDays       int                     `json:"trainingDays"`
	TrainingClosures   int                     `json:"trainingClosures"`
	TrainingUnverified int                     `json:"trainingUnverifiedReplays"`
	RequiredTrainDays  int                     `json:"requiredTrainingDays"`
	RequiredTrain      int                     `json:"requiredTrainingClosures"`
	RequiredTest       int                     `json:"requiredTestClosures"`
	RequiredTestDays   int                     `json:"requiredTestDays"`
	Candidate          string                  `json:"candidate,omitempty"`
	Observed           rejectedLearningMetrics `json:"observed"`
	Test               rejectedLearningMetrics `json:"walkForward"`
	CandidateTest      rejectedLearningMetrics `json:"candidateWalkForward"`
}

type rejectedLearningFilter struct {
	Tag    string                 `json:"tag"`
	Vetoes []rejectedLearningVeto `json:"vetoes,omitempty"`
	rejectedLearningStatus
}

type rejectedLearningVeto struct {
	Veto string `json:"veto"`
	rejectedLearningStatus
}

type rejectedLearningView struct {
	rejectedLearningStatus
	Filters []rejectedLearningFilter `json:"filters"`
	recent  []rejectedBookOutcome
}

func (e *Engine) enableRejectedEntryLearning(accountDir string) {
	if e.decisionAudit == nil || e.decisionAudit.books == nil {
		return
	}
	sampler := e.decisionAudit.books
	sampler.rejectedLearning = openRejectedEntryLearning(
		filepath.Join(accountDir, "rejected-entry-learning-v2"), time.Now(),
		filepath.Join(accountDir, "rejected-entry-learning-v1"))
	sampler.restoreRejectedBookObservations(accountDir)
}

func openRejectedEntryLearning(dir string, now time.Time, prior ...string) *rejectedEntryLearning {
	s := &rejectedEntryLearning{dir: dir, rows: make(map[int64]rejectedBookOutcome)}
	for _, root := range append([]string{dir}, prior...) {
		if err := s.load(root, now); err != nil {
			log.Printf("[rejected-entry-learning] архив недоступен: %v", err)
			s.failed = true
		}
	}
	return s
}

func (s *rejectedEntryLearning) load(dir string, now time.Time) error {
	for day := 0; day < rejectedLearningLookbackDays; day++ {
		date := decisionAuditDate(now.AddDate(0, 0, -day))
		folder := filepath.Join(dir, date)
		info, err := os.Lstat(folder)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() {
			return fmt.Errorf("invalid sample directory for %s", date)
		}
		files, err := os.ReadDir(folder)
		if err != nil {
			return err
		}
		for _, file := range files {
			stem, ok := strings.CutSuffix(file.Name(), ".json")
			bar, err := strconv.ParseInt(stem, 10, 64)
			if !ok || err != nil || strconv.FormatInt(bar, 10) != stem || bar <= 0 ||
				bar%300 != 0 || decisionAuditDate(time.Unix(bar, 0)) != date {
				continue
			}
			raw, err := researchstore.ReadFile(filepath.Join(folder, file.Name()), 8<<10)
			if err != nil {
				return err
			}
			var row rejectedBookOutcome
			if json.Unmarshal(raw, &row) != nil || !validRejectedLearningRow(row) || row.Origin.BarBegin.Unix() != bar {
				return fmt.Errorf("invalid sample for %s", stem)
			}
			if previous, duplicate := s.rows[bar]; !duplicate || row.Origin.DecisionAt.Before(previous.Origin.DecisionAt) {
				s.rows[bar] = row
			}
		}
	}
	return nil
}

func rejectedLearningUsesCappedEntry(rules string) bool {
	switch rules {
	case rejectedOutcomeRules, rejectedOutcomeFollow, rejectedOutcomeRetry:
		return true
	default:
		return false
	}
}

func validRejectedLearningRow(row rejectedBookOutcome) bool {
	bar := row.Origin.BarBegin.Unix()
	if row.Schema != rejectedOutcomeSchema ||
		(row.PriceModel != "" && row.PriceModel != rejectedBookTickPricing) || row.TickNanoRub < 0 ||
		row.PriceModel == "" && row.TickNanoRub != 0 ||
		row.PriceModel == rejectedBookTickPricing && row.TickNanoRub == 0 && row.Status != "entry_unavailable" ||
		(!rejectedLearningUsesCappedEntry(row.Rules) && row.Rules != rejectedOutcomeLegacy) ||
		row.ID != rejectedBookID(row.Origin) ||
		rejectedBookSchemaFor(row.Origin.Tag) == "" || row.Origin.Direction != "long" || !fillNumber(row.Origin.Score) ||
		row.Origin.Tag != rejectedBookTag && !rejectedReasonMatches(row.Origin.Tag, row.Origin.Reason) ||
		bar <= 0 || bar%300 != 0 || row.Origin.DecisionAt.Before(row.Origin.BarBegin.Add(5*time.Minute)) ||
		row.At.Before(row.Origin.DecisionAt) || !decisionValidHash(row.Origin.CycleEndDigest) ||
		!decisionValidHash(row.EntrySHA256) {
		return false
	}
	switch row.Origin.Selection {
	case "", rejectedBookRotatingPick:
	case rejectedBookReplayedBuy:
		if row.DecisionReplay == nil || row.DecisionReplay.Status != rejectedReplayBuy {
			return false
		}
	default:
		return false
	}
	if row.Rules == rejectedOutcomeFollow || row.Rules == rejectedOutcomeRetry {
		if !decisionValidHash(row.FollowupSHA256) || !decisionValidHash(row.ExitSHA256) {
			return false
		}
	} else if row.FollowupSHA256 != "" || row.FollowupStatus != "" {
		return false
	}
	if replay := row.DecisionReplay; replay != nil {
		if replay.ParameterDigest != "" || replay.ProactiveState != "" {
			if replay.Status == rejectedReplayUnknown || !decisionValidHash(replay.ParameterDigest) || !decisionValidHash(replay.ProactiveState) {
				return false
			}
		}
		switch replay.Status {
		case rejectedReplayBuy:
			if replay.Shares <= 0 || replay.BuyLimit <= 0 || !fillNumber(replay.BuyLimit) {
				return false
			}
			if row.PriceModel == rejectedBookTickPricing && row.ReplayFill == nil {
				return false
			}
		case rejectedReplayBlocked, rejectedReplayUnknown:
			if replay.Shares != 0 || replay.BuyLimit != 0 {
				return false
			}
		default:
			return false
		}
	}
	if fill := row.ReplayFill; fill != nil {
		replay := row.DecisionReplay
		if replay == nil || replay.Status != rejectedReplayBuy ||
			fill.Shares < 0 || fill.Shares > replay.Shares ||
			!fillNumber(fill.ModeledBuyRub) || fill.ModeledBuyRub < 0 || fill.ModeledBuyRub > replay.BuyLimit ||
			fill.Shares > 0 && fill.ModeledBuyRub <= 0 ||
			!validRejectedExitProgress(fill.ExitProgress, fill.Shares, fill.Status, row) {
			return false
		}
		switch fill.Status {
		case "closed":
			if fill.NetRub == nil || !fillNumber(*fill.NetRub) || fill.Shares == 0 || !decisionValidHash(row.ExitSHA256) {
				return false
			}
		case "entry_limit_exceeded", "insufficient_entry_size", "entry_unavailable":
			if fill.NetRub != nil || fill.Shares != 0 {
				return false
			}
		case "exit_unavailable", "insufficient_exit_depth":
			if fill.NetRub != nil || fill.Shares == 0 {
				return false
			}
		default:
			return false
		}
	}
	if !validRejectedExitProgress(row.ExitProgress, row.Shares, row.Status, row) {
		return false
	}
	switch row.Status {
	case "closed":
		return row.NetRub != nil && fillNumber(*row.NetRub) && row.Shares > 0 && decisionValidHash(row.ExitSHA256)
	case "entry_limit_exceeded", "insufficient_entry_size", "entry_unavailable", "exit_unavailable", "insufficient_exit_depth":
		return row.NetRub == nil
	default:
		return false
	}
}

func validRejectedExitProgress(p *rejectedExitProgress, shares int, status string, row rejectedBookOutcome) bool {
	if p == nil {
		return true // archived rows predate per-window quantities
	}
	if shares <= 0 || p.Remaining < 0 || (p.Remaining == 0) != (status == "closed") || len(p.Fills) > 2 {
		return false
	}
	remaining, previousHorizon := shares, 0
	previousAt := row.Origin.SampleAt
	for _, fill := range p.Fills {
		switch fill.Horizon {
		case 300:
			if row.ExitObserved != "received" || !decisionValidHash(row.ExitSHA256) {
				return false
			}
		case 600:
			if row.FollowupStatus != "received" || !decisionValidHash(row.FollowupSHA256) {
				return false
			}
		default:
			return false
		}
		if fill.Horizon <= previousHorizon || !fill.ObservedAt.After(previousAt) || fill.ObservedAt.After(row.At) ||
			fill.Shares <= 0 || fill.Shares > remaining || !fillNumber(fill.PriceRub) || fill.PriceRub <= 0 {
			return false
		}
		remaining -= fill.Shares
		previousHorizon, previousAt = fill.Horizon, fill.ObservedAt
	}
	return remaining == p.Remaining
}

func (s *rejectedEntryLearning) record(row rejectedBookOutcome) bool {
	if s == nil {
		return true
	}
	if !validRejectedLearningRow(row) {
		return false
	}
	bar := row.Origin.BarBegin.Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return false
	}
	if previous, duplicate := s.rows[bar]; duplicate {
		return previous.ID == row.ID
	}
	folder := filepath.Join(s.dir, decisionAuditDate(row.Origin.BarBegin))
	err := os.MkdirAll(folder, 0700)
	if err == nil {
		err = saveCandidateBook(filepath.Join(folder, strconv.FormatInt(bar, 10)+".json"), row)
	}
	if err != nil {
		if !errors.Is(err, os.ErrExist) {
			log.Printf("[rejected-entry-learning] результат не сохранён: %v", err)
			s.failed = true
		}
		return false
	}
	s.rows[bar] = row
	oldest := decisionAuditDate(row.Origin.BarBegin.AddDate(0, 0, 1-rejectedLearningLookbackDays))
	for key := range s.rows {
		if decisionAuditDate(time.Unix(key, 0)) < oldest {
			delete(s.rows, key)
		}
	}
	return true
}

func (s *rejectedEntryLearning) hasObservation(bar int64) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, seen := s.rows[bar]
	return seen
}

func (s *rejectedEntryLearning) snapshot(now time.Time) *rejectedLearningView {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	failed := s.failed
	rows := make([]rejectedBookOutcome, 0, len(s.rows))
	for _, row := range s.rows {
		rows = append(rows, row)
	}
	s.mu.Unlock()
	byFilter := make(map[string][]rejectedBookOutcome)
	for _, row := range rows {
		byFilter[row.Origin.Tag] = append(byFilter[row.Origin.Tag], row)
	}
	view := rejectedLearningView{}
	for _, tag := range rejectedResearchFilters {
		filter := rejectedLearningFilter{Tag: tag}
		switch tag {
		case rejectedBookTag:
			filter.evaluateVetoes(byFilter[tag], now, failed, "hard-sideways", "range-score")
		case "min-score":
			filter.evaluateVetoes(byFilter[tag], now, failed, "min-score", "pilot-score")
		default:
			filter.rejectedLearningStatus = evaluateRejectedLearning(byFilter[tag], now)
		}
		if failed {
			filter.Status, filter.Candidate = "archive_unavailable", ""
		}
		if tag == rejectedBookTag {
			// Keep the original summary for clients that only show this filter.
			view.rejectedLearningStatus = filter.rejectedLearningStatus
		}
		view.Filters = append(view.Filters, filter)
	}
	slices.SortFunc(rows, func(a, b rejectedBookOutcome) int { return a.Origin.BarBegin.Compare(b.Origin.BarBegin) })
	for i := len(rows) - 1; i >= 0 && len(view.recent) < rejectedBookLimit; i-- {
		if !rows[i].At.After(now) && decisionAuditDate(rows[i].Origin.BarBegin) >= decisionAuditDate(now.AddDate(0, 0, 1-rejectedLearningLookbackDays)) {
			view.recent = append(view.recent, rows[i])
		}
	}
	return &view
}

func (f *rejectedLearningFilter) evaluateVetoes(rows []rejectedBookOutcome, now time.Time, failed bool, vetoes ...string) {
	f.rejectedLearningStatus, rows = rejectedLearningEvidence(rows, now)
	f.Status = "separate_vetoes"
	byVeto := make(map[string][]rejectedBookOutcome, len(vetoes))
	for _, row := range rows {
		veto := rejectedReplayVeto(row.Origin.Tag, row.Origin.Reason)
		byVeto[veto] = append(byVeto[veto], row)
	}
	for _, veto := range vetoes {
		status := evaluateRejectedLearning(byVeto[veto], now)
		if failed {
			status.Status, status.Candidate = "archive_unavailable", ""
		}
		f.Vetoes = append(f.Vetoes, rejectedLearningVeto{Veto: veto, rejectedLearningStatus: status})
	}
}

type rejectedLearningRule struct {
	name     string
	minScore float64
}

var rejectedLearningRules = []rejectedLearningRule{
	{"score_080", 0.80}, {"score_065", 0.65}, {"score_055", 0.55}, {"score_045", 0.45}, {"all_sampled", 0},
}

func (r rejectedLearningRule) results(rows []rejectedBookOutcome) rejectedLearningMetrics {
	var m rejectedLearningMetrics
	for _, row := range rows {
		if r.name != "all_sampled" && row.Origin.Score < r.minScore {
			continue
		}
		switch row.reportedStatus() {
		case "closed":
			m.Closed++
			m.NetRub += *row.NetRub
			if *row.NetRub > 0 {
				m.Positive++
				m.GainRub += *row.NetRub
			} else if *row.NetRub < 0 {
				m.Negative++
				m.LossRub -= *row.NetRub
			}
		case "entry_limit_exceeded", "insufficient_entry_size", rejectedReplayBlocked:
			m.NoEntry++
		case rejectedReplayUnknown:
			m.Unresolved++
			m.UnverifiedReplays++
		default:
			m.Unresolved++
		}
	}
	return m
}

func (m *rejectedLearningMetrics) addTestDay(day rejectedLearningMetrics) {
	m.Days++
	m.Unresolved += day.Unresolved
	m.UnverifiedReplays += day.UnverifiedReplays
	m.Closed += day.Closed
	m.Positive += day.Positive
	m.Negative += day.Negative
	m.NoEntry += day.NoEntry
	if day.Unresolved > 0 {
		return
	}
	m.GainRub += day.GainRub
	m.LossRub += day.LossRub
	m.NetRub += day.NetRub
	if day.NetRub > 0 {
		m.PositiveDays++
	}
}

func (m rejectedLearningMetrics) enoughTestData() bool {
	return m.Days >= rejectedLearningTestDays && m.Closed >= rejectedLearningTestMin
}

func (m rejectedLearningMetrics) beatsCash() bool {
	return m.NetRub > 0 && m.PositiveDays > m.Days/2
}

func chooseRejectedLearningRule(days []string, groups map[string][]rejectedBookOutcome) rejectedLearningRule {
	var choice rejectedLearningRule
	var best float64
	for _, rule := range rejectedLearningRules {
		var net float64
		var closed, profitableDays, missing int
		for _, day := range days {
			m := rule.results(groups[day])
			net += m.NetRub
			closed += m.Closed
			missing += m.Unresolved
			if m.NetRub > 0 {
				profitableDays++
			}
		}
		if missing == 0 && closed >= rejectedLearningTrainingMin && profitableDays > len(days)/2 && net > best {
			best, choice = net, rule
		}
	}
	return choice
}

func rejectedLearningEvidence(rows []rejectedBookOutcome, now time.Time) (rejectedLearningStatus, []rejectedBookOutcome) {
	today := decisionAuditDate(now)
	oldest := decisionAuditDate(now.AddDate(0, 0, 1-rejectedLearningLookbackDays))
	var observed []rejectedBookOutcome
	for _, row := range rows {
		day := decisionAuditDate(row.Origin.BarBegin)
		if day >= oldest && day <= today && !row.At.After(now) {
			observed = append(observed, row)
		}
	}
	slices.SortFunc(observed, func(a, b rejectedBookOutcome) int { return a.Origin.BarBegin.Compare(b.Origin.BarBegin) })
	view := rejectedLearningStatus{Status: "collecting", RequiredTrain: rejectedLearningTrainingMin,
		RequiredTrainDays: rejectedLearningTrainingDays, RequiredTest: rejectedLearningTestMin,
		RequiredTestDays: rejectedLearningTestDays}
	view.Observed = (rejectedLearningRule{name: "all_sampled"}).results(observed)
	view.Samples, view.Closed = len(observed), view.Observed.Closed
	return view, observed
}

func evaluateRejectedLearning(rows []rejectedBookOutcome, now time.Time) rejectedLearningStatus {
	view, observed := rejectedLearningEvidence(rows, now)
	groups := make(map[string][]rejectedBookOutcome)
	var days []string
	today := decisionAuditDate(now)
	for _, row := range observed {
		day := decisionAuditDate(row.Origin.BarBegin)
		// Older prices remain visible in the log. Threshold selection uses
		// one pricing model across training, testing and follow-up exits.
		if row.PriceModel != rejectedBookTickPricing || !rejectedLearningUsesCappedEntry(row.Rules) ||
			day == today || decisionAuditDate(row.At) != day {
			continue
		}
		row.Status, row.NetRub = rejectedReplayUnknown, nil
		if replay := row.DecisionReplay; replay != nil {
			switch replay.Status {
			case rejectedReplayBlocked:
				row.Status = rejectedReplayBlocked
			case rejectedReplayBuy:
				row.Status = "entry_unavailable"
				if priced := row.ReplayFill; priced != nil {
					row.Status, row.NetRub = priced.Status, priced.NetRub
				}
			}
		}
		if _, seen := groups[day]; !seen {
			days = append(days, day)
		}
		groups[day] = append(groups[day], row)
	}
	training := days[max(0, len(days)-rejectedLearningTrainingDays):]
	view.TrainingDays = len(training)
	for _, day := range training {
		evidence := (rejectedLearningRule{name: "all_sampled"}).results(groups[day])
		view.TrainingClosures += evidence.Closed
		view.TrainingUnverified += evidence.UnverifiedReplays
	}
	if len(days) >= rejectedLearningTrainingDays {
		view.Candidate = chooseRejectedLearningRule(training, groups).name
	}
	for i := rejectedLearningTrainingDays; i < len(days); i++ {
		rule := chooseRejectedLearningRule(days[i-rejectedLearningTrainingDays:i], groups)
		if rule.name == "" {
			view.Test.addTestDay(rejectedLearningMetrics{})
			continue
		}
		m := rule.results(groups[days[i]])
		view.Test.addTestDay(m)
		// Earlier days check the current threshold only if the training window
		// before that day had independently selected that same threshold.
		if rule.name == view.Candidate {
			view.CandidateTest.addTestDay(m)
		}
	}
	switch {
	case view.Test.Unresolved > 0:
		view.Status = "incomplete_test"
	case !view.Test.enoughTestData():
		// Evidence from an unfinished day never participates in this check.
	case !view.Test.beatsCash():
		view.Status = "outperformed_by_cash"
	case view.Candidate == "":
		view.Status = "no_current_candidate"
	case !view.CandidateTest.enoughTestData():
		view.Status = "candidate_collecting"
	case !view.CandidateTest.beatsCash():
		view.Status = "candidate_outperformed_by_cash"
	default:
		view.Status = "positive_diagnostic"
	}
	return view
}
