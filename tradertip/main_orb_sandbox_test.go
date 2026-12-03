package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
	"tradertip/internal/openingrange"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
)

type orbBatchFixture struct {
	read sandboxAI2BatchFunc
}

func (s orbBatchFixture) ReadBatch(ctx context.Context, ticker string, minutes int, from, through time.Time) (candlevolume.Batch, error) {
	return s.read(ctx, ticker, minutes, from, through)
}

func (orbBatchFixture) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return nil, errors.New("ORB requires a recorded batch")
}

func TestSandboxORBUsesFirstClosedMinuteAndRecoversMissingTail(t *testing.T) {
	sessionAt := func(hour, minute int) time.Time {
		return time.Date(2026, 11, 30, hour, minute, 0, 0, risk.MSK)
	}
	open := sessionAt(10, 0)
	now := sessionAt(11, 0).Add(orbFirstReadDelay)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	limits := candlevolume.StoreLimits{MaxBytes: 8 << 20, MaxRecords: 128, CacheBytes: 2 << 20}
	storePath := filepath.Join(root, "receipts", behaviorMidnight(now).Format(time.DateOnly))
	store, err := candlevolume.OpenStore(ctx, storePath, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	path := filepath.Join(root, "current.json")
	journal := filepath.Join(root, "orb-evidence")
	end := sessionAt(18, 55)
	board := scheduleTestRecord("", end)
	board.Day, board.KnownAt, board.PublishedAt = open.Format(time.DateOnly), sessionAt(8, 0), sessionAt(8, 0)
	board.Phases[0].From = open
	instrument := board
	instrument.Ticker = "SBER"
	scheduleTestPublish(t, path, sessionAt(9, 0), end, board, instrument)
	schedule := newRuntimeSessionSchedule(path)
	schedule.refreshWithClock(func() time.Time { return now })
	var starts []time.Time
	var missing, revision bool
	source := orbBatchFixture{read: func(ctx context.Context, ticker string, minutes int, from, through time.Time) (candlevolume.Batch, error) {
		if ctx.Err() != nil || ticker != "SBER" || minutes != 1 || through.After(now) {
			return candlevolume.Batch{}, fmt.Errorf("unverified request")
		}
		starts = append(starts, from)
		batch := candlevolume.Batch{Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX",
			CodeID: strings.Repeat("a", 64), PolicyID: strings.Repeat("b", 64), ObservedAt: now}
		for at := from; at.Before(through); at = at.Add(time.Minute) {
			bar := moex.Candle{Begin: at, Open: 100, High: 100.5, Low: 99.8, Close: 100.1, Volume: 100}
			switch at.Sub(open) / time.Minute {
			case 59:
				bar.High, bar.Close, bar.Volume = 101.3, 101, 250
			case 60:
				bar.Open, bar.High, bar.Low, bar.Close = 101, 101.3, 100.9, 101.2
				if revision {
					bar.Volume++
				}
			}
			batch.Candles = append(batch.Candles, bar)
		}
		if missing {
			batch.Candles = batch.Candles[:len(batch.Candles)-1]
		}
		raw, err := json.Marshal(candlevolume.Receipt{Schema: candlevolume.Schema,
			Environment: batch.Environment, CodeID: batch.CodeID, PolicyID: batch.PolicyID,
			Ticker: ticker, IntervalMinutes: minutes, Status: "NORMALIZED", From: from, Through: through,
			RequestedAt: now, ReceivedAt: now, Original: batch.Candles, Canonical: batch.Candles})
		if err != nil {
			return candlevolume.Batch{}, err
		}
		batch.ReceiptID, err = store.Record(ctx, raw)
		return batch, err
	}}
	bookReads := 0
	makeFeed := func() *sandboxORBFeed {
		feed := newSandboxORBFeed(&sandboxTradingCandles{intraday: source}, schedule, []Stock{{Ticker: "SBER"}, {Ticker: "GAZP"}, {Ticker: "FESH"}}, journal)
		feed.signalMinutes = 1
		feed.bookReader = orbBookReaderFunc(func(_ context.Context, ticker string) (broker.SandboxBookRead, error) {
			bookReads++
			if now.Minute() == 1 {
				return sandboxORBBookFixture(ticker, now, now), nil
			}
			return broker.SandboxBookRead{}, errors.New("book unavailable")
		})
		return feed
	}
	f := makeFeed()
	read := func() sandboxORBRow {
		f.observe(context.Background(), func() time.Time { return now })
		rows := f.view(now).Rows
		if len(rows) != 2 || rows[1].Ticker != "GAZP" || rows[1].Status != "calendar_unconfirmed" {
			t.Fatalf("unexpected registered universe or calendar fallback: %+v", rows)
		}
		return rows[0]
	}
	onBreakout := read()
	if len(starts) != 1 || !starts[0].Equal(open) || onBreakout.Status != "ready" ||
		onBreakout.Confirmed != 60 || onBreakout.Through == nil || !onBreakout.Through.Equal(sessionAt(11, 0)) ||
		len(onBreakout.Signals) != 3 || !onBreakout.Signals[0].Buy || onBreakout.Signals[1].Buy || onBreakout.Signals[2].Buy ||
		!decisionValidHash(onBreakout.ObservationID) || bookReads != 1 ||
		onBreakout.EntryBook == nil || onBreakout.EntryBook.Status != "read_failed" {
		t.Fatalf("incorrect 11:00 minute signal: %+v", onBreakout)
	}
	now = sessionAt(11, 0).Add(orbRetryDelay)
	if same := read(); len(starts) != 1 || same.EvidenceID != onBreakout.EvidenceID || same.ObservationID != onBreakout.ObservationID ||
		bookReads != 1 || same.EntryBook == nil || same.EntryBook.Status != "read_failed" {
		t.Fatalf("successful minute was fetched again: %+v", same)
	}
	now = sessionAt(11, 1)
	if next := f.view(now).Rows[0]; next.Status != "waiting" || len(next.Signals) != 0 {
		t.Fatalf("expired buy remained visible: %+v", next)
	}
	now = now.Add(orbFirstReadDelay)
	missing = true
	if gap := read(); gap.Status != "minute_series_incomplete" || gap.Confirmed != 60 || len(gap.Signals) != 0 {
		t.Fatalf("missing minute became fresh: %+v", gap)
	}
	missing = false
	now = sessionAt(11, 1).Add(orbRetryDelay)
	delayed := read()
	if len(starts) != 3 || !starts[1].Equal(sessionAt(10, 59)) || !starts[2].Equal(starts[1]) ||
		delayed.Status != "ready" || delayed.Confirmed != 61 || len(delayed.Signals) != 3 || delayed.Signals[0].Buy ||
		!delayed.Signals[1].Buy || !delayed.Signals[2].Buy || delayed.EvidenceID == onBreakout.EvidenceID ||
		!decisionValidHash(delayed.ObservationID) || delayed.ObservationID == onBreakout.ObservationID || bookReads != 2 ||
		delayed.EntryBook == nil || delayed.EntryBook.Status != "received" {
		t.Fatalf("11:01 confirmation failed: %+v", delayed)
	}
	replayPath := filepath.Join(journal, "SBER-"+delayed.Through.UTC().Format("2006-01-02T1504")+"Z.json")
	raw, err := os.ReadFile(replayPath)
	if err != nil || researchstore.Hash(raw) != delayed.ObservationID {
		t.Fatalf("decision was not published: %v", err)
	}
	doc, err := decodeSandboxORBObservation(raw)
	if err != nil || len(doc.ReceiptIDs) != 2 {
		t.Fatalf("invalid persisted decision: %v %+v", err, doc.ReceiptIDs)
	}
	configPath := filepath.Join(root, "volume-config.json")
	config, err := json.Marshal(runtimeVolumeConfiguration{Schema: "sandbox-candle-volume-configuration-v1",
		Environment: "SANDBOX", CodeID: doc.CodeID, Directory: "receipts", DailyJournal: true, Limits: limits})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, config, 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := runSandboxORBObservationCheck([]string{"--observation", replayPath, "--volume-config", configPath, "--expected-id", delayed.ObservationID}, &output, &output); err != nil ||
		!strings.Contains(output.String(), delayed.ObservationID) {
		t.Fatalf("replay while live writer is open: %s %v", &output, err)
	}
	missingReceipt := strings.Repeat("f", 64)
	for _, invalid := range []struct {
		name string
		edit func(*sandboxORBObservation)
	}{
		{"swapped receipts", func(o *sandboxORBObservation) { o.ReceiptIDs[0], o.ReceiptIDs[1] = o.ReceiptIDs[1], o.ReceiptIDs[0] }},
		{"missing receipt", func(o *sandboxORBObservation) { o.ReceiptIDs[1] = missingReceipt }},
		{"different calendar", func(o *sandboxORBObservation) { o.CalendarID = missingReceipt }},
		{"changed rule", func(o *sandboxORBObservation) { o.Signals[1].DefinitionID = missingReceipt }},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			edited, err := decodeSandboxORBObservation(raw)
			if err != nil {
				t.Fatal(err)
			}
			invalid.edit(&edited)
			if err := edited.replay(ctx, storePath, limits, nil); err == nil {
				t.Fatal("changed decision accepted")
			}
		})
	}
	late := doc
	late.DecisionAt = late.Through.Add(time.Minute)
	encoded, _ := json.Marshal(late)
	if _, err := decodeSandboxORBObservation(encoded); err == nil {
		t.Fatal("late decision accepted")
	}
	restarted := makeFeed()
	restarted.archive, err = loadSandboxORBReceiptArchive(configPath)
	if err != nil {
		t.Fatal(err)
	}
	readsBeforeRestart := len(starts)
	restarted.observe(ctx, func() time.Time { return now })
	if row := restarted.view(now).Rows[0]; row.Status != "ready" || row.ObservationID != delayed.ObservationID ||
		row.EvidenceID != delayed.EvidenceID || row.Confirmed != delayed.Confirmed || !slices.Equal(row.Signals, delayed.Signals) ||
		len(starts) != readsBeforeRestart || bookReads != 2 || row.EntryBook == nil || row.EntryBook.Status != "received" {
		t.Fatalf("restart did not recover the verified minute without a broker read: %+v, reads %d", row, len(starts)-readsBeforeRestart)
	}
	afterRestart, err := os.ReadFile(replayPath)
	if err != nil || !bytes.Equal(raw, afterRestart) {
		t.Fatalf("restart altered stored evidence: %v", err)
	}
	pending := restarted.pendingExitBooks(ctx, now.Add(2*time.Minute))
	if len(pending) != 1 || pending[0].id != delayed.ObservationID || !pending[0].target.Equal(delayed.EntryBook.ReceivedAt.Add(5*time.Minute)) ||
		len(restarted.pendingExitBooks(ctx, now.Add(5*time.Minute+candidateBookTimeout))) != 0 || bookReads != 2 {
		t.Fatalf("restart did not recover exactly the unexpired exit observation: %+v", pending)
	}
	now = sessionAt(11, 2).Add(orbFirstReadDelay)
	revision = true
	if changed := read(); changed.Status != "minute_prefix_changed" || changed.Confirmed != 0 {
		t.Fatalf("revised minute silently joined the prefix: %+v", changed)
	}
	now = sessionAt(11, 2).Add(orbRetryDelay)
	skipped := read()
	if skipped.Status != "ready" || !starts[len(starts)-1].Equal(open) ||
		skipped.Confirmed != 62 || orbHasBuy(skipped.Signals) || !decisionValidHash(skipped.ObservationID) {
		t.Fatalf("complete rebuild did not archive the skip: %+v", skipped)
	}
	// Keep the corrected overlap stable for subsequent minutes.
	now = sessionAt(11, 3).Add(orbFirstReadDelay)
	if same := read(); same.Status != "ready" || same.ObservationID != "" || orbHasBuy(same.Signals) {
		t.Fatalf("unchanged decision wrote another archive record: %+v", same)
	}
	if _, err := os.Stat(orbObservationPath(journal, "SBER", sessionAt(11, 3))); !os.IsNotExist(err) {
		t.Fatalf("unexpected file for unchanged decision: %v", err)
	}
	readArchive := func(query string, wantCode int, wantState string) sandboxORBArchiveView {
		t.Helper()
		d := &dashboard{sandboxORB: restarted}
		out := httptest.NewRecorder()
		d.apiSandboxORBArchive(out, httptest.NewRequest(http.MethodGet, "/api/research/sandbox-orb/archive?"+query, nil))
		var view sandboxORBArchiveView
		if err := json.Unmarshal(out.Body.Bytes(), &view); err != nil || out.Code != wantCode || view.State != wantState ||
			!view.ReadOnly || view.ExecutionAuthorized || out.Header().Get("Cache-Control") == "" {
			t.Fatalf("archive status: %d %s %v", out.Code, out.Body.String(), err)
		}
		return view
	}
	day := behaviorMidnight(now).Format(time.DateOnly)
	query := "ticker=SBER&day=" + day
	latest := readArchive(query, http.StatusOK, "verified")
	if latest.ObservationID != skipped.ObservationID || orbHasBuy(latest.Signals) || latest.Signals[0].Reason != "orb_already_signalled" ||
		latest.Through == nil || !latest.Through.Equal(*skipped.Through) {
		t.Fatalf("archive did not return the last saved skip: %+v", latest)
	}
	readArchive(query+"&minute=11:03", http.StatusOK, "missing")
	readArchive(query+"&minute=09:00", http.StatusBadRequest, "invalid_selection")
	readArchive("ticker=FESH&day="+day, http.StatusBadRequest, "invalid_selection")
	readArchive("ticker=SBER&day=2026-02-31", http.StatusBadRequest, "invalid_selection")
	restarted.archiveRead.Lock()
	readArchive(query, http.StatusServiceUnavailable, "busy")
	restarted.archiveRead.Unlock()
	if archived := readArchive(query+"&minute=11:01", http.StatusOK, "verified"); archived.ObservationID != delayed.ObservationID || !orbHasBuy(archived.Signals) ||
		archived.EntryBook == nil || archived.EntryBook.Status != "received" || archived.ExitBook == nil ||
		!archived.ExitBook.TargetAt.Equal(delayed.EntryBook.ReceivedAt.Add(5*time.Minute)) || bookReads != 2 {
		t.Fatalf("exact archive lookup lost buys: %+v", archived)
	}
	t.Run("reviewed M5 and legacy M1 remain independently verifiable", func(t *testing.T) {
		savedNow := now
		defer func() { now = savedNow }()
		legacyPath := orbObservationPath(journal, "SBER", sessionAt(11, 0))
		legacyBefore, err := os.ReadFile(legacyPath)
		if err != nil {
			t.Fatal(err)
		}
		reviewed := newSandboxORBFeed(&sandboxTradingCandles{intraday: source}, schedule, []Stock{{Ticker: "SBER"}}, journal)
		reviewed.archive = restarted.archive
		reviewed.bookReader = orbBookReaderFunc(func(_ context.Context, ticker string) (broker.SandboxBookRead, error) {
			return sandboxORBBookFixture(ticker, now, now), nil
		})
		now = sessionAt(11, 0).Add(orbFirstReadDelay)
		reviewed.observe(ctx, func() time.Time { return now })
		first := reviewed.view(now)
		if first.SignalMinutes != openingrange.ReviewedSignalMinutes || len(first.Rows) != 1 ||
			first.Rows[0].Status != "ready" || !first.Rows[0].Signals[0].Buy || first.Rows[0].Signals[1].Buy ||
			first.Rows[0].ObservationID == onBreakout.ObservationID ||
			first.Rows[0].EntryBook == nil || first.Rows[0].EntryBook.Status != "received" {
			t.Fatalf("M5 breakout missing: %+v", first)
		}
		now = sessionAt(11, 1).Add(orbFirstReadDelay)
		count := len(starts)
		reviewed.observe(ctx, func() time.Time { return now })
		if view := reviewed.view(now); len(starts) != count || len(view.Rows[0].Signals) != 0 ||
			!reviewed.nextObservation(now).Equal(sessionAt(11, 5).Add(orbFirstReadDelay)) {
			t.Fatal("an intervening minute was treated as a new M5 decision", view)
		}
		now = sessionAt(11, 5).Add(orbFirstReadDelay)
		reviewed.observe(ctx, func() time.Time { return now })
		second := reviewed.view(now).Rows[0]
		if second.Status != "ready" || second.Confirmed != 65 || !starts[len(starts)-1].Equal(sessionAt(10, 59)) ||
			second.Signals[0].Buy || !second.Signals[1].Buy || second.Signals[2].Buy {
			t.Fatalf("M5 confirmation used the wrong close: %+v", second)
		}
		if archived := readArchive(query+"&minute=11:05", http.StatusOK, "verified"); archived.SignalMinutes != 5 ||
			archived.ObservationID != second.ObservationID || archived.EntryBook == nil || archived.EntryBook.Status != "received" ||
			archived.ExitBook == nil {
			t.Fatalf("archive failed to verify the M5 decision and its book: %+v", archived)
		}
		if archived := readArchive(query+"&minute=11:01", http.StatusOK, "verified"); archived.SignalMinutes != 1 ||
			archived.ObservationID != delayed.ObservationID {
			t.Fatalf("M5 capture lost the legacy decision: %+v", archived)
		}
		if archived := readArchive(query+"&minute=11:00&signalMinutes=1", http.StatusOK, "verified"); archived.SignalMinutes != 1 ||
			archived.ObservationID != onBreakout.ObservationID {
			t.Fatalf("explicit M1 selection lost the same-minute legacy record: %+v", archived)
		}
		readArchive(query+"&minute=11:01&signalMinutes=5", http.StatusOK, "missing")
		legacyAfter, err := os.ReadFile(legacyPath)
		if err != nil || !bytes.Equal(legacyBefore, legacyAfter) {
			t.Fatal("M5 overwrote an original M1 decision", err)
		}
		resumed := newSandboxORBFeed(&sandboxTradingCandles{intraday: source}, schedule, []Stock{{Ticker: "SBER"}}, journal)
		resumed.archive, resumed.bookReader = reviewed.archive, reviewed.bookReader
		count = len(starts)
		resumed.observe(ctx, func() time.Time { return now })
		if current := resumed.view(now).Rows[0]; len(starts) != count || current.ObservationID != second.ObservationID ||
			current.EntryBook == nil || current.EntryBook.Status != "received" {
			t.Fatalf("restart did not recover the M5 observation: %+v", current)
		}
		pending := resumed.pendingExitBooks(ctx, now.Add(2*time.Minute))
		if len(pending) != 1 || pending[0].decision.Schema != orbObservationM5Schema || pending[0].id != second.ObservationID {
			t.Fatalf("restart lost the pending M5 exit observation: %+v", pending)
		}
	})
	doc.Schema = orbObservationBuySchema
	legacy, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replayPath, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if got := readArchive(query+"&minute=11:01", http.StatusOK, "verified"); got.ObservationID != researchstore.Hash(legacy) {
		t.Fatalf("legacy buy-only schema was not replayed: %+v", got)
	}
	doc.ReceiptIDs[1] = missingReceipt
	tampered, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replayPath, tampered, 0600); err != nil {
		t.Fatal(err)
	}
	if got := readArchive(query+"&minute=11:01", http.StatusUnprocessableEntity, "invalid_evidence"); len(got.Signals) > 0 {
		t.Fatalf("archive returned unverified signals: %+v", got)
	}
	corrupt := makeFeed()
	corrupt.archive = restarted.archive
	later := now
	now = sessionAt(11, 1).Add(orbRetryDelay)
	readsBeforeRestart = len(starts)
	corrupt.observe(ctx, func() time.Time { return now })
	if row := corrupt.view(now).Rows[0]; row.Status != "minute_evidence_unavailable" || len(row.Signals) != 0 ||
		len(starts) != readsBeforeRestart {
		t.Fatalf("restart did not withhold invalid archive evidence: %+v", row)
	}
	now = later
	schedule.mu.Lock()
	schedule.issue = "calendar_unavailable"
	schedule.mu.Unlock()
	if row := f.view(now).Rows[0]; row.Status != "calendar_unconfirmed" || len(row.Signals) != 0 {
		t.Fatalf("withdrawn calendar left signals visible: %+v", row)
	}
}

func TestSandboxORBSchedulesMinuteReadsWithoutDrift(t *testing.T) {
	f := &sandboxORBFeed{}
	f.config.SessionStartMinute, f.config.RangeMinutes, f.config.LastEntryMinute = 600, 30, 1000
	for _, tc := range []struct{ at, want time.Time }{
		{scheduleTestDay(5, 0), scheduleTestDay(10, 30).Add(orbFirstReadDelay)},
		{scheduleTestDay(11, 1), scheduleTestDay(11, 1).Add(orbFirstReadDelay)},
		{scheduleTestDay(11, 1).Add(20 * time.Second), scheduleTestDay(11, 1).Add(orbRetryDelay)},
		{scheduleTestDay(11, 1).Add(46 * time.Second), scheduleTestDay(11, 2).Add(orbFirstReadDelay)},
		{scheduleTestDay(16, 40).Add(46 * time.Second), scheduleTestDay(10, 30).AddDate(0, 0, 1).Add(orbFirstReadDelay)},
	} {
		if got := f.nextObservation(tc.at); !got.Equal(tc.want) {
			t.Fatalf("after %s scheduled %s, want %s", tc.at, got, tc.want)
		}
	}
}

func TestSandboxORBUsesRegisteredVariantDefinitions(t *testing.T) {
	raw, err := os.ReadFile("research/orb-confirmation-2026-11-27/protocol.json")
	if err != nil {
		t.Fatal(err)
	}
	var protocol struct {
		Candidates []struct {
			ID, Family    string
			Configuration sessionstrategy.OpeningRangeConfig
		}
	}
	if err := json.Unmarshal(raw, &protocol); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, candidate := range protocol.Candidates {
		if candidate.Family != "ORB" {
			continue
		}
		rule, err := sessionstrategy.NewOpeningRange(candidate.Configuration)
		if err != nil {
			t.Fatal(err)
		}
		definition, err := rule.ResearchDefinition()
		if err != nil {
			t.Fatal(err)
		}
		want[candidate.ID] = researchstore.Hash(definition)
	}
	f := newSandboxORBFeed(&sandboxTradingCandles{intraday: orbBatchFixture{}},
		newRuntimeSessionSchedule(""), []Stock{{Ticker: "SBER"}}, t.TempDir())
	if len(f.rules) != 3 || len(want) != len(f.rules) {
		t.Fatalf("unrecognized set of ORB variants: %+v", want)
	}
	for _, rule := range f.rules {
		if want[rule.id] != rule.definitionID {
			t.Fatal("observation differs from registered variant", rule.id)
		}
		set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{rule.id: true}})
		snapshot, err := set.SnapshotDefinition()
		if err != nil {
			t.Fatal(err)
		}
		var definition struct {
			Candles struct {
				Components []struct {
					Parameters json.RawMessage
				}
			}
		}
		if json.Unmarshal(snapshot.Artifact(), &definition) != nil || len(definition.Candles.Components) != 1 ||
			researchstore.Hash(definition.Candles.Components[0].Parameters) != want[rule.id] {
			t.Fatalf("signed strategy and observer use different rules for %s", rule.id)
		}
		parsed, err := strategy.ParseDefinition(snapshot.Artifact())
		if err != nil || parsed.Info().ID != snapshot.Info().ID {
			t.Fatalf("ORB definition did not round trip for %s: %v", rule.id, err)
		}
		changed := bytes.Replace(snapshot.Artifact(), []byte(`"RangeMinutes":30`), []byte(`"RangeMinutes":31`), 1)
		if bytes.Equal(changed, snapshot.Artifact()) {
			t.Fatal("fixture did not change the registered rule")
		}
		if _, err := strategy.ParseDefinition(changed); err == nil {
			t.Fatal("an altered ORB rule retained a registered strategy name")
		}
	}
}

func TestSandboxORBEndpointIsReadOnlyWithNoCollector(t *testing.T) {
	d := &dashboard{}
	out := httptest.NewRecorder()
	d.apiSandboxORB(out, httptest.NewRequest(http.MethodGet, "/api/research/sandbox-orb", nil))
	var view sandboxORBView
	if err := json.Unmarshal(out.Body.Bytes(), &view); err != nil || view.State != "unavailable" ||
		!view.ReadOnly || view.ExecutionAuthorized || view.Rows == nil || out.Code != http.StatusOK {
		t.Fatalf("invalid status response: %d %s %v", out.Code, out.Body.String(), err)
	}
	out = httptest.NewRecorder()
	d.apiSandboxORB(out, httptest.NewRequest(http.MethodPost, "/api/research/sandbox-orb", nil))
	if out.Code != http.StatusMethodNotAllowed {
		t.Fatal("mutation accepted", out.Code)
	}
	out = httptest.NewRecorder()
	d.apiSandboxORBArchive(out, httptest.NewRequest(http.MethodGet, "/api/research/sandbox-orb/archive", nil))
	var archive sandboxORBArchiveView
	if err := json.Unmarshal(out.Body.Bytes(), &archive); err != nil || out.Code != http.StatusServiceUnavailable ||
		archive.State != "unavailable" || !archive.ReadOnly || archive.ExecutionAuthorized {
		t.Fatalf("invalid unavailable archive response: %d %s %v", out.Code, out.Body.String(), err)
	}
	out = httptest.NewRecorder()
	d.apiSandboxORBArchive(out, httptest.NewRequest(http.MethodPost, "/api/research/sandbox-orb/archive", nil))
	if out.Code != http.StatusMethodNotAllowed || out.Header().Get("Allow") != http.MethodGet {
		t.Fatal("archive mutation accepted", out.Code)
	}
}
