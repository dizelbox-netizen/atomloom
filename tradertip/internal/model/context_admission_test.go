package model

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/trades"
)

// Only synthetic fixtures may create a decision from declared test inputs.
// Production history must never be attested retrospectively this way.
func syntheticModelDecision(tr trades.Trade) trades.Trade {
	tr = syntheticOutcomeCash(tr)
	at, err := time.Parse(time.RFC3339Nano, tr.EntryTime)
	if err != nil {
		panic(err)
	}
	tr.EntryDecision, err = trades.SealEntryDecision(trades.EntryDecision{
		At: at, Ticker: tr.Ticker, Buy: !tr.IsShort, ReferencePrice: tr.EntryPrice,
		PolicyID: tr.PolicyID, PolicyContextID: tr.PolicyContextID, PolicyVersion: tr.ProfileVersion,
		Score: tr.Score, Vol: tr.Vol, RVOL: tr.EntryRvol, Drop: tr.EntryDrop,
		VWAP: tr.EntryVwap, VWAPPct: tr.EntryVwapPct, Turnover: tr.EntryTurnover,
		Breadth: tr.EntryBreadth, BreadthKnown: tr.EntryBreadth != 0,
		TrendOK: tr.EntryTrendOK, HTFOK: tr.EntryHTFOK, HTFDown: tr.EntryHTFDown,
		Regime: tr.Regime, Strategy: tr.Strategy, Ind: tr.Ind, Strats: tr.EntryStrats,
		GatePeak: tr.EntryGatePeak, GateKnife: tr.EntryGateKnife, GateWall: tr.EntryGateWall,
	})
	if err != nil {
		panic(err)
	}
	return tr
}

func TestContextAdmissionModelRejectsStandaloneSnapshot(t *testing.T) {
	tr := mkWin("SBER")
	tr.EntryDecision = nil
	for _, batch := range []bool{false, true} {
		a, _ := NewAnalyzer("")
		before := *a.net
		if batch {
			a.Rebuild([]trades.Trade{tr})
		} else {
			a.Learn(tr, FeaturesFromTrade(tr))
		}
		if a.nTr != 0 || *a.net != before || a.training.Excluded["missing_entry_decision"] != 1 {
			t.Fatalf("batch=%v: standalone label trained model: %+v", batch, a.training)
		}
	}
}

func TestContextAdmissionModelOldPolicyCannotRestoreWeights(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.json")
	a, _ := NewAnalyzer(path)
	tr := syntheticModelDecision(mkWin("SBER"))
	a.Rebuild([]trades.Trade{tr})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var p persisted
	if err := json.Unmarshal(data, &p); err != nil {
		t.Fatal(err)
	}
	p.TrainingPolicyVersion = 3 // Previous permissive admission policy.
	old, _ := json.Marshal(p)
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	b, _ := NewAnalyzer(path)
	after, _ := os.ReadFile(path)
	if !b.Info(nil).NeedsRebuild || b.nTr != 0 || b.Bias(FeaturesFromTrade(tr)) != 0 || !bytes.Equal(after, old) {
		t.Fatal("old admission policy restored weights or its source was overwritten")
	}
}

func TestContextAdmissionModelRebuildKeepsOnlyProvenContext(t *testing.T) {
	good, legacy := mkWin("SBER"), mkLoss("GAZP")
	legacy.EntryDecision = nil
	a, _ := NewAnalyzer("")
	a.Rebuild([]trades.Trade{legacy, good})
	b, _ := NewAnalyzer("")
	b.Rebuild([]trades.Trade{good})
	if a.nTr != 1 || *a.net != *b.net || a.training.InputRecords != 2 || a.training.Excluded["missing_entry_decision"] != 1 || a.training.DatasetSHA256 != b.training.DatasetSHA256 {
		t.Fatal("legacy context contaminated a full rebuild")
	}
}

func TestContextAdmissionModelVersionSpoofCannotAdmitLegacyHistory(t *testing.T) {
	a, _ := NewAnalyzer("")
	tr := mkWin("SBER")
	tr.EntryDecision = nil
	weights, _ := a.net.marshal()
	p := persisted{TrainingPolicyVersion: trainingPolicyVersion, FeatureSchemaVersion: featureSchemaVersion,
		Net: weights, NTr: 1, History: []trades.Trade{tr}, Training: TrainingReport{InputRecords: 1, Accepted: 1,
			Excluded: map[string]int{}, DatasetSHA256: datasetDigest([]trades.Trade{tr})}}
	data, _ := json.Marshal(p)
	if err := a.load(data); err == nil || a.nTr != 0 {
		t.Fatal("changing policy number bypassed source admission")
	}
}

func TestContextAdmissionModelRejectionSurvivesRebuildRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.json")
	a, _ := NewAnalyzer(path)
	tr := mkLoss("SBER")
	tr.EntryDecision = nil
	a.Rebuild([]trades.Trade{tr})
	b, _ := NewAnalyzer(path)
	if b.nTr != 0 || b.Info(nil).NeedsRebuild || b.training.Excluded["missing_entry_decision"] != 1 || b.training.InputRecords != 1 {
		t.Fatal("restart forgot why the history was excluded")
	}
}
