package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
)

func TestAIReportMarksDisplayedHistoryWithoutWholeArchive(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Reversal.Enabled = false
	d.SetAI(aistrat.NewAIStrategy(cfg, func(string) {}))
	calls := 0
	d.br = forecastSandboxBroker{&fakeBroker{}, func(_ context.Context, symbol string, minutes int, from, to time.Time) ([]moex.Candle, error) {
		calls++
		var out []moex.Candle
		for i, p := range []float64{100, 99, 98, 99, 101, 100, 102, 101} {
			out = append(out, moex.Candle{Begin: from.Add(10*time.Hour + time.Duration(i)*5*time.Minute), Open: p, High: p + .1, Low: p - .1, Close: p, Volume: 10})
		}
		return out, nil
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=report&ticker=FESH&day="+day.Format(time.DateOnly), nil)
	d.handler().ServeHTTP(w, req)
	var response struct {
		Bars            []aiReportBar
		Points          []aistrat.LabeledBar
		AnnotationIssue string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != 200 {
		t.Fatalf("report %d %v", w.Code, err)
	}
	if calls != 1 || len(response.Bars) != 8 || response.AnnotationIssue != "" || len(response.Points) != 2 {
		t.Fatalf("calls %d bars %d points %d issue %s", calls, len(response.Bars), len(response.Points), response.AnnotationIssue)
	}
	entry := response.Points[0]
	if entry.Target != aistrat.TargetBuy || entry.Bar.Close != 98 || entry.ExitPrice != 102.1 || len(entry.TakeProfits) != 2 {
		t.Fatalf("wrong take profits %+v", entry)
	}
	if rows := d.ai.DayBars(day, "FESH"); len(rows) > 0 {
		t.Fatal("display data written into archive")
	}
}
