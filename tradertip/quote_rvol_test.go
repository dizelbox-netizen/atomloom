package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/replay"
	"tradertip/internal/strategy"
)

func TestQuoteRelativeVolumeClock(t *testing.T) {
	// IRKT Sandbox receipt on 2026-11-21. Two earlier bars only supply warmup.
	first := time.Date(2026, 11, 21, 11, 25, 0, 0, mskZone)
	volumes := []int{100, 100, 1100, 9900, 2100, 10100, 16300, 1800, 300, 1000, 20600, 500}
	candles := make([]moex.Candle, len(volumes))
	for i, volume := range volumes {
		begin := first.Add(time.Duration(i) * 5 * time.Minute)
		if i >= 9 {
			begin = begin.Add(10 * time.Minute)
		}
		candles[i] = moex.Candle{Begin: begin, Open: 100, High: 100, Low: 100, Close: 100, Volume: volume}
	}
	at := candles[len(candles)-1].Begin.Add(5 * time.Minute)
	quote := func(interval int) Quote {
		return baseQuote(strategy.NewComposite(), Stock{Ticker: "IRKT"}, candles, 0, 0, 0, 0, nil, 0, nil, 0, strategy.MTFCandles{},
			intraday.VWAPContext{IntervalMinutes: interval, AsOf: at})
	}
	if q := quote(5); q.RVOL != 0 || q.RVOLIssue != intraday.RVOLWindowIncomplete || q.Price != 100 {
		t.Fatalf("IRKT gap returned RVOL %v, issue %q and price %v", q.RVOL, q.RVOLIssue, q.Price)
	}
	for _, interval := range []int{0, 1440} {
		if q := quote(interval); q.RVOL != 24200.0/39500 || q.RVOLIssue != "" {
			t.Fatalf("interval %d returned legacy RVOL %v with issue %q", interval, q.RVOL, q.RVOLIssue)
		}
	}
	for i := 0; i < 9; i++ {
		candles[i].Begin = candles[i].Begin.Add(10 * time.Minute)
	}
	candles[9].Volume = 0
	if q := quote(5); q.RVOL != 23200.0/39500 || q.RVOLIssue != "" {
		t.Fatalf("observed zero-volume candle returned RVOL %v with issue %q", q.RVOL, q.RVOLIssue)
	}
	for i := 7; i < len(candles); i++ {
		candles[i].Volume = 0
	}
	if q := quote(5); q.RVOL != 0 || q.RVOLIssue != "" {
		t.Fatalf("observed zero-volume window returned RVOL %v with issue %q", q.RVOL, q.RVOLIssue)
	}
	for i := 2; i < 7; i++ {
		candles[i].Volume = 0
	}
	if q := quote(5); q.RVOL != 0 || q.RVOLIssue != intraday.RVOLReferenceZero {
		t.Fatalf("zero baseline returned RVOL %v with issue %q", q.RVOL, q.RVOLIssue)
	}
}

func TestQuoteRelativeVolumeDiagnosticsAndReplay(t *testing.T) {
	q := mkQuote("IRKT", 100, 0, 0, strategy.Buy)
	q.RVOLIssue = intraday.RVOLWindowIncomplete
	q.Score = .6
	var reason string
	cfg := EngineConfig{RVOLMin: .7, MaxShare: .2, NoteReject: func(_, _, why string) { reason = why }}
	now := behNow()
	quotes := []Quote{q}
	actions := decide(cfg, quotes, nil, 10000, 10000, constLot(""), nil, now, nil, nil, 1.003, nil, nil)
	if len(actions) != 0 || !strings.Contains(reason, "разрыв") {
		t.Fatalf("gap should refuse entry with a specific reason, actions=%v reason=%q", actions, reason)
	}
	eng := NewEngine(cfg, &boundaryLotBroker{lot: 10}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	_, gates := prepEntryReason(&q, 10000, eng, now, trendBreadth{}, nil, true, nil)
	var matching bool
	for _, gate := range gates {
		matching = matching || gate.Name == "RVOL" && gate.Detail == reason
	}
	if !matching {
		t.Fatalf("preview lacked engine refusal %q: %+v", reason, gates)
	}
	witness, err := decisionQuoteSnapshot(q)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := witness.restore()
	if err != nil || restored.RVOLIssue != q.RVOLIssue {
		t.Fatalf("decision witness returned issue %q, err=%v", restored.RVOLIssue, err)
	}
	for _, raw := range []string{`{"rvol":0.5}`, `{"rvolIssue":"rvol_window_incomplete"}`} {
		var snapshot replay.TickSnap
		if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
			t.Fatal(err)
		}
		got := snapToQuote(snapshot)
		encoded, err := json.Marshal(got)
		if err != nil || got.RVOL != snapshot.RVOL || got.RVOLIssue != snapshot.RVOLIssue ||
			strings.Contains(string(encoded), `"rvolIssue"`) != (snapshot.RVOLIssue != "") {
			t.Fatalf("snapshot %s produced RVOL %v and issue %q, err=%v", raw, got.RVOL, got.RVOLIssue, err)
		}
	}
}
