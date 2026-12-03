package main

import (
	"cmp"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tradertip/internal/risk"
)

type ai2RangeDailyBand struct {
	Hits        int     `json:"hits"`
	MeanScoreBP float64 `json:"meanScoreBP"`
}

func (band *ai2RangeDailyBand) add(inside bool, score float64) {
	if inside {
		band.Hits++
	}
	band.MeanScoreBP += score
}

func (row ai2RangePublication) intervalScore(actual float64, bounds [2]float64) (bool, float64) {
	if row.RangeMethod != ai2EveningRangeMethod {
		return forecastIntervalScore(row.Anchor, actual, bounds)
	}
	// The frozen evening evaluation uses log returns and an 80% interval.
	value := math.Log(actual / row.Anchor)
	lo, hi := math.Log(bounds[0]/row.Anchor), math.Log(bounds[1]/row.Anchor)
	miss := math.Max(lo-value, 0) + math.Max(value-hi, 0)
	return miss == 0, (hi - lo + 10*miss) * 10000
}

type ai2RangeCenterComparison struct {
	Observed  int               `json:"observed"`
	Model     ai2RangeDailyBand `json:"model"`
	LastPrice ai2RangeDailyBand `json:"lastPrice"`
}

type ai2RangeDailyGroup struct {
	ModelSHA256      string                    `json:"modelSHA256"`
	Method           string                    `json:"method"`
	Observed         int                       `json:"observed"`
	Scaled           ai2RangeDailyBand         `json:"scaled"`
	Fixed            ai2RangeDailyBand         `json:"fixed"`
	CenterComparison *ai2RangeCenterComparison `json:"centerComparison,omitempty"`
}

type ai2RangeDailyReport struct {
	Day               string               `json:"day,omitempty"`
	Ticker            string               `json:"ticker,omitempty"`
	HorizonMinutes    int                  `json:"horizonMinutes,omitempty"`
	Status            string               `json:"status"`
	Publications      int                  `json:"publications"`
	Observed          int                  `json:"observed"`
	Pending           int                  `json:"pending"`
	ClosesUnavailable int                  `json:"closesUnavailable"`
	CorrectedInputs   int                  `json:"correctedInputs"`
	TargetRevisions   int                  `json:"targetRevisionsPending,omitempty"`
	InputStatus       *ai2RangeObservation `json:"inputStatus,omitempty"`
	Groups            []ai2RangeDailyGroup `json:"groups,omitempty"`
}

func dailyAI2RangeReport(root, ticker string, day, now time.Time, horizon int) (ai2RangeDailyReport, error) {
	report := ai2RangeDailyReport{Day: day.In(risk.MSK).Format(time.DateOnly), Ticker: ticker,
		HorizonMinutes: horizon, Status: "awaiting_publications"}
	versions, err := ai2RangeDirectories(root, 256)
	if err != nil {
		return report, err
	}
	bars, _ := readAI2RangeCandles(filepath.Join(filepath.Dir(root), "csv-sandbox-iss", ticker+".csv"))
	for _, version := range versions {
		if !rangeSHA256(version) {
			continue
		}
		groups := map[string]*ai2RangeDailyGroup{}
		var scoreErr error
		walkAI2RangePublications(root, ticker, version, report.Day, now, func(publication archivedAI2Range) bool {
			row := publication.row
			if row.TargetAt.Sub(row.AsOf) != time.Duration(horizon)*time.Minute {
				return true
			}
			report.Publications++
			if row.TargetAt.After(now) {
				report.Pending++
				return true
			}
			observation := ai2RangeObservation{Publication: &row}
			resolveAI2RangeClose(root, publication, bars, now, &observation)
			switch observation.State {
			case "source_close_corrected":
				report.CorrectedInputs++
				return true
			case ai2TargetCloseRevisionPending:
				report.TargetRevisions++
				return true
			case "close_unavailable":
				report.ClosesUnavailable++
				return true
			}
			actual := observation.Outcome.Actual
			scaledInside, scaled := row.intervalScore(actual, row.Scaled)
			fixedInside, fixed := row.intervalScore(actual, row.Fixed)
			if !fillNumber(scaled) || !fillNumber(fixed) {
				scoreErr = fmt.Errorf("invalid AI2 interval score")
				return false
			}
			method := row.RangeMethod
			if method == "" {
				method = "volatility"
			}
			group := groups[method]
			if group == nil {
				group = &ai2RangeDailyGroup{ModelSHA256: version, Method: method}
				groups[method] = group
			}
			report.Observed++
			group.Observed++
			group.Scaled.add(scaledInside, scaled)
			group.Fixed.add(fixedInside, fixed)
			if bounds := row.flatScaledRange(); bounds != nil {
				inside, score := forecastIntervalScore(row.Anchor, actual, *bounds)
				if !fillNumber(score) {
					scoreErr = fmt.Errorf("invalid AI2 last-price interval score")
					return false
				}
				if group.CenterComparison == nil {
					group.CenterComparison = &ai2RangeCenterComparison{}
				}
				paired := group.CenterComparison
				paired.Observed++
				paired.Model.add(scaledInside, scaled)
				paired.LastPrice.add(inside, score)
			}
			return true
		})
		if scoreErr != nil {
			return report, scoreErr
		}
		for _, group := range groups {
			group.Scaled.MeanScoreBP /= float64(group.Observed)
			group.Fixed.MeanScoreBP /= float64(group.Observed)
			if paired := group.CenterComparison; paired != nil {
				paired.Model.MeanScoreBP /= float64(paired.Observed)
				paired.LastPrice.MeanScoreBP /= float64(paired.Observed)
			}
			report.Groups = append(report.Groups, *group)
		}
	}
	slices.SortFunc(report.Groups, func(a, b ai2RangeDailyGroup) int {
		if version := cmp.Compare(a.ModelSHA256, b.ModelSHA256); version != 0 {
			return version
		}
		return cmp.Compare(a.Method, b.Method)
	})
	switch {
	case report.Observed > 0:
		report.Status = "observed"
	case report.Publications > 0:
		report.Status = "awaiting_closes"
	}
	return report, nil
}

func (d *dashboard) apiResearchAI2RangeHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Используйте GET.", http.StatusMethodNotAllowed)
		return
	}
	horizon := 30
	switch r.URL.Query().Get("horizon") {
	case "", "30":
	case "15":
		horizon = 15
	default:
		http.Error(w, "Выберите горизонт 15 или 30 минут.", http.StatusBadRequest)
		return
	}
	root := d.ai2RangeRoot()
	if root == "" {
		writeJSON(w, ai2RangeDailyReport{HorizonMinutes: horizon, Status: "disabled"})
		return
	}
	now := time.Now()
	date := r.URL.Query().Get("day")
	if date == "" {
		date = now.In(risk.MSK).Format(time.DateOnly)
	}
	day, err := time.ParseInLocation(time.DateOnly, date, risk.MSK)
	if err != nil || day.After(now) {
		http.Error(w, "Дата наблюдения недоступна.", http.StatusBadRequest)
		return
	}
	ticker := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ticker")))
	if ticker == "" || !slices.ContainsFunc(d.stocks, func(stock Stock) bool { return stock.Ticker == ticker }) {
		http.Error(w, "Акция отсутствует в рабочем списке.", http.StatusNotFound)
		return
	}
	if horizon == 30 && !m5RangeEligibleTicker(ticker, day) {
		writeJSON(w, ai2RangeDailyReport{Day: date, Ticker: ticker, HorizonMinutes: horizon, Status: "excluded"})
		return
	}
	if horizon == 15 {
		root += "-evening"
	}
	report, err := dailyAI2RangeReport(root, ticker, day, now, horizon)
	if err != nil {
		http.Error(w, "Журнал ИИ2 требует сверки.", http.StatusServiceUnavailable)
		return
	}
	if report.Publications == 0 && day.Equal(behaviorMidnight(now)) {
		report.InputStatus = ai2RangeUnpublishedState(root, ticker, date, now, now)
	}
	writeJSON(w, report)
}
