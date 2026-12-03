package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

type importStub struct {
	calls int
	apply func(int, string) (aistrat.BackfillResult, error)
}

func (s *importStub) BackfillTickerRangeContext(_ context.Context, _ string, _ []aistrat.Bar, _ int, _ time.Time, after string) (aistrat.BackfillResult, error) {
	s.calls++
	return s.apply(s.calls, after)
}

func TestImportHistoricalSeriesStopsWithoutProgress(t *testing.T) {
	day := time.Date(2018, 1, 10, 10, 0, 0, 0, time.FixedZone("MSK", 10800))
	bars := []aistrat.Bar{{Time: day}}
	for _, kind := range []string{"budget", "review", "partial_without_error", "foreign_cursor"} {
		t.Run(kind, func(t *testing.T) {
			s := &importStub{apply: func(_ int, _ string) (aistrat.BackfillResult, error) {
				out := aistrat.BackfillResult{RemainingDays: 1}
				switch kind {
				case "budget":
					return out, aistrat.ErrWorkBudget
				case "review":
					return out, aistrat.ErrDailyResearchReview
				case "foreign_cursor":
					out.NextAfterDay = "2018-01-11"
					return out, aistrat.ErrWorkBudget
				default:
					return out, nil
				}
			}}
			if _, err := importHistoricalSeries(context.Background(), s, "SBER", bars, 1, day.Add(time.Minute)); err == nil || s.calls != 1 {
				t.Fatal("unbounded or false-complete import", s.calls, err)
			}
		})
	}
}

func TestImportHistoricalSeriesAcknowledgesFinalMetadata(t *testing.T) {
	day := time.Date(2018, 1, 10, 10, 0, 0, 0, time.FixedZone("MSK", 10800))
	s := &importStub{apply: func(call int, after string) (aistrat.BackfillResult, error) {
		if call == 1 {
			return aistrat.BackfillResult{Labeled: 3, NextAfterDay: "2018-01-10"}, aistrat.ErrWorkBudget
		}
		if after != "2018-01-10" {
			return aistrat.BackfillResult{}, fmt.Errorf("lost cursor")
		}
		return aistrat.BackfillResult{}, nil
	}}
	if n, err := importHistoricalSeries(context.Background(), s, "SBER", []aistrat.Bar{{Time: day}}, 1, day.Add(time.Minute)); err != nil || n != 3 || s.calls != 2 {
		t.Fatal(n, s.calls, err)
	}
}

func TestImportHistoricalSeriesActualBoundedContinuation(t *testing.T) {
	zone := time.FixedZone("MSK", 10800)
	var bars []aistrat.Bar
	for day := 0; day < 3; day++ {
		for minute := 0; minute < 600; minute++ {
			p := 100 + .02*float64(minute) + math.Sin(float64(minute))*.2
			bars = append(bars, aistrat.Bar{Time: time.Date(2018, 1, 10+day, 10, 0, 0, 0, zone).Add(time.Duration(minute) * time.Minute), Open: p, High: p + .3, Low: p - .3, Close: p + .05, Volume: 1000 + float64(minute)})
		}
	}
	makeAI := func(maxDays int) *aistrat.AIStrategy {
		cfg := aistrat.DefaultConfig()
		cfg.Storage.Path = t.TempDir()
		cfg.AnalysisIntervalMin = 1
		cfg.Model.Trees, cfg.Model.Depth = 4, 2
		cfg.CatchUpWork.MaxDays = maxDays
		return aistrat.NewAIStrategy(cfg, nil)
	}
	asOf := bars[len(bars)-1].Time.Add(time.Minute)
	bounded, full := makeAI(1), makeAI(7)
	n, err := importHistoricalSeries(context.Background(), bounded, "SBER", bars, 1, asOf)
	if err != nil || n == 0 {
		t.Fatal("actual bounded import", n, err)
	}
	one, err := full.BackfillTickerAtContext(context.Background(), "SBER", bars, 1, asOf)
	if err != nil || one.Labeled != n || one.RemainingDays != 0 {
		t.Fatal("full comparison", one, err)
	}
	a, err := bounded.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := full.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) || bounded.DatasetSize() != len(a) || full.DatasetSize() != len(b) {
		t.Fatal("bounded continuation changed actual labels", len(a), len(b))
	}
	if _, err := bounded.InvalidateTrainingCoverageContext(context.Background(), time.Time{}, asOf); err == nil || errors.Is(err, aistrat.ErrWorkBudget) {
		t.Fatal("invalid request was not validated", err)
	}
}
