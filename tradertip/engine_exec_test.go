package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// execTestEngine — движок с включённым слоем наблюдения и пустой картой obs.
func execTestEngine(confirm int, hold time.Duration) *Engine {
	e := newExecutionTestEngine(EngineConfig{
		ExecConfirm: confirm,
		ExecHold:    hold,
	}, nil, nil, nil, execution.CostModel{}, false)
	return e
}

// входит ли действие в результирующий список по тикеру и направлению.
func contains(t *testing.T, acts []Action, ticker string, isBuy bool) bool {
	t.Helper()
	for _, a := range acts {
		if a.Ticker == ticker && a.IsBuy == isBuy {
			return true
		}
	}
	return false
}

// TestExecLayerIsNoopByDefault — при выключенном слое (0/0) все действия проходят сразу.
func TestExecLayerIsNoopByDefault(t *testing.T) {
	e := execTestEngine(0, 0)
	pos := map[string]int{}
	acts := []Action{{Ticker: "SBER", IsBuy: true, Shares: 10, Reason: "сигнал покупки"}}
	out := e.applyExecObservation(time.Now(), pos, acts, nil, nil, false)
	if !contains(t, out, "SBER", true) {
		t.Fatal("при выключенном слое рекомендация должна исполняться сразу")
	}
}

// TestExecLayerEntryConfirm — вход исполняется только после N циклов И времени hold.
func TestExecLayerEntryConfirm(t *testing.T) {
	e := execTestEngine(3, 2*time.Minute)
	pos := map[string]int{}
	base := time.Now()
	buy := []Action{{Ticker: "SBER", IsBuy: true, Shares: 10, Reason: "сигнал покупки"}}

	// Цикл 1: 1/3, времени нет.
	if out := e.applyExecObservation(base, pos, buy, nil, nil, false); contains(t, out, "SBER", true) {
		t.Fatal("цикл 1: вход не должен исполняться (1/3)")
	}
	// Цикл 2 (спустя 1м): 2/3, hold 2м ещё не прошёл.
	if out := e.applyExecObservation(base.Add(time.Minute), pos, buy, nil, nil, false); contains(t, out, "SBER", true) {
		t.Fatal("цикл 2: вход не должен исполняться (2/3, с 1м < 2м)")
	}
	// Цикл 3 (спустя 2м): 3/3 И прошло 2м — подтверждён.
	if out := e.applyExecObservation(base.Add(2*time.Minute), pos, buy, nil, nil, false); !contains(t, out, "SBER", true) {
		t.Fatal("цикл 3: вход должен исполниться (3/3 и hold 2м прошёл)")
	}
}

// TestExecLayerNeedsHoldEvenIfStreakMet — даже при достигнутой серии циклов раньше
// времени hold вход не исполняется (нужно И то, И другое).
func TestExecLayerNeedsHoldEvenIfStreakMet(t *testing.T) {
	e := execTestEngine(2, 30*time.Minute)
	pos := map[string]int{}
	base := time.Now()
	buy := []Action{{Ticker: "GAZP", IsBuy: true, Shares: 5, Reason: "сигнал покупки"}}
	e.applyExecObservation(base, pos, buy, nil, nil, false) // 1/2
	if out := e.applyExecObservation(base.Add(time.Second), pos, buy, nil, nil, false); contains(t, out, "GAZP", true) {
		t.Fatal("серия 2/2 достигнута, но hold 30м не прошёл — исполнять рано")
	}
}

// TestExecLayerSignalDissolveResets — исчезновение сигнала сбрасывает серию.
func TestExecLayerSignalDissolveResets(t *testing.T) {
	e := execTestEngine(2, time.Second)
	pos := map[string]int{}
	base := time.Now()
	buy := []Action{{Ticker: "LKOH", IsBuy: true, Shares: 5, Reason: "сигнал покупки"}}
	e.applyExecObservation(base, pos, buy, nil, nil, false) // 1/2
	// Сигнал разошёлся (пустой цикл) — серия должна сброситься (кандидат удалён).
	e.applyExecObservation(base.Add(time.Second), pos, nil, nil, nil, false)
	// Снова пришёл сигнал — это снова 1/2, а не 2/2 (confirmed бы исполнился при hold 1с).
	if out := e.applyExecObservation(base.Add(2*time.Second), pos, buy, nil, nil, false); contains(t, out, "LKOH", true) {
		t.Fatal("после развала сигнала серия сброшена — вход не должен подтвердиться на 1-м цикле")
	}
}

func TestExecLayerProfileMismatchResetsConfirmation(t *testing.T) {
	e := execTestEngine(2, time.Second)
	at := time.Now()
	buy := []Action{{Ticker: "FESH", IsBuy: true, Shares: 10}}
	e.applyExecObservation(at, nil, buy, nil, nil, false)
	if got := e.observedSnapshot(at); len(got) != 1 {
		t.Fatal("expected a pending confirmation", got)
	}
	blockedAt := at.Add(time.Second)
	if out := e.applyExecObservation(blockedAt, nil, buy, nil, nil, true); len(out) != 1 || len(e.observedSnapshot(blockedAt)) != 0 {
		t.Fatal("profile mismatch must preserve the refused action and reset its confirmation", out)
	}
	if out := e.applyExecObservation(at.Add(2*time.Second), nil, buy, nil, nil, false); len(out) != 0 {
		t.Fatal("matching settings after a mismatch must confirm anew", out)
	}
}

// TestExecLayerProtectiveAlwaysImmediate — защитные действия (стоп/тейк/рез) исполняются
// сразу, минуя слой, даже когда есть ненаблюдаемый кандидат по тому же тикеру.
func TestExecLayerProtectiveAlwaysImmediate(t *testing.T) {
	e := execTestEngine(5, 30*time.Minute) // строгий слой
	pos := map[string]int{"SBER": 10}
	base := time.Now()
	// Стоп-лосс при held>0 всегда сразу.
	stop := []Action{{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 0, Reason: "стоп-лосс (цена 275.00 <= 275.00)"}}
	if out := e.applyExecObservation(base, pos, stop, nil, nil, false); !contains(t, out, "SBER", false) {
		t.Fatal("стоп-лосс должен исполняться сразу, минуя слой наблюдения")
	}
	// Тейк-профит — тоже сразу.
	tp := []Action{{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 0, Reason: "тейк-профит (цена 295.00 >= 295.00)"}}
	if out := e.applyExecObservation(base.Add(time.Second), pos, tp, nil, nil, false); !contains(t, out, "SBER", false) {
		t.Fatal("тейк-профит должен исполняться сразу, минуя слой наблюдения")
	}
}

// TestExecLayerExitSignalIsObserved — сигнальный выход лонга тоже ведётся слоем.
func TestExecLayerExitSignalIsObserved(t *testing.T) {
	e := execTestEngine(2, time.Second)
	pos := map[string]int{"SBER": 10}
	base := time.Now()
	sell := []Action{{Ticker: "SBER", IsBuy: false, Shares: 10, Reason: "сигнал продажи"}}
	// Первый цикл — не исполняем.
	if out := e.applyExecObservation(base, pos, sell, nil, nil, false); contains(t, out, "SBER", false) {
		t.Fatal("сигнальный выход не должен исполняться на 1-м цикле")
	}
	// Второй цикл (прошло >= hold) — подтверждён, исполняем.
	if out := e.applyExecObservation(base.Add(2*time.Second), pos, sell, nil, nil, false); !contains(t, out, "SBER", false) {
		t.Fatal("сигнальный выход должен исполниться после подтверждения")
	}
}

// TestExecLayerShortEntryObserved — открытие шорта тоже наблюдается.
func TestExecLayerShortEntryObserved(t *testing.T) {
	e := execTestEngine(2, time.Second)
	pos := map[string]int{}
	base := time.Now()
	sh := []Action{{Ticker: "NVTK", IsBuy: false, Short: true, Shares: 10, Reason: "открытие шорта по сигналу продажи"}}
	if out := e.applyExecObservation(base, pos, sh, nil, nil, false); contains(t, out, "NVTK", false) {
		t.Fatal("шорт не должен исполняться на 1-м цикле")
	}
	if out := e.applyExecObservation(base.Add(2*time.Second), pos, sh, nil, nil, false); !contains(t, out, "NVTK", false) {
		t.Fatal("шорт должен исполниться после подтверждения")
	}
}

// TestExecLayerObservedSnapshot — observedSnapshot показывает кандидатов, которые движок
// ведёт, но заявки по которым ещё НЕ созданы (пока они в наблюдении); после подтверждения
// и исполнения кандидат исчезает из снимка.
func TestExecLayerObservedSnapshot(t *testing.T) {
	e := execTestEngine(3, 2*time.Minute)
	pos := map[string]int{}
	base := time.Now()
	buy := []Action{{Ticker: "SBER", IsBuy: true, Shares: 10, Reason: "сигнал покупки"}}

	// Цикл 1: вход под наблюдением, заявка не создана — снимок должен показать кандидата.
	e.applyExecObservation(base, pos, buy, nil, nil, false)
	obs := e.observedSnapshot(base.Add(30 * time.Second))
	if len(obs) != 1 {
		t.Fatalf("ожидался 1 кандидат в наблюдении, получено %d", len(obs))
	}
	o := obs[0]
	if o.Ticker != "SBER" || o.Kind != "enterLong" {
		t.Fatalf("неверный кандидат: %+v", o)
	}
	if o.Streak != 1 || o.Need != 3 {
		t.Fatalf("серия/лимит неверны: streak=%d need=%d", o.Streak, o.Need)
	}
	if o.Left == "" {
		t.Fatal("ожидалось «осталось до исполнения», время hold ещё не прошло")
	}
	if o.KindRu == "" {
		t.Fatal("должен быть человекочитаемый вид")
	}

	// Цикл 3 (прошло >= hold): подтверждена и исполнена — из снимка исчезает.
	e.applyExecObservation(base.Add(time.Minute), pos, buy, nil, nil, false)   // 2/3
	e.applyExecObservation(base.Add(2*time.Minute), pos, buy, nil, nil, false) // 3/3 + hold → исполнена
	if obs2 := e.observedSnapshot(base.Add(2 * time.Minute)); len(obs2) != 0 {
		t.Fatalf("после исполнения снимок должен быть пуст, получено %d: %+v", len(obs2), obs2)
	}
}

func sandboxConfirmationQuote(at, begin time.Time) Quote {
	return Quote{Ticker: "SBER", Price: 100, EntryMarket: &trades.EntryMarketData{
		BarBegin: begin, ObservedAt: at.Add(-time.Second), IntervalMinutes: 5,
		VolumeReceiptID: strings.Repeat("a", 64),
	}}
}

func sandboxConfirmationAction(t *testing.T, at time.Time, q Quote) Action {
	t.Helper()
	decision, err := trades.SealEntryDecision(trades.EntryDecision{
		At: at, Ticker: q.Ticker, Buy: true, ReferencePrice: q.Price, Strategy: "fixture", Market: q.EntryMarket,
	})
	if err != nil {
		t.Fatal(err)
	}
	return Action{Ticker: q.Ticker, IsBuy: true, Shares: 5, Price: q.Price, EntryDecision: decision}
}

func TestExecLayerSandboxRequiresThreeDistinctClosedCandles(t *testing.T) {
	e := execTestEngine(3, 2*time.Minute)
	begin := time.Date(2026, 11, 19, 11, 0, 0, 0, risk.MSK)
	var last Action
	for _, step := range []struct {
		at, bar time.Duration
		signal  bool
		count   int
		wait    bool
		send    bool
	}{
		{5*time.Minute + 20*time.Second, 0, true, 1, false, false},
		{6 * time.Minute, 0, true, 1, false, false},
		{8 * time.Minute, 0, false, 1, true, false},
		{10*time.Minute + 20*time.Second, 5 * time.Minute, true, 2, false, false},
		{13 * time.Minute, 5 * time.Minute, false, 2, true, false},
		{15*time.Minute + 20*time.Second, 10 * time.Minute, true, 0, false, true},
	} {
		at := begin.Add(step.at)
		quotes := []Quote{sandboxConfirmationQuote(at, begin.Add(step.bar))}
		var acts []Action
		if step.signal {
			last = sandboxConfirmationAction(t, at, quotes[0])
			acts = []Action{last}
		}
		sanitizePriceQuotes(quotes, at, true)
		bars := e.sandboxExecBars(at, quotes, "", nil, nil)
		out := e.applyExecObservation(at, nil, acts, bars, nil, false)
		if (len(out) == 1) != step.send {
			t.Fatalf("unexpected order at %v: %+v", step.at, out)
		}
		if step.send {
			if out[0].EntryDecision.ID != last.EntryDecision.ID || out[0].EntryDecision.ValidateFreshness(at, true) != nil {
				t.Fatal("confirmation submitted anything other than the current decision")
			}
			expired := begin.Add(step.bar + sandboxConfirmationInterval + trades.EntrySignalTTL + time.Second)
			if err := out[0].EntryDecision.ValidateFreshness(expired, true); err == nil {
				t.Fatal("confirmation extended the expiration of the input")
			}
		}
		snapshot := e.observedSnapshot(at)
		if step.count == 0 {
			if len(snapshot) != 0 {
				t.Fatal("released decision stayed under observation")
			}
		} else if len(snapshot) != 1 || snapshot[0].Streak != step.count || !snapshot[0].ClosedBars || snapshot[0].WaitingForBar != step.wait {
			t.Fatalf("unexpected observation at %v: %+v", step.at, snapshot)
		} else {
			nextClose, err := time.Parse(time.RFC3339, snapshot[0].NextBarCloseAt)
			if err != nil || !nextClose.Equal(begin.Add(step.bar+2*sandboxConfirmationInterval)) {
				t.Fatalf("next candle does not follow the last confirmed bar at %v: %+v", step.at, snapshot[0])
			}
			deadline, err := time.Parse(time.RFC3339, snapshot[0].NextBarDeadline)
			if err != nil || !deadline.Equal(nextClose.Add(trades.EntrySignalTTL)) {
				t.Fatalf("next candle deadline does not match its freshness window at %v: %+v", step.at, snapshot[0])
			}
		}
	}
}

func TestExecLayerSandboxClosesConfirmationAtEntryCutoff(t *testing.T) {
	for _, tc := range []struct {
		name       string
		configured int
		venueEnd   time.Time
		hold       time.Duration
		stop       bool
	}{
		{"configured cutoff equals final close", 11*60 + 15, scheduleTestDay(12, 0), 2 * time.Minute, true},
		{"venue cutoff equals final close", 11*60 + 45, scheduleTestDay(11, 25), 2 * time.Minute, true},
		{"hold extends past cutoff", 11*60 + 20, scheduleTestDay(12, 0), 15 * time.Minute, true},
		{"final close and hold fit", 11*60 + 16, scheduleTestDay(12, 0), 2 * time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := execTestEngine(3, tc.hold)
			e.cfg.LastEntryMinute = tc.configured
			e.iday = intraday.New(intraday.Config{Enabled: true, EntryCutoff: 10 * time.Minute})
			path := filepath.Join(t.TempDir(), "current.json")
			scheduleTestPublish(t, path, scheduleTestDay(9, 0), tc.venueEnd,
				scheduleTestRecord("", tc.venueEnd), scheduleTestRecord("SBER", tc.venueEnd))
			e.sessionSchedule = newRuntimeSessionSchedule(path)
			e.sessionSchedule.refreshAt(scheduleTestDay(9, 1))

			first := scheduleTestDay(11, 0)
			for i := 0; i < 3; i++ {
				begin := first.Add(time.Duration(i) * sandboxConfirmationInterval)
				at := begin.Add(sandboxConfirmationInterval + 20*time.Second)
				quote := sandboxConfirmationQuote(at, begin)
				action := sandboxConfirmationAction(t, at, quote)
				bars := e.sandboxExecBars(at, []Quote{quote}, "", nil, nil)
				bar, ok := bars[quote.Ticker]
				if !ok {
					t.Fatal("verified candle fixture was not admitted", e.sessionDecision(quote.Ticker, at))
				}
				report := newCycleDecisionBuilder([]Quote{quote}, at)
				out := e.applyExecObservation(at, nil, []Action{action}, bars, report, false)
				if tc.stop {
					ended := report.symbol(quote.Ticker).ConfirmationEnds
					if len(out) != 0 || len(e.observedSnapshot(at)) != 0 || len(ended) != 1 ||
						ended[0].Outcome != confirmationAfterEntryCutoff || ended[0].Streak != 1 || ended[0].Need != 3 ||
						ended[0].EntryDeadline == nil || !ended[0].EntryDeadline.Equal(bar.entryDeadline) ||
						len(report.windowBlockedEntries) != 1 {
						t.Fatalf("unreachable confirmation remained active: actions=%v, report=%+v", out, report.symbol(quote.Ticker))
					}
					if err := validateDecisionAuditConfirmations(decisionAuditRecord{Stage: "execution_candidates", ActionIndex: -1,
						Confirmations: report.auditConfirmations()}); err != nil {
						t.Fatal(err)
					}
					break
				}
				if (len(out) == 1) != (i == 2) || len(report.windowBlockedEntries) != 0 {
					t.Fatalf("confirmed entry released in candle %d: %+v", i+1, out)
				}
				if i == 2 && out[0].EntryDecision.ID != action.EntryDecision.ID {
					t.Fatal("the final candle released an earlier decision")
				}
			}
		})
	}
}

func TestExecLayerSandboxReportsClosedEntryWindowWithFreshCandle(t *testing.T) {
	e := execTestEngine(3, 2*time.Minute)
	e.cfg.LastEntryMinute = 22*60 + 25
	e.iday = intraday.New(intraday.Config{Enabled: true, EntryCutoff: 20 * time.Minute})
	phaseEnd := scheduleTestDay(9, 0)
	board := scheduleTestRecord("", phaseEnd)
	board.Phases[0].From = scheduleTestDay(7, 0)
	instrument := board
	instrument.Ticker = "DOMRF"
	path := filepath.Join(t.TempDir(), "current.json")
	scheduleTestPublish(t, path, scheduleTestDay(8, 10), phaseEnd, board, instrument)
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.reviewedSessionHours = true
	e.sessionSchedule.refreshAt(scheduleTestDay(8, 11))

	at := scheduleTestDay(8, 41).Add(12 * time.Second)
	quote := sandboxConfirmationQuote(at, scheduleTestDay(8, 35))
	quote.Ticker = "DOMRF"
	action := sandboxConfirmationAction(t, at, quote)
	if err := action.EntryDecision.ValidateFreshness(at, true); err != nil {
		t.Fatalf("stale test input: %v", err)
	}
	report := newCycleDecisionBuilder([]Quote{quote}, at)
	bars := e.sandboxExecBars(at, []Quote{quote}, "", nil, nil)
	if kept := e.applyExecObservation(at, nil, []Action{action}, bars, report, false); len(kept) != 0 {
		t.Fatal("action was allowed after the exchange cutoff", kept)
	}
	symbol := report.symbol(quote.Ticker)
	if len(symbol.MarketBars) != 1 || symbol.InputsIssue != "" || len(symbol.Execution) != 1 {
		t.Fatalf("the valid candle or refusal was lost: %+v", symbol)
	}
	refused := symbol.Execution[0]
	if refused.Outcome != confirmationEntryWindowClosed || refused.EntryDeadline == nil ||
		!refused.EntryDeadline.Equal(scheduleTestDay(8, 40)) || refused.EntryDecisionID != action.EntryDecision.ID {
		t.Fatalf("wrong reason or deadline after the cutoff: %+v", refused)
	}
	record := decisionAuditRecord{Stage: "execution_candidates", ActionIndex: -1, Confirmations: report.auditConfirmations()}
	if err := validateDecisionAuditConfirmations(record); err != nil {
		t.Fatal(err)
	}
	record.Confirmations[0].Refused[0].EntryDeadline = nil
	if err := validateDecisionAuditConfirmations(record); err == nil {
		t.Fatal("the audit accepted a cutoff refusal without a deadline")
	}
}

func TestExecLayerSandboxMinuteExpiresAndConfirmsConsecutiveBars(t *testing.T) {
	e := execTestEngine(2, time.Second)
	path := filepath.Join(t.TempDir(), "current.json")
	end := scheduleTestDay(18, 55)
	scheduleTestPublish(t, path, scheduleTestDay(9, 0), end, scheduleTestRecord("", end), scheduleTestRecord("SBER", end))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(scheduleTestDay(9, 1))
	begin := scheduleTestDay(11, 0)
	quote := func(at, start time.Time, interval int) Quote {
		q := sandboxConfirmationQuote(at, start)
		q.EntryMarket.IntervalMinutes = interval
		return q
	}
	for _, tc := range []struct {
		at, bar    time.Duration
		interval   int
		propose    bool
		streak     int
		wait, send bool
	}{
		{72 * time.Second, 0, 1, true, 1, false, false},
		{90 * time.Second, 0, 1, true, 1, false, false},
		{120 * time.Second, 0, 1, false, 1, true, false},
		{132 * time.Second, time.Minute, 1, true, 0, false, true},
		{192 * time.Second, 2 * time.Minute, 1, true, 1, false, false},
		{612 * time.Second, 5 * time.Minute, 5, true, 1, false, false},
		{612 * time.Second, 9 * time.Minute, 1, true, 1, false, false},
		{732 * time.Second, 11 * time.Minute, 1, true, 1, false, false},
	} {
		at := begin.Add(tc.at)
		q := quote(at, begin.Add(tc.bar), tc.interval)
		bars := e.sandboxExecBars(at, []Quote{q}, "", nil, nil)
		var acts []Action
		if tc.propose {
			acts = []Action{sandboxConfirmationAction(t, at, q)}
		}
		out := e.applyExecObservation(at, nil, acts, bars, nil, false)
		if (len(out) != 0) != tc.send {
			t.Fatalf("send at %s with M%d = %t, want %t", tc.at, tc.interval, len(out) != 0, tc.send)
		}
		obs := e.observedSnapshot(at)
		if tc.streak == 0 && len(obs) != 0 || tc.streak > 0 && (len(obs) != 1 || obs[0].Streak != tc.streak || obs[0].WaitingForBar != tc.wait) {
			t.Fatalf("unexpected observation at %s with M%d: %+v", tc.at, tc.interval, obs)
		}
	}
	at := begin.Add(2 * time.Minute)
	q := quote(at, begin, 1)
	if err := q.EntryMarket.ValidateFreshness(at.Add(-time.Second)); err != nil {
		t.Fatal("the current closed M1 expired before the next close", err)
	}
	if err := q.EntryMarket.ValidateFreshness(at); err == nil || err.Error() != "entry_source_bar_expired" {
		t.Fatal("the earlier M1 stayed current after the next close", err)
	}
	q.EntryMarket.ObservedAt = begin.Add(59 * time.Second)
	if err := q.EntryMarket.Validate(); err == nil || err.Error() != "entry_source_bar_unclosed" {
		t.Fatal("an unclosed M1 carried trade authority", err)
	}
}

func TestExecLayerSandboxRestartsConfirmationWhenStrategyChanges(t *testing.T) {
	e := execTestEngine(3, 2*time.Minute)
	begin := time.Date(2026, 11, 22, 11, 0, 0, 0, risk.MSK)
	for i, strategyName := range []string{"отскок-тренд", "моментум", "моментум", "моментум"} {
		bar := begin.Add(time.Duration(i) * sandboxConfirmationInterval)
		at := bar.Add(sandboxConfirmationInterval + 20*time.Second)
		q := sandboxConfirmationQuote(at, bar)
		a := sandboxConfirmationAction(t, at, q)
		decision := *a.EntryDecision
		decision.Strategy = strategyName
		var err error
		a.EntryDecision, err = trades.SealEntryDecision(decision)
		if err != nil {
			t.Fatal(err)
		}
		a.Strategy = strategyName
		report := newCycleDecisionBuilder([]Quote{q}, at)
		out := e.applyExecObservation(at, nil, []Action{a}, e.sandboxExecBars(at, []Quote{q}, "", nil, nil), report, false)
		ends := report.symbol(q.Ticker).ConfirmationEnds
		if i == 1 {
			if len(ends) != 1 || ends[0].Outcome != "confirmation_strategy_changed" || ends[0].Strategy != "отскок-тренд" ||
				ends[0].Streak != 1 || ends[0].Need != 3 || !ends[0].LastBar.Equal(begin) {
				t.Fatalf("reset lost the earlier strategy or candle: %+v", ends)
			}
		} else if len(ends) != 0 {
			t.Fatalf("continued or confirmed series reported as stopped: %+v", ends)
		}
		if want := []int{1, 1, 2, 0}[i]; want > 0 {
			got := e.observedSnapshot(at)
			if len(out) != 0 || len(report.confirmedEntries) != 0 || len(got) != 1 || got[0].Streak != want || got[0].Strategy != strategyName {
				t.Fatalf("strategy %q at bar %d should have %d confirmations: sent=%d, snapshot=%+v", strategyName, i+1, want, len(out), got)
			}
		} else if len(out) != 1 || out[0].EntryDecision.ID != a.EntryDecision.ID || len(report.confirmedEntries) != 1 {
			t.Fatalf("third matching candle must release its own decision: %+v", out)
		}
	}
}

func TestExecLayerSandboxDiscardsUnconfirmedGaps(t *testing.T) {
	begin := time.Date(2026, 11, 19, 11, 0, 0, 0, risk.MSK)
	for _, name := range []string{"read-failure", "overdue-bar", "risk-denied", "session-cutoff", "blocked-stock", "working-order", "contradicted", "duplicate-source", "stale-read", "receipt-mismatch", "missing-decision", "missing-strategy", "skipped-bar"} {
		t.Run(name, func(t *testing.T) {
			e := execTestEngine(2, time.Minute)
			firstAt := begin.Add(5*time.Minute + 20*time.Second)
			first := sandboxConfirmationQuote(firstAt, begin)
			e.applyExecObservation(firstAt, nil, []Action{sandboxConfirmationAction(t, firstAt, first)},
				e.sandboxExecBars(firstAt, []Quote{first}, "", nil, nil), nil, false)
			at := begin.Add(8 * time.Minute)
			q := sandboxConfirmationQuote(at, begin)
			var act []Action
			var blocked, working map[string]bool
			var cycleRefusal string
			switch name {
			case "read-failure":
				q.EntryMarket, q.Error = nil, "source unavailable"
			case "overdue-bar":
				at = sandboxNextConfirmationDeadline(begin, sandboxConfirmationInterval).Add(time.Second)
				q = sandboxConfirmationQuote(at, begin)
			case "risk-denied":
				cycleRefusal = confirmationRiskDenied
				at = begin.Add(10*time.Minute + 20*time.Second)
				q = sandboxConfirmationQuote(at, begin.Add(5*time.Minute))
				act = []Action{sandboxConfirmationAction(t, at, q)}
			case "session-cutoff":
				e.cfg.LastEntryMinute = 11*60 + 8
			case "blocked-stock":
				blocked = map[string]bool{q.Ticker: true}
			case "working-order":
				working = map[string]bool{q.Ticker: true}
			case "contradicted":
				at = begin.Add(10*time.Minute + 20*time.Second)
				q = sandboxConfirmationQuote(at, begin.Add(5*time.Minute))
				q.Raw = strategy.Sell
			case "stale-read":
				q.EntryMarket.ObservedAt = at.Add(-trades.EntrySignalTTL - time.Second)
			case "receipt-mismatch":
				at = begin.Add(10*time.Minute + 20*time.Second)
				q = sandboxConfirmationQuote(at, begin.Add(5*time.Minute))
				act = []Action{sandboxConfirmationAction(t, at, q)}
				q.EntryMarket.VolumeReceiptID = strings.Repeat("b", 64)
			case "missing-decision":
				at = begin.Add(10*time.Minute + 20*time.Second)
				q = sandboxConfirmationQuote(at, begin.Add(5*time.Minute))
				act = []Action{sandboxConfirmationAction(t, at, q)}
				act[0].EntryDecision = nil
			case "missing-strategy":
				at = begin.Add(10*time.Minute + 20*time.Second)
				q = sandboxConfirmationQuote(at, begin.Add(5*time.Minute))
				a := sandboxConfirmationAction(t, at, q)
				decision := *a.EntryDecision
				decision.Strategy = ""
				var err error
				a.EntryDecision, err = trades.SealEntryDecision(decision)
				if err != nil {
					t.Fatal(err)
				}
				act = []Action{a}
			case "skipped-bar":
				at = begin.Add(15*time.Minute + 20*time.Second)
				q = sandboxConfirmationQuote(at, begin.Add(10*time.Minute))
				act = []Action{sandboxConfirmationAction(t, at, q)}
			}
			quotes := []Quote{q}
			if name == "duplicate-source" {
				quotes = append(quotes, q)
			}
			sanitizePriceQuotes(quotes, at, true)
			report := newCycleDecisionBuilder(quotes, at)
			if out := e.applyExecObservation(at, nil, act, e.sandboxExecBars(at, quotes, cycleRefusal, blocked, working), report, false); len(out) != 0 {
				t.Fatal("invalid continuity released an order", out)
			}
			refusal := map[string]string{
				"risk-denied":      "confirmation_risk_entry_denied",
				"receipt-mismatch": "confirmation_bar_mismatch",
				"missing-decision": "confirmation_decision_missing",
				"missing-strategy": "confirmation_strategy_missing",
			}[name]
			if refusal != "" {
				outcomes := report.symbol(q.Ticker).Execution
				if len(outcomes) != 1 || outcomes[0].Outcome != refusal || !outcomes[0].Entry {
					t.Fatalf("confirmation refusal: got %+v, want %s", outcomes, refusal)
				}
			}
			stopReason := refusal
			if stopReason == "" {
				stopReason = "confirmation_bar_unavailable"
				switch name {
				case "blocked-stock":
					stopReason = confirmationAdaptiveBlocked
				case "working-order":
					stopReason = confirmationWorkingEntry
				case "contradicted":
					stopReason = "confirmation_signal_reversed"
				case "session-cutoff":
					stopReason = confirmationEntryWindowClosed
				case "skipped-bar":
					stopReason = "confirmation_closed_bar_skipped"
				}
			}
			ends := report.symbol(q.Ticker).ConfirmationEnds
			if len(ends) != 1 || ends[0].Outcome != stopReason || ends[0].Streak != 1 || ends[0].Need != 2 || !ends[0].LastBar.Equal(begin) {
				t.Fatalf("confirmation loss: got %+v, want %s", ends, stopReason)
			}
			observed := e.observedSnapshot(at)
			if name == "skipped-bar" {
				if len(observed) != 1 || observed[0].Streak != 1 {
					t.Fatal("skipped candle did not start a new series", observed)
				}
			} else if len(observed) != 0 || len(e.obs) != 0 {
				t.Fatal("invalid continuity kept confirmations", observed)
			}
		})
	}
}

func TestExecLayerSandboxAccountFailureDiscardsEntrySeries(t *testing.T) {
	br := &workflowTestBroker{cash: 10000, unavailable: true}
	e := newExecutionTestEngine(EngineConfig{ExecConfirm: 2, ExecHold: time.Minute}, br, nil, nil, execution.CostModel{}, false)
	begin := time.Date(2026, 11, 19, 11, 0, 0, 0, risk.MSK)
	at := begin.Add(5*time.Minute + time.Second)
	q := sandboxConfirmationQuote(at, begin)
	e.applyExecObservation(at, nil, []Action{sandboxConfirmationAction(t, at, q)}, e.sandboxExecBars(at, []Quote{q}, "", nil, nil), nil, false)
	source := &sandboxTradingCandles{intraday: workflowTestSource{}, history: workflowTestSource{}}
	e.Cycle(context.Background(), source, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: q.Ticker}}, 5, 1, 0, 0)
	if e.CycleObservation().Stage != "account" || len(e.obs) != 0 || br.requests != 0 {
		t.Fatal("unavailable account retained Sandbox entry confirmation", e.CycleObservation(), e.obs, br.requests)
	}
}
