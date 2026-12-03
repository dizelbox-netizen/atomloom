package aistrat

import (
	"context"
	"sort"
	"time"
)

// The forecast and shape profiles may use different history windows. Decode
// their union once, while preserving each input report and eligibility rule.
type catchUpHistory struct {
	historicalReadBatch
	forecastFrom, shapeFrom time.Time
	forecast                []wfDay
	forecastReport          HistoricalInputReport
	shape                   shapeHistoryRead
	ready                   bool
}

func (s *AIStrategy) catchUpHistoryAt(at time.Time) (*catchUpHistory, error) {
	before := forecastDate(at)
	forecastFrom := time.Time{}
	if s.cfg.Model.ForecastRetrainDays > 0 {
		forecastFrom = before.AddDate(0, 0, -s.cfg.Model.ForecastRetrainDays)
	}
	shapeWindow, err := shapeHistoryWindow(s.cfg.Shape.Days)
	if err != nil {
		return nil, err
	}
	shapeFrom := before.AddDate(0, 0, -shapeWindow)
	from := forecastFrom
	if shapeFrom.Before(from) {
		from = shapeFrom
	}
	report, err := historicalInputWindow(s.cfg.AnalysisIntervalMin, from, at)
	if err != nil {
		return nil, err
	}
	stage := s.catchUpHistory
	if stage == nil || !stage.report.Before.Equal(before) || stage.report.IntervalMinutes != report.IntervalMinutes ||
		!stage.forecastFrom.Equal(forecastFrom) || !stage.shapeFrom.Equal(shapeFrom) {
		stage = &catchUpHistory{historicalReadBatch: historicalReadBatch{report: report}, forecastFrom: forecastFrom, shapeFrom: shapeFrom}
		s.catchUpHistory = stage
	}
	return stage, nil
}

func (stage *catchUpHistory) read(ctx context.Context, root string) error {
	if stage.ready {
		return workCheck(ctx)
	}
	err := stage.advance(ctx, root, func(day historicalDay) {
		if !day.date.Before(stage.forecastFrom) {
			stage.forecast = appendForecastDay(stage.forecast, day, stage.report.IntervalMinutes)
		}
		if !day.date.Before(stage.shapeFrom) {
			stage.shape.add(day)
		}
	})
	if err != nil {
		return err
	}
	stage.forecastReport = stage.reportFrom(stage.forecastFrom)
	sortForecastDays(stage.forecast)
	stage.shape.report = stage.reportFrom(stage.shapeFrom)
	stage.shape.finish()
	stage.ready = true
	return nil
}

func (stage *catchUpHistory) reportFrom(cut time.Time) HistoricalInputReport {
	report := stage.report
	first := sort.Search(len(report.Files), func(i int) bool { return !report.Files[i].Date.Before(cut) })
	report.From, report.Files = cut, report.Files[first:]
	return report
}
