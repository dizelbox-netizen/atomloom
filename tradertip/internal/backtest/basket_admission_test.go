package backtest

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func admissionFixture() ([]BasketStock, BasketParams) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	for i := 0; i < 32; i++ {
		price := 100.
		if i >= 29 {
			price = 99
		}
		cs = append(cs, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), price, price))
	}
	p := entryCausalParams()
	p.EntryJournal = true
	return []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p
}

func TestBasketAdmissionFirstGateAndNoExecution(t *testing.T) {
	cases := []struct {
		name, reason string
		change       func([]BasketStock, *BasketParams)
	}{
		{"warmup_before_trend", "warmup", func(s []BasketStock, p *BasketParams) { s[0].WarmupBars = 31; p.TrendBars = 20 }},
		{"minimum_score", "min_score", func(_ []BasketStock, p *BasketParams) { p.MinScore = 1.1 }},
		{"no_trade_quality", "entry_quality", func(_ []BasketStock, p *BasketParams) { p.EntryQuality = &BasketQualityConfig{Rule: "no_trade"} }},
		{"last_entry", "last_entry", func(_ []BasketStock, p *BasketParams) { p.LastEntryMinute = 620 }},
		{"first_minutes", "first_minutes", func(_ []BasketStock, p *BasketParams) { p.NoEntryFirstMin = 60 }},
		{"price_floor", "min_price", func(_ []BasketStock, p *BasketParams) { p.MinEntryPrice = 100 }},
		{"turnover_floor", "min_turnover", func(_ []BasketStock, p *BasketParams) { p.MinTurnover = 1e12 }},
		{"volatility", "max_volatility", func(_ []BasketStock, p *BasketParams) { p.MaxVol = .00001 }},
		{"falling_knife", "falling_knife", func(_ []BasketStock, p *BasketParams) { p.KnifePct = .005 }},
		{"trend_before_breadth", "trend_sma", func(_ []BasketStock, p *BasketParams) { p.TrendBars = 20; p.BreadthMin = .35 }},
		{"breadth", "breadth", func(_ []BasketStock, p *BasketParams) { p.BreadthMin = .35 }},
		{"direction_vwap", "vwap_direction", func(_ []BasketStock, p *BasketParams) { p.VWAPFilter = true }},
		{"rvol", "rvol", func(_ []BasketStock, p *BasketParams) { p.RVOLMin = 1.1 }},
		{"zero_lot_size", "zero_risk_or_lot_size", func(s []BasketStock, _ *BasketParams) { s[0].Lot = 100000 }},
		{"position_value", "min_position_value", func(_ []BasketStock, p *BasketParams) { p.MinPositionRub = 1e9 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stocks, p := admissionFixture()
			tc.change(stocks, &p)
			r := RunBasket(&clockControl{Buy: map[int]bool{30: true}}, stocks, p)
			if r.Full.InputError != "" || r.Admission == nil || r.Admission.Evaluated != 1 || r.Admission.Scheduled != 0 || r.Admission.Rejected[tc.reason] != 1 || len(r.Admission.Events) != 1 {
				t.Fatalf("first rejection missing or wrong: input=%s audit=%+v", r.Full.InputError, r.Admission)
			}
			e := r.Admission.Events[0]
			if e.Reason != tc.reason || e.Ticker != "A" || e.Side != "long" || e.Origin != "technical" || e.SourceBars != 30 || e.SourceIntervalMinutes != 1 || e.Composite == nil || *e.Composite != 1 || e.EntryScore == nil || *e.EntryScore != 1 || !e.SourceBegin.Equal(stocks[0].Candles[29].Begin) || !e.SourceEnd.Equal(e.SourceBegin.Add(time.Minute)) || !e.DecisionAt.Equal(e.SourceEnd) {
				t.Fatal("incorrect signal provenance", e)
			}
			if r.EntryExecution.Candidates != 0 || r.EntryExecution.Filled != 0 || len(r.EntryEvents) != 0 || r.Cash != p.Initial || r.Accounting.Turnover != 0 {
				t.Fatal("admission denial reached execution", r.EntryExecution, r.Cash)
			}
			if tc.reason == "entry_quality" && e.Detail != "no_trade_control" {
				t.Fatal("quality denial lost its underlying reason", e)
			}
		})
	}
}

func TestBasketAdmissionScheduledIsNotFilledAndUnknownClockIsVisible(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	for _, interval := range []int{0, 1} {
		p := entryCausalParams()
		p.EntryJournal = true
		r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: interval,
			Candles: []moex.Candle{entryCausalCandle(at, 100, 100)}}}, p)
		if r.Admission.Evaluated != 1 || r.Admission.Scheduled != 1 || len(r.Admission.Rejected) != 0 || r.EntryExecution.Filled != 0 || r.EntryExecution.Rejected["no_subsequent_instrument_open"] != 1 {
			t.Fatal("scheduled signal was confused with a fill", interval, r.Admission, r.EntryExecution)
		}
		e := r.Admission.Events[0]
		if interval == 0 && (!e.SourceEnd.IsZero() || !e.DecisionAt.IsZero()) || interval == 1 && !e.DecisionAt.Equal(at.Add(time.Minute)) {
			t.Fatal("invented or lost signal clock", e)
		}
	}
}

func TestBasketAdmissionJournalOptionalKeepsCountsAndFinancialResults(t *testing.T) {
	stocks, p := admissionFixture()
	a := RunBasket(&clockControl{Buy: map[int]bool{30: true}}, stocks, p)
	p.EntryJournal = false
	b := RunBasket(&clockControl{Buy: map[int]bool{30: true}}, stocks, p)
	if len(a.Admission.Events) != 1 || len(b.Admission.Events) != 0 || a.Admission.Evaluated != b.Admission.Evaluated || a.Admission.Scheduled != b.Admission.Scheduled || !reflect.DeepEqual(a.Admission.Rejected, b.Admission.Rejected) || !reflect.DeepEqual(a.Admission.BySide, b.Admission.BySide) || a.Cash != b.Cash || !reflect.DeepEqual(a.Accounting, b.Accounting) || !reflect.DeepEqual(a.Positions, b.Positions) || !reflect.DeepEqual(a.Trades, b.Trades) || !reflect.DeepEqual(a.Full, b.Full) {
		t.Fatal("journal changed economics or lost aggregate evidence", a.Admission, b.Admission)
	}
}

func TestBasketAdmissionFutureExecutionCannotChangeEarlierDecision(t *testing.T) {
	stocks, p := admissionFixture()
	a := RunBasket(&clockControl{Buy: map[int]bool{30: true}}, stocks, p)
	stocks[0].Candles[30] = entryCausalCandle(stocks[0].Candles[30].Begin, 150, 160)
	stocks[0].Candles[30].Volume = 1
	b := RunBasket(&clockControl{Buy: map[int]bool{30: true}}, stocks, p)
	if len(a.Admission.Events) != 1 || !reflect.DeepEqual(a.Admission.Events, b.Admission.Events) {
		t.Fatal("future prices or volume changed past admission", a.Admission, b.Admission)
	}
}

func TestBasketAdmissionBreadthUsesAllClosesAvailableAtDecision(t *testing.T) {
	for _, dualClock := range []bool{false, true} {
		name := "single clock"
		interval := 1
		if dualClock {
			name = "minute execution and M5 signals"
			interval = 5
		}
		t.Run(name, func(t *testing.T) {
			const decisionBar = 21
			tape := func(ticker string, target, risingAtDecision bool) BasketStock {
				candles := clockTape((decisionBar + 2) * interval)
				for i, c := range candles {
					bar := i / interval
					price := 100.
					if !target {
						price = 120 - float64(bar)
						if (bar == decisionBar && risingAtDecision) || (bar == decisionBar+1 && !risingAtDecision) {
							price = 130
						}
					}
					candles[i] = entryCausalCandle(c.Begin, price, price)
					candles[i].Volume = 10000
				}
				if dualClock {
					return clockStock(ticker, candles)
				}
				return BasketStock{Ticker: ticker, Lot: 1, IntervalMinutes: interval, Candles: candles}
			}
			for _, risingAtDecision := range []bool{true, false} {
				for _, target := range []string{"A", "Z"} {
					stock := tape(target, true, risingAtDecision)
					stock.AI = make([]float64, len(stock.Candles))
					stock.AI[decisionBar] = .95
					stocks := []BasketStock{tape("C", false, risingAtDecision), stock, tape("B", false, risingAtDecision)}
					p := entryCausalParams()
					if dualClock {
						p = clockParams()
					}
					p.EntryJournal, p.AIScoreMin, p.BreadthMin = true, .6, .6
					result := RunBasket(&clockControl{}, stocks, p)
					if result.Full.InputError != "" || len(result.Admission.Events) != 1 {
						t.Fatalf("expected one evaluated candidate, got %q %+v", result.Full.InputError, result.Admission)
					}
					event := result.Admission.Events[0]
					want := "breadth"
					if risingAtDecision {
						want = "scheduled"
					}
					if event.Ticker != target || event.Reason != want {
						t.Errorf("ticker %s, peers rising at the close %v: want %s, got %+v", target, risingAtDecision, want, event)
					}
				}
			}
		})
	}
}

func TestBasketAdmissionAIDrivenAndLegacyShortDenials(t *testing.T) {
	t.Run("ai", func(t *testing.T) {
		stocks, p := admissionFixture()
		stocks[0].AI = make([]float64, len(stocks[0].Candles))
		stocks[0].AI[29] = .95
		p.AIScoreMin, p.TrendBars = .6, 20
		r := RunBasket(&clockControl{}, stocks, p)
		if r.Admission.Evaluated != 1 || r.Admission.Rejected["trend_sma"] != 1 || r.Admission.Events[0].Origin != "ai" || *r.Admission.Events[0].EntryScore != .95 || *r.Admission.Events[0].Composite != 0 {
			t.Fatal("AI admission provenance wrong", r.Admission)
		}
	})
	t.Run("existing_short_path_only", func(t *testing.T) {
		stocks, p := admissionFixture()
		p.Short, p.MinEntryPrice = true, 100
		r := RunBasket(&clockControl{Sell: map[int]bool{30: true}}, stocks, p)
		if r.Admission.Evaluated != 1 || r.Admission.Rejected["min_price"] != 1 || r.Admission.Events[0].Side != "short" || *r.Admission.Events[0].EntryScore != -1 || r.EntryExecution.Filled != 0 {
			t.Fatal("existing disabled-in-research short branch lost its denial", r.Admission)
		}
	})
}

func TestBasketAdmissionClosedSourceClockWithMinuteExecution(t *testing.T) {
	fine := clockTape(15)
	p := clockParams()
	p.MinEntryPrice = 101
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
	if r.Full.InputError != "" || r.Admission.Evaluated != 1 || r.Admission.Rejected["min_price"] != 1 || len(r.Admission.Events) != 1 {
		t.Fatal("multi-clock rejection missing", r.Full.InputError, r.Admission)
	}
	e := r.Admission.Events[0]
	if !e.SourceBegin.Equal(fine[0].Begin) || !e.SourceEnd.Equal(fine[5].Begin) || !e.DecisionAt.Equal(fine[5].Begin) || e.SourceIntervalMinutes != 5 || e.SourceBars != 1 || e.SignalBar != 4 {
		t.Fatal("minute execution leaked into signal provenance", e)
	}
}

func TestBasketAdmissionWorkingOrderRejectsDuplicateBeforeScheduling(t *testing.T) {
	fine := clockTape(20)
	for i := 5; i < 10; i++ {
		fine[i].Volume = 0
	}
	p := clockParams()
	p.Liquidity.EntryTTLMinutes = 12
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true, 2: true}}, []BasketStock{clockStock("A", fine)}, p)
	if r.Full.InputError != "" || r.Admission.Evaluated != 2 || r.Admission.Scheduled != 1 || r.Admission.Rejected["working_entry"] != 1 || r.EntryExecution.Candidates != 1 || r.LiquidityExecution.RequestedOrders != 1 || r.EntryExecution.Filled != 1 {
		t.Fatal("duplicate signal was lost or scheduled again", r.Full.InputError, r.Admission, r.EntryExecution)
	}
	if r.Admission.Events[1].SourceBars != 2 || !r.Admission.Events[1].DecisionAt.Equal(fine[10].Begin) {
		t.Fatal("working-entry denial used the wrong source clock", r.Admission.Events)
	}
}

func TestBasketAdmissionDailyLossHaltIsVisibleAndCannotBeRelaxed(t *testing.T) {
	stocks, p := admissionFixture()
	stocks[0].Candles = stocks[0].Candles[:4]
	for i, price := range []float64{100, 100, 80, 80} {
		stocks[0].Candles[i] = entryCausalCandle(stocks[0].Candles[i].Begin, price, price)
	}
	p.Risk.MaxDailyLoss = .001
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true, 4: true}}, stocks, p)
	if r.Full.InputError != "" || r.Admission.Evaluated != 2 || r.Admission.Scheduled != 1 || r.Admission.Rejected["risk_halted"] != 1 || r.EntryExecution.Filled != 1 || r.Cash != 9800 {
		t.Fatal("daily loss denial missing or safety behavior changed", r.Full.InputError, r.Admission, r.Cash)
	}
	e := r.Admission.Events[1]
	if !e.DailyHalted || e.DrawdownHalted || e.Reason != "risk_halted" {
		t.Fatal("risk denial lost its actual halt state", e)
	}
}

func TestBasketAdmissionEntryPolicyRetainsUnderlyingDenial(t *testing.T) {
	stocks, p := policyHandFixture(t)
	p.EntryPolicy = policyHandRegister(t, stocks, p, true, nil)
	r := policyHandRun(t, stocks, p)
	if r.Full.InputError != "" || r.Admission.Evaluated == 0 || r.Admission.Rejected["entry_policy"] != r.Admission.Evaluated || len(r.EntryPolicy.Events) != len(r.Admission.Events) || r.EntryExecution.Candidates != 0 {
		t.Fatal("policy denial lost or bypassed", r.Full.InputError, r.Admission, r.EntryPolicy)
	}
	for i, e := range r.Admission.Events {
		if e.Detail == "" || e.Detail != r.EntryPolicy.Events[i].Reason {
			t.Fatal("policy-specific reason missing", e)
		}
	}
}

func TestBasketAdmissionNonfiniteScoresAreNotFabricatedOrUnserializable(t *testing.T) {
	a := newBasketAdmissionAudit(true)
	a.note(BasketAdmissionEvent{Side: "long", Reason: "min_score", EntryScore: admissionScore(math.NaN()), Composite: admissionScore(math.Inf(1))})
	if a.Events[0].EntryScore != nil || a.Events[0].Composite != nil {
		t.Fatal("nonfinite score was invented")
	}
	if _, err := json.Marshal(a); err != nil {
		t.Fatal(err)
	}
}

// Every early continue inside an opening admission branch must record the
// terminal reason. This protects coverage when a new gate is added later.
func TestBasketAdmissionEveryGateHasTerminalAudit(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "basket.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	branches, rejections, scheduled := 0, 0, 0
	ast.Inspect(f, func(n ast.Node) bool {
		v, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		increments := 0
		ast.Inspect(v.Body, func(n ast.Node) bool {
			inc, ok := n.(*ast.IncDecStmt)
			if !ok {
				return true
			}
			sel, ok := inc.X.(*ast.SelectorExpr)
			if ok && sel.Sel.Name == "Candidates" {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "entryAudit" {
					increments++
				}
			}
			return true
		})
		if increments != 1 {
			return true
		}
		branches++
		ast.Inspect(v.Body, func(n ast.Node) bool {
			block, ok := n.(*ast.BlockStmt)
			if !ok {
				return true
			}
			for i, stmt := range block.List {
				if jump, ok := stmt.(*ast.BranchStmt); ok && jump.Tok == token.CONTINUE {
					rejections++
					if i == 0 {
						t.Fatal("gate exit has no preceding reason")
					}
					expr, ok := block.List[i-1].(*ast.ExprStmt)
					if !ok {
						t.Fatal("gate exit has no terminal audit call")
					}
					call, ok := expr.X.(*ast.CallExpr)
					if !ok {
						t.Fatal("gate exit has no terminal audit call")
					}
					id, ok := call.Fun.(*ast.Ident)
					if !ok || id.Name != "noteAdmission" {
						t.Fatal("gate exit has no terminal admission record")
					}
				}
				if expr, ok := stmt.(*ast.ExprStmt); ok {
					if call, ok := expr.X.(*ast.CallExpr); ok {
						if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "noteAdmission" && len(call.Args) >= 2 {
							if reason, ok := call.Args[1].(*ast.BasicLit); ok && reason.Value == `"scheduled"` {
								scheduled++
							}
						}
					}
				}
			}
			return true
		})
		return false
	})
	// One configured entry-window gate per side records either clock reason.
	if branches != 2 || rejections != 78 || scheduled != 2 {
		t.Fatal("admission control-flow coverage changed; review each path", branches, rejections, scheduled)
	}
}
