package tune

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/trades"
)

// Independently specified financial fixtures, never evidence of market edge.
func historicalFixture(d, h, seq int, pnl, rvol float64) trades.Trade {
	at := time.Date(2026, 9, d, h, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	return syntheticTuneDecision(trades.Trade{ID: fmt.Sprintf("%d-%d-%d", d, h, seq), Ticker: "SBER", Qty: 100,
		EntryPrice: 100, ExitPrice: 100 + (pnl+1)/100, PnL: pnl, PnLPct: pnl / 100,
		Commission: 1, CommissionSource: "broker", Win: pnl > 0,
		EntryTime: at.Format(time.RFC3339), ExitTime: at.Add(time.Hour).Format(time.RFC3339),
		ContextSource: "snapshot", Score: .95, EntryRvol: rvol, EntryTurnover: 500000,
		Regime: "боковик", Vol: 1})
}

// Convert old intentionally incomplete synthetic fixtures to an explicitly
// specified financial record. Production code must never invent these fields.
func completeSyntheticHistory(all []trades.Trade) []trades.Trade {
	out := append([]trades.Trade(nil), all...)
	for i := range out {
		tr := &out[i]
		tr.ID = fmt.Sprintf("synthetic-%06d", i)
		tr.Qty, tr.EntryPrice = 100, 100
		tr.Commission, tr.CommissionSource = 1, "broker"
		tr.ExitPrice = 100 + (tr.PnL+1)/100
		tr.PnLPct, tr.Win = tr.PnL/100, tr.PnL > 0
		if tr.ContextSource == "" {
			tr.ContextSource = "snapshot"
		}
		if tr.Vol == 0 {
			tr.Vol = 1
		}
		if tr.ContextSource == "snapshot" {
			*tr = syntheticTuneDecision(*tr)
		}
	}
	return out
}

func diagnosticFixtureCandidate(t *testing.T, rvol float64) *Candidate {
	t.Helper()
	var all []trades.Trade
	for d := 1; d <= 10; d++ {
		all = append(all, historicalFixture(d, 13, 0, -100, 1), historicalFixture(d, 12, 0, 120, 1.4))
	}
	c := NightSweep(all, sweepBases, DefaultSweepGrid, 2)
	if !c.WFOk {
		t.Fatalf("invalid diagnostic fixture: %+v", c)
	}
	c.RVOLAdd, c.BuiltAt = rvol, base.Format(time.RFC3339)
	c.Evidence.CandidateSHA256 = candidateHash(c, sweepBases)
	return c
}

func TestHistoricalArchiveRejectsPartialSuccess(t *testing.T) {
	for _, content := range []string{"[", "null", "{}"} {
		t.Run(content, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "tune", "enriched", "acc")
			if err := writeJSON(filepath.Join(dir, "01.json"), []trades.Trade{historicalFixture(1, 10, 0, 10, 1)}); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "02.json"), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := LoadEnriched(root)
			if err == nil || got != nil {
				t.Fatalf("corrupted suffix must reject the whole archive: n=%d err=%v", len(got), err)
			}
		})
	}
}

func TestHistoricalArchiveRejectsDuplicateAndSymlink(t *testing.T) {
	for _, kind := range []string{"duplicate", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "tune", "enriched", "acc")
			tr := historicalFixture(1, 10, 0, 10, 1)
			first := filepath.Join(dir, "01.json")
			if err := writeJSON(first, []trades.Trade{tr}); err != nil {
				t.Fatal(err)
			}
			if kind == "duplicate" {
				if err := writeJSON(filepath.Join(dir, "02.json"), []trades.Trade{tr}); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink(first, filepath.Join(dir, "02.json")); err != nil {
				t.Fatal(err)
			}
			got, err := LoadEnriched(root)
			if err == nil || got != nil {
				t.Fatalf("%s must not produce a successful history: n=%d err=%v", kind, len(got), err)
			}
		})
	}
}

func TestHistoricalSweepPurgesUnavailableTrainOutcome(t *testing.T) {
	var all []trades.Trade
	for d := 1; d <= 10; d++ {
		all = append(all, historicalFixture(d, 12, 0, 100, 1.4))
	}
	cross := historicalFixture(7, 13, 0, -100, 1)
	cross.ExitTime = "2026-09-08T10:00:00+03:00"
	cross = syntheticOutcomeCash(cross)
	a := NightSweep(append(append([]trades.Trade(nil), all...), cross), sweepBases, DefaultSweepGrid, 2)
	cross.PnL, cross.PnLPct, cross.ExitPrice, cross.Win = 2000, 20, 120.01, true
	cross = syntheticOutcomeCash(cross)
	b := NightSweep(append(append([]trades.Trade(nil), all...), cross), sweepBases, DefaultSweepGrid, 2)
	if a.Base.N != 7 || a.Base.PnL != 700 || b.Base.N != 7 || b.Base.PnL != 700 || a.Evidence.PurgedTrainN != 1 || b.Evidence.PurgedTrainN != 1 {
		t.Fatalf("expected exactly seven available outcomes and one purged outcome: %+v %+v", a, b)
	}
	if !reflect.DeepEqual(a.Base, b.Base) || a.RVOLAdd != b.RVOLAdd || a.MinScoreAdd != b.MinScoreAdd || a.TurnMult != b.TurnMult {
		t.Fatalf("unavailable outcome changed training: before=%+v after=%+v", a, b)
	}
}

func TestHistoricalSweepKeepsProvenance(t *testing.T) {
	var all []trades.Trade
	for d := 1; d <= 10; d++ {
		all = append(all, historicalFixture(d, 12, 0, 100, 1.4))
	}
	c := NightSweep(all, sweepBases, DefaultSweepGrid, 2)
	if c.Source != "night-sweep" || c.BuiltAt == "" {
		t.Fatalf("lost candidate provenance: %+v", c)
	}
}

func TestHistoricalIdentityDoesNotClaimValidation(t *testing.T) {
	if c := NightSweepIdentity([]trades.Trade{historicalFixture(1, 12, 0, 100, 1.4)}, sweepBases); c.WFOk {
		t.Fatal("identity metrics did not perform an independent validation")
	}
}

func TestHistoricalProposedBootstrapDoesNotChangeProfile(t *testing.T) {
	dir := t.TempDir()
	bt := &Table{Status: "bootstrap-proposed", Axes: map[string]CellPolicy{"час 10": {Forbidden: true, N: 200}}}
	if err := bt.SaveJSON(filepath.Join(dir, "tune", "tune-config.json")); err != nil {
		t.Fatal(err)
	}
	p, err := NewLiveProvider(dir, ModeObserve, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.Active(EntryCtx{Hour: 10}).Forbidden {
		t.Fatal("a proposed bootstrap artifact changed active rules")
	}
}

func TestHistoricalShadowCannotReleaseTradingProfile(t *testing.T) {
	p, err := NewLiveProvider(t.TempDir(), ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetBases(sweepBases)
	// Also exercise a legacy candidate restored from disk, without new metadata.
	p.tbl.Candidate = &ShadowState{RVOLAdd: .2, TurnMult: 1, Source: "night-sweep", Started: base.Format(time.RFC3339), Status: "shadow"}
	for d := 0; d < ShadowDays+1; d++ {
		p.shadowStep(EntryCtx{RVOL: .8, Score: .95, Turnover: 500000}, Outcome{PnL: -100}, base.Add(time.Duration(d)*24*time.Hour))
	}
	if p.tbl.Global != nil || p.tbl.Version != 0 || p.tbl.Candidate.Status == "applied" {
		t.Fatalf("subset shadow released a trading profile: %+v", p.tbl)
	}
}

func TestHistoricalClockUsesMoscow(t *testing.T) {
	a := historicalFixture(2, 1, 0, 100, 1.4)
	b := a
	et, _ := time.Parse(time.RFC3339, a.EntryTime)
	xt, _ := time.Parse(time.RFC3339, a.ExitTime)
	b.EntryTime, b.ExitTime = et.UTC().Format(time.RFC3339), xt.UTC().Format(time.RFC3339)
	ca, _ := CellOf(a)
	cb, _ := CellOf(b)
	da, _ := splitByDays([]trades.Trade{a})
	db, _ := splitByDays([]trades.Trade{b})
	if ca != cb || hourMSK(a) != hourMSK(b) || !reflect.DeepEqual(da, db) {
		t.Fatalf("same instant produced different Moscow cells/days: %v %v %v %v", ca, cb, da, db)
	}
}

func TestHistoricalArchiveManifestIdentifiesEmptyDaysAndBytes(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "tune", "enriched", "acc")
	if err := writeJSON(filepath.Join(dir, "01.json"), []trades.Trade{historicalFixture(1, 10, 0, 10, 1)}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(dir, "02.json"), []trades.Trade{}); err != nil {
		t.Fatal(err)
	}
	a, err := LoadEnrichedArchive(root)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadEnrichedArchive(root)
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256 != b.SHA256 || len(a.Files) != 2 || a.Files[1].Records != 0 || a.Records != 1 {
		t.Fatalf("manifest incomplete or unstable: %+v %+v", a, b)
	}
	if err := os.WriteFile(filepath.Join(dir, "02.json"), []byte("[ ]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadEnrichedArchive(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.SHA256 == a.SHA256 || c.Files[1].SHA256 == a.Files[1].SHA256 {
		t.Fatal("manifest did not bind exact source bytes")
	}
}

func TestHistoricalDiagnosticsRejectUnverifiedHistory(t *testing.T) {
	for _, kind := range []string{"fee", "duplicate", "future", "accounting", "missing-feature"} {
		t.Run(kind, func(t *testing.T) {
			var all []trades.Trade
			for d := 1; d <= 10; d++ {
				all = append(all, historicalFixture(d, 12, 0, 100, 1.4))
			}
			switch kind {
			case "fee":
				all[3].CommissionSource = "estimated"
			case "duplicate":
				all = append(all, all[3])
			case "future":
				all[3].ExitTime = time.Now().Add(24 * time.Hour).Format(time.RFC3339)
			case "accounting":
				all[3].AccountingIssue = "unreconciled"
			case "missing-feature":
				all[3].EntryRvol = 0
			}
			c := NightSweep(all, sweepBases, DefaultSweepGrid, 2)
			r := Replay(all, 2, DefaultBootstrap)
			if c.WFOk || c.Base.N != 0 || c.Evidence.Reason == "" || r.Base.N != 0 || r.CanApply || r.ComparisonPassed {
				t.Fatalf("unverified history produced an eligible partial result: %+v %+v", c, r)
			}
		})
	}
}

func TestHistoricalCandidateBindingAndBareFlag(t *testing.T) {
	for _, kind := range []string{"bare-flag", "parameter", "data", "config", "time"} {
		t.Run(kind, func(t *testing.T) {
			p, err := NewLiveProvider(t.TempDir(), ModeObserve, false)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			p.SetBases(sweepBases)
			c := diagnosticFixtureCandidate(t, .2)
			switch kind {
			case "bare-flag":
				c = &Candidate{WFOk: true, TurnMult: 1}
			case "parameter":
				c.RVOLAdd += .1
			case "data":
				c.Evidence.DataSHA256 = "missing"
			case "config":
				c.Evidence.ConfigSHA256 = "missing"
			case "time":
				c.BuiltAt = "unavailable"
			}
			if err := p.ProposeCandidate(c, base); err == nil || p.tbl.Candidate != nil {
				t.Fatal("unbound candidate accepted")
			}
		})
	}
}

func TestHistoricalReplayDoesNotSeeNextMoscowDayOutcome(t *testing.T) {
	var all []trades.Trade
	for i := 0; i < 20; i++ {
		tr := historicalFixture(1, 23, i, -100, 1.4)
		tr.ExitTime = "2026-09-02T01:00:00+03:00"
		tr = syntheticOutcomeCash(tr)
		all = append(all, tr)
	}
	all = append(all, historicalFixture(2, 23, 0, 100, 1.4))
	r := Replay(all, 1, DefaultBootstrap)
	if r.Base.N != 21 || r.Blocked != 0 {
		t.Fatalf("Moscow midnight rule saw an unavailable outcome: %+v", r)
	}
}

func TestHistoricalSweepPurgesOverlappingTestWindows(t *testing.T) {
	var all []trades.Trade
	for d := 1; d <= 10; d++ {
		all = append(all, historicalFixture(d, 12, 0, 100, 1.4))
	}
	cross := historicalFixture(8, 13, 0, -100, 1)
	cross.ExitTime = "2026-09-10T10:00:00+03:00"
	cross = syntheticOutcomeCash(cross)
	all = append(all, cross)
	c := NightSweep(all, sweepBases, DefaultSweepGrid, 2)
	if len(c.Folds) != 2 || c.Folds[0].Purged != 1 || c.Folds[0].Base.N != 2 || c.Folds[1].Base.N != 1 {
		t.Fatalf("overlapping outcome not purged: %+v", c)
	}
}

func TestHistoricalSnapshotDoesNotExposeMutableCandidate(t *testing.T) {
	p, err := NewLiveProvider(t.TempDir(), ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetBases(sweepBases)
	if err := p.ProposeCandidate(diagnosticFixtureCandidate(t, .2), base); err != nil {
		t.Fatal(err)
	}
	p.tbl.Candidate.Days = []string{"2026-10-03"}
	s := p.SnapshotTable()
	s.Candidate.Status = "applied"
	s.Candidate.Days[0] = "corrupt"
	if p.tbl.Candidate.Status != "shadow" || p.tbl.Candidate.Days[0] != "2026-10-03" {
		t.Fatal("snapshot mutated provider state")
	}
}

func TestHistoricalDiagnosticTrialsAndPersistence(t *testing.T) {
	c := diagnosticFixtureCandidate(t, .2)
	// One baseline and at most three sweeps of the 5+4+4 fixed coordinates.
	if len(c.Trials) < 14 || len(c.Trials) > 40 || c.CanApply || c.Evidence.PurgedTrainN != 0 {
		t.Fatalf("unexpected diagnostic budget/result: %+v", c)
	}
	dir := t.TempDir()
	path, err := SaveNightDiagnostic(dir, c)
	if err != nil {
		t.Fatal(err)
	}
	again, err := SaveNightDiagnostic(dir, c)
	if err != nil || again != path {
		t.Fatalf("not idempotent: %s %v", again, err)
	}
	if err := os.WriteFile(path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveNightDiagnostic(dir, c); err == nil {
		t.Fatal("modified artifact overwritten")
	}
	blocked := t.TempDir()
	if err := os.WriteFile(filepath.Join(blocked, "tune"), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveNightDiagnostic(blocked, c); err == nil {
		t.Fatal("persistence failure hidden")
	}
}

func TestHistoricalBootstrapSelfDeclaredStatusIsNotRelease(t *testing.T) {
	for _, status := range []string{"", "bootstrap-proposed", "applied", "rolled-back"} {
		t.Run(status, func(t *testing.T) {
			dir := t.TempDir()
			p, err := NewLiveProvider(dir, ModeObserve, false)
			if err != nil {
				t.Fatal(err)
			}
			p.tbl.Global, p.dirty = &CellState{RVOLSteps: 2}, true
			p.Close()
			bt := &Table{Status: status, Axes: map[string]CellPolicy{"час 10": {Forbidden: true}}}
			if err := bt.SaveJSON(filepath.Join(dir, "tune", "tune-config.json")); err != nil {
				t.Fatal(err)
			}
			p2, err := NewLiveProvider(dir, ModeObserve, true)
			if err != nil {
				t.Fatal(err)
			}
			defer p2.Close()
			if p2.tbl.Global == nil || p2.tbl.Global.RVOLSteps != 2 || p2.Active(EntryCtx{Hour: 10}).Forbidden {
				t.Fatal("bootstrap changed existing restrictions or self-authorized a new rule")
			}
		})
	}
}

func TestHistoricalDiagnosticIsStableUnderInputOrdering(t *testing.T) {
	var all []trades.Trade
	for d := 1; d <= 10; d++ {
		all = append(all, historicalFixture(d, 13, 0, -100, 1), historicalFixture(d, 12, 0, 120, 1.4))
	}
	a := NightSweep(all, sweepBases, DefaultSweepGrid, 2)
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	b := NightSweep(all, sweepBases, DefaultSweepGrid, 2)
	if a.Evidence.DataSHA256 != b.Evidence.DataSHA256 || !reflect.DeepEqual(a.Trials, b.Trials) || !reflect.DeepEqual(a.Folds, b.Folds) || a.Evidence.CandidateSHA256 != b.Evidence.CandidateSHA256 {
		t.Fatal("diagnostic depends on input order")
	}
}

func TestHistoricalZeroPnLIsNotWin(t *testing.T) {
	// +100, 0, -50: exactly one win; net 50, PF 2, realized drawdown 50.
	list := []trades.Trade{historicalFixture(1, 10, 0, 100, 1), historicalFixture(1, 11, 0, 0, 1), historicalFixture(1, 12, 0, -50, 1)}
	for _, m := range []Metrics{computeMetrics(list), metricsFromPnL([]float64{100, 0, -50})} {
		if m.N != 3 || m.Wins != 1 || m.PnL != 50 || m.PF != 2 || m.MaxDD != 50 {
			t.Fatalf("hand-calculated metrics differ: %+v", m)
		}
	}
}
