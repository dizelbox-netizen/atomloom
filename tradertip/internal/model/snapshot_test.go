package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func snapshotModelFixture(t *testing.T) (*Analyzer, []trades.Trade, Features, time.Time) {
	t.Helper()
	a, _ := NewAnalyzer("")
	list := make([]trades.Trade, 12)
	for i := range list {
		tr := mkWin("SBER")
		tr.ID = string(rune('a' + i))
		tr = syntheticOutcomeCash(tr)
		list[i] = tr
	}
	a.Rebuild(list)
	at, _ := time.Parse(time.RFC3339, "2026-09-03T13:00:00+03:00")
	return a, list, FeaturesFromTrade(list[0]), at
}

func mustModelSnapshot(t *testing.T, a *Analyzer) *InferenceSnapshot {
	t.Helper()
	s, err := a.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestInferenceSnapshotMatchesResearchAtExplicitTime(t *testing.T) {
	a, list, f, at := snapshotModelFixture(t)
	s := mustModelSnapshot(t, a)
	for _, now := range []time.Time{at, at.Add(6 * 24 * time.Hour), at.Add(90 * 24 * time.Hour)} {
		got := s.Evaluate(f, now)
		if got.Bias != a.BiasAt(f, now) || got.NetEdge != a.NetEdge(f) {
			t.Fatal("frozen estimate lost weights, decay or regime history", now, got)
		}
	}
	if s.Evaluate(f, at).Bias == s.Evaluate(f, at.Add(30*24*time.Hour)).Bias {
		t.Fatal("capturing parameters also froze market time")
	}
	info := s.Info()
	if !info.Usable || info.Trades != len(list) || info.DatasetSHA256 != a.Info(nil).Training.DatasetSHA256 {
		t.Fatal("snapshot provenance does not match the actual training dataset", info)
	}
}

func TestInferenceSnapshotCannotChangeAfterLearnOrRebuild(t *testing.T) {
	a, list, f, at := snapshotModelFixture(t)
	s := mustModelSnapshot(t, a)
	before, artifact, id := s.Evaluate(f, at), string(s.Artifact()), s.Info().ID
	f.Ind, f.Strats = append([]float64(nil), f.Ind...), append([]float64(nil), f.Strats...)
	loss := mkLoss("SBER")
	loss.ID = "new-loss"
	a.Learn(loss, FeaturesFromTrade(loss))
	a.Rebuild([]trades.Trade{loss})
	list[0].Ind[0], list[0].PnLPct = -1, -99
	if s.Evaluate(f, at) != before || string(s.Artifact()) != artifact || s.Info().ID != id {
		t.Fatal("research mutations reached the frozen model")
	}
	data := s.Artifact()
	data[0] = '!'
	if string(s.Artifact()) != artifact {
		t.Fatal("artifact bytes alias internal snapshot memory")
	}
	info := s.ResearchInfo(nil)
	info.Training.Excluded["caller"] = 999
	if s.ResearchInfo(nil).Training.Excluded["caller"] != 0 {
		t.Fatal("research metadata aliases the snapshot")
	}
}

func TestInferenceSnapshotIdentityIncludesHiddenRegimeInputs(t *testing.T) {
	a, _, _, _ := snapshotModelFixture(t)
	before := mustModelSnapshot(t, a).Info().ID
	changes := []func(){
		func() { a.net.B2 += .1 },
		func() { a.stats.trades[0].Regime = "боковик" },
		func() { a.stats.trades[0].ExitTime = "2026-09-03T12:01:00+03:00" },
		func() { a.stats.trades[0].ExitDistorted = true },
		func() { a.stats.trades[0].PnLPct++ },
		func() { a.stats.byTickClean["SBER"].LossSumPct-- },
		func() { a.on = false },
		func() { a.needsRebuild = true },
	}
	for i, change := range changes {
		change()
		next := mustModelSnapshot(t, a).Info().ID
		if next == before {
			t.Fatalf("inference dependency %d was omitted from snapshot identity", i)
		}
		before = next
	}
}

func TestInferenceSnapshotIdentityIsDeterministicAndOmitsPrivateResearchData(t *testing.T) {
	a, list, _, _ := snapshotModelFixture(t)
	s := mustModelSnapshot(t, a)
	digest := sha256.Sum256(s.Artifact())
	if s.Info().ID != hex.EncodeToString(digest[:]) {
		t.Fatal("snapshot identity does not bind exact artifact bytes")
	}
	b, _ := NewAnalyzer("")
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	b.Rebuild(list)
	if mustModelSnapshot(t, b).Info().ID != s.Info().ID {
		t.Fatal("same rebuilt dataset produced different snapshot identities")
	}
	a.path, a.persistenceError = "PRIVATE_CHECKPOINT_MARKER", "research diagnostic"
	if after := mustModelSnapshot(t, a); after.Info().ID != s.Info().ID || strings.Contains(string(after.Artifact()), "PRIVATE_CHECKPOINT_MARKER") {
		t.Fatal("persistence details affected or leaked into inference evidence")
	}
}

func TestInferenceSnapshotRejectsBusyAndInvalidSources(t *testing.T) {
	a, _, _, _ := snapshotModelFixture(t)
	a.mu.Lock()
	_, err := a.Snapshot()
	a.mu.Unlock()
	if !errors.Is(err, ErrSnapshotBusy) {
		t.Fatal("capture waited for or ignored active researcher", err)
	}
	a.stats.mu.Lock()
	_, err = a.Snapshot()
	a.stats.mu.Unlock()
	if !errors.Is(err, ErrSnapshotBusy) {
		t.Fatal("capture ignored busy statistics", err)
	}
	a.net.B2 = math.NaN()
	if _, err := a.Snapshot(); err == nil {
		t.Fatal("non-finite weights acquired a valid snapshot identity")
	}
	a.net.B2 = 0
	a.nTr++
	if _, err := a.Snapshot(); err == nil {
		t.Fatal("inconsistent sample count acquired a snapshot identity")
	}
}

func TestInferenceSnapshotRejectsFutureLabelsAndInvalidFeatures(t *testing.T) {
	a, _, f, at := snapshotModelFixture(t)
	s := mustModelSnapshot(t, a)
	if s.Evaluate(f, s.Info().LatestOutcomeAt.Add(-time.Nanosecond)) != (Estimate{}) {
		t.Fatal("historical prediction read labels unavailable at signal time")
	}
	if s.Evaluate(f, s.Info().LatestOutcomeAt) == (Estimate{}) {
		t.Fatal("available labels were excluded at the boundary")
	}
	f.Vol = math.Inf(1)
	if s.Evaluate(f, at) != (Estimate{}) {
		t.Fatal("invalid features produced a forecast")
	}
	if s.Evaluate(Features{}, time.Time{}) != (Estimate{}) || (*InferenceSnapshot)(nil).Evaluate(Features{}, at) != (Estimate{}) {
		t.Fatal("unknown model or clock produced a forecast")
	}
}

func TestInferenceSnapshotHoldsNeutralForUntrainedOrQuarantinedModel(t *testing.T) {
	a, _, f, at := snapshotModelFixture(t)
	a.needsRebuild = true
	s := mustModelSnapshot(t, a)
	if s.Info().Usable || s.Info().Reason != "rebuild_required" || s.Evaluate(f, at) != (Estimate{}) {
		t.Fatal("quarantined model affected inference")
	}
	zero, _ := NewAnalyzer("")
	if s := mustModelSnapshot(t, zero); s.Info().Usable || s.Evaluate(f, at) != (Estimate{}) {
		t.Fatal("random untrained weights affected inference")
	}
}

func TestInferenceSnapshotFieldContractRejectsUnknownFields(t *testing.T) {
	if err := classifiedSnapshotFields(reflect.TypeOf(Analyzer{}), analyzerSnapshotFields); err != nil {
		t.Fatal(err)
	}
	if err := classifiedSnapshotFields(reflect.TypeOf(struct{ Known, New int }{}), map[string]string{"Known": "inference"}); err == nil {
		t.Fatal("new field silently fell outside snapshot scope")
	}
}

func TestResearchNotificationNeverWaitsForTraining(t *testing.T) {
	a, _ := NewAnalyzer("")
	a.mu.Lock()
	for i := 0; i < 10000; i++ {
		a.RequestRebuild()
	}
	a.mu.Unlock()
	if len(a.rebuildRequests) != 1 {
		t.Fatal("notification did not coalesce a burst")
	}
	<-a.RebuildRequests()
	a.RequestRebuild()
	if len(a.rebuildRequests) != 1 {
		t.Fatal("notification channel could not be reused")
	}
}

func TestFrozenInferenceDoesNotContendWithConcurrentResearch(t *testing.T) {
	a, list, f, at := snapshotModelFixture(t)
	s := mustModelSnapshot(t, a)
	want := s.Evaluate(f, at)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			a.Rebuild(list)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			if s.Evaluate(f, at) != want {
				t.Error("frozen inference drifted during research")
				return
			}
		}
	}()
	wg.Wait()
}
