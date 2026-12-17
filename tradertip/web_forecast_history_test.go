package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"tradertip/internal/risk"
)

func forecastFixture(count int) ([]historyDay, chartCloseSeries, time.Time) {
	at := time.Date(2026, 12, 15, 14, 50, 0, 0, risk.MSK)
	closes := make(chartCloseSeries)
	for j := 0; j <= 12; j++ {
		closes[at.Add(-time.Duration(j)*trajectoryStep).UnixNano()] = 100
	}
	days := make([]historyDay, count)
	slot := chartMinute(at) / 5
	for i := range days {
		day := &days[i]
		day.date = at.AddDate(0, 0, i-count).Format(time.DateOnly)
		for k := -12; k <= 24; k++ {
			day.close[slot+k] = 100 + float64(max(k, 0))
		}
	}
	return days, closes, at
}
func TestHistoryForecastNoLookahead(t *testing.T) {
	days, closes, at := forecastFixture(160)
	run := func() historyForecast {
		return calculateHistory(context.Background(), days, closes, at.Add(3*time.Minute), at.Add(-time.Hour), at.Add(2*time.Hour))
	}
	a := run()
	if len(a.Points) != 24 || len(a.Frames) != 4 || !a.At.Equal(at) {
		t.Fatal(a)
	}
	p := a.Points[11]
	if p.Checks != 60 || p.Covered != 60 || p.ErrorPct != 0 || math.Abs(p.FlatPct-12) > 1e-8 || math.Abs(p.Median-112) > 1e-8 || p.Neighbors != 32 || p.Up != 32 {
		t.Fatal(p)
	}
	closes[at.Add(time.Minute).UnixNano()] = 10
	closes[at.Add(trajectoryStep).UnixNano()] = 3000
	future := days[0]
	for j := 1; j <= 24; j++ {
		future.close[chartMinute(at)/5+j] = 999
	}
	for i := 0; i < 100; i++ {
		future.date = at.AddDate(0, 0, i).Format(time.DateOnly)
		days = append(days, future)
	}
	if !reflect.DeepEqual(a, run()) {
		t.Fatal("future prices affected history")
	}
}
func TestHistoryForecastWalkForward(t *testing.T) {
	days, closes, at := forecastFixture(25)
	days[24].close[chartMinute(at)/5+1] = 90
	f := calculateHistory(context.Background(), days, closes, at, at.Add(-time.Hour), at.Add(15*time.Minute))
	if len(f.Points) != 3 {
		t.Fatal(f)
	}
	p := f.Points[0]
	if p.Checks != 1 || p.Covered != 0 || math.Abs(p.ErrorPct-11) > 1e-8 || math.Abs(p.FlatPct-10) > 1e-8 {
		t.Fatal(p)
	}
	if historyPadding(make([]float64, 22)) != 0 {
		t.Fatal("not enough residuals")
	}
	residuals := make([]float64, 40)
	for i := range residuals {
		residuals[i] = float64(i)
	}
	if historyPadding(residuals) != 32 {
		t.Fatal("wrong rank")
	}
}
func TestHistoryForecastMissingAndBreak(t *testing.T) {
	days, closes, at := forecastFixture(27)
	check := func() historyForecast {
		return calculateHistory(context.Background(), days, closes, at, at.Add(-29*time.Minute), at.Add(18*time.Minute))
	}
	a := check()
	if !reflect.DeepEqual(a.Frames, []int{5, 15}) || len(a.Points) != 3 {
		t.Fatal(a)
	}
	for i := 0; i < 4; i++ {
		days[i].close[chartMinute(at)/5+2] = 0
	}
	if got := check(); len(got.Points) != 1 {
		t.Fatal("filled a missing target", got)
	}
	if got := calculateHistory(context.Background(), days[:23], closes, at, at.Add(-time.Hour), at.Add(time.Hour)); len(got.Points) != 0 || got.Reason == "" {
		t.Fatal(got)
	}
	closes[at.Add(-trajectoryStep).UnixNano()] = 0
	if got := check(); len(got.Points) != 0 || got.Reason == "" {
		t.Fatal(got)
	}
	delete(closes, at.UnixNano())
	if got := check(); got.Price != 0 || len(got.Points) != 0 {
		t.Fatal(got)
	}
}
func TestHistoryForecastPricesOnly(t *testing.T) {
	dir := t.TempDir()
	_, _, at := forecastFixture(0)
	folder := filepath.Join(dir, at.Format("2006/01/02"))
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "AAA.txt")
	row := func(i, price int) string {
		return fmt.Sprintf("2026-12-15T12:%02d:00+03:00\t100\t110\t95\t%d\t1\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":1}\n", i, price)
	}
	data := row(4, 100) + row(4, 101) + row(9, 102) + row(9, 102) + row(14, 103) + row(19, 104)
	write := func(text string) {
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(data)
	d, ok := readHistoryDay(dir, "AAA", at)
	if !ok || d.close[145] >= 0 || d.close[146] != 102 {
		t.Fatal("M1 time or conflict handling")
	}
	write(strings.ReplaceAll(data, "\"intervalMinutes\":1", "\"intervalMinutes\":5"))
	if _, ok := readHistoryDay(dir, "AAA", at); ok {
		t.Fatal("accepted M5 input")
	}
	if err := os.Symlink(file, filepath.Join(folder, "BBB.txt")); err != nil {
		t.Fatal(err)
	}
	if _, ok := readHistoryDay(dir, "BBB", at); ok {
		t.Fatal("symlink")
	}
	if _, ok := readHistoryDay(dir, "../AAA", at); ok {
		t.Fatal("path")
	}
}
