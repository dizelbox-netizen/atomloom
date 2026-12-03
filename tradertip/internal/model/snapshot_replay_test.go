package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sync"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func mustReplaySnapshot(t *testing.T, frozen *InferenceSnapshot) *ReplaySnapshot {
	t.Helper()
	replay, err := ParseSnapshotForReplay(frozen.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	return replay
}

func TestSnapshotReplayMatchesOriginalWeightsRegimesAndDecay(t *testing.T) {
	a, list, f, at := snapshotModelFixture(t)
	for i := range list {
		if i%3 == 0 {
			list[i] = mkLoss("GAZP")
		}
		list[i].ID = fmt.Sprintf("replay-%d", i)
		list[i] = syntheticOutcomeCash(list[i])
		list[i].ExitDistorted = i%4 == 0
	}
	a.Rebuild(list)
	frozen := mustModelSnapshot(t, a)
	replay := mustReplaySnapshot(t, frozen)
	if replay.Info() != frozen.Info() || !bytes.Equal(replay.Artifact(), frozen.Artifact()) {
		t.Fatal("replay changed original evidence identity")
	}
	var networkUsed bool
	for _, ticker := range []string{"SBER", "GAZP", "UNKNOWN"} {
		for _, regime := range []string{"тренд", "боковик", "волатильность", ""} {
			for _, short := range []bool{false, true} {
				for _, now := range []time.Time{at, frozen.Info().LatestOutcomeAt, at.Add(6 * 24 * time.Hour), at.Add(90 * 24 * time.Hour)} {
					f.Ticker, f.Regime, f.IsShort = ticker, regime, short
					got, want := replay.Evaluate(f, now), frozen.Evaluate(f, now)
					if got != want {
						t.Fatalf("replay differs: %s %s %v %s: %+v != %+v", ticker, regime, short, now, got, want)
					}
					networkUsed = networkUsed || got.NetEdge != 0
				}
			}
		}
	}
	if !networkUsed {
		t.Fatal("fixture did not exercise neural weights")
	}
}

func TestSnapshotReplayMatchesHandCalculatedRegimeEstimate(t *testing.T) {
	a, _ := NewAnalyzer("")
	tr := mkWin("SBER")
	a.Rebuild([]trades.Trade{tr})
	frozen := mustModelSnapshot(t, a)
	replay := mustReplaySnapshot(t, frozen)
	for _, days := range []int{0, 6, 12} {
		at := frozen.Info().LatestOutcomeAt.Add(time.Duration(days) * 24 * time.Hour)
		weight := math.Exp2(-float64(days) / 6)
		// One 5% outcome: ticker and same-regime global estimates coincide.
		// The network is off below eight observations; the hybrid weight is 0.7.
		want := .7 * math.Tanh(5.0/2) * weight / (weight + 10)
		got := replay.Evaluate(FeaturesFromTrade(tr), at)
		if got.NetEdge != 0 || math.Abs(got.Bias-want) > 1e-15 {
			t.Fatalf("day %d: %+v, expected bias %.17g", days, got, want)
		}
	}
}

func TestSnapshotReplayPreservesCappedHistoryWindow(t *testing.T) {
	a, _ := NewAnalyzer("")
	list := make([]trades.Trade, maxStatTrades+3)
	for i := range list {
		list[i] = mkWin("SBER")
		list[i].ID = fmt.Sprintf("capped-replay-%d", i)
		list[i] = syntheticOutcomeCash(list[i])
	}
	a.Rebuild(list)
	frozen := mustModelSnapshot(t, a)
	replay := mustReplaySnapshot(t, frozen)
	if frozen.Info().Trades != len(list) || len(replay.view.stats.trades) != maxStatTrades {
		t.Fatal("fixture/replay lost complete training count or retained window")
	}
	f, at := FeaturesFromTrade(list[0]), frozen.Info().LatestOutcomeAt.Add(24*time.Hour)
	if replay.Evaluate(f, at) != frozen.Evaluate(f, at) {
		t.Fatal("replay rebuilt a different capped regime history")
	}
}

func TestSnapshotReplayOwnsEvidenceAndSurvivesResearchChanges(t *testing.T) {
	a, _, f, at := snapshotModelFixture(t)
	frozen := mustModelSnapshot(t, a)
	raw := frozen.Artifact()
	replay, err := ParseSnapshotForReplay(raw)
	if err != nil {
		t.Fatal(err)
	}
	want, id, artifact := replay.Evaluate(f, at), replay.Info().ID, string(replay.Artifact())
	raw[0] = '!'
	returned := replay.Artifact()
	returned[0] = '!'
	a.Rebuild([]trades.Trade{mkLoss("SBER")})
	other := mustReplaySnapshot(t, frozen)
	other.view.stats.trades[0].PnLPct = -99 // must not alias another decoder
	other.view.state.Net.B2 += 1
	if replay.Evaluate(f, at) != want || replay.Info().ID != id || string(replay.Artifact()) != artifact {
		t.Fatal("mutable source, caller bytes or another replay reached retained evidence")
	}
	if _, ok := reflect.TypeOf(replay).MethodByName("ResearchInfo"); ok {
		t.Fatal("replay exposes fabricated training diagnostics")
	}
}

func TestSnapshotReplayRejectsInvalidOrIncompleteEvidence(t *testing.T) {
	a, _, _, _ := snapshotModelFixture(t)
	frozen := mustModelSnapshot(t, a)
	for name, change := range map[string]func(*snapshotArtifact){
		"schema":         func(d *snapshotArtifact) { d.Version++ },
		"dataset":        func(d *snapshotArtifact) { d.DatasetSHA256 = "" },
		"count":          func(d *snapshotArtifact) { d.Trades++ },
		"missing regime": func(d *snapshotArtifact) { d.Statistics.Recent = d.Statistics.Recent[1:] },
		"future regime": func(d *snapshotArtifact) {
			d.Statistics.Recent[0].ExitTime = d.LatestOutcomeAt.Add(time.Second).Format(time.RFC3339Nano)
		},
		"invalid exit":  func(d *snapshotArtifact) { d.Statistics.Recent[0].ExitTime = "invalid" },
		"invalid entry": func(d *snapshotArtifact) { d.Statistics.Recent[0].EntryTime = "" },
		"zero clock":    func(d *snapshotArtifact) { d.Statistics.Recent[0].EntryTime = time.Time{}.Format(time.RFC3339Nano) },
		"negative holding": func(d *snapshotArtifact) {
			d.Statistics.Recent[0].EntryTime = d.LatestOutcomeAt.Add(time.Second).Format(time.RFC3339Nano)
		},
		"blank ticker": func(d *snapshotArtifact) { d.Statistics.Recent[0].Ticker = " " },
	} {
		t.Run(name, func(t *testing.T) {
			var doc snapshotArtifact
			if err := json.Unmarshal(frozen.Artifact(), &doc); err != nil {
				t.Fatal(err)
			}
			change(&doc)
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if replay, err := ParseSnapshotForReplay(raw); err == nil || replay != nil {
				t.Fatal("invalid evidence acquired a replay implementation")
			}
		})
	}
	for _, raw := range [][]byte{nil, []byte("null"), append(frozen.Artifact(), '\n'), bytes.Repeat([]byte(" "), (8<<20)+1), []byte(`{"version":1,"version":1}`)} {
		if replay, err := ParseSnapshotForReplay(raw); err == nil || replay != nil {
			t.Fatal("invalid/noncanonical bytes accepted")
		}
	}
}

func TestSnapshotReplayPreservesFutureLabelAndNeutralGuards(t *testing.T) {
	a, _, f, at := snapshotModelFixture(t)
	frozen := mustModelSnapshot(t, a)
	replay := mustReplaySnapshot(t, frozen)
	if replay.Evaluate(f, frozen.Info().LatestOutcomeAt.Add(-time.Nanosecond)) != (Estimate{}) {
		t.Fatal("future training outcome affected historical inference")
	}
	invalid := f
	invalid.Vol = math.Inf(1)
	if replay.Evaluate(invalid, at) != (Estimate{}) || replay.Evaluate(f, time.Time{}) != (Estimate{}) {
		t.Fatal("invalid features or clock produced an estimate")
	}
	for _, state := range []string{"disabled", "rebuild", "empty"} {
		t.Run(state, func(t *testing.T) {
			b, _, _, _ := snapshotModelFixture(t)
			switch state {
			case "disabled":
				b.on = false
			case "rebuild":
				b.needsRebuild = true
			case "empty":
				b.Rebuild(nil)
			}
			s := mustModelSnapshot(t, b)
			decoded := mustReplaySnapshot(t, s)
			if decoded.Info() != s.Info() || decoded.Info().Usable || decoded.Evaluate(f, at) != (Estimate{}) {
				t.Fatal("replay bypassed neutral/rebuild guard")
			}
		})
	}
	var nilReplay *ReplaySnapshot
	if nilReplay.Evaluate(f, at) != (Estimate{}) || nilReplay.Info().Reason != "snapshot_absent" || nilReplay.Artifact() != nil || (&ReplaySnapshot{}).Evaluate(f, at) != (Estimate{}) {
		t.Fatal("absent replay is not neutral")
	}
}

func TestSnapshotReplayIsIndependentDuringConcurrentResearch(t *testing.T) {
	a, list, f, at := snapshotModelFixture(t)
	replay := mustReplaySnapshot(t, mustModelSnapshot(t, a))
	want := replay.Evaluate(f, at)
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			a.Rebuild(list)
		}
	}()
	for j := 0; j < 2; j++ {
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				if replay.Evaluate(f, at) != want {
					t.Error("retained inference drifted")
					return
				}
			}
		}()
	}
	wg.Wait()
}
