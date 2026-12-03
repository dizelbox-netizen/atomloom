package aistrat

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func rawCaptureRows(day time.Time, count, interval int) []BarRecord {
	bars := make([]Bar, count)
	for i := range bars {
		p := 100 + float64(i%11)/7
		bars[i] = Bar{Time: day.Add(time.Duration(600+i*interval) * time.Minute), DurationMinutes: interval, Open: p, High: p + 1, Low: p - 1, Close: p + 0.25, Volume: float64(100 + i)}
	}
	return rawObservations("SYNTH", bars)
}

func TestRawObservationPreciseRoundTrip(t *testing.T) {
	for _, n := range []int{1, 5, 15, 60, 1440} {
		t.Run(time.Duration(n).String(), func(t *testing.T) {
			row := rawCaptureRows(forecastDate(time.Now()), 1, n)[0]
			row.Bar.Time = marketBucket(row.Bar.Time, n)
			row.Bar.Open = 100.12345678901235
			row.Bar.Close = 100.23456789012346
			row.Bar.Volume = 1234567890123456
			row.Bar.Time = row.Bar.Time.UTC()
			line := encodeLine(row)
			if strings.Count(line, "\t") != 6 || !strings.Contains(line, "@raw:") {
				t.Fatal("raw observation includes fabricated feature columns")
			}
			for _, decode := range []func(string, string) (BarRecord, bool){decodeLine, decodeLineSlim} {
				got, ok := decode(row.Ticker, strings.TrimSuffix(line, "\n"))
				row.Bar.Time = row.Bar.Time.In(mskZone)
				if !ok || !reflect.DeepEqual(row, got) || forecastSourceMinutes(got) != n {
					t.Fatal("raw precision/context round trip", row, got)
				}
				if _, err := BuildFeaturesChecked(DefaultConfig(), got); err == nil {
					t.Fatal("raw became a ready feature row")
				}
			}
			row.Bar.Time = row.Bar.Time.In(mskZone)
			line = encodeLine(row)
			got, err := trainingRaw(row.Ticker, strings.TrimSuffix(line, "\n"), row.Bar.Time)
			if err != nil || encodeLine(got) != line {
				t.Fatal("pending recovery cannot preserve exact raw line", err)
			}
		})
	}
}

func TestRawObservationRejectsMalformedAndFabricatedFeatures(t *testing.T) {
	row := rawCaptureRows(forecastDate(time.Now()), 1, 1)[0]
	line := strings.TrimSuffix(encodeLine(row), "\n")
	bad := []string{
		strings.Replace(line, "@raw:", " @raw:", 1),
		strings.Replace(line, "@raw:", "@future:", 1),
		strings.Replace(line, RawOHLCVSchema, "raw_ohlcv_v99", 1),
		strings.Replace(line, `"intervalMinutes":1`, `"intervalMinutes":0`, 1),
		strings.Replace(line, `"intervalMinutes":1`, `"intervalMinutes":7`, 1),
		strings.Replace(line, `"intervalMinutes":1`, `"intervalMinutes":1,"intervalMinutes":5`, 1),
		strings.Replace(line, `"intervalMinutes":1`, `"intervalMinutes":1,"extra":0`, 1),
		strings.Replace(line, `"intervalMinutes":1`, `"intervalMinutes":null`, 1),
		line + "\t0", line + "{}", line[:strings.Index(line, "@raw:")] + "@raw:null",
	}
	for _, num := range []string{"NaN", "+Inf", "garbage", "0", "-1"} {
		p := strings.Split(line, "\t")
		p[1] = num
		bad = append(bad, strings.Join(p, "\t"))
	}
	p := strings.Split(line, "\t")
	p[3] = "200"
	bad = append(bad, strings.Join(p, "\t"))
	for _, b := range bad {
		if _, ok := decodeLine(row.Ticker, b); ok {
			t.Fatal("accepted malformed raw", b)
		}
	}
	for _, kind := range []string{"indicators", "strategies", "context", "derived", "nan", "fractional-volume", "interval", "ticker", "misaligned"} {
		t.Run(kind, func(t *testing.T) {
			r := row
			switch kind {
			case "indicators":
				r.Ind = []float64{0}
			case "strategies":
				r.Strats = []StrategyOut{{Name: "fake"}}
			case "context":
				r.Observation.HasPrevious = true
			case "derived":
				r.RangePos = 0.5
			case "fractional-volume":
				r.Bar.Volume = 123.5
			case "nan":
				r.Bar.Volume = math.NaN()
			case "interval":
				r.Observation.IntervalMinutes = 5
			case "ticker":
				r.Ticker = "../BAD"
			case "misaligned":
				r.Bar.Time = r.Bar.Time.Add(time.Second)
			}
			if r.Validate() == nil || encodeLine(r) != "invalid_raw_observation\n" {
				t.Fatal("raw feature/input corruption was serialized")
			}
		})
	}
	if _, ok := decodeLine("../BAD", line); ok {
		t.Fatal("unsafe raw ticker accepted")
	}
}

func TestRawObservationMixedHistoryAndLabelBoundary(t *testing.T) {
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	day := forecastDate(time.Now()).AddDate(0, 0, -2)
	raw := rawCaptureRows(day, 80, 1)
	bars := make([]Bar, len(raw))
	for i := range raw {
		bars[i] = raw[i].Bar
	}
	dense := s.buildRecords("SYNTH", bars)
	if len(dense) == 0 {
		t.Fatal("dense positive control unavailable")
	}
	legacy := mkBar(raw[0].Bar.Time.Add(-time.Minute), 99)
	legacy.Ticker = "SYNTH"
	legacy.Observation = ObservationContext{}
	var text strings.Builder
	rows := []BarRecord{legacy, raw[0], dense[len(dense)-1]}
	for _, r := range rows {
		text.WriteString(encodeLine(r))
	}
	path := s.rec.dayPath(day, "SYNTH")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text.String()), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readRawTrainingDay(cfg, day)
	if err == nil || len(got) != 0 {
		t.Fatal("mixed file silently admitted unitless legacy row", err, got)
	}
	if got := s.DayBars(day, "SYNTH"); len(got) != 0 {
		t.Fatal("chart admitted a verified subset of unverified file")
	}
	// Replace only this synthetic fixture with the two explicitly declared rows.
	if err := os.WriteFile(path, []byte(encodeLine(raw[0])+encodeLine(dense[len(dense)-1])), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = readRawTrainingDay(cfg, day)
	if err != nil || len(got) != 2 || got[0].Observation.Schema != RawOHLCVSchema || got[1].Observation.Schema != DenseFeatureSchema {
		t.Fatal("declared raw/dense compatibility", err, got)
	}
	if got := s.DayBars(day, "SYNTH"); len(got) != 2 || got[0].Bar.Close != raw[0].Bar.Close {
		t.Fatal("chart lost declared raw-only bars")
	}
	row := LabeledBar{BarRecord: raw[0], Target: TargetBuy, LabelKnownAt: raw[0].Bar.Time.Add(time.Hour)}
	if _, ok := decodeDatasetLine(row.Ticker, encodeDatasetLine(row)); ok {
		t.Fatal("raw OHLCV admitted as labeled feature row")
	}
	if err := appendTrainingRowsContext(context.Background(), cfg, map[string]string{}, []LabeledBar{row}, nil); err == nil {
		t.Fatal("raw labeled publication accepted")
	}
	good := LabeledBar{BarRecord: dense[len(dense)-1], Target: TargetHold, LabelKnownAt: dense[len(dense)-1].Bar.Time.Add(time.Hour)}
	if _, ok := decodeDatasetLine(good.Ticker, encodeDatasetLine(good)); !ok {
		t.Fatal("dense label compatibility broken")
	}
}
