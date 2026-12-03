package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"tradertip/internal/risk"
)

type m5RangeDailyScore struct {
	Minutes           int     `json:"minutes"`
	CandidateCoverage float64 `json:"candidateCoverage"`
	ControlCoverage   float64 `json:"controlCoverage"`
	CandidateScoreBP  float64 `json:"candidateScoreBP"`
	ControlScoreBP    float64 `json:"controlScoreBP"`
}

func (s *m5RangeDailyScore) record(candidateHit, controlHit bool, candidate, control float64) {
	if candidateHit {
		s.CandidateCoverage++
	}
	if controlHit {
		s.ControlCoverage++
	}
	s.CandidateScoreBP += candidate
	s.ControlScoreBP += control
}

func (s *m5RangeDailyScore) average(minutes, count int) {
	s.Minutes = minutes
	if count == 0 {
		return
	}
	n := float64(count)
	s.CandidateCoverage /= n
	s.ControlCoverage /= n
	s.CandidateScoreBP /= n
	s.ControlScoreBP /= n
}

type m5RangeHorizonScore struct {
	m5RangeDailyScore
	Observed int `json:"observed"`
}

type m5RangeLastCloseScore struct {
	Minutes  int     `json:"minutes"`
	Observed int     `json:"observed"`
	ScoreBP  float64 `json:"scoreBP"`
}

type m5RangeDailyReport struct {
	Day               string                  `json:"day"`
	Ticker            string                  `json:"ticker,omitempty"`
	Status            string                  `json:"status"`
	ModelSHA256       string                  `json:"modelSHA256,omitempty"`
	EligibleTickers   int                     `json:"eligibleTickers"`
	Publications      int                     `json:"publications"`
	Observed          int                     `json:"observed"`
	Pending           int                     `json:"pending"`
	ProgressObserved  int                     `json:"progressObserved,omitempty"` // Included in Pending.
	ClosesUnavailable int                     `json:"closesUnavailable"`
	PartiallyObserved int                     `json:"partiallyObserved,omitempty"` // Included in ClosesUnavailable.
	CorrectedInputs   int                     `json:"correctedInputs"`
	ShortWindows      int                     `json:"shortWindows,omitempty"`
	CheckAnchor       *time.Time              `json:"checkAnchor,omitempty"`
	Scores            []m5RangeDailyScore     `json:"scores,omitempty"`
	HorizonScores     []m5RangeHorizonScore   `json:"horizonScores,omitempty"`
	LastCloseScores   []m5RangeLastCloseScore `json:"lastCloseScores,omitempty"`
}

func (j *m5RangeJournal) nextCheckAnchor(ticker string, now time.Time) *time.Time {
	phase := j.confirmedPhase(ticker, now, now.Add(time.Nanosecond), now)
	if !phase.Allowed {
		return nil
	}
	firstBegin := phase.PhaseFrom.Truncate(m5RangeStep)
	if firstBegin.Before(phase.PhaseFrom) {
		firstBegin = firstBegin.Add(m5RangeStep)
	}
	firstReady := firstBegin.Add(m5RangeLookback * m5RangeStep)
	anchor := now.Truncate(m5RangeStep)
	if anchor.Before(firstReady) {
		anchor = firstReady
	}
	if m5RangeTargetCount(anchor, phase.PhaseUntil) == 0 {
		return nil
	}
	return &anchor
}

func (j *m5RangeJournal) daily(day, now time.Time, stocks []Stock) (m5RangeDailyReport, error) {
	report := m5RangeDailyReport{Day: day.Format(time.DateOnly), ModelSHA256: j.modelID, Status: "awaiting_publications"}
	scores := make([]m5RangeDailyScore, m5RangeHorizons)
	horizons := make([]m5RangeHorizonScore, m5RangeHorizons)
	lastCloseScores := make([]m5RangeLastCloseScore, m5RangeHorizons)
	completeHours := 0
	for _, stock := range stocks {
		if !m5RangeEligibleTicker(stock.Ticker, day) {
			continue
		}
		report.EligibleTickers++
		err := j.publications(day, stock.Ticker, func(path string, row m5RangePublication, id string) error {
			if row.CapturedAt.After(now) {
				return nil
			}
			report.Publications++
			fullHour := len(row.Targets) == m5RangeHorizons
			if !fullHour {
				report.ShortWindows++
			}
			outcome, err := readM5RangeLatest(path, id, row, now)
			if err != nil {
				return err
			}
			if outcome != nil && outcome.Issue == m5RangeCorrectedInputs {
				report.CorrectedInputs++
				return nil
			}
			pending := row.lastTarget().After(now)
			complete := outcome != nil && outcome.Schema == m5RangeOutcomeSchema
			switch {
			case pending:
				report.Pending++
				if outcome != nil {
					report.ProgressObserved++
				}
			case !complete:
				report.ClosesUnavailable++
				if outcome != nil {
					report.PartiallyObserved++
				}
			default:
				report.Observed++
				if fullHour {
					completeHours++
				}
			}
			if outcome == nil {
				return nil
			}
			for i, actual := range outcome.Closes {
				if actual == 0 {
					continue
				}
				candidate := row.Targets[i].Candidate
				hit, loss := forecastIntervalScore(row.Price, actual, candidate)
				controlHit, controlLoss := forecastIntervalScore(row.Price, actual, row.Targets[i].Control)
				lastCloseLoss := forecastLastCloseIntervalScore(row.Price, actual, candidate[1]-candidate[0])
				if !fillNumber(loss) || !fillNumber(controlLoss) || !fillNumber(lastCloseLoss) {
					return fmt.Errorf("invalid M5 interval score")
				}
				horizons[i].Observed++
				horizons[i].record(hit, controlHit, loss, controlLoss)
				lastCloseScores[i].ScoreBP += lastCloseLoss
				if complete && fullHour {
					scores[i].record(hit, controlHit, loss, controlLoss)
				}
			}
			return nil
		})
		if err != nil {
			return report, err
		}
	}
	if completeHours > 0 {
		for i := range scores {
			scores[i].average(5*(i+1), completeHours)
		}
		report.Scores = scores
	}
	switch {
	case report.Observed+report.PartiallyObserved+report.ProgressObserved > 0:
		report.Status = "observed"
		for i := range horizons {
			horizons[i].average(5*(i+1), horizons[i].Observed)
			lastCloseScores[i].Minutes = horizons[i].Minutes
			lastCloseScores[i].Observed = horizons[i].Observed
			if count := horizons[i].Observed; count > 0 {
				lastCloseScores[i].ScoreBP /= float64(count)
			}
		}
		report.HorizonScores = horizons
		report.LastCloseScores = lastCloseScores
	case report.Publications > 0:
		report.Status = "awaiting_closes"
	}
	return report, nil
}

func (d *dashboard) apiResearchM5RangeHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Используйте GET.", http.StatusMethodNotAllowed)
		return
	}
	journal := d.m5RangeJournal
	if journal == nil {
		writeJSON(w, m5RangeDailyReport{Status: "disabled"})
		return
	}
	now := journal.clock()
	name := r.URL.Query().Get("day")
	if name == "" {
		name = now.In(risk.MSK).Format(time.DateOnly)
	}
	day, err := time.ParseInLocation(time.DateOnly, name, risk.MSK)
	if err != nil || day.After(now) {
		http.Error(w, "Дата наблюдения недоступна.", http.StatusBadRequest)
		return
	}
	stocks := d.stocks
	ticker := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ticker")))
	if ticker != "" {
		stocks = nil
		for _, stock := range d.stocks {
			if stock.Ticker == ticker {
				stocks = []Stock{stock}
				break
			}
		}
		if len(stocks) == 0 {
			http.Error(w, "Акция отсутствует в рабочем списке.", http.StatusNotFound)
			return
		}
		if !m5RangeEligibleTicker(ticker, day) {
			writeJSON(w, m5RangeDailyReport{Day: name, Ticker: ticker, Status: "excluded"})
			return
		}
	}
	report, err := journal.daily(day, now, stocks)
	if err != nil {
		http.Error(w, "Журнал диапазонов требует сверки.", http.StatusServiceUnavailable)
		return
	}
	report.Ticker = ticker
	if report.Publications == 0 && ticker != "" && day.Equal(behaviorMidnight(now)) {
		report.CheckAnchor = journal.nextCheckAnchor(ticker, now)
	}
	writeJSON(w, report)
}
