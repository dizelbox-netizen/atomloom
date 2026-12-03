package aistrat

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"time"
)

var ErrShapeRefreshBusy = errors.New("shape refresh busy")

type ShapeHistoryQuality struct {
	InputID            string    `json:"inputID"`
	Status             string    `json:"status"`
	From               time.Time `json:"from"`
	Before             time.Time `json:"before"`
	SelectedFiles      int       `json:"selectedFiles"`
	AcceptedTickerDays int       `json:"acceptedTickerDays"`
	ExcludedIncomplete int       `json:"excludedIncomplete"`
	ExcludedGaps       int       `json:"excludedGaps"`
	ExcludedShort      int       `json:"excludedShort"`
	ProfileTickerDays  int       `json:"profileTickerDays"`
}

type shapeHistoryRead struct {
	days    []dayT
	report  HistoricalInputReport
	quality ShapeHistoryQuality
}

func readShapeDays(root string, step, days int, at time.Time) (shapeHistoryRead, error) {
	return readShapeDaysContext(context.Background(), root, step, days, at)
}

func readShapeDaysContext(ctx context.Context, root string, step, days int, at time.Time) (shapeHistoryRead, error) {
	if days <= 0 {
		days = 180
	}
	var result shapeHistoryRead
	report, err := scanHistoricalDaysContext(ctx, root, step, forecastDate(at).AddDate(0, 0, -days), at, func(day historicalDay) error {
		result.add(day)
		return nil
	})
	if err != nil {
		return shapeHistoryRead{}, err
	}
	result.report = report
	result.finish()
	return result, nil
}

func (result *shapeHistoryRead) add(day historicalDay) {
	// Without a verified session calendar, gaps must not become fabricated
	// targets through the profile's forward-fill operation.
	if day.coverage.Incomplete != 0 || day.coverage.FormingOrFuture != 0 {
		result.quality.ExcludedIncomplete++
		return
	}
	if day.segments > 1 {
		result.quality.ExcludedGaps++
		return
	}
	if len(day.bars) < 2 {
		result.quality.ExcludedShort++
		return
	}
	series := historyDaySeries(day)
	result.days = append(result.days, dayT{ticker: day.ticker, dayL: dayL{date: day.date, dow: day.date.Weekday(), closes: series.closes, mins: series.mins}})
	result.quality.AcceptedTickerDays++
}

func (result *shapeHistoryRead) finish() {
	report := result.report
	result.quality.InputID, result.quality.From, result.quality.Before = report.ID(), report.From, report.Before
	result.quality.SelectedFiles = len(report.Files)
	sort.SliceStable(result.days, func(i, j int) bool {
		if !result.days[i].date.Equal(result.days[j].date) {
			return result.days[i].date.Before(result.days[j].date)
		}
		return result.days[i].ticker < result.days[j].ticker
	})
	switch {
	case len(result.days) == 0:
		result.quality.Status = "NO_ELIGIBLE_DAYS"
	case result.quality.ExcludedIncomplete+result.quality.ExcludedGaps+result.quality.ExcludedShort > 0:
		result.quality.Status = "EXCLUSIONS_RECORDED"
	default:
		result.quality.Status = "CHECKED_INPUT_ROWS"
	}
}

func shapeHistoryWindow(days int) (int, error) {
	days = shapeProfileDays(days)
	if days > (int(^uint(0)>>1)-15)/2 {
		return 0, fmt.Errorf("shape history window overflow")
	}
	// The existing walk-forward calendar allowance is shared by the active
	// profile. It is an input-fetch window, not proof of N complete MOEX sessions.
	return days*2 + 15, nil
}

func shapeProfileDays(days int) int {
	if days <= 0 {
		return 45
	}
	return days
}

func (s *AIStrategy) refreshShapesAt(at time.Time) error {
	return s.refreshShapesAtContext(context.Background(), at)
}

func (s *AIStrategy) refreshShapesAtContext(ctx context.Context, at time.Time) error {
	if err := workCheck(ctx); err != nil {
		return err
	}
	if err := s.rawHistoryReadyContext(ctx); err != nil {
		return err
	}
	if !s.shapeRefreshMu.TryLock() {
		return ErrShapeRefreshBusy
	}
	defer s.shapeRefreshMu.Unlock()
	window, err := shapeHistoryWindow(s.cfg.Shape.Days)
	if err != nil {
		if workCheck(ctx) == nil {
			_ = s.applyShapeHistoryContext(ctx, nil, ShapeHistoryQuality{Status: "UNAVAILABLE"}, "shape_history_unavailable")
		}
		return err
	}
	root := filepath.Join(s.cfg.BaseDir(), "raw")
	input, err := readShapeDaysContext(ctx, root, s.cfg.AnalysisIntervalMin, window, at)
	if err != nil {
		if workCheck(ctx) == nil {
			_ = s.applyShapeHistoryContext(ctx, nil, ShapeHistoryQuality{Status: "UNAVAILABLE"}, "shape_history_unavailable")
		}
		return err
	}
	return s.fitShapeHistoryContext(ctx, root, input, verifyHistoricalInputs)
}

// Callers hold shapeRefreshMu. Fit the same snapshot that was selected for
// this refresh and verify its source bytes before publishing it.
func (s *AIStrategy) fitShapeHistoryContext(ctx context.Context, root string, input shapeHistoryRead, verify func(context.Context, string, HistoricalInputReport) error) error {
	cfg := s.cfg.Shape
	days := shapeProfileDays(cfg.Days)
	byTicker := map[string][]dayL{}
	for _, item := range input.days {
		byTicker[item.ticker] = append(byTicker[item.ticker], item.dayL)
	}
	profiles := map[string]*shapeProfile{}
	smooth := cfg.Smooth
	if smooth <= 0 {
		smooth = 1
	}
	minimum := cfg.MinDays
	if minimum <= 0 {
		minimum = 1
	}
	nPath := 0
	for ticker, list := range byTicker {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if len(list) > days {
			list = list[len(list)-days:]
		}
		if len(list) < minimum {
			continue
		}
		profile := buildShapeProfileContext(ctx, ticker, list, s.cfg.AnalysisIntervalMin, smooth, cfg.WeekMinDays, cfg.RecencyHalflife, cfg.OutlierMult)
		if profile == nil || profile.nDays < minimum {
			continue
		}
		if cfg.PathEnabled {
			profile.pv = trainPathModelContext(ctx, profile, cfg)
			if profile.pv != nil {
				nPath++
			}
		}
		profiles[ticker] = profile
		input.quality.ProfileTickerDays += profile.nDays
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	if err := verify(ctx, root, input.report); err != nil {
		return err
	}
	if err := s.applyShapeHistoryContext(ctx, profiles, input.quality, ""); err != nil {
		return err
	}
	s.log(fmt.Sprintf("[aistrat] профили пересобраны: тикеров=%d path=%d, история=%s, исключено неполных=%d с разрывами=%d коротких=%d", len(profiles), nPath, input.quality.InputID, input.quality.ExcludedIncomplete, input.quality.ExcludedGaps, input.quality.ExcludedShort))
	return nil
}

func (s *AIStrategy) applyShapeHistory(profiles map[string]*shapeProfile, quality ShapeHistoryQuality, issue string) {
	_ = s.applyShapeHistoryContext(context.Background(), profiles, quality, issue)
}

func (s *AIStrategy) applyShapeHistoryContext(ctx context.Context, profiles map[string]*shapeProfile, quality ShapeHistoryQuality, issue string) error {
	if profiles == nil {
		profiles = map[string]*shapeProfile{}
	}
	// Same lock order as parameter capture and forecast reads. All expensive
	// parsing, profile construction and path fitting precede this short swap.
	if err := catchUpLock(ctx, s.forecastMu.TryLock); err != nil {
		return err
	}
	defer s.forecastMu.Unlock()
	if err := catchUpLock(ctx, s.shapesLock.TryLock); err != nil {
		return err
	}
	defer s.shapesLock.Unlock()
	if err := workCheck(ctx); err != nil {
		return err
	}
	s.shapes, s.shapeHistoryID, s.shapeHistoryError, s.shapeHistoryQuality = profiles, quality.InputID, issue, quality
	s.forecastEpoch.Add(1)
	return nil
}

func (s *AIStrategy) shapeHistoryAvailable() bool {
	s.shapesLock.RLock()
	defer s.shapesLock.RUnlock()
	return s.shapeHistoryError == ""
}
