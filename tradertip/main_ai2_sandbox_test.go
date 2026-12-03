package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/ai2runtime"
	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/strategy"
)

type sandboxAI2BatchFunc func(context.Context, string, int, time.Time, time.Time) (candlevolume.Batch, error)

func TestSandboxAI2UsesSamePublicationForEngineAndCharts(t *testing.T) {
	primary := filepath.Join(t.TempDir(), "predictions.json")
	store := newSandboxAI2(primary, .1)
	at := scheduleTestDay(11, 5)
	legacy := releaseAuthorityRecord(at)
	writeAI2PublicationFixture(t, primary, ai2File{
		GeneratedAt: at.Format(time.RFC3339), Tickers: map[string]AI2Rec{"BSPB": legacy},
	})
	if rec := store.RecommendationByTickerAt("BSPB", at); rec != nil {
		t.Fatal("Sandbox used a different input in the absence of a broker publication", rec)
	}
	published := at.Add(-time.Minute)
	record := releaseAuthorityRecord(at)
	record.AsOf, record.PublishedAt, record.ValidationStatus = scheduleTestDay(11, 0), &published, "unvalidated"
	record.ExecutionApproval, record.MetaPass = "research_only", false
	record.ForecastQuality = &AI2ForecastQuality{InputContract: ai2.SandboxHistoryContract, IntervalMinutes: 15}
	record.EntryCheck = &ai2runtime.EntryCheck{Reason: "sandbox_independent_review_required", MinimumWindows: 3, MinimumTrades: 20}
	writeAI2PublicationFixture(t, store.path, ai2File{
		GeneratedAt: published.Format(time.RFC3339), Timeframe: "15min", Horizon: 10,
		Tickers: map[string]AI2Rec{"BSPB": record},
	})
	chart, issue := store.chartRecommendation("BSPB", at)
	if issue != "" || chart == nil || !chart.AsOf.Equal(record.AsOf) || !chart.sandboxResearch() {
		t.Fatalf("chart lost the Sandbox publication: %+v (%s)", chart, issue)
	}
	var trace ai2ProviderTrace
	m, p := ai2ResultsAt(store, "BSPB", at, &trace)
	if trace.Issue != "" || m.Signal != strategy.Hold || p.Signal != strategy.Hold || m.Fired || p.Fired ||
		!strings.Contains(m.Detail, "свечи Sandbox") || !strings.Contains(p.Detail, "независимый допуск") {
		t.Fatalf("engine lost input provenance or used a research signal for entry: %+v %+v (%s)", m, p, trace.Issue)
	}
	if _, issue := store.chartRecommendation("BSPB", record.ValidUntil); issue != "prediction_expired" {
		t.Fatal("expired Sandbox publication remained available", issue)
	}
}

func (f sandboxAI2BatchFunc) ReadBatch(ctx context.Context, ticker string, minutes int, from, through time.Time) (candlevolume.Batch, error) {
	return f(ctx, ticker, minutes, from, through)
}

func TestSandboxAI2RangeCalendarUsesKnownInstrumentAndBoardPhases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	mainEnd := scheduleTestDay(13, 30)
	eveningEnd := scheduleTestDay(17, 0)
	board := scheduleTestRecord("", mainEnd)
	board.Phases = append(board.Phases, sessioncalendar.Phase{
		From: scheduleTestDay(14, 0), Until: eveningEnd, Mode: sessioncalendar.Continuous,
	})
	ticker := scheduleTestRecord("FESH", scheduleTestDay(16, 0))
	scheduleTestPublish(t, path, scheduleTestDay(9, 0), eveningEnd, board, ticker)
	schedule := newRuntimeSessionSchedule(path)
	now := scheduleTestDay(13, 5)
	schedule.refreshWithClock(func() time.Time { return now })
	tickers := []string{"FESH", "SBER"}
	snapshot := sandboxAI2RangeCalendar(schedule, tickers, now)
	if phase := snapshot.Phases["FESH"]; phase == nil || !phase.Until.Equal(mainEnd) ||
		!phase.From.Equal(scheduleTestDay(10, 0)) || !rangeSHA256(phase.RecordID) || !rangeSHA256(snapshot.CalendarID) {
		t.Fatalf("wrong board/instrument intersection: %+v", snapshot)
	}
	if _, exists := snapshot.Phases["SBER"]; exists {
		t.Fatal("board-only fallback for an instrument with no verified declaration")
	}
	if phase, known := sandboxAI2RangeCalendar(schedule, tickers, mainEnd).Phases["FESH"]; !known || phase != nil {
		t.Fatal("board break must be recorded as outside a continuous phase")
	}
	afterBreak := sandboxAI2RangeCalendar(schedule, tickers, scheduleTestDay(14, 1))
	if phase := afterBreak.Phases["FESH"]; phase == nil || !phase.From.Equal(scheduleTestDay(14, 0)) ||
		!phase.Until.Equal(scheduleTestDay(16, 0)) {
		t.Fatalf("resumed phase: %+v", phase)
	}
	for _, at := range []time.Time{now.Add(-time.Nanosecond), eveningEnd} {
		if p := sandboxAI2RangeCalendar(schedule, tickers, at); len(p.Phases) != 0 || p.CalendarID != "" {
			t.Fatalf("accepted early/expired publication at %s: %+v", at, p)
		}
	}
}

func TestSandboxAI2ExportDelayKeepsClosingSlotsAfterSlowSweeps(t *testing.T) {
	anchor := scheduleTestDay(19, 45).Add(sandboxAI2CloseWait)
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
		period  time.Duration
		delay   time.Duration
	}{
		{"before new close is eligible", -time.Second, 5 * time.Minute, time.Second},
		{"on time", 0, 5 * time.Minute, 5 * time.Minute},
		{"slow sweep", 97 * time.Second, 5 * time.Minute, 203 * time.Second},
		{"missed first retry", 7 * time.Minute, 5 * time.Minute, 3 * time.Minute},
		{"retry period does not divide M15", 14 * time.Minute, 7 * time.Minute, time.Minute},
		{"explicit slower cadence", time.Minute, 20 * time.Minute, 20 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sandboxAI2ExportDelay(anchor.Add(tc.elapsed), tc.period); got != tc.delay {
				t.Fatalf("waited %s, want %s", got, tc.delay)
			}
		})
	}
}

func TestSandboxAI2PredictionWaitsForAWholeClosedCandleInTheCurrentPhase(t *testing.T) {
	start, end := scheduleTestDay(10, 1), scheduleTestDay(13, 0)
	eligible := scheduleTestDay(10, 30).Add(sandboxAI2CloseWait)
	phase := &ai2RangePhase{From: start, Until: end}
	for _, tc := range []struct {
		name     string
		snapshot ai2RangeCalendar
		want     bool
	}{
		{"unverified calendar", ai2RangeCalendar{CapturedAt: eligible, ValidUntil: end, Phases: map[string]*ai2RangePhase{"FESH": phase}}, false},
		{"instrument outside its phase", ai2RangeCalendar{CalendarID: "verified", CapturedAt: eligible, ValidUntil: end, Phases: map[string]*ai2RangePhase{"FESH": nil}}, false},
		{"partial first candle", ai2RangeCalendar{CalendarID: "verified", CapturedAt: scheduleTestDay(10, 17), ValidUntil: end, Phases: map[string]*ai2RangePhase{"FESH": phase}}, false},
		{"before receipt wait", ai2RangeCalendar{CalendarID: "verified", CapturedAt: eligible.Add(-time.Nanosecond), ValidUntil: end, Phases: map[string]*ai2RangePhase{"FESH": phase}}, false},
		{"first eligible close", ai2RangeCalendar{CalendarID: "verified", CapturedAt: eligible, ValidUntil: end, Phases: map[string]*ai2RangePhase{"FESH": phase}}, true},
		{"expired verification", ai2RangeCalendar{CalendarID: "verified", CapturedAt: eligible, ValidUntil: eligible, Phases: map[string]*ai2RangePhase{"FESH": phase}}, false},
		{"phase finished", ai2RangeCalendar{CalendarID: "verified", CapturedAt: end, ValidUntil: end.Add(time.Hour), Phases: map[string]*ai2RangePhase{"FESH": phase}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if ready := tc.snapshot.readyForPrediction(); ready != tc.want {
				t.Fatalf("ready = %v, want %v", ready, tc.want)
			}
		})
	}
}

func TestSandboxAI2CollectorPublishesFullListDespiteSlowAndSparseTickers(t *testing.T) {
	root := t.TempDir()
	history, output := filepath.Join(root, "seed"), filepath.Join(root, "current")
	if err := os.Mkdir(history, 0700); err != nil {
		t.Fatal(err)
	}
	const count = 111
	now := scheduleTestDay(13, 2)
	slot := scheduleTestDay(13, 0)
	prior := slot.AddDate(0, 0, -1).Format(time.RFC3339)
	body := []byte(ai2.CSVHeader + "\n" + prior + ",100,102,99,101,500\n")
	seed := append([]byte(ai2.ISSHistoryM15Prelude+researchstore.Hash(body)+"\n"), body...)
	closeAt := scheduleTestDay(17, 0)
	board := scheduleTestRecord("", closeAt)
	board.Phases[0].From = scheduleTestDay(10, 1)
	records := []sessioncalendar.Record{board}
	wantFrom := scheduleTestDay(10, 15)
	tickers := make([]string, count)
	for i := range tickers {
		tickers[i] = fmt.Sprintf("A%03d", i)
		records = append(records, scheduleTestRecord(tickers[i], closeAt))
		if err := os.WriteFile(filepath.Join(history, tickers[i]+".csv"), seed, 0600); err != nil {
			t.Fatal(err)
		}
	}
	schedulePath := filepath.Join(root, "calendar.json")
	scheduleTestPublish(t, schedulePath, scheduleTestDay(9, 0), closeAt.Add(time.Minute), records...)
	schedule := newRuntimeSessionSchedule(schedulePath)
	var mu sync.Mutex
	calls := make(map[string]int)
	var active, maximum int
	reader := sandboxAI2BatchFunc(func(ctx context.Context, ticker string, interval int, from, through time.Time) (candlevolume.Batch, error) {
		mu.Lock()
		calls[ticker]++
		active++
		maximum = max(maximum, active)
		mu.Unlock()
		defer func() { mu.Lock(); active--; mu.Unlock() }()
		if !through.Equal(slot) || !from.Equal(wantFrom) || interval != 15 {
			return candlevolume.Batch{}, fmt.Errorf("unexpected M15 window %s–%s", from, through)
		}
		if ticker == tickers[0] {
			<-ctx.Done()
			return candlevolume.Batch{}, ctx.Err()
		}
		select {
		case <-ctx.Done():
			return candlevolume.Batch{}, ctx.Err()
		case <-time.After(2 * time.Millisecond):
		}
		closed := through
		if ticker == tickers[1] {
			closed = closed.Add(-15 * time.Minute)
		}
		id := strings.Repeat("a", 64)
		return candlevolume.Batch{Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX",
			ReceiptID: id, CodeID: id, PolicyID: id, ObservedAt: now,
			Candles: []moex.Candle{{Begin: closed.Add(-15 * time.Minute), Open: 101, High: 102, Low: 100, Close: 101, Volume: 500}}}, nil
	})
	refresh := sandboxAI2Collector(reader, schedule, tickers, history, output, func() time.Time { return now },
		3*time.Second, 100*time.Millisecond)
	for turn := 1; turn <= 2; turn++ {
		refresh(context.Background())
		for i, ticker := range tickers {
			if i < 2 && calls[ticker] != turn || i >= 2 && calls[ticker] != 1 {
				t.Fatalf("retry count for %s: %d", ticker, calls[ticker])
			}
			rows, err := ai2.ReadCSV(filepath.Join(output, ticker+".csv"))
			if i == 0 {
				if !os.IsNotExist(err) {
					t.Fatalf("timed-out ticker unexpectedly published: %v", err)
				}
				continue
			}
			want := slot.Add(-15 * time.Minute)
			if i == 1 {
				want = want.Add(-15 * time.Minute)
			}
			if err != nil || len(rows) != 2 || !rows[1].Begin.Equal(want) {
				t.Fatalf("%s: %v %v", ticker, rows, err)
			}
		}
	}
	if maximum != 4 {
		t.Fatalf("expected a shared four-request limit, got %d", maximum)
	}
}
