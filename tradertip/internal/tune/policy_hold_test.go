package tune

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func TestPolicyHoldBanditOnlyCreatesHypothesis(t *testing.T) {
	for _, mode := range []string{ModeObserve, ModeApply} {
		t.Run(mode, func(t *testing.T) {
			p := newTestProvider(t, mode)
			p.globalN, p.globalWins = 100, 70
			st := &CellState{N: 100, Wins: 0, SinceChange: 100}
			p.tbl.Axes["час 12"] = st
			p.maybeAct(st, "час 12", base)
			if st.MinScoreSteps != 0 || p.tbl.Version != 0 || len(p.tbl.Versions) != 0 {
				t.Fatal("unvalidated bandit statistics changed execution policy")
			}
			if p.tbl.PolicyReview == nil || p.tbl.PolicyReview.ID == "" {
				t.Fatal("bandit hypothesis was not durably saved")
			}
		})
	}
}

func TestPolicyHoldMoratoriumDoesNotCreateExecutionEpoch(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	st := &CellState{N: MinCellN}
	p.maybeAct(st, "час 12", base)
	if p.tbl.Version != 0 || st.LastChange != "" {
		t.Fatal("insufficient observations were recorded as an applied policy change")
	}
}

func TestPolicyHoldDegradationPreservesRestrictions(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Version = 7
	p.tbl.Global = &CellState{MinScoreSteps: 2}
	p.tbl.Axes["blocked"] = &CellState{Forbidden: true}
	p.tbl.Versions = []ProfileSnapshot{{Version: 6, Cells: map[string]*CellState{}, Axes: map[string]*CellState{}}}
	p.ledger = []tradeRec{{day: dayOf(base), pnl: -100}}
	p.checkSustainability(base)
	if p.tbl.Global == nil || p.tbl.Global.MinScoreSteps != 2 || !p.tbl.Axes["blocked"].Forbidden || p.tbl.Version != 7 || len(p.tbl.Versions) != 1 {
		t.Fatal("degradation removed restrictions instead of retaining them")
	}
}

func TestPolicyHoldDecayDoesNotResetToDefaults(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Global = &CellState{MinScoreSteps: 2}
	p.tbl.Axes["blocked"] = &CellState{Forbidden: true}
	p.tbl.Sustain = &SustainState{DecayCount: DecayChecks - 1}
	p.ledger = []tradeRec{{day: dayOf(base), pnl: 80}, {day: dayOf(base), pnl: -100}}
	p.SetExpectation(2)
	p.CheckDecay(base)
	if p.tbl.Global == nil || !p.tbl.Axes["blocked"].Forbidden || p.tbl.Version != 0 {
		t.Fatal("a decay warning deleted execution restrictions")
	}
}

func TestPolicyHoldRollbackIsAProposal(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{MinScoreSteps: 2}
	p.tbl.Version = 2
	p.tbl.Versions = []ProfileSnapshot{{Version: 1, Cells: map[string]*CellState{}, Axes: map[string]*CellState{}}}
	if p.RollbackLast("review request") || p.tbl.Global == nil || p.tbl.Version != 2 || len(p.tbl.Versions) != 1 {
		t.Fatal("rollback request directly published another policy")
	}
}

func TestPolicyHoldKnownFailureBlocksEvenWhenOff(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Sustain = &SustainState{Degraded: true, Reason: "unreconciled outcome"}
	if err := p.SetMode(ModeOff); err != nil {
		t.Fatal(err)
	}
	if !p.Active(EntryCtx{}).Forbidden {
		t.Fatal("off mode bypassed the entry safety hold")
	}
}

func TestPolicyHoldRestartsCannotClearKnownFailure(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	p.Report(base, 100, 1)
	p.Close()
	p2, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if !p2.Active(EntryCtx{}).Forbidden {
		t.Fatal("restart restored risk-taking after a known accounting failure")
	}
}

func TestPolicyHoldSnapshotsDoNotShareMutableState(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{MinScoreSteps: 1, RecentLosses: []string{"old"}}
	p.tbl.Cells["cell"] = &CellState{RecentLosses: []string{"old"}}
	p.snapshotLocked("fixture")
	p.tbl.Global.MinScoreSteps = 2
	p.tbl.Cells["cell"].RecentLosses[0] = "new"
	if p.tbl.Versions[0].Global.MinScoreSteps != 1 || p.tbl.Versions[0].Cells["cell"].RecentLosses[0] != "old" {
		t.Fatal("rollback evidence changed with current state")
	}
}

func TestPolicyHoldRejectsUnsafeSavedPolicies(t *testing.T) {
	for _, kind := range []string{"null", "negative-step", "negative-gate", "fractional-multiplier", "unknown-schema", "invalid-snapshot"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "tune", "tune-live.json")
			tbl := &LiveTable{Cells: map[string]*CellState{}, Axes: map[string]*CellState{}}
			switch kind {
			case "negative-step":
				tbl.Global = &CellState{MinScoreSteps: -1}
			case "negative-gate":
				tbl.Global = &CellState{MinScoreSteps: 1, Gates: Thresholds{EntriesDaySub: -10}}
			case "fractional-multiplier":
				tbl.Global = &CellState{MinScoreSteps: 1, Gates: Thresholds{CooldownMult: .5}}
			case "invalid-snapshot":
				tbl.Versions = []ProfileSnapshot{{Global: &CellState{RVOLSteps: -1}}}
			}
			if err := writeJSON(path, tbl); err != nil {
				t.Fatal(err)
			}
			if kind == "null" {
				if err := os.WriteFile(path, []byte("null"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "unknown-schema" {
				if err := os.WriteFile(path, []byte(`{"schemaVersion":99,"version":0,"cells":{},"axes":{}}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			p, err := NewLiveProvider(dir, ModeObserve, false)
			if p != nil {
				p.Close()
			}
			if err == nil {
				t.Fatal("unsafe policy was accepted as a valid profile")
			}
		})
	}
}

func TestPolicyHoldVersionRetainsIdentityInObserve(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Version = 17
	if p.Version() != "t17" {
		t.Fatal("observation mode erased the active policy identity")
	}
}

func TestPolicyHoldSnapshotViewCannotMutateVersionHistory(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Versions = []ProfileSnapshot{{Version: 4, Global: &CellState{MinScoreSteps: 1}, Cells: map[string]*CellState{"x": {RecentLosses: []string{"old"}}}}}
	s := p.SnapshotTable()
	s.Versions[0].Global.MinScoreSteps = 9
	s.Versions[0].Cells["x"].RecentLosses[0] = "new"
	if p.tbl.Versions[0].Global.MinScoreSteps != 1 || p.tbl.Versions[0].Cells["x"].RecentLosses[0] != "old" {
		t.Fatal("read-only snapshot mutated rollback history")
	}
}

func TestPolicyHoldMarkerOutlivesModeAndRecoveredMetrics(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	p.learningHoldLocked("explicit test data failure")
	first := p.tbl.EntryHold.ID
	// Even an optimistic summary cannot invalidate the separate hold record.
	p.tbl.Sustain.Degraded = false
	p.tbl.Sustain.Sustainable = true
	if err := p.SetMode(ModeApply); err == nil {
		t.Fatal("summary metadata bypassed a persisted safety hold")
	}
	if err := p.SetMode(ModeOff); err != nil {
		t.Fatal(err)
	}
	if p.EntryBlockReason() == "" {
		t.Fatal("off cleared hold")
	}
	p.Close()
	r, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.EntryBlockReason() == "" || r.tbl.EntryHold.ID != first {
		t.Fatal("restart replaced or cleared the original hold")
	}
}

func TestPolicyHoldLedgerAheadOfCheckpointRequiresReconciliation(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	tr := sustainTradeFixture(time.Now().Add(-time.Hour), 99, 1)
	if err := p.ReportTrade(tr, time.Now()); err != nil {
		t.Fatal(err)
	}
	p.Close()
	path := filepath.Join(dir, "tune", "trade_ledger.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var ledger ledgerFile
	if err := json.Unmarshal(b, &ledger); err != nil {
		t.Fatal(err)
	}
	laterAt := time.Now().Add(-time.Minute)
	later := sustainTradeFixture(laterAt, 98, 1)
	ledger.Days = append(ledger.Days, ledgerRecJSON{Day: dayOf(laterAt), PnL: later.PnL, R: later.RMultiple, Outcome: &later})
	b, err = json.Marshal(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if !r.Active(EntryCtx{}).Forbidden || r.EntryBlockReason() == "" {
		t.Fatal("a torn financial/policy transaction resumed entries")
	}
	if len(r.ledger) != 2 {
		t.Fatal("committed outcomes were discarded to make the checkpoint appear valid")
	}
}

func TestPolicyHoldMissingOrEmptyFinancialLedgerRequiresReview(t *testing.T) {
	for _, missing := range []bool{true, false} {
		t.Run(map[bool]string{true: "missing", false: "empty"}[missing], func(t *testing.T) {
			dir := t.TempDir()
			p, err := NewLiveProvider(dir, ModeOff, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.ReportTrade(sustainTradeFixture(time.Now().Add(-time.Minute), 99, 1), time.Now()); err != nil {
				t.Fatal(err)
			}
			p.Close()
			// Positive control: an intact financial checkpoint may restart.
			r, err := NewLiveProvider(dir, ModeOff, false)
			if err != nil {
				t.Fatal(err)
			}
			if r.EntryBlockReason() != "" || len(r.ledger) != 1 {
				t.Fatal("intact checkpoint incorrectly denied")
			}
			r.Close()
			path := filepath.Join(dir, "tune", "trade_ledger.json")
			if missing {
				err = os.Remove(path)
			} else {
				var b []byte
				b, err = json.Marshal(ledgerFile{Version: trades.LearningPolicyVersion, Days: []ledgerRecJSON{}})
				if err == nil {
					err = os.WriteFile(path, b, 0600)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			r, err = NewLiveProvider(dir, ModeOff, false)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if r.EntryBlockReason() == "" || !r.Active(EntryCtx{}).Forbidden {
				t.Fatal("lost financial ledger became permission to resume entries")
			}
		})
	}
}

func TestPolicyHoldCheckpointWriteFailureIsExplicit(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	if err := os.Mkdir(p.tblPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := p.ReportTrade(sustainTradeFixture(time.Now().Add(-time.Minute), 99, 1), time.Now()); err == nil {
		t.Fatal("financial checkpoint failure was hidden")
	}
	if len(p.ledger) != 1 || p.EntryBlockReason() == "" {
		t.Fatal("committed evidence lost or safety hold missing")
	}
	if _, err := NewLiveProvider(filepath.Dir(filepath.Dir(p.tblPath)), ModeOff, false); err == nil {
		t.Fatal("unreadable checkpoint became default trading state")
	}
}

func TestPolicyHoldUnreadableMarkerNeverBecomesPermission(t *testing.T) {
	for _, kind := range []string{"corrupt", "null", "directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "tune", "entry-hold.json")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "directory":
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				target := filepath.Join(dir, "local-fixture.json")
				if err := os.WriteFile(target, []byte("null"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			default:
				data := "{"
				if kind == "null" {
					data = "null"
				}
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			p, err := NewLiveProvider(dir, ModeOff, false)
			if p != nil {
				p.Close()
			}
			if err == nil {
				t.Fatal("unreadable safety state became permissive defaults")
			}
		})
	}
}

func TestPolicyHoldMarkerPersistenceFailureKeepsMemoryBlocked(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	if err := os.Mkdir(p.entryHoldPath(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := p.recordEntryHoldLocked("test failure"); err == nil {
		t.Fatal("marker error hidden")
	}
	if p.EntryBlockReason() == "" || !p.Active(EntryCtx{}).Forbidden {
		t.Fatal("failed hold persistence resumed risk-taking")
	}
}

func TestPolicyHoldMalformedObservationsDoNotChangeStatistics(t *testing.T) {
	for _, o := range []Outcome{{PnL: math.NaN()}, {PnL: 10, Win: true, Notional: math.Inf(1)}, {PnL: 10, Win: false}} {
		p := newTestProvider(t, ModeOff)
		p.Observe(EntryCtx{Hour: 12}, o, time.Now())
		if p.globalN != 0 || len(p.tbl.Cells) != 0 || p.EntryBlockReason() == "" {
			t.Fatal("invalid financial observation entered policy statistics")
		}
	}
}

func TestPolicyHoldRollbackWriteFailurePreservesHistory(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{MinScoreSteps: 3}
	p.tbl.Version = 9
	p.tbl.Versions = []ProfileSnapshot{{Version: 8, Global: &CellState{MinScoreSteps: 2}}}
	if err := os.WriteFile(filepath.Join(filepath.Dir(p.tblPath), "policy-proposals"), []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ProposeRollback("test"); err == nil {
		t.Fatal("rollback proposal error hidden")
	}
	if p.tbl.Version != 9 || p.tbl.Global.MinScoreSteps != 3 || len(p.tbl.Versions) != 1 {
		t.Fatal("failed proposal consumed or changed execution history")
	}
}
