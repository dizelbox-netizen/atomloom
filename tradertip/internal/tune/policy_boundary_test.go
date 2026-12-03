package tune

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func readPolicyProposal(t *testing.T, p *LiveProvider) PolicyProposal {
	t.Helper()
	s := p.SnapshotTable()
	if s.PolicyReview == nil || s.PolicyReview.ID == "" || s.PolicyReview.Error != "" {
		t.Fatalf("proposal not saved: %+v", s.PolicyReview)
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(p.tblPath), "policy-proposals", s.PolicyReview.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var out PolicyProposal
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != s.PolicyReview.ID || out.ReleaseAllowed || out.Stage != "IMPLEMENTED" {
		t.Fatalf("invalid research stage: %+v", out)
	}
	return out
}

func TestPolicyBoundaryGridCannotLowerExistingAxis(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Axes["тикер SBER"] = &CellState{MinScoreSteps: 8}
	planned := clonePolicyTable(p.tbl)
	planGridCells(planned, []GridCellRule{{Ticker: "SBER", Hour: 12, BestTh: .6, KeptN: 100}}, Bases{MinScore: .5})
	if planned.Axes["тикер SBER"].MinScoreSteps != 8 {
		t.Fatal("pure planner weakened existing threshold")
	}

	p.ApplyGridCells([]GridCellRule{{Ticker: "SBER", Hour: 12, BestTh: .6, KeptN: 100}}, Bases{MinScore: .5}, base)
	if p.tbl.Axes["тикер SBER"].MinScoreSteps != 8 {
		t.Fatal("grid weakened an existing threshold")
	}
}

func TestPolicyBoundaryGridDoesNotReleaseInAnyMode(t *testing.T) {
	for _, mode := range []string{ModeOff, ModeObserve, ModeApply} {
		t.Run(mode, func(t *testing.T) {
			p := newTestProvider(t, mode)
			if n := p.ApplyGridCells([]GridCellRule{{Ticker: "SBER", Hour: 12, BestTh: .8, KeptN: 100}}, Bases{MinScore: .5}, base); n != 0 || len(p.tbl.Axes) != 0 || p.tbl.Version != 0 {
				t.Fatal("unvalidated grid result changed execution policy")
			}
		})
	}
}

func TestPolicyBoundaryMissingStockRulePreservesBans(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Axes["тикер AAA"] = &CellState{Forbidden: true, StockSrc: true}
	p.tbl.Axes["тикер BBB"] = &CellState{Forbidden: true}
	p.ApplyStockTune(nil, base)
	for _, key := range []string{"тикер AAA", "тикер BBB"} {
		if st := p.tbl.Axes[key]; st == nil || !st.Forbidden {
			t.Fatalf("absence of a research rule removed restriction %s", key)
		}
	}
}

func TestPolicyBoundaryStockMetricsAreNotRelease(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	n := p.ApplyStockTune([]StockRule{{Ticker: "SBER", MinScoreSteps: 3, TestN: 100, BaseExp: -.1, TunedExp: .2}}, base)
	if n != 0 || len(p.tbl.Axes) != 0 || p.tbl.Version != 0 {
		t.Fatal("self-reported stock metrics released a profile")
	}
}

func TestPolicyBoundaryPinDoesNotChangeExecution(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	flags := Bases{MinScore: .5, RVOLMin: .9, MinTurnover: 20000}
	p.SetBases(flags)
	p.PinBases(Bases{MinScore: .9, RVOLMin: 1.2, MinTurnover: 50000})
	if p.Bases() != flags {
		t.Fatal("pin request changed execution without independent release")
	}
	if _, err := os.Stat(p.basesPath); !os.IsNotExist(err) {
		t.Fatalf("research pin wrote an execution config: %v", err)
	}
}

func TestPolicyBoundaryPinWriteFailureCannotChangeMemory(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	flags := Bases{MinScore: .5, RVOLMin: .9}
	p.SetBases(flags)
	// An existing directory cannot be replaced by os.WriteFile.
	p.basesPath = filepath.Dir(p.tblPath)
	p.PinBases(Bases{MinScore: .9, RVOLMin: 1.2})
	if p.Bases() != flags {
		t.Fatal("failed pin persistence changed in-memory execution policy")
	}
}

func TestPolicyBoundaryCorruptPinCannotBecomeDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tune", "tune-bases.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := NewLiveProvider(dir, ModeApply, false)
	if p != nil {
		p.Close()
	}
	if err == nil {
		t.Fatal("corrupt pinned restrictions were silently treated as absent")
	}
}

func TestPolicyBoundaryChangedFlagsPreservePinnedRestriction(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tune", "tune-bases.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := saveBasesPin(path, basesPin{Pinned: Bases{MinScore: .9, RVOLMin: 1.2}, Flags: Bases{MinScore: .5, RVOLMin: .9}}); err != nil {
		t.Fatal(err)
	}
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetBases(Bases{MinScore: .4, RVOLMin: .7})
	if p.Bases().MinScore < .9 || p.Bases().RVOLMin < 1.2 {
		t.Fatal("flag mismatch silently removed pinned restrictions")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("pin evidence was deleted")
	}
}

func TestPolicyBoundaryIdleRejectionsAreNotAnEdge(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.SetBases(Bases{MinScore: .8, RVOLMin: .9})
	for d := 0; d < 4; d++ {
		p.ObserveIdle(base.AddDate(0, 0, d), 0, 300)
	}
	th := p.Active(EntryCtx{})
	if th.MinScoreAdd < 0 || th.RVOLAdd < 0 || p.tbl.Version != 0 {
		t.Fatal("rejections and inactivity weakened execution thresholds")
	}
}

func TestPolicyBoundaryLegacyRelaxationIsNotAdmission(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.SetBases(Bases{MinScore: .8, RVOLMin: .9})
	p.tbl.Relax = &RelaxState{Steps: []RelaxStep{{Param: "minScore", Delta: .2, ExpiresDay: "2099-01-01"}, {Param: "rvol", Delta: .3, ExpiresDay: "2099-01-01"}}}
	th := p.Active(EntryCtx{})
	if th.MinScoreAdd < 0 || th.RVOLAdd < 0 {
		t.Fatal("legacy JSON authorized unvalidated relaxation")
	}
}

func TestPolicyBoundaryTTLDoesNotRemoveRestriction(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Axes["час 12"] = &CellState{Forbidden: true, LastTighten: base.Add(-72 * time.Hour).Format(time.RFC3339)}
	p.relaxExpiredForbidden(base)
	if !p.tbl.Axes["час 12"].Forbidden || p.tbl.Version != 0 {
		t.Fatal("age alone removed a restriction")
	}
}

func TestPolicyBoundaryPurgeNeedsIndependentEvidence(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Axes["час 12"] = &CellState{Forbidden: true, N: 3, Wins: 2, PnL: 100}
	if n := p.PurgeStale(base); n != 0 || !p.tbl.Axes["час 12"].Forbidden || p.tbl.Version != 0 {
		t.Fatal("three self-reported outcomes removed a restriction")
	}
}

func TestPolicyProposalIdempotencyAndTamperDetection(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	a, err := p.ProposePolicyChange("test", map[string]float64{"threshold": .7}, base)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.ProposePolicyChange("test", map[string]float64{"threshold": .7}, base)
	if err != nil || a.ID != b.ID {
		t.Fatalf("same proposal changed identity: %v", err)
	}
	path := filepath.Join(filepath.Dir(p.tblPath), "policy-proposals", a.ID+".json")
	if err := os.WriteFile(path, []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ProposePolicyChange("test", map[string]float64{"threshold": .7}, base); err == nil {
		t.Fatal("modified record overwritten")
	}
	if p.tbl.Version != 0 || len(p.tbl.Axes) != 0 || p.tbl.PolicyReview.Error == "" {
		t.Fatal("tamper failure was hidden or changed policy")
	}
}

func TestPolicyProposalSelfReportedEvidenceIsNotAuthorization(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	proposal, err := p.ProposePolicyChange("untrusted-producer", map[string]any{"valid": true, "stage": "VALIDATED_OOS", "releaseAllowed": true, "liveApproved": true}, base)
	if err != nil {
		t.Fatal(err)
	}
	if proposal.Stage != "IMPLEMENTED" || proposal.ReleaseAllowed || p.tbl.Version != 0 || len(p.tbl.Axes) != 0 {
		t.Fatal("producer promoted its own research")
	}
}

func TestPolicyProposalWriteFailureKeepsExecutionState(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.SetBases(Bases{MinScore: .8, RVOLMin: 1.2})
	path := filepath.Join(filepath.Dir(p.tblPath), "policy-proposals")
	if err := os.WriteFile(path, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	before := p.Bases()
	if err := p.PinBases(Bases{MinScore: .95}); err == nil {
		t.Fatal("pin proposal write error hidden")
	}
	if _, err := p.ProposeStockTune([]StockRule{{Ticker: "SBER", Forbid: true}}, base); err == nil {
		t.Fatal("stock proposal write error hidden")
	}
	if before != p.Bases() || p.tbl.Version != 0 || len(p.tbl.Axes) != 0 || p.tbl.PolicyReview.Error == "" {
		t.Fatal("persistence failure changed execution policy")
	}
}

func TestPolicyProposalValidatesStockResearchWithoutOverwriting(t *testing.T) {
	dir := t.TempDir()
	if err := SaveStockTune(dir, nil); err != nil {
		t.Fatal(err)
	}
	if rules, err := ReadStockTune(dir); err != nil || len(rules) != 0 {
		t.Fatalf("explicit empty research result: %v", err)
	}
	path := filepath.Join(dir, "tune", "stock-tune.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, rules := range [][]StockRule{
		{{Ticker: "SBER", MinScoreSteps: -1}}, {{Ticker: "SBER", CompGateSteps: 99}}, {{Ticker: "SBER", TestN: -1}}, {{Ticker: "SBER", BaseExp: math.NaN()}}, {{Ticker: "SBER"}, {Ticker: "SBER"}},
	} {
		if err := SaveStockTune(dir, rules); err == nil {
			t.Fatalf("invalid research accepted: %+v", rules)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Fatal("invalid research overwrote last artifact")
		}
	}
}

func TestPolicyProposalStrictPinSchemaAndTurnoverOnly(t *testing.T) {
	for _, data := range []string{"{}", "null", `{"pinned":null,"flags":{}}`, `{"pinned":{"MinScore":-1},"flags":{}}`, `{"pinned":{"MinScore":0.5},"flags":{"MinScore":0.9}}`} {
		dir := t.TempDir()
		path := filepath.Join(dir, "tune-bases.json")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := loadBasesPin(path); err == nil {
			t.Fatalf("unusable pin treated as absent/valid: %s", data)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "pin.json")
	if err := saveBasesPin(path, basesPin{Pinned: Bases{MinTurnover: 50000}, Flags: Bases{MinTurnover: 20000}}); err != nil {
		t.Fatal(err)
	}
	if pin, ok, err := loadBasesPin(path); err != nil || !ok || pin.Pinned.MinTurnover != 50000 {
		t.Fatalf("turnover-only restriction lost: %+v %v", pin, err)
	}
}

func TestPolicyProposalIgnoresReplayedIdleDays(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.ObserveIdle(base, 0, 300)
	p.ObserveIdle(base.AddDate(0, 0, 1), 0, 300)
	p.ObserveIdle(base, 0, 300)
	p.ObserveIdle(base.AddDate(0, 0, 1), 0, 300)
	if p.tbl.Relax.IdleDays != 2 || len(p.tbl.Relax.ProposedSteps) != 0 {
		t.Fatal("replayed calendar days created false independent observations")
	}
}

func TestPolicyProposalNilCellsAndInvalidNumbers(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.SetBases(Bases{MinScore: .8})
	p.tbl.Axes["legacy nil"] = nil
	if _, err := p.ProposeStockTune([]StockRule{{Ticker: "SBER", MinScoreSteps: 3}}, base); err != nil {
		t.Fatal(err)
	}
	before := p.Bases()
	if err := p.SetBases(Bases{MinScore: math.NaN()}); err == nil || p.Bases() != before {
		t.Fatal("invalid defaults changed execution")
	}
	if err := p.PinBases(Bases{MinScore: math.Inf(1)}); err == nil || p.Bases() != before {
		t.Fatal("invalid pin changed execution")
	}
	copy := p.SnapshotTable()
	copy.PolicyReview.ID = "modified"
	if p.tbl.PolicyReview.ID == "modified" {
		t.Fatal("snapshot exposes mutable review metadata")
	}
	p.tbl.Relax = &RelaxState{Steps: []RelaxStep{{Delta: .1}}, ProposedSteps: []RelaxStep{{Delta: .2}}}
	copy = p.SnapshotTable()
	copy.Relax.Steps[0].Delta = 9
	copy.Relax.ProposedSteps[0].Delta = 9
	if p.tbl.Relax.Steps[0].Delta != .1 || p.tbl.Relax.ProposedSteps[0].Delta != .2 {
		t.Fatal("snapshot exposes mutable relaxation evidence")
	}
}
