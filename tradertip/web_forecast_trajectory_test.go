package main

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

func TestAnalogueTrajectoryUsesCompleteStockPaths(t *testing.T) {
	at := time.Date(2026, 12, 2, 13, 30, 0, 0, risk.MSK)
	prefix := []float64{97, 98, 99, 100}
	past := []chartTrajectoryDay{
		{closed: map[int]float64{795: 97, 800: 98, 805: 99, 810: 100, 815: 102, 820: 101, 825: 104}},
		{closed: map[int]float64{795: 194, 800: 196, 805: 198, 810: 200, 815: 204, 820: 202, 825: 208}},
		{closed: map[int]float64{795: 48.5, 800: 49, 805: 49.5, 810: 50, 815: 51, 820: 50.5, 825: 52}},
		{closed: map[int]float64{795: 97, 800: 98, 805: 99, 810: 100, 815: 300, 825: 350}},
	}
	points, count := analogueTrajectory(past, prefix, at, at.Add(15*time.Minute), 1)
	if count != 3 || len(points) != 4 {
		t.Fatalf("incomplete historical tail entered the trajectory: %+v", points)
	}
	for i, want := range []float64{100, 102, 101, 104} {
		if math.Abs(points[i].Price-want) > 1e-9 || points[i].Time != at.Add(time.Duration(i)*trajectoryStep).Format(time.RFC3339) {
			t.Fatalf("wrong historical price path: %+v", points)
		}
	}
	target := at.Add(2 * trajectoryStep)
	if !steerTrajectory(points, []AI2Point{{Time: target, Price: 110}}, at) {
		t.Fatal("the native AI2 target was not used")
	}
	if points[0].Price != 100 || points[2].Price != 110 || math.Abs(points[3].Price/110-104.0/101) > 1e-9 {
		t.Fatalf("adjustment moved the observed anchor, missed the model estimate, or lost the historical continuation: %+v", points)
	}
}

func TestChartTrajectorySpansBothTradingPhasesFromSliderMinute(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 2, h, m, 0, 0, risk.MSK) }
	anchor, selected := at(18, 50), at(18, 53)
	phases := []sessioncalendar.Phase{
		{From: at(9, 10), Until: at(18, 55)},
		{From: at(19, 1), Until: at(19, 15)},
	}
	times := chartTrajectoryTimes(selected, phases)
	for i, want := range []time.Time{selected, at(18, 55), at(19, 5), at(19, 10), at(19, 15)} {
		if len(times) != 5 || !times[i].Equal(want) {
			t.Fatalf("forecast grid includes non-trading time or cuts off the evening: %v", times)
		}
	}
	prior := chartTrajectoryDay{closed: map[int]float64{
		1125: 99, 1130: 100, 1135: 102, 1145: 101, 1150: 103, 1155: 104,
	}}
	for _, stride := range []int{1, 3} {
		points, count := projectedChartTrajectory([]chartTrajectoryDay{prior, prior, prior},
			[]float64{99, 100}, anchor, times, stride)
		if count != 3 || len(points) != 5 || points[0].Time != selected.Format(time.RFC3339) ||
			points[0].Price != 100 || math.Abs(points[4].Price-104) > 1e-9 {
			t.Fatalf("stride %d lost the anchor or historical continuation: %v", stride, points)
		}
	}
}

func TestAnalogueTrajectoryWithShortHistoricalGaps(t *testing.T) {
	at := time.Date(2026, 12, 3, 14, 50, 0, 0, risk.MSK)
	anchor := chartMinute(at)
	observed := map[int]float64{anchor - 25: 95, anchor - 20: 0, anchor - 15: 97,
		anchor - 10: 98, anchor - 5: 99, anchor: 100, anchor + 10: 104, anchor + 15: 103}
	days := interpolateChartHistory([]chartTrajectoryDay{{closed: observed}, {closed: observed}, {closed: observed}})
	if days[0].closed[anchor+5] != 0 || days[0].historicalPrice(anchor-20) != 0 || days[0].historicalPrice(anchor+20) != 0 {
		t.Fatal("interpolation changed recorded prices, overwrote a conflict or extrapolated past the sample")
	}
	points, n := analogueTrajectory(days, []float64{97, 98, 99, 100}, at, at.Add(15*time.Minute), 1)
	if n != 3 || len(points) != 4 || points[0].Price != 100 || math.Abs(points[1].Price-102) > 1e-9 {
		t.Fatalf("short gaps prevented a complete path: %+v", points)
	}
}

func TestChartTrajectoryIncludesPartialCloseAndMarksShortBreak(t *testing.T) {
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 2, hour, minute, 0, 0, risk.MSK) }
	selected := at(18, 53)
	phases := []sessioncalendar.Phase{
		{From: at(9, 10), Until: at(18, 57)},
		{From: at(18, 58), Until: at(19, 7)},
	}
	times := chartTrajectoryTimes(selected, phases)
	want := []time.Time{selected, at(18, 55), at(18, 57), at(19, 0), at(19, 5), at(19, 7)}
	if len(times) != len(want) {
		t.Fatalf("unexpected times: %v", times)
	}
	for i, time := range want {
		if !times[i].Equal(time) {
			t.Fatalf("unexpected times: %v", times)
		}
	}
	breaks := chartTrajectoryBreaks(times, phases)
	if len(breaks) != 1 || !breaks[0].Equal(at(19, 0)) {
		t.Fatalf("short break missing: %v", breaks)
	}
}

func TestForecastUsesLastMinuteCloseAndM15KeepsPhaseEndpoints(t *testing.T) {
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 2, hour, minute, 0, 0, risk.MSK) }
	selected := at(12, 13)
	closes := chartCloseSeries{at(12, 10).UnixNano(): 100, selected.UnixNano(): 101, at(12, 14).UnixNano(): 80}
	clock, seed := latestTrajectoryClose(closes, selected)
	if !clock.Equal(selected) || seed != 101 {
		t.Fatalf("forecast used a different closing price: %v %v", clock, seed)
	}
	times := []time.Time{selected, at(12, 15), at(12, 20), at(12, 25), at(12, 30), at(12, 37), at(12, 40)}
	prices := []float64{100, 101, 110, 111, 102, 99, 103}
	points := make([]aistrat.ForecastPoint, len(times))
	for i, stamp := range times {
		points[i] = aistrat.ForecastPoint{Time: stamp.Format(time.RFC3339), Price: prices[i]}
	}
	calibrateChartPath(points, seed)
	same := func(i int) bool {
		return math.Abs(points[i].Price-seed*math.Pow(prices[i]/prices[0], chartHistoricalMoveShare)) < 1e-9
	}
	smoothChartM15(points, times, []time.Time{times[5]})
	if !same(0) || !same(1) || !same(4) || !same(5) || !same(6) || same(2) || same(3) {
		t.Fatalf("unexpected interpolation across the session: %+v", points)
	}
}
