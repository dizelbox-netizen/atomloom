package main

import (
	"context"
	"math"
	"reflect"
	"testing"
	"time"
	"tradertip/internal/sessioncalendar"
)

func TestHistoryForecastEndOfDay(t *testing.T) {
	days, closes, at := forecastFixture(85)
	p := []sessioncalendar.Phase{{From: at.Add(-time.Hour), Until: at.Add(245 * time.Minute)}, {From: at.Add(251 * time.Minute), Until: at.Add(540 * time.Minute)}}
	for i := range days {
		for j := 1; j <= 108; j++ {
			days[i].close[chartMinute(at)/5+j] = 100 + float64(j)/10
		}
		days[i].close[chartMinute(at)/5+68] = 0
	}
	run := func() historyForecast {
		return calculateHistoryDay(context.Background(), days, closes, at, p[0].From, p[1].Until, p)
	}
	f := run()
	if len(f.Points) != 106 || !f.DayEnd.Equal(p[1].Until) {
		t.Fatal(len(f.Points), f.DayEnd)
	}
	for _, v := range f.Points {
		if v.Minutes == 250 || v.Minutes == 340 || v.Checks != 60 || v.Covered != 60 || v.ErrorPct > 1e-8 || math.Abs(v.Median-(100+float64(v.Minutes)/50)) > 1e-8 {
			t.Fatal(v)
		}
	}
	if f.Points[len(f.Points)-1].Minutes != 540 {
		t.Fatal("lost last close")
	}
	for j := 1; j <= 108; j++ {
		closes[at.Add(time.Duration(j)*trajectoryStep).UnixNano()] = 999
	}
	more := days[0]
	more.date = at.Format(time.DateOnly)
	more.close[chartMinute(at)/5+108] = 8000
	days = append(days, more)
	if !reflect.DeepEqual(f, run()) {
		t.Fatal("future closes changed the displayed scenario")
	}
}
