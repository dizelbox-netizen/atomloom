package aistrat

import (
	"reflect"
	"testing"
	"time"
)

func TestChartLabelsUsesCompleteDisplayedBuckets(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Reversal.Enabled = false
	model := &AIStrategy{cfg: cfg, anl: NewDayAnalyzer(cfg, nil, nil)}
	day := time.Date(2026, 7, 7, 0, 0, 0, 0, mskZone)
	now := day.Add(12 * time.Hour)
	var minutes []BarRecord
	for i, p := range []float64{100, 99, 98, 99, 101, 100, 102, 101} {
		for m := 0; m < 5; m++ {
			minutes = append(minutes, BarRecord{Ticker: "OZON", Bar: Bar{Time: day.Add(10*time.Hour + time.Duration(i*5+m)*time.Minute), DurationMinutes: 1, Open: p, High: p + .1, Low: p - .1, Close: p, Volume: 1}})
		}
	}
	want := model.labelAllDay(minutes)
	if len(want) != 2 || len(want[0].TakeProfits) != 2 {
		t.Fatalf("bad fixture %+v", want)
	}
	got, _, issue := model.ChartLabels(day, "OZON", minutes, now)
	if issue != "" || !reflect.DeepEqual(want, got) {
		t.Fatalf("minute %s %+v", issue, got)
	}
	mixed := append([]BarRecord(nil), minutes[:20]...)
	for i := 20; i < len(minutes); i += 5 {
		r := minutes[i]
		r.Bar.DurationMinutes = 5
		r.Bar.Volume = 5
		mixed = append(mixed, r)
	}
	got, _, issue = model.ChartLabels(day, "OZON", mixed, now)
	if issue != "" || !reflect.DeepEqual(want, got) {
		t.Fatalf("mixed %s %+v", issue, got)
	}
	got, _, issue = model.ChartLabels(day, "OZON", minutes, minutes[34].Bar.Time)
	if issue != "" || len(got) != 2 || got[0].ExitPrice != 101.1 {
		t.Fatalf("future used %s %+v", issue, got)
	}
	for _, invalid := range [][]BarRecord{minutes[:9], append([]BarRecord{minutes[0]}, minutes...), append([]BarRecord{minutes[1]}, minutes...), nil} {
		if p, n, w := model.ChartLabels(day, "OZON", invalid, now); p != nil || n != nil || w == "" {
			t.Fatal("invalid input accepted")
		}
	}
	if _, _, w := model.ChartLabels(day, "SBER", minutes, now); w == "" {
		t.Fatal("foreign ticker")
	}
	if _, _, w := model.ChartLabels(day.AddDate(0, 0, -1), "OZON", minutes, now); w == "" {
		t.Fatal("foreign day")
	}
	wrong := append([]BarRecord(nil), minutes...)
	wrong[0].Bar.DurationMinutes = 0
	if _, _, w := model.ChartLabels(day, "OZON", wrong, now); w == "" {
		t.Fatal("unknown duration")
	}
	hole := append(append([]BarRecord(nil), minutes[:10]...), minutes[11:]...)
	got, _, _ = model.ChartLabels(day, "OZON", hole, now)
	for _, p := range got {
		if p.Bar.Time.Equal(minutes[10].Bar.Time) {
			t.Fatal("partial bucket turned into a pivot")
		}
	}
}
