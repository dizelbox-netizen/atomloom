package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/durablefile"
)

func TestHistoricalInputsReceiptsIdentifyExactBytesAndAvailability(t *testing.T) {
	root, today := t.TempDir(), forecastTrainingDay()
	day := today.AddDate(0, 0, -1)
	path := forecastTrainingFile(t, root, day, "SBER", 5, -1)
	input, report, err := readHistoricalDays(root, 5, day, today.Add(2*time.Hour))
	if err != nil || len(input) != 1 || len(report.Files) != 1 {
		t.Fatal("history read", err)
	}
	raw, _ := os.ReadFile(path)
	file := report.Files[0]
	if file.Path != day.Format("2006/01/02/")+"SBER.txt" || file.SHA256 != trainingHash(raw) || file.Rows != 60 || file.CompleteBars != 60 || file.Segments != 1 || !file.AvailableThrough.Equal(day.Add(15*time.Hour)) {
		t.Fatal("wrong input read receipt", file)
	}
	_, repeated, err := readHistoricalDays(root, 5, day, today.Add(12*time.Hour))
	if err != nil || repeated.ID() != report.ID() {
		t.Fatal("same calendar selection and bytes changed identity", err)
	}
	copy := report.Artifact()
	copy[0] = '!'
	if report.Artifact()[0] != '{' {
		t.Fatal("receipt artifact aliases caller bytes")
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	_, changed, err := readHistoricalDays(root, 5, day, today)
	if err != nil || changed.ID() == report.ID() {
		t.Fatal("different source bytes retained the same identity", err)
	}
	series := historyDaySeries(input[0])
	series.closes[0] = 999
	if input[0].bars[0].Close == 999 {
		t.Fatal("derived series retained mutable ownership of source bars")
	}
}

func TestHistoricalInputsShapeExclusionsAreCountedAndFnetRemainsCompatible(t *testing.T) {
	root, today := t.TempDir(), forecastTrainingDay()
	day := today.AddDate(0, 0, -1)
	forecastTrainingFile(t, root, day, "SBER", 5, -1)
	forecastTrainingFile(t, root, day, "SBERP", 5, 30)
	forecastTrainingFile(t, root, day, "GAZP", 1, 30*5+4)
	short := forecastTrainingFile(t, root, day, "ROSN", 5, -1)
	raw, _ := os.ReadFile(short)
	first := bytes.SplitN(raw, []byte("\n"), 2)[0]
	if err := os.WriteFile(short, append(first, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(filepath.Dir(short), "LKOH.txt")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	result, err := readShapeDays(root, 5, 5, today)
	if err != nil || len(result.days) != 1 || result.days[0].ticker != "SBER" {
		t.Fatal("invalid shape day filter", err)
	}
	q := result.quality
	if q.SelectedFiles != 5 || q.AcceptedTickerDays != 1 || q.ExcludedIncomplete != 1 || q.ExcludedGaps != 1 || q.ExcludedShort != 2 || q.InputID != result.report.ID() || q.Status != "EXCLUSIONS_RECORDED" {
		t.Fatal("excluded data were hidden", q)
	}
	if output := os.Getenv("TRADERTIP_HISTORY_INPUT_EXPORT"); output != "" {
		if err := os.MkdirAll(output, 0700); err != nil {
			t.Fatal(err)
		}
		quality, _ := json.Marshal(q)
		for name, raw := range map[string][]byte{"report.json": result.report.Artifact(), "quality.json": quality} {
			if err := os.WriteFile(filepath.Join(output, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		for _, receipt := range result.report.Files {
			raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(receipt.Path)))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(output, "raw", filepath.FromSlash(receipt.Path))
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	netDays, err := readForecastDays(root, 5, day, today)
	if err != nil || len(netDays) != 1 || netDays[0].ticker != "SBER" || len(netDays[0].closes) != 60 {
		t.Fatal("common reader changed the fnet contiguous-window contract", err)
	}
}

func TestHistoricalInputsRefreshErrorBlocksCachesAndCanRecover(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	s := NewAIStrategy(cfg, nil)
	root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
	var path string
	for i := 1; i <= 3; i++ {
		path = forecastTrainingFile(t, root, today.AddDate(0, 0, -i), "SBER", 5, -1)
	}
	if err := s.refreshShapesAt(today); err != nil {
		t.Fatal(err)
	}
	before := s.Info()
	if before.ShapeHistoryID == "" || before.ShapeHistoryError != "" || before.ShapeHistoryQuality.ProfileTickerDays != 3 {
		t.Fatal("active history identity missing", before)
	}
	epoch := s.forecastEpoch.Load()
	s.forecastCachePut(fcKey{epoch: epoch, day: today.Format("2006-01-02"), ticker: "SBER", at: "0"}, []ForecastPoint{{Price: 999}})
	s.planCachePut(fcKey{epoch: epoch, day: today.Format("2006-01-02"), ticker: "SBER", at: "p"}, &ForecastTradePlan{Signal: "BUY"})
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(raw, []byte("broken\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.refreshShapesAt(today); err == nil {
		t.Fatal("corrupt refresh succeeded")
	}
	if s.Info().ShapeHistoryError == "" || s.Info().ShapeHistoryID != "" || s.forecastEpoch.Load() == epoch || s.shape("SBER") != nil || s.forecastStoreAvailable() {
		t.Fatal("failure retained a previous successful profile")
	}
	if len(s.Forecast(today, "SBER")) != 0 {
		t.Fatal("cached/fallback forecast bypassed failed shape input")
	}
	for _, plan := range []*ForecastTradePlan{s.ForecastTradePlan(today, "SBER"), s.ForecastTradePlanAt(today, "SBER", today)} {
		if plan == nil || plan.Signal != "HOLD" || plan.Issue != "forecast_source_unavailable" || len(plan.Points) != 0 {
			t.Fatal("failed shape input lost its explicit refusal or retained a trading plan", plan)
		}
	}
	if _, err := s.SnapshotParameters(); err == nil {
		t.Fatal("failed history captured as valid AI parameters")
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.refreshShapesAt(today); err != nil || s.Info().ShapeHistoryError != "" || s.Info().ShapeHistoryID != before.ShapeHistoryID || !s.forecastStoreAvailable() {
		t.Fatal("verified input recovery did not clear the failure", err)
	}
}

func TestHistoricalInputsBusyRefreshDoesNotChangeActiveProfile(t *testing.T) {
	s, _ := aiParametersFixture(t)
	before := mustAIParameters(t, s)
	s.shapeRefreshMu.Lock()
	err := s.refreshShapesAt(forecastTrainingDay())
	s.shapeRefreshMu.Unlock()
	if !errors.Is(err, ErrShapeRefreshBusy) || s.Info().ShapeHistoryError != "" || mustAIParameters(t, s).Info().ID != before.Info().ID {
		t.Fatal("busy refresh waited, invalidated or replaced the active profile", err)
	}
}

func TestHistoricalInputsShapeEvaluationUsesCalendarPeriod(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	s := NewAIStrategy(cfg, nil)
	root, today := t.TempDir(), forecastTrainingDay()
	for _, offset := range []int{1, 4, 7, 10, 13, 16, 19} {
		forecastTrainingFile(t, root, today.AddDate(0, 0, -offset), "SBER", 5, -1)
	}
	report, err := s.WalkForwardShape(root, 5, 2)
	if err != nil || report.EvalDays != 2 || report.FirstDate != today.AddDate(0, 0, -4).Format("2006-01-02") || report.LastDate != today.AddDate(0, 0, -1).Format("2006-01-02") {
		t.Fatalf("warmup dates entered the declared five-calendar-day test: %+v %v", report, err)
	}
	if report.HistoryInputs == nil || report.HistoryInputID != report.HistoryInputs.ID() || report.HistoryQuality.InputID != report.HistoryInputID {
		t.Fatal("walk-forward report is detached from its input read receipts")
	}
	if report.BlockCount != 2 || len(report.Blocks) != 2 || report.Blocks[0].To != today.AddDate(0, 0, -3).Format("2006-01-02") || report.Blocks[1].From != report.LastDate {
		t.Fatal("missing dates stretched the calendar block or created a fabricated evaluation", report.Blocks)
	}
	raw, err := os.ReadFile(report.SavedCalib)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyShapeCalibrationInputs(raw, root); err != nil {
		t.Fatal("sparse calendar calibration cannot be rebuilt", err)
	}
}

func TestHistoricalInputsNoEvaluationDatesNeverPublishesCalibration(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	s := NewAIStrategy(cfg, nil)
	before := forecastStoreCommit(t, s, 1)
	root, today := t.TempDir(), forecastTrainingDay()
	for _, offset := range []int{7, 10, 13} {
		forecastTrainingFile(t, root, today.AddDate(0, 0, -offset), "SBER", 5, -1)
	}
	if _, err := s.WalkForwardShape(root, 5, 2); err == nil {
		t.Fatal("only warmup data were called an evaluation")
	}
	after, err := readForecastSnapshot(cfg)
	if err != nil || after.id != before.id {
		t.Fatal("experiment without evaluation changed its active calibration", err)
	}
}

func TestHistoricalInputsRejectsLinksAndExposesNoPartialSuccess(t *testing.T) {
	root, today := t.TempDir(), forecastTrainingDay()
	forecastTrainingFile(t, root, today.AddDate(0, 0, -1), "SBER", 5, -1)
	linked := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, linked); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readHistoricalDays(linked, 5, time.Time{}, today); err == nil {
		t.Fatal("linked input root was accepted")
	}
	path := forecastTrainingFile(t, root, today.AddDate(0, 0, -1), "GAZP", 5, -1)
	if err := os.WriteFile(path, []byte("broken\n"), 0600); err != nil {
		t.Fatal(err)
	}
	input, report, err := readHistoricalDays(root, 5, time.Time{}, today)
	if err == nil || input != nil || report.Schema != "" || len(report.Files) != 0 {
		t.Fatal("fatal reader failure returned apparently successful partial receipts", err)
	}
}

func TestHistoricalInputsConcurrentRefreshAndParameterReaders(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	s := NewAIStrategy(cfg, nil)
	root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
	var path string
	for i := 1; i <= 3; i++ {
		path = forecastTrainingFile(t, root, today.AddDate(0, 0, -i), "SBER", 5, -1)
	}
	if err := s.refreshShapesAt(today); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var wg sync.WaitGroup
	for reader := 0; reader < 2; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 12; i++ {
				_ = s.Info()
				if _, err := s.SnapshotParameters(); err != nil && !errors.Is(err, ErrParametersBusy) {
					t.Error(err)
					return
				}
			}
		}()
	}
	for i := 0; i < 6; i++ {
		if err := durablefile.Write(path, append(append([]byte{}, raw...), []byte(strings.Repeat("\n", i+1))...), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.refreshShapesAt(today); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}

func TestHistoricalInputsNonPositiveProfileDaysUseConsistentDefaults(t *testing.T) {
	for _, days := range []int{0, -1} {
		t.Run(string(rune('A'+days+1)), func(t *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("nonpositive shape window panicked: %v", recovered)
				}
			}()
			cfg := trainingTestConfig(t)
			cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = days, 2, false
			s := NewAIStrategy(cfg, nil)
			root, today := t.TempDir(), forecastTrainingDay()
			for offset := 1; offset <= 12; offset++ {
				forecastTrainingFile(t, root, today.AddDate(0, 0, -offset), "SBER", 5, -1)
			}
			report, err := s.WalkForwardShape(root, 5, 2)
			if err != nil || report.Forecasts == 0 {
				t.Fatalf("default profile window produced no actual evaluation: %+v %v", report, err)
			}
		})
	}
}

func TestHistoricalInputsInsufficientWarmupDoesNotPublishEmptyCalibration(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 45, 30, false
	s := NewAIStrategy(cfg, nil)
	before := forecastStoreCommit(t, s, 1)
	root, today := t.TempDir(), forecastTrainingDay()
	for offset := 1; offset <= 8; offset++ {
		forecastTrainingFile(t, root, today.AddDate(0, 0, -offset), "SBER", 5, -1)
	}
	if _, err := s.WalkForwardShape(root, 5, 2); err == nil {
		t.Fatal("zero evaluated forecasts replaced a previously populated calibration")
	}
	after, err := readForecastSnapshot(cfg)
	if err != nil || after.id != before.id {
		t.Fatal("insufficient warmup changed the active parameter set", err)
	}
}

func TestHistoricalInputsStreamingMatchesReceiptAndPropagatesConsumerError(t *testing.T) {
	root, today := t.TempDir(), forecastTrainingDay()
	for _, ticker := range []string{"SBER", "GAZP"} {
		forecastTrainingFile(t, root, today.AddDate(0, 0, -1), ticker, 5, -1)
	}
	collected, reference, err := readHistoricalDays(root, 5, time.Time{}, today)
	if err != nil {
		t.Fatal(err)
	}
	visited := 0
	report, err := scanHistoricalDays(root, 5, time.Time{}, today, func(day historicalDay) error {
		if len(day.bars) != 60 || day.coverage.Complete != 60 {
			t.Fatal("streamed an incomplete or unvalidated day")
		}
		visited++
		return nil
	})
	if err != nil || visited != len(collected) || report.ID() != reference.ID() {
		t.Fatal("streaming changed source identity or selected observations", err)
	}
	stop := errors.New("consumer stopped")
	visited = 0
	report, err = scanHistoricalDays(root, 5, time.Time{}, today, func(day historicalDay) error {
		visited++
		return stop
	})
	if !errors.Is(err, stop) || visited != 1 || report.Schema != "" {
		t.Fatal("consumer failure was hidden as successful partial history", err)
	}
}

func TestHistoricalInputsOnlyOpenDirectoriesInWindow(t *testing.T) {
	cfg := trainingTestConfig(t)
	root := filepath.Join(cfg.BaseDir(), "raw")
	today := time.Date(2026, 11, 20, 0, 0, 0, 0, mskZone)
	first := today.AddDate(0, 0, -4)
	forecastTrainingFile(t, root, first, "FESH", 5, -1)
	// Outside the window include a prior year, a prior month, a prior day in
	// the same month and today's directory. Opening any would exhaust rows.
	for _, excluded := range []time.Time{
		today.AddDate(-1, 0, 0), today.AddDate(0, -1, 0), first.AddDate(0, 0, -1), today,
	} {
		folder := filepath.Join(root, excluded.Format("2006/01/02"))
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		for n := 0; n < 120; n++ {
			if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("TK%d.txt", n)), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx, stop, work, err := newWorkContext(context.Background(), WorkLimits{MaxRows: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	ctx = withResearchCapture(ctx, newResearchCapture(cfg))
	days, report, err := readForecastInputsContext(ctx, root, 5, first, today)
	if err != nil || len(days) != 1 || len(report.Files) != 1 || !report.Files[0].Date.Equal(first) {
		t.Fatalf("historical window did not fit the budget: days %d, usage %+v, error %v", len(days), work.snapshot(), err)
	}
}
