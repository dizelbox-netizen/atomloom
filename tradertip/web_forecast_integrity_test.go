package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

func apiForecastIntegrityRead(t *testing.T, ai *aistrat.AIStrategy, day time.Time, cut string) aiForecastAtResp {
	t.Helper()
	d := &dashboard{ai: ai}
	w := httptest.NewRecorder()
	d.apiAIForecastAtHandler(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy/forecast-at?ticker=SBER&day="+day.Format("2006-01-02")+"&t="+cut, nil))
	var r aiForecastAtResp
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
		t.Fatal("forecast HTTP contract", w.Code)
	}
	return r
}

func TestAPIForecastIntegrityUnclosedCandleCannotChangeCurve(t *testing.T) {
	now := time.Now().In(mskZone)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, mskZone).AddDate(0, 0, -2)
	read := func(price float64) aiForecastAtResp {
		cfg := aistrat.DefaultConfig()
		cfg.Storage.Path = t.TempDir()
		cfg.Shape.MinDays = 1
		cfg.Shape.PathEnabled = false
		cfg.Model.CatchUpOnStart = false
		root, err := cfg.Dir("raw")
		if err != nil {
			t.Fatal(err)
		}
		writeRawDay(t, root, day.AddDate(0, 0, -1), "SBER")
		ai := aistrat.NewAIStrategy(cfg, nil)
		if err := ai.StartupResearchContext(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		writeDeclaredAIForecastDay(t, root, day, "SBER", []float64{100, price, 200})
		return apiForecastIntegrityRead(t, ai, day, "10:05")
	}
	a, b := read(1000), read(2)
	if len(a.Forecast) == 0 || a.ForecastSource == nil || a.ForecastSource.Method != "shape" {
		t.Fatalf("historical shape fixture unavailable: %+v", a.ForecastSource)
	}
	if !reflect.DeepEqual(a.Forecast, b.Forecast) {
		t.Fatal("HTTP historical forecast used the not-yet-closed 10:05 candle")
	}
	for _, point := range a.Forecast {
		at, err := time.Parse(time.RFC3339Nano, point.Time)
		if err != nil || !at.After(day.Add(10*time.Hour+5*time.Minute)) {
			t.Fatal("forecast point at or before cutoff")
		}
	}
}

func TestAPIForecastIntegrityUnknownSparseSourceCannotInventCoverage(t *testing.T) {
	day := time.Date(2026, 9, 21, 0, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, day.Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var raw strings.Builder
	for i := 0; i < 3; i++ {
		at := day.Add(10*time.Hour + time.Duration(i*5)*time.Minute)
		fmt.Fprintf(&raw, "%s\t100\t101\t99\t100\t100\t0,0\t\t0\n", at.Format(time.RFC3339))
	}
	if err := os.WriteFile(filepath.Join(dir, "SBER.txt"), []byte(raw.String()), 0600); err != nil {
		t.Fatal(err)
	}
	r := apiForecastIntegrityRead(t, ai, day, "10:15")
	if len(r.Bars) != 0 || len(r.Forecast) != 0 || r.Plan != nil {
		t.Fatal("unitless legacy source acquired chart/trading admission")
	}
}
