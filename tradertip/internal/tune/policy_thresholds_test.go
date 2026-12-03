package tune

import (
	"bytes"
	"math"
	"reflect"
	"strings"
	"testing"

	"tradertip/internal/trades"
)

func thresholdContext() EntryCtx {
	return EntryCtx{Hour: 13, Ticker: "SBER", Regime: "боковик", Turnover: 500000, Vol: 1.2}
}

func TestPolicyThresholdsAllFieldsComposeAtThreeLevels(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	g := Thresholds{MinScoreAdd: .01, RVOLAdd: .02, TurnMult: 1.5, CompositeGateSub: .02, ConflictSub: .01, BreadthAdd: .02, MaxVolSub: .01, PeakSub: .02, KnifeSub: .01, MinPriceMult: 2, NoEntryAdd: 1, EntriesDaySub: 3, CooldownMult: 1.5, WeakRvolAdd: .01, WeakCompAdd: .01, AIMinCompAdd: .01, AIMinRvolAdd: .01, AIMaxVolSub: .01, AIConfirmAdd: 1, AIGateVetoSub: 1, StopVetoAdd: .01}
	p.tbl.Global = &CellState{Gates: g}
	p.tbl.Axes["тикер SBER"] = &CellState{Gates: g}
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{Gates: g}
	p.tbl.Axes["час 13"] = &CellState{MinScoreSteps: 8} // Less specific; must not be added twice.
	want := Thresholds{MinScoreAdd: .03, RVOLAdd: .06, TurnMult: 3.375, CompositeGateSub: .06, ConflictSub: .03, BreadthAdd: .06, MaxVolSub: .03, PeakSub: .06, KnifeSub: .03, MinPriceMult: 8, NoEntryAdd: 3, EntriesDaySub: 9, CooldownMult: 3.375, WeakRvolAdd: .03, WeakCompAdd: .03, AIMinCompAdd: .03, AIMinRvolAdd: .03, AIMaxVolSub: .03, AIConfirmAdd: 3, AIGateVetoSub: 3, StopVetoAdd: .03}
	got := p.Active(c)
	a, b := reflect.ValueOf(got), reflect.ValueOf(want)
	for i := 0; i < a.NumField(); i++ {
		if a.Field(i).Kind() == reflect.Float64 {
			if math.Abs(a.Field(i).Float()-b.Field(i).Float()) > 1e-12 {
				t.Fatalf("%s: got %g want %g", a.Type().Field(i).Name, a.Field(i).Float(), b.Field(i).Float())
			}
		} else if a.Field(i).Interface() != b.Field(i).Interface() {
			t.Fatalf("%s differs", a.Type().Field(i).Name)
		}
	}
}

func TestPolicyThresholdsUnknownWindowsDoNotReportPartialSavings(t *testing.T) {
	tbl := &LiveTable{Axes: map[string]*CellState{"тикер AAA": {Forbidden: true}, "тикер BBB": {Gates: Thresholds{MinPriceMult: 1.5}}}}
	var all []trades.Trade
	for d := 1; d <= 10; d++ {
		a, b := historicalFixture(d, 13, 0, -10, 1.1), historicalFixture(d, 13, 1, 20, 1.1)
		a.Ticker, b.Ticker = "AAA", "BBB"
		all = append(all, syntheticTuneDecision(a), syntheticTuneDecision(b))
	}
	windows := EconomicsOf(all, sweepBases, tbl)
	if len(windows) != 2 {
		t.Fatal("missing diagnostic windows")
	}
	for _, w := range windows {
		if w.ContributionKnown || w.UnknownN != 5 || w.BlockedN != 5 || w.Contribution != 0 {
			t.Fatalf("partial savings presented as full effect: %+v", w)
		}
	}
}

func TestPolicyThresholdsMetaPrintsUnknownInsteadOfPayback(t *testing.T) {
	tbl := &LiveTable{Global: &CellState{Gates: Thresholds{MinPriceMult: 1.5}}}
	var all []trades.Trade
	for d := 1; d <= 21; d++ {
		all = append(all, historicalFixture(d, 13, 0, 10, 1.1))
	}
	rep := MetaObserve(all, sweepBases, tbl, "", base)
	if !strings.Contains(rep.Verdict, "Недостаточно данных") || strings.Contains(rep.Verdict, "окупаются") {
		t.Fatal(rep.Verdict)
	}
	var out bytes.Buffer
	PrintMeta(rep, &out)
	if !strings.Contains(out.String(), "разница не определена") || strings.Contains(out.String(), "диагностическая разница +0") {
		t.Fatal(out.String())
	}
}

func TestPolicyThresholdsUnknownPlannerRankCannotPanicOrMutate(t *testing.T) {
	st := &CellState{ExtraSteps: 99, Gates: Thresholds{MinPriceMult: 2}}
	before := *st
	if _, _, _, ok := relaxGates(AllGateRungs(), st); ok || !reflect.DeepEqual(st, &before) {
		t.Fatal("unknown rank was interpreted as a valid relaxation")
	}
}

func TestPolicyThresholdsStandaloneGateIsApplied(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{Gates: Thresholds{CompositeGateSub: .1}}
	if got := p.Active(c); got.CompositeGateSub != .1 {
		t.Fatalf("standalone gate lost: %+v", got)
	}
}

func TestPolicyThresholdsGlobalGatesAreApplied(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{MinScoreSteps: 1, Gates: Thresholds{BreadthAdd: .1}}
	if got := p.Active(thresholdContext()); got.BreadthAdd != .1 {
		t.Fatalf("global gate lost: %+v", got)
	}
}

func TestPolicyThresholdsMultipliersStartFromIdentity(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{ExtraSteps: 1, Gates: Thresholds{MinPriceMult: 1.5, CooldownMult: 2}}
	if got := p.Active(c); got.MinPriceMult != 1.5 || got.CooldownMult != 2 {
		t.Fatalf("multiplicative limits disappeared: %+v", got)
	}
}

func TestPolicyThresholdsNeutralBookkeepingCannotMaskHourRule(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{ExtraSteps: 1, Gates: Thresholds{TurnMult: 1, MinPriceMult: 1, CooldownMult: 1}}
	p.tbl.Axes["час 13"] = &CellState{MinScoreSteps: 2}
	if got := p.Active(c); got.MinScoreAdd != .1 {
		t.Fatalf("neutral metadata masked a restriction: %+v", got)
	}
}

func TestPolicyThresholdsHistoricalAndLiveUseSameComposition(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Global = &CellState{MinScoreSteps: 1}
	p.tbl.Axes["тикер SBER"] = &CellState{MinScoreSteps: 2}
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{MinScoreSteps: 3}
	live, historical := p.Active(c), activeThresholds(p.tbl, c)
	if live != historical || math.Abs(live.MinScoreAdd-.3) > 1e-12 {
		t.Fatalf("policy views disagree: live=%+v historical=%+v", live, historical)
	}
}

func TestPolicyThresholdsPlannerMultipliersAdvanceFromZero(t *testing.T) {
	for _, r := range AllGateRungs() {
		if r.Name != "min-price" && r.Name != "cooldown" {
			continue
		}
		th := Thresholds{}
		_, got := r.Tighten(&th)
		if got != 1.5 {
			t.Fatalf("%s step remained zero: %+v", r.Name, th)
		}
	}
}

func TestPolicyThresholdsFineAdjustmentIsNotRoundedAway(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{ExtraSteps: 1, Gates: Thresholds{CompositeGateSub: .004}}
	if got := p.Active(c); got.CompositeGateSub < .004 {
		t.Fatalf("saved adjustment rounded down: %+v", got)
	}
}

func TestPolicyThresholdsDirectGateFieldsCannotBeIgnored(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{Gates: Thresholds{MinScoreAdd: .02, RVOLAdd: .03, TurnMult: 1.5, Forbidden: true}}
	got := p.Active(c)
	if !got.Forbidden || got.MinScoreAdd != .02 || got.RVOLAdd != .03 || got.TurnMult != 1.5 {
		t.Fatalf("saved gate fields ignored: %+v", got)
	}
}

func TestPolicyThresholdsNonfiniteCompositionFailsClosed(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Global = &CellState{MinScoreSteps: 1, Gates: Thresholds{MinPriceMult: 1e200}}
	p.tbl.Axes["тикер SBER"] = &CellState{MinScoreSteps: 1, Gates: Thresholds{MinPriceMult: 1e200}}
	if got := p.Active(c); !got.Forbidden || p.EntryBlockReason() == "" {
		t.Fatalf("overflow produced permissive thresholds: %+v", got)
	}
}

func TestPolicyThresholdsEconomicsCannotCreditUnknownGates(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{ExtraSteps: 1, Gates: Thresholds{CompositeGateSub: .1}}
	var all []trades.Trade
	for d := 1; d <= 10; d++ {
		all = append(all, historicalFixture(d, 13, 0, -10, 1.1))
	}
	rep := p.CheckEconomics(all, base)
	if rep.Action != "insufficient_policy_context" {
		t.Fatalf("unknown gate context was evaluated as a number: %+v", rep)
	}
}

func TestPolicyThresholdsEconomicsKeepsTickerRestriction(t *testing.T) {
	tbl := &LiveTable{Cells: map[string]*CellState{}, Axes: map[string]*CellState{"тикер SBER": {Forbidden: true}}}
	if profileAllowsView(historicalFixture(1, 13, 0, 10, 1.1), sweepBases, tbl) {
		t.Fatal("ticker ban missing from historical comparison")
	}
}
