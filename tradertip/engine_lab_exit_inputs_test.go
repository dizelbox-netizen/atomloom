package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategyformula"
	"tradertip/internal/structurebreak"
	"tradertip/internal/trades"
)

func TestSandboxHeldM15ExitSkipsDormantHourlyHistory(t *testing.T) {
	dir := t.TempDir()
	l := &labFormulaTrading{ideas: filepath.Join(dir, "ideas"), preferences: filepath.Join(dir, "prefs.json"), minutes: 5}
	register := func(title, universe, entry string) {
		t.Helper()
		idea := strategyIdea{SubmittedAt: time.Now(), strategyIdeaRules: strategyIdeaRules{Title: title, TradeDirection: structurebreak.LongOnly,
			strategyFormulas: strategyFormulas{UniverseFormula: universe, EntryFormula: entry, ExitFormula: "position.net_return > 0.02 or position.net_return < -0.02 or position.age_seconds >= 14400"}}}
		idea.ID = idea.id()
		raw, err := json.Marshal(idea)
		if err != nil {
			t.Fatal(err)
		}
		if err := researchstore.WriteNew(filepath.Join(l.ideas, idea.ID+".json"), raw); err != nil {
			t.Fatal(err)
		}
		f, err := strategyformula.Compile(strategyformula.Rules(idea.strategyFormulas))
		if err != nil {
			t.Fatal(err)
		}
		if err := saveLabTradingSelection(l.preferences, l.ideas, labTradingSelection{Idea: idea.ID, Version: f.ID(), Modes: map[string]string{"VKCO": "long"}}); err != nil {
			t.Fatal(err)
		}
	}
	register("M15", `bars(15,"VKCO")`, "bars.close > sma(bars.close, 24)")
	register("H1", `bars(60,"VKCO")`, "bars.close > sma(bars.close, 96)")
	e := &Engine{br: &labSandboxPolicyBroker{}, labFormulaTrading: l, ledger: map[string]*ledgerPos{}}
	ctx := context.Background()
	prior := e.readLabFormulaCycle(ctx)
	if prior.windows["VKCO"][60] != 96 || prior.windows["VKCO"][15] != 24 {
		t.Fatal("both entries must be available when flat")
	}
	var origin trades.StrategyOrigin
	for _, rule := range prior.entries["VKCO"] {
		if rule.formula.Minutes() == 15 {
			origin = rule.origin
		}
	}
	cut := scheduleTestDay(15, 0)
	e.ledger["VKCO"] = &ledgerPos{qty: 213, avg: 233.90, entryTime: cut.Add(-43 * time.Minute), entryDecision: &trades.EntryDecision{Buy: true, StrategyOrigin: &origin}}
	held := e.readLabFormulaCycle(ctx)
	rows := make([]moex.Candle, 72)
	for i := range rows {
		rows[i] = moex.Candle{Begin: cut.Add(time.Duration(i-72) * 5 * time.Minute), Open: 234, Low: 232, High: 235, Close: 233.15, Volume: 100}
	}
	reader := &sandboxQuoteWindowFixture{at: cut.Add(time.Second), candles: map[int][]moex.Candle{5: rows}}
	market := &trades.EntryMarketData{BarBegin: cut.Add(-5 * time.Minute), IntervalMinutes: 5, ObservedAt: reader.at, VolumeReceiptID: strings.Repeat("b", 64)}
	frames := held.quoteFrames(ctx, reader, "VKCO", market, rows, nil)
	if len(reader.reads) != 0 || frames[15] == nil || frames[60] != nil || len(held.entries["VKCO"]) != 2 || held.exits["VKCO"].origin != origin {
		t.Fatalf("unnecessary history on M15 exit: %v, windows %v", reader.reads, held.windows)
	}
	delete(e.ledger, "VKCO")
	flat := e.readLabFormulaCycle(ctx)
	if flat.windows["VKCO"][60] != 96 || len(flat.exits) != 0 {
		t.Fatal("hourly input did not return after close")
	}
}
