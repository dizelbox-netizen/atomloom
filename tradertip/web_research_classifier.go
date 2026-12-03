package main

import (
	"net/http"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
)

type classifierMarkoutStats struct {
	Buy               int      `json:"buy"`
	Sell              int      `json:"sell"`
	Hold              int      `json:"hold"`
	PositiveAfterCost int      `json:"positiveAfterCost"`
	MeanAfterCostPct  *float64 `json:"meanAfterCostPct,omitempty"`
	netSum            float64
}

func (s *classifierMarkoutStats) add(action string, movePct float64) {
	switch action {
	case "BUY":
		s.Buy++
	case "SELL":
		s.Sell++
		movePct = -movePct
	case "HOLD":
		s.Hold++
		return
	}
	net := movePct - classifierCostPct
	if net > 0 {
		s.PositiveAfterCost++
	}
	s.netSum += net
}

func (s *classifierMarkoutStats) finish() {
	if s.Buy+s.Sell != 0 {
		mean := s.netSum / float64(s.Buy+s.Sell)
		s.MeanAfterCostPct = &mean
	}
}

type classifierMarkoutPair struct {
	Reference classifierMarkoutStats `json:"reference"`
	Candidate classifierMarkoutStats `json:"candidate"`
}

type classifierDailyReport struct {
	Day                 string                            `json:"day,omitempty"`
	Ticker              string                            `json:"ticker,omitempty"`
	Status              string                            `json:"status"`
	CandidateSHA256     string                            `json:"candidateSHA256,omitempty"`
	HorizonMinutes      int                               `json:"horizonMinutes"`
	HypotheticalCostPct float64                           `json:"hypotheticalCostPct"`
	Recorded            int                               `json:"recorded"`
	Settled             int                               `json:"settled"`
	Pending             int                               `json:"pending"`
	Missing             int                               `json:"missing"`
	Revised             int                               `json:"revised"`
	CorrectedCloses     int                               `json:"correctedCloses,omitempty"`
	ByReference         map[string]*classifierMarkoutPair `json:"byReference,omitempty"`
	Scores              classifierMarkoutPair             `json:"scores"`
}

func readClassifierOutcome(path string, row classifierPublication, id string, now time.Time) (*classifierOutcome, float64, error) {
	history, err := readClassifierOutcomeHistory(path, row, id)
	if err != nil {
		return nil, 0, err
	}
	for i := len(history) - 1; i >= 0; i-- {
		outcome := &history[i]
		if !outcome.ObservedAt.After(now) {
			if outcome.Issue != "" {
				return outcome, 0, nil
			}
			return outcome, 100 * (outcome.TargetClose/row.Observation.Bar.Close - 1), nil
		}
	}
	return nil, 0, nil
}

type classifierChartObservation struct {
	Status      string                      `json:"status"`
	Publication *classifierChartPublication `json:"publication,omitempty"`
	Outcome     *classifierChartOutcome     `json:"outcome,omitempty"`
}

type classifierChartPublication struct {
	BarClosedAt time.Time                        `json:"barClosedAt"`
	CapturedAt  time.Time                        `json:"capturedAt"`
	TargetAt    time.Time                        `json:"targetAt"`
	Reference   aistrat.ClassifierResearchSignal `json:"reference"`
	Candidate   aistrat.ClassifierResearchSignal `json:"candidate"`
}

type classifierChartOutcome struct {
	Status              string     `json:"status"`
	ObservedAt          *time.Time `json:"observedAt,omitempty"`
	TargetClose         float64    `json:"targetClose,omitempty"`
	TargetRevised       bool       `json:"targetRevised,omitempty"`
	ReferenceNetPct     *float64   `json:"referenceNetPct,omitempty"`
	CandidateNetPct     *float64   `json:"candidateNetPct,omitempty"`
	HypotheticalCostPct float64    `json:"hypotheticalCostPct,omitempty"`
}

func (d *dashboard) classifierForChart(ticker string, day, at, now time.Time) *classifierChartObservation {
	if at.After(now) {
		return nil
	}
	return d.classifierArchive(ticker, day, at, at)
}

func (d *dashboard) classifierArchive(ticker string, day, publicationsThrough, outcomesThrough time.Time) *classifierChartObservation {
	if d.m5RangeJournal == nil || d.m5RangeJournal.classifier == nil || publicationsThrough.IsZero() ||
		!behaviorMidnight(publicationsThrough).Equal(day) || !m5RangeEligibleTicker(ticker, day) {
		return nil
	}
	journal := d.m5RangeJournal.classifier
	var selected classifierPublication
	var path, id string
	err := journal.publications(day, ticker, func(file string, row classifierPublication, hash string) error {
		if !row.CapturedAt.After(publicationsThrough) && row.CapturedAt.After(selected.CapturedAt) {
			selected, path, id = row, file, hash
		}
		return nil
	})
	if err != nil {
		return &classifierChartObservation{Status: "unavailable"}
	}
	if path == "" {
		return &classifierChartObservation{Status: "no_publication"}
	}
	target := selected.Anchor.Add(classifierHorizon)
	view := &classifierChartObservation{
		Status: "recorded",
		Publication: &classifierChartPublication{
			BarClosedAt: selected.Anchor, CapturedAt: selected.CapturedAt, TargetAt: target,
			Reference: selected.Observation.Reference, Candidate: selected.Observation.Candidate,
		},
		Outcome: &classifierChartOutcome{Status: "pending"},
	}
	if target.After(outcomesThrough) {
		return view
	}
	outcome, move, err := readClassifierOutcome(path, selected, id, outcomesThrough)
	switch {
	case err != nil:
		view.Outcome.Status = "unavailable"
	case outcome == nil:
		view.Outcome.Status = "close_unavailable"
	case outcome.Issue == "anchor_corrected":
		view.Outcome.Status = "revised"
		view.Outcome.ObservedAt = &outcome.ObservedAt
	default:
		pair := classifierMarkoutPair{}
		pair.Reference.add(selected.Observation.Reference.Action, move)
		pair.Reference.finish()
		pair.Candidate.add(selected.Observation.Candidate.Action, move)
		pair.Candidate.finish()
		view.Outcome = &classifierChartOutcome{Status: "observed", ObservedAt: &outcome.ObservedAt, TargetClose: outcome.TargetClose,
			TargetRevised:   outcome.targetRevised,
			ReferenceNetPct: pair.Reference.MeanAfterCostPct, CandidateNetPct: pair.Candidate.MeanAfterCostPct,
			HypotheticalCostPct: classifierCostPct}
	}
	return view
}

func (d *dashboard) classifierForDay(ticker string, day, now time.Time) *classifierChartObservation {
	at := day.AddDate(0, 0, 1).Add(-time.Nanosecond)
	if at.After(now) {
		at = now
	}
	// The report selects that day's signal and includes any verified result
	// recovered since then. Only the explicit chart slider uses one cutoff.
	return d.classifierArchive(ticker, day, at, now)
}

func (j *classifierJournal) daily(day, now time.Time, tickers []string) (classifierDailyReport, error) {
	report := classifierDailyReport{Day: day.In(risk.MSK).Format(time.DateOnly), Status: "awaiting_publications", CandidateSHA256: j.candidateID,
		HorizonMinutes: int(classifierHorizon / time.Minute), HypotheticalCostPct: classifierCostPct, ByReference: map[string]*classifierMarkoutPair{}}
	for _, ticker := range tickers {
		if !m5RangeEligibleTicker(ticker, day) {
			continue
		}
		err := j.publications(day, ticker, func(path string, row classifierPublication, id string) error {
			if row.CapturedAt.After(now) {
				return nil
			}
			report.Recorded++
			target := row.Anchor.Add(classifierHorizon)
			if target.After(now) {
				report.Pending++
				return nil
			}
			outcome, move, err := readClassifierOutcome(path, row, id, now)
			if err != nil {
				return err
			}
			if outcome == nil {
				report.Missing++
				return nil
			}
			if outcome.Issue == "anchor_corrected" {
				report.Revised++
				return nil
			}
			report.Settled++
			if outcome.targetRevised {
				report.CorrectedCloses++
			}
			baseID := row.Observation.ReferenceSHA256
			if report.ByReference[baseID] == nil {
				report.ByReference[baseID] = &classifierMarkoutPair{}
			}
			for _, pair := range []*classifierMarkoutPair{&report.Scores, report.ByReference[baseID]} {
				pair.Reference.add(row.Observation.Reference.Action, move)
				pair.Candidate.add(row.Observation.Candidate.Action, move)
			}
			return nil
		})
		if err != nil {
			return classifierDailyReport{}, err
		}
	}
	for _, pair := range report.ByReference {
		pair.Reference.finish()
		pair.Candidate.finish()
	}
	report.Scores.Reference.finish()
	report.Scores.Candidate.finish()
	if report.Recorded > 0 {
		report.Status = "observed"
	}
	return report, nil
}

func (d *dashboard) apiResearchClassifierHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Используйте GET.", http.StatusMethodNotAllowed)
		return
	}
	if d.m5RangeJournal == nil || d.m5RangeJournal.classifier == nil {
		writeJSON(w, classifierDailyReport{Status: "disabled"})
		return
	}
	journal := d.m5RangeJournal.classifier
	now := journal.clock()
	dayText := r.URL.Query().Get("day")
	if dayText == "" {
		dayText = now.In(risk.MSK).Format(time.DateOnly)
	}
	day, err := time.ParseInLocation(time.DateOnly, dayText, risk.MSK)
	if err != nil || day.After(now) {
		http.Error(w, "Дата наблюдения недоступна.", http.StatusBadRequest)
		return
	}
	ticker := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ticker")))
	tickers := make([]string, 0, len(d.stocks))
	for _, stock := range d.stocks {
		if ticker == "" || ticker == stock.Ticker {
			tickers = append(tickers, stock.Ticker)
		}
	}
	if ticker != "" && len(tickers) == 0 {
		http.Error(w, "Акция отсутствует в рабочем списке.", http.StatusNotFound)
		return
	}
	if ticker != "" && !m5RangeEligibleTicker(ticker, day) {
		writeJSON(w, classifierDailyReport{Day: dayText, Ticker: ticker, Status: "excluded"})
		return
	}
	report, err := journal.daily(day, now, tickers)
	if err != nil {
		http.Error(w, "Журнал ИИ требует сверки.", http.StatusServiceUnavailable)
		return
	}
	report.Ticker = ticker
	writeJSON(w, report)
}
