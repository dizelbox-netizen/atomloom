package aistrat

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func forecastTrainingDay() time.Time {
	now := time.Now().In(mskZone)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, mskZone)
}

func forecastTrainingFile(t *testing.T, root string, day time.Time, ticker string, source int, skip int) string {
	t.Helper()
	path := filepath.Join(root, day.Format("2006/01/02"), ticker+".txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	var raw strings.Builder
	for i := 0; i < 60*5/source; i++ {
		if i == skip {
			continue
		}
		price := 100 + .001*float64(i)
		r := BarRecord{Ticker: ticker, Bar: Bar{Time: day.Add(10*time.Hour + time.Duration(i*source)*time.Minute), DurationMinutes: source, Open: price, High: price, Low: price, Close: price, Volume: 100}, Observation: ObservationContext{Schema: DenseFeatureSchema, IntervalMinutes: source}, Ind: make([]float64, indicatorCount())}
		raw.WriteString(encodeLine(r))
	}
	if err := os.WriteFile(path, []byte(raw.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestForecastTrainingExcludesCurrentAndFutureDates(t *testing.T) {
	root, day := t.TempDir(), forecastTrainingDay()
	for _, offset := range []int{-1, 0, 1} {
		forecastTrainingFile(t, root, day.AddDate(0, 0, offset), "SBER", 5, -1)
	}
	days, err := collectForecastDays(root, 5, 10, day.Add(12*time.Hour))
	if err != nil || len(days) != 1 || !days[0].date.Equal(day.AddDate(0, 0, -1)) {
		t.Fatalf("only yesterday is available: series=%d err=%v", len(days), err)
	}
}

func TestForecastTrainingWindowIncludesWholeFirstDay(t *testing.T) {
	root, day := t.TempDir(), forecastTrainingDay()
	first := day.AddDate(0, 0, -5)
	forecastTrainingFile(t, root, first, "SBER", 5, -1)
	days, err := collectForecastDays(root, 5, 5, day.Add(12*time.Hour))
	if err != nil || len(days) != 1 || !days[0].date.Equal(first) {
		t.Fatalf("calendar window lost first day: series=%d err=%v", len(days), err)
	}
}

func TestForecastTrainingRejectsMalformedDuplicateAndMismatchedRows(t *testing.T) {
	for _, kind := range []string{"malformed", "duplicate", "date", "ohlc", "order"} {
		t.Run(kind, func(t *testing.T) {
			root, day := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -1)
			path := forecastTrainingFile(t, root, day, "SBER", 5, -1)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
			switch kind {
			case "malformed":
				raw = append(raw, []byte("broken\n")...)
			case "duplicate":
				raw = append(raw, []byte(lines[len(lines)-1]+"\n")...)
			case "date":
				raw = bytes.ReplaceAll(raw, []byte(day.Format("2006-01-02")), []byte(day.AddDate(0, 0, -1).Format("2006-01-02")))
			case "ohlc":
				parts := strings.Split(lines[0], "\t")
				parts[1] = "NaN"
				lines[0] = strings.Join(parts, "\t")
				raw = []byte(strings.Join(lines, "\n") + "\n")
			case "order":
				lines[0], lines[1] = lines[1], lines[0]
				raw = []byte(strings.Join(lines, "\n") + "\n")
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if days, err := collectForecastDays(root, 5, 10, forecastTrainingDay()); err == nil || len(days) != 0 {
				t.Fatalf("invalid %s history accepted: series=%d err=%v", kind, len(days), err)
			}
		})
	}
}

func TestForecastTrainingDoesNotBridgeMissingCandle(t *testing.T) {
	root, day := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -1)
	// Bucket 30 lacks its last minute: 30 complete buckets before, 29 after.
	// Neither contiguous segment has the 42 prices required for one example.
	forecastTrainingFile(t, root, day, "SBER", 1, 30*5+4)
	days, err := collectForecastDays(root, 5, 10, forecastTrainingDay())
	if err != nil || len(days) != 0 {
		t.Fatalf("missing candle became a continuous training path: series=%d err=%v", len(days), err)
	}
}

func TestForecastTrainingSameDateNeverBecomesValidation(t *testing.T) {
	cfg := trainingTestConfig(t)
	var logs []string
	s := NewAIStrategy(cfg, func(line string) { logs = append(logs, line) })
	root, day := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -1)
	for _, ticker := range []string{"SBER", "GAZP"} {
		forecastTrainingFile(t, root, day, ticker, 5, -1)
	}
	n, err := s.buildForecastNet(root, time.Time{})
	if err != nil || n != 38 {
		t.Fatalf("two 60-bar series contain exactly 2*(60-40-1)=38 training examples: %d %v", n, err)
	}
	if strings.Contains(strings.Join(logs, "\n"), "валидация на отложенном периоде") {
		t.Fatal("assets from the same date were called an independent validation period")
	}
}

func TestForecastTrainingCountsOnlyTrainAndInvalidatesCache(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	root, day := t.TempDir(), forecastTrainingDay()
	for i := 1; i <= 3; i++ {
		forecastTrainingFile(t, root, day.AddDate(0, 0, -i), "SBER", 5, -1)
	}
	epoch := s.forecastEpoch.Load()
	n, err := s.buildForecastNet(root, time.Time{})
	if err != nil || n != 38 {
		t.Fatalf("two train dates = 38 examples; 19 validation examples stay out: %d %v", n, err)
	}
	if s.forecastEpoch.Load() == epoch {
		t.Fatal("forecast cache retained old model epoch")
	}
}

func TestForecastTrainingWarmupConsumesWholeBoundaryDate(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	root, first := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -10)
	forecastTrainingFile(t, root, first, "SBER", 5, -1)
	// The minimum of 30 series is reached inside this date; none of that
	// date's 30 assets may be evaluated after the model has seen its peers.
	for i := 0; i < 30; i++ {
		forecastTrainingFile(t, root, first.AddDate(0, 0, 1), fmt.Sprintf("T%02d", i), 5, -1)
	}
	last := first.AddDate(0, 0, 2)
	forecastTrainingFile(t, root, last, "SBER", 5, -1)
	report, err := s.WalkForwardForecast(root, 730, 1, 10, 1)
	if err != nil || len(report.Blocks) != 1 || report.Blocks[0].From != last.Format("2006-01-02") || report.EvalDays != 1 {
		t.Fatalf("warmup split date between training and OOS: report=%+v err=%v", report, err)
	}
}

func TestForecastTrainingRejectedHistoryDoesNotReplaceModel(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	s.fnet = newFnet() // explicit stored test model, not a startup forecast
	before := s.fnet
	if err := before.save(s.forecastNetPath()); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(s.forecastNetPath())
	if err != nil {
		t.Fatal(err)
	}
	root, day := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -1)
	path := forecastTrainingFile(t, root, day, "SBER", 5, -1)
	if err := os.WriteFile(path, []byte("broken\n"), 0600); err != nil {
		t.Fatal(err)
	}
	epoch := s.forecastEpoch.Load()
	if n, err := s.buildForecastNet(root, time.Time{}); err == nil || n != 0 {
		t.Fatal("malformed training was published", n, err)
	}
	after, err := os.ReadFile(s.forecastNetPath())
	if err != nil || !bytes.Equal(after, saved) || s.fnet != before || s.forecastEpoch.Load() != epoch {
		t.Fatal("failed preparation changed the existing model", err)
	}
}

func TestForecastTrainingMissingRootAndLinksAreErrors(t *testing.T) {
	root, day := t.TempDir(), forecastTrainingDay()
	if _, err := collectForecastDays(filepath.Join(root, "absent"), 5, 10, day); err == nil {
		t.Fatal("missing root was silently accepted")
	}
	path := forecastTrainingFile(t, root, day.AddDate(0, 0, -1), "SBER", 5, -1)
	if err := os.Symlink(path, filepath.Join(filepath.Dir(path), "GAZP.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := collectForecastDays(root, 5, 10, day); err == nil {
		t.Fatal("selected symlink was accepted")
	}
	link := filepath.Join(t.TempDir(), "linked-root")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if _, err := collectForecastDays(link, 5, 10, day); err == nil {
		t.Fatal("linked root was accepted")
	}
}

func TestForecastTrainingKeepsSegmentsAndNormalizesToMSK(t *testing.T) {
	root, day := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -1)
	path := forecastTrainingFile(t, root, day, "SBER", 1, -1)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Two 300-minute segments with a one-hour gap. Each has 60 complete bars,
	// hence 19 next-bar examples; no target crosses the one-hour gap.
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	var extra strings.Builder
	for _, line := range lines {
		r, ok := decodeLine("SBER", line)
		if !ok {
			t.Fatal("fixture decode")
		}
		r.Bar.Time = r.Bar.Time.Add(6 * time.Hour).In(time.UTC)
		extra.WriteString(encodeLine(r))
	}
	if err := os.WriteFile(path, append(raw, []byte(extra.String())...), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := collectForecastDays(root, 5, 10, forecastTrainingDay())
	if err != nil || len(got) != 2 || len(got[0].closes) != 60 || len(got[1].closes) != 60 || got[0].mins[0] != 600 || got[1].mins[0] != 960 {
		t.Fatalf("segments or market timezone lost: series=%d err=%v", len(got), err)
	}
}

func TestForecastTrainingSplitIsStrictForUnequalUniverses(t *testing.T) {
	day := forecastTrainingDay().AddDate(0, 0, -10)
	var series []fSeries
	for d, assets := range []int{1, 4, 2, 9, 1, 3, 1} {
		for n := 0; n < assets; n++ {
			series = append(series, fSeries{date: day.AddDate(0, 0, d), closes: make([]float64, 60)})
		}
	}
	train, val := splitForecastSeries(series)
	// floor(7*0.85)=5 dates, 17 series train; remaining 2 dates, 4 series val.
	if len(train) != 17 || len(val) != 4 || !train[len(train)-1].date.Before(val[0].date) || forecastSampleCount(train) != 17*19 {
		t.Fatal("split depends on the number of assets per date", len(train), len(val))
	}
	if n := forecastSampleCount([]fSeries{{closes: make([]float64, fnetSampleCap+100)}}); n != fnetSampleCap {
		t.Fatal("sample budget not applied", n)
	}
	if tr, va := splitForecastSeries(nil); tr != nil || va != nil {
		t.Fatal("empty history created a split")
	}
}
