package main

import (
	"context"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

func TestDecisionUnitsMemoizesPerInstrumentAndCycle(t *testing.T) {
	calls := map[string]int{}
	source := func(ticker string) int { calls[ticker]++; return calls[ticker] * 10 }
	first := decisionLots(source)
	for i := 0; i < 3; i++ {
		if first("A") != 10 || first("B") != 10 {
			t.Fatal("one decision mixed observations")
		}
	}
	if calls["A"] != 1 || calls["B"] != 1 || decisionLots(source)("A") != 20 {
		t.Fatal("observations leaked across instruments or decisions", calls)
	}
}

func TestDecisionUnitsUnknownProvidersBlockEntriesAndAdditions(t *testing.T) {
	for _, source := range []func(string) int{nil, func(string) int { return 0 }, func(string) int { return -10 }} {
		for _, held := range []int{0, 10} {
			q := mkQuote("A", 100, 0, 0, strategy.Buy)
			acts := decide(EngineConfig{MaxShare: .2}, []Quote{q}, map[string]int{"A": held}, 10000, 10000, source, nil, time.Now(), map[string]float64{"A": 100}, nil, 0, nil, nil)
			if len(acts) != 0 {
				t.Fatalf("unknown lot planned new risk: held=%d acts=%+v", held, acts)
			}
		}
	}
}

func TestDecisionUnitsKnownLotPreservesEntrySize(t *testing.T) {
	for _, lot := range []int{1, 10} {
		q := mkQuote("A", 100, 0, 0, strategy.Buy)
		acts := decide(EngineConfig{MaxShare: .2}, []Quote{q}, nil, 10000, 10000, func(string) int { return lot }, nil, time.Now(), nil, nil, 0, nil, nil)
		if len(acts) != 1 || !acts[0].IsBuy || acts[0].Shares != 20 {
			t.Fatalf("valid lot changed size: lot=%d acts=%+v", lot, acts)
		}
	}
}

func TestDecisionUnitsUnknownLotPreservesMandatoryExitButCannotSubmit(t *testing.T) {
	for _, kind := range []string{"long stop", "long panic", "short stop"} {
		t.Run(kind, func(t *testing.T) {
			cfg := EngineConfig{PanicStopPct: .02, Short: true, Rebalance: true, TrimThresh: 1}
			q, held := mkQuote("A", 97, 98, 0, strategy.Hold), 100
			if kind == "long panic" {
				q.StopLoss = 0
			}
			if kind == "short stop" {
				held, q.Price, q.ShortStop = -100, 103, 102
			}
			acts := decide(cfg, []Quote{q}, map[string]int{"A": held}, 10000, 20000, nil, nil, time.Now(), map[string]float64{"A": 100}, nil, 0, nil, nil)
			if len(acts) != 1 || acts[0].Shares != 100 || acts[0].Price != 0 || acts[0].IsBuy != (held < 0) || acts[0].Cover != (held < 0) {
				t.Fatalf("mandatory exit lost: %+v", acts)
			}
			b := &boundaryLotBroker{lot: 0}
			e := newExecutionTestEngine(cfg, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
			if err := e.place(context.Background(), acts[0], nil); err == nil || b.buys+b.sells != 0 {
				t.Fatalf("unknown metadata reached sender: err=%v calls=%d", err, b.buys+b.sells)
			}
		})
	}
}

func TestDecisionUnitsUnknownLotDoesNotClaimPartialTake(t *testing.T) {
	for _, short := range []bool{false, true} {
		for _, manage := range []bool{false, true} {
			cfg := EngineConfig{Short: true, TakeProfit: true, ScaleOut: true, ScaleFirst: .5, ManageWinners: manage}
			q, held := mkQuote("A", 110, 0, 105, strategy.Hold), 100
			if short {
				held, q.Price, q.ShortCover, q.TakeProfit = -100, 90, 95, 0
			}
			scaled := map[string]bool{}
			acts := decide(cfg, []Quote{q}, map[string]int{"A": held}, 10000, 20000, nil, nil, time.Now(), map[string]float64{"A": 100}, scaled, 0, nil, nil)
			if scaled["A"] {
				t.Fatal("missing lot marked a partial action as planned")
			}
			if manage && len(acts) != 0 || !manage && (len(acts) != 1 || acts[0].Shares != 100) {
				t.Fatalf("unknown lot created partial size: manage=%v acts=%+v", manage, acts)
			}
		}
	}
}

func TestDecisionUnitsUnknownLotDoesNotClaimProactivePartial(t *testing.T) {
	for _, short := range []bool{false, true} {
		q, held, peak := mkQuote("A", 102, 0, 0, strategy.Hold), 40, 103.
		q.RVOL, q.DropPct = 2, -.01
		if short {
			held, peak, q.Price, q.DropPct = -40, 97, 98, .01
		}
		cfg := EngineConfig{Short: true, ProactivePeak: map[string]float64{"A": peak}, ProactiveScaled: map[string]bool{}}
		events := 0
		acts := decideWithDependencies(cfg, []Quote{q}, map[string]int{"A": held}, 10000, 20000, nil, nil, time.Now(), map[string]float64{"A": 100}, nil, 0, nil, nil,
			decisionDependencies{Rules: &decisionTestRules{}, ScaleEvent: func(proactive.S2Event) { events++ }}, nil)
		if len(acts) != 0 || events != 0 || cfg.ProactiveScaled["A"] {
			t.Fatalf("unknown lot emitted partial event/state: %+v events=%d", acts, events)
		}
	}
}

func TestDecisionUnitsPreviewExplainsUnknownLot(t *testing.T) {
	q := mkQuote("A", 100, 0, 0, strategy.Buy)
	for _, lot := range []int{0, -10, 10} {
		b := &boundaryLotBroker{lot: lot}
		e := NewEngine(EngineConfig{}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
		ok, gates := prepEntryReason(&q, 10000, e, time.Now(), trendBreadth{}, nil, true, nil)
		hasLotGate := false
		for _, gate := range gates {
			hasLotGate = hasLotGate || gate.Name == "лот"
		}
		if hasLotGate != (lot <= 0) || lot <= 0 && ok || b.buys+b.sells != 0 {
			t.Fatalf("preview misrepresented metadata: lot=%d ok=%v gates=%+v", lot, ok, gates)
		}
	}
}

func TestDecisionUnitsImpulseGuardsMatchPreview(t *testing.T) {
	cfg := EngineConfig{MaxShare: .2, PeakPct: .12, KnifePct: .05, Short: true}
	for _, tc := range []struct {
		name    string
		signal  strategy.Signal
		gate    string
		movePct float64
		blocked bool
	}{
		{"peak modest rise", strategy.Buy, "пик", .28, false},
		{"peak below threshold", strategy.Buy, "пик", 11.99, false},
		{"peak at threshold", strategy.Buy, "пик", 12, true},
		{"knife modest fall", strategy.Buy, "падающий нож", -.28, false},
		{"knife at threshold", strategy.Buy, "падающий нож", -5, true},
		{"short modest rise", strategy.Sell, "восходящий нож", .28, false},
		{"short at threshold", strategy.Sell, "восходящий нож", 5, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := mkQuote("A", 100, 0, 0, tc.signal)
			q.DropPct = tc.movePct
			if tc.signal == strategy.Sell {
				q.Score, q.ShortBudget = -.5, 2000
			}
			now := time.Now()
			acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, nil, nil)
			if (len(acts) == 0) != tc.blocked {
				t.Fatalf("movement %.2f%%, expected blocked=%v, got %+v", tc.movePct, tc.blocked, acts)
			}
			eng := NewEngine(cfg, &boundaryLotBroker{lot: 10}, broker.NewJournal(""), nil, execution.CostModel{}, false)
			_, gates := prepEntryReason(&q, 10000, eng, now, trendBreadth{}, nil, true, nil)
			var blocked bool
			for _, gate := range gates {
				blocked = blocked || gate.Name == tc.gate
			}
			if blocked != tc.blocked {
				t.Fatalf("preview got blocked=%v, expected %v: %+v", blocked, tc.blocked, gates)
			}
		})
	}
}

func TestDecisionUnitsImpulseGuardTighteningUsesFractions(t *testing.T) {
	if impulseGuardBlocks(7.99, .12, .04) || !impulseGuardBlocks(8, .12, .04) ||
		impulseGuardBlocks(0, .05, .08) || impulseGuardBlocks(-1, .05, .08) ||
		!impulseGuardBlocks(.01, .05, .08) || impulseGuardBlocks(50, 0, .08) {
		t.Fatal("tuned impulse thresholds changed their units, direction or disabled state")
	}
}

func TestDecisionUnitsRoundDownShares(t *testing.T) {
	for _, tc := range [][3]int{{0, 7, 0}, {-1, 7, 0}, {10, -7, 0}, {10, 0, 0}, {10, 9, 0}, {10, 29, 20}, {10, 30, 30}, {1, int(^uint(0) >> 1), int(^uint(0) >> 1)}} {
		if got := roundToLot(tc[0], tc[1]); got != tc[2] {
			t.Fatalf("lot=%d shares=%d got=%d want=%d", tc[0], tc[1], got, tc[2])
		}
	}
}
