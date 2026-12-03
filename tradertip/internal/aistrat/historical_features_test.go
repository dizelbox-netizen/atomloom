package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func historicalFeaturesFixture(t *testing.T) (Config, []Bar) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.AnalysisIntervalMin = 1
	var bars []Bar
	// Small/missing sessions and boundaries inside the first120 observations
	// exercise both short warmup and previous/week anchors across chunks.
	for day := 0; day < 8; day++ {
		for i := 0; i < 90; i++ {
			p := 100 + float64(day) + float64(i)*.01 + math.Sin(float64(i))*.2
			bars = append(bars, Bar{Time: time.Date(2018, 1, 10+day, 10, i, 0, 0, mskZone), Open: p, High: p + .3, Low: p - .3, Close: p + .05, Volume: 1000 + float64(i), DurationMinutes: 1})
		}
	}
	return cfg, bars
}

func TestHistoricalFeaturesExactLegacyKernelAndCausalAnchors(t *testing.T) {
	cfg, bars := historicalFeaturesFixture(t)
	s := NewAIStrategy(cfg, nil)
	legacy := s.makeRecordsWithContext(context.Background(), "SBER", bars, strategy.NewSet(strategy.SetConfig{}))
	got, err := historicalRecordsContext(context.Background(), cfg, "SBER", bars)
	if err != nil || len(got) != len(legacy) {
		t.Fatal(len(got), len(legacy), err)
	}
	for i, row := range got {
		day := int(forecastDate(row.Bar.Time).Sub(forecastDate(bars[0].Time)) / (24 * time.Hour))
		if day > 0 {
			last := bars[day*90-1].Close
			if math.Abs(row.RetDayPct-(row.Bar.Close/last-1)*100) > 1e-12 || math.Abs(row.GapPct-(bars[day*90].Open/last-1)*100) > 1e-12 {
				t.Fatal("preceding close not supplied-source causal", i, row)
			}
		}
		if day >= 5 {
			last := bars[(day-4)*90-1].Close
			if math.Abs(row.RetWeekPct-(row.Bar.Close/last-1)*100) > 1e-12 {
				t.Fatal("fifth preceding session incorrect", i, row.RetWeekPct)
			}
		} else if row.RetWeekPct != 0 {
			t.Fatal("invented fifth session", i)
		}
		row.GapPct, row.RetDayPct, row.RetWeekPct = 0, 0, 0
		if !reflect.DeepEqual(row, legacy[i]) {
			t.Fatal("non-anchor legacy feature changed", i)
		}
	}
}

func TestHistoricalFeaturesEveryChunkBoundaryMatchesOnePass(t *testing.T) {
	cfg, bars := historicalFeaturesFixture(t)
	want, err := historicalRecordsContext(context.Background(), cfg, "SBER", bars)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 7, 59, 60, 89, 90, 119, 120, 121, 500} {
		f, err := NewHistoricalFeatureStream(cfg, "SBER", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		var got []BarRecord
		for i, bar := range bars {
			row, ready, err := f.Push(context.Background(), bar)
			if err != nil {
				t.Fatal(err)
			}
			if ready {
				got = append(got, row)
			}
			if (i+1)%size == 0 {
				raw, id, err := f.Checkpoint()
				if err != nil || len(raw) > 100000 {
					t.Fatal(len(raw), err)
				}
				f, err = NewHistoricalFeatureStream(cfg, "SBER", raw, id)
				if err != nil {
					t.Fatal(i, err)
				}
			}
		}
		a, _ := json.Marshal(want)
		b, _ := json.Marshal(got)
		if !bytes.Equal(a, b) {
			t.Fatal("checkpoint boundary changes feature sequence", size)
		}
	}
}

func TestHistoricalFeaturesRejectsChangedStateAndRequest(t *testing.T) {
	cfg, bars := historicalFeaturesFixture(t)
	f, err := NewHistoricalFeatureStream(cfg, "SBER", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, bar := range bars[:200] {
		if _, _, err := f.Push(context.Background(), bar); err != nil {
			t.Fatal(err)
		}
	}
	raw, id, err := f.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"bytes", "ticker", "configuration", "hash", "oversized", "sequence", "anchor"} {
		t.Run(kind, func(t *testing.T) {
			input := append([]byte(nil), raw...)
			digest := id
			ticker := "SBER"
			changed := cfg
			switch kind {
			case "bytes":
				input[0] = '['
			case "ticker":
				ticker = "GAZP"
			case "configuration":
				changed.MinGate.WindowBars++
			case "hash":
				digest = trainingHash([]byte("other"))
			case "oversized":
				input = make([]byte, historicalFeatureStateBytes+1)
				digest = trainingHash(input)
			case "sequence", "anchor":
				var state historicalFeatureSnapshot
				if json.Unmarshal(input, &state) != nil {
					t.Fatal("fixture")
				}
				if kind == "sequence" {
					state.Bars[1] = state.Bars[0]
				} else {
					state.Previous[0].Day = state.Day.AddDate(0, 0, 1)
				}
				input, _ = json.Marshal(state)
				digest = trainingHash(input)
			}
			if _, err := NewHistoricalFeatureStream(changed, ticker, input, digest); err == nil {
				t.Fatal("changed checkpoint accepted", kind)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := f.Push(ctx, bars[200]); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, _, err := f.Push(context.Background(), bars[199]); err == nil {
		t.Fatal("duplicate accepted")
	}
	again, hash, err := f.Checkpoint()
	if err != nil || hash != id || !bytes.Equal(again, raw) {
		t.Fatal("refused input mutated feature state", err)
	}
}

func TestHistoricalFeaturesSessionGapAndCheckpointOwnership(t *testing.T) {
	cfg, bars := historicalFeaturesFixture(t)
	f, err := NewHistoricalFeatureStream(cfg, "SBER", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bars[:90] {
		if _, _, err := f.Push(context.Background(), b); err != nil {
			t.Fatal(err)
		}
	}
	raw, id, err := f.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := NewHistoricalFeatureStream(cfg, "SBER", raw, id)
	if err != nil {
		t.Fatal(err)
	}
	raw[0] = '[' // caller-owned bytes cannot alias restored state
	b := bars[90]
	b.Time = b.Time.AddDate(0, 0, 30)
	row, ready, err := restored.Push(context.Background(), b)
	if err != nil || !ready || row.GapPct != 0 || row.RetDayPct != 0 || row.RetWeekPct != 0 {
		t.Fatal("expired/missing sessions invented anchors", row, err)
	}
	if raw, hash, err := restored.Checkpoint(); err != nil {
		t.Fatal(err)
	} else if _, err := NewHistoricalFeatureStream(cfg, "SBER", raw, hash); err != nil {
		t.Fatal(err)
	}
}
