package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// A receipt identifies the bytes actually read. It does not certify the feed,
// completeness of a MOEX session, corporate actions or model fit provenance.
type HistoricalFileReceipt struct {
	VolumeUnit        string    `json:"volumeUnit"`
	Path              string    `json:"path"`
	SHA256            string    `json:"sha256"`
	Date              time.Time `json:"date"`
	SourceMinutes     int       `json:"sourceMinutes"`
	Rows              int       `json:"rows"`
	CompleteBars      int       `json:"completeBars"`
	IncompleteBuckets int       `json:"incompleteBuckets"`
	FormingOrFuture   int       `json:"formingOrFuture"`
	Segments          int       `json:"segments"`
	FirstBegin        time.Time `json:"firstBegin"`
	AvailableThrough  time.Time `json:"availableThrough"`
}

type HistoricalInputReport struct {
	Schema          string                  `json:"schema"`
	Scope           string                  `json:"scope"`
	IntervalMinutes int                     `json:"intervalMinutes"`
	From            time.Time               `json:"from"`
	Before          time.Time               `json:"before"`
	Files           []HistoricalFileReceipt `json:"files"`
}

func (r HistoricalInputReport) Artifact() []byte {
	raw, err := json.Marshal(r)
	if err != nil {
		return nil
	}
	return raw
}
func (r HistoricalInputReport) ID() string { return trainingHash(r.Artifact()) }

type historicalDay struct {
	ticker   string
	date     time.Time
	bars     []Bar
	coverage BarCoverage
	segments int
}

func historicalSafeRoot(root string) error {
	path, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	for {
		st, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("historical input directory contains a link or non-directory")
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}

func readHistoricalDays(root string, step int, cutBefore, asOf time.Time) ([]historicalDay, HistoricalInputReport, error) {
	var days []historicalDay
	report, err := scanHistoricalDays(root, step, cutBefore, asOf, func(day historicalDay) error {
		days = append(days, day)
		return nil
	})
	if err != nil {
		return nil, report, err
	}
	sort.SliceStable(days, func(i, j int) bool {
		if !days[i].date.Equal(days[j].date) {
			return days[i].date.Before(days[j].date)
		}
		return days[i].ticker < days[j].ticker
	})
	return days, report, nil
}

// Production readers consume one validated file at a time and retain only the
// prices required by their models. Full OHLCV history is not buffered twice.
func scanHistoricalDays(root string, step int, cutBefore, asOf time.Time, visit func(historicalDay) error) (HistoricalInputReport, error) {
	return scanHistoricalDaysContext(context.Background(), root, step, cutBefore, asOf, visit)
}

// A calendar directory that cannot intersect the selected dates need not be
// opened. Other directory names still go through the normal path validation.
func outsideHistoricalWindow(rel string, from, before time.Time) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	var layout string
	var years, months, days int
	switch len(parts) {
	case 1:
		layout, years = "2006", 1
	case 2:
		layout, months = "2006-01", 1
	case 3:
		layout, days = "2006-01-02", 1
	default:
		return false
	}
	key := strings.Join(parts, "-")
	start, err := time.ParseInLocation(layout, key, mskZone)
	if err != nil || start.Format(layout) != key {
		return false
	}
	end := start.AddDate(years, months, days)
	return !start.Before(before) || !from.IsZero() && !end.After(from)
}

func walkHistoricalFiles(ctx context.Context, root string, from, before time.Time, visit func(path, relative string, date time.Time) error) error {
	if err := workCheck(ctx); err != nil {
		return err
	}
	if err := historicalSafeRoot(root); err != nil {
		return fmt.Errorf("historical input root unavailable: %w", err)
	}
	return researchWalkDirContext(ctx, root, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if path != root && strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("historical input contains a link")
		}
		if path == root || !entry.IsDir() && !strings.HasSuffix(entry.Name(), ".txt") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if outsideHistoricalWindow(rel, from, before) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeType != 0 {
			return fmt.Errorf("historical input is not a regular file")
		}
		rel = filepath.ToSlash(rel)
		parts := strings.Split(rel, "/")
		if len(parts) != 4 || !trainingKey(rel) {
			return fmt.Errorf("invalid historical input path")
		}
		date, err := time.ParseInLocation("2006-01-02", strings.Join(parts[:3], "-"), mskZone)
		if err != nil {
			return fmt.Errorf("invalid historical input date")
		}
		if !date.Before(before) || !from.IsZero() && date.Before(from) {
			return nil
		}
		return visit(path, rel, date)
	})
}

func historicalInputWindow(step int, cutBefore, asOf time.Time) (HistoricalInputReport, error) {
	report := HistoricalInputReport{Schema: "historical-inputs-v1", Scope: "raw_file_read_receipts", IntervalMinutes: step, Files: []HistoricalFileReceipt{}}
	if asOf.IsZero() || step <= 0 || step > 1440 || 1440%step != 0 {
		return report, fmt.Errorf("invalid history interval or clock")
	}
	today := forecastDate(asOf)
	if !cutBefore.IsZero() {
		cutBefore = forecastDate(cutBefore)
	}
	report.From, report.Before = cutBefore, today
	return report, nil
}

func scanHistoricalDaysContext(ctx context.Context, root string, step int, cutBefore, asOf time.Time, visit func(historicalDay) error) (HistoricalInputReport, error) {
	report, err := historicalInputWindow(step, cutBefore, asOf)
	if checkErr := workCheck(ctx); checkErr != nil {
		return report, checkErr
	}
	if err != nil {
		return report, err
	}
	err = walkHistoricalFiles(ctx, root, report.From, report.Before, func(path, rel string, date time.Time) error {
		if len(report.Files) >= historicalFileLimit {
			return fmt.Errorf("historical input file budget exceeded")
		}
		raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
		if err != nil {
			return fmt.Errorf("history %s: %w", rel, err)
		}
		day, receipt, err := decodeHistoricalDay(ctx, raw, rel, date, step)
		if err != nil {
			return err
		}
		report.Files = append(report.Files, receipt)
		return visit(day)
	})
	if err != nil {
		return HistoricalInputReport{}, fmt.Errorf("historical input rejected: %w", err)
	}
	sort.Slice(report.Files, func(i, j int) bool { return report.Files[i].Path < report.Files[j].Path })
	return report, nil
}

const historicalFileLimit = 500000

func decodeHistoricalDay(ctx context.Context, raw []byte, rel string, date time.Time, step int) (historicalDay, HistoricalFileReceipt, error) {
	ticker := strings.TrimSuffix(filepath.Base(rel), ".txt")
	var bars []Bar
	source := 0
	for lineNo, line := range strings.Split(string(raw), "\n") {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return historicalDay{}, HistoricalFileReceipt{}, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		r, err := trainingRaw(ticker, line, date)
		if err != nil {
			return historicalDay{}, HistoricalFileReceipt{}, fmt.Errorf("history %s:%d: %w", rel, lineNo+1, err)
		}
		interval := forecastSourceMinutes(r)
		if source == 0 {
			source = interval
		}
		if source != interval || r.Bar.DurationMinutes != 0 && r.Observation.IntervalMinutes != 0 && r.Bar.DurationMinutes != r.Observation.IntervalMinutes {
			return historicalDay{}, HistoricalFileReceipt{}, fmt.Errorf("inconsistent historical source intervals")
		}
		r.Bar.DurationMinutes = interval
		bars = append(bars, r.Bar)
	}
	item := HistoricalFileReceipt{Path: rel, SHA256: trainingHash(raw), Date: date, SourceMinutes: source, Rows: len(bars)}
	if len(bars) > 0 {
		item.VolumeUnit = "shares"
	}
	if len(bars) == 0 {
		return historicalDay{ticker: ticker, date: date}, item, nil
	}
	closed, coverage, err := ResampleClosed(bars, source, step, date.AddDate(0, 0, 1))
	if err != nil {
		return historicalDay{}, HistoricalFileReceipt{}, fmt.Errorf("history %s: %w", rel, err)
	}
	segments := 0
	for i, bar := range closed {
		if i == 0 || !bar.Time.Equal(closed[i-1].Time.Add(time.Duration(step)*time.Minute)) {
			segments++
		}
	}
	item.CompleteBars, item.IncompleteBuckets = len(closed), coverage.Incomplete
	item.FormingOrFuture, item.Segments = coverage.FormingOrFuture, segments
	if len(closed) > 0 {
		item.FirstBegin = closed[0].Time
		item.AvailableThrough = closed[len(closed)-1].Time.Add(time.Duration(step) * time.Minute)
	}
	return historicalDay{ticker: ticker, date: date, bars: closed, coverage: coverage, segments: segments}, item, nil
}

func historyDaySeries(day historicalDay) wfDay {
	d := wfDay{ticker: day.ticker, date: day.date}
	for _, b := range day.bars {
		d.closes = append(d.closes, b.Close)
		t := b.Time.In(mskZone)
		d.mins = append(d.mins, t.Hour()*60+t.Minute())
	}
	return d
}

func verifyHistoricalInputs(ctx context.Context, root string, report HistoricalInputReport) error {
	for _, file := range report.Files {
		if !trainingKey(file.Path) {
			return fmt.Errorf("invalid captured historical path")
		}
		if err := verifyHistoricalFile(ctx, filepath.Join(root, filepath.FromSlash(file.Path)), file.SHA256); err != nil {
			return err
		}
	}
	return workCheck(ctx)
}

func verifyHistoricalFile(ctx context.Context, path, digest string) error {
	raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
	if err != nil {
		return err
	}
	if trainingHash(raw) != digest {
		return fmt.Errorf("historical source changed during fit")
	}
	return nil
}

// Verify the exact captured date window before using an automatic fit. A
// late file in a selected date also changes the input, even when the captured
// files themselves still match. Verification hashes bytes without re-parsing bars.
func verifyForecastSelection(ctx context.Context, root string, report HistoricalInputReport) error {
	expected := make(map[string]string, len(report.Files))
	for _, file := range report.Files {
		expected[file.Path] = file.SHA256
	}
	if err := walkHistoricalFiles(ctx, root, report.From, report.Before, func(path, rel string, _ time.Time) error {
		digest, ok := expected[rel]
		if !ok {
			return fmt.Errorf("forecast source changed across phase")
		}
		if err := verifyHistoricalFile(ctx, path, digest); err != nil {
			return err
		}
		delete(expected, rel)
		return nil
	}); err != nil {
		return err
	}
	if len(expected) != 0 {
		return fmt.Errorf("forecast source changed across phase")
	}
	return workCheck(ctx)
}
