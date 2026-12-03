package aistrat

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func observationFixture() BarRecord {
	at := time.Date(2018, 1, 10, 10, 5, 0, 123, time.UTC)
	prior := Bar{Time: at.Add(-5 * time.Minute), Close: 100, Volume: 100}
	r := mkBar(at, 102)
	r.Bar.Open = 101
	r.Bar.High = 103
	r.Bar.Low = 100
	r.Bar.Volume = 150
	r.Observation = observationContext(&prior)
	r.Observation.IntervalMinutes = r.Bar.DurationMinutes
	return r
}

func TestObservationHandComputedReturnsAndVolume(t *testing.T) {
	r := observationFixture()
	x, err := BuildFeaturesChecked(Config{}, r)
	if err != nil {
		t.Fatal(err)
	}
	offset := indicatorCount()
	want := []float64{101. / 102, 103. / 102, 100. / 102, 102, 1.5, .03, .02, .01, .5}
	for i, v := range want {
		if math.Abs(x[offset+i]-v) > 1e-14 {
			t.Fatal("hand calculation mismatch", i, x[offset+i], v)
		}
	}
	foreign := mkBar(r.Bar.Time.Add(time.Hour), 1000)
	if !reflect.DeepEqual(x, BuildFeatures(Config{}, r, &foreign)) {
		t.Fatal("external prediction cache overrode the dense context")
	}
}

func TestObservationRejectsMissingFutureAndNonfiniteInputs(t *testing.T) {
	for _, mutate := range []func(*BarRecord){
		func(r *BarRecord) { r.Observation = ObservationContext{} }, func(r *BarRecord) { r.Observation.PreviousTime = r.Bar.Time },
		func(r *BarRecord) { r.Observation.PreviousClose = math.NaN() }, func(r *BarRecord) { r.Observation.PreviousVolume = -1 },
		func(r *BarRecord) { r.Ind = r.Ind[:1] }, func(r *BarRecord) { r.Bar.Close = r.Bar.High + 1 }, func(r *BarRecord) { r.Ind[0] = math.Inf(1) },
	} {
		r := observationFixture()
		mutate(&r)
		if _, err := BuildFeaturesChecked(Config{}, r); err == nil {
			t.Fatal("invalid feature evidence accepted")
		}
	}
	first := mkBar(time.Date(2018, 1, 10, 10, 0, 0, 0, time.UTC), 100)
	x, err := BuildFeaturesChecked(Config{}, first)
	if err != nil || x[indicatorCount()+4] != 0 {
		t.Fatal("missing prior volume manufactured a denominator", err)
	}
}

func TestObservationExactRoundTripIncludingNanosecondsAndStrategies(t *testing.T) {
	r := observationFixture()
	r.Ind[0] = 1.123456789123
	r.Strats = []StrategyOut{{Name: "custom", Signal: "Buy", Score: .123456789123, Fired: true}}
	r.CtxRets[2] = .112233445566
	decoded, ok := decodeLine(r.Ticker, encodeLine(r))
	if !ok {
		t.Fatal("new row cannot be decoded")
	}
	cfg := Config{StrategyNames: []string{"custom"}}
	a, _ := BuildFeaturesChecked(cfg, r)
	b, err := BuildFeaturesChecked(cfg, decoded)
	if err != nil || !reflect.DeepEqual(a, b) || !r.Bar.Time.Equal(decoded.Bar.Time) {
		t.Fatal("precision lost across persistence", err)
	}
	// A malformed or unknown extension must not be interpreted as old evidence.
	for _, line := range []string{strings.Replace(encodeLine(r), `"hasPrevious":true`, `"hasPrevious":true,"hasPrevious":true`, 1), strings.Replace(encodeLine(r), DenseFeatureSchema, "future_schema", 1)} {
		if _, ok := decodeLine(r.Ticker, line); ok {
			t.Fatal("ambiguous observation extension accepted")
		}
	}
}

func TestObservationLegacyRowsAreReadableButNotAdmitted(t *testing.T) {
	r := observationFixture()
	r.Observation = ObservationContext{}
	decoded, ok := decodeLine(r.Ticker, encodeLine(r))
	if !ok {
		t.Fatal("legacy history became unreadable")
	}
	if _, err := BuildFeaturesChecked(Config{}, decoded); err == nil {
		t.Fatal("legacy row silently acquired dense provenance")
	}
	m := NewTradingModel(DefaultConfig().Model, FeatureDim(Config{}))
	if err := m.train([]LabeledBar{{BarRecord: decoded, Target: TargetBuy}}, true); err == nil {
		t.Fatal("legacy dataset trained current weights")
	}
}

func TestObservationLegacyWeightsAndSnapshotsKeepTheirIdentity(t *testing.T) {
	cfg := DefaultConfig()
	m := NewTradingModel(cfg.Model, FeatureDim(cfg))
	m.SetStrategyNames(cfg.StrategyNames)
	saved := savedModel{Cfg: cfg.Model, NFeatures: FeatureDim(cfg), Trained: true, BuyTrees: []*gbNode{{Leaf: 5}}, SellTrees: []*gbNode{{Leaf: -5}}, CalibT: 1}
	raw, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "old.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.LoadModel(path); err != nil {
		t.Fatal(err)
	}
	if pred, why := m.PredictObservation(cfg, observationFixture()); pred.Action != "HOLD" || why != "classifier_feature_schema_incompatible" {
		t.Fatal("legacy weights interpreted new feature semantics", pred, why)
	}
	old := modelCoreArtifact{Schema: "ai-gbm-core-v1", Scope: "classifier_core_only", FeatureHistory: "sparse_labeled_previous_bar_v1", StrategyNames: cfg.StrategyNames, Model: saved}
	raw, err = json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := ParseModelSnapshot(raw)
	if err != nil || !reflect.DeepEqual(snapshot.Artifact(), raw) || snapshot.Info().CausalFeatureReady || snapshot.Info().FeatureSchema != LegacyFeatureSchema {
		t.Fatal("legacy snapshot upgraded or lost", err)
	}
}

func TestObservationCurrentModelPredictsIdenticallyAfterReload(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Model.Trees = 3
	cfg.Model.Depth = 1
	m := NewTradingModel(cfg.Model, FeatureDim(cfg))
	m.SetStrategyNames(cfg.StrategyNames)
	rows := makeSyntheticVal(60)
	if err := m.train(rows, true); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "current.json")
	if err := m.SaveModel(path); err != nil {
		t.Fatal(err)
	}
	n := NewTradingModel(cfg.Model, FeatureDim(cfg))
	n.SetStrategyNames(cfg.StrategyNames)
	if err := n.LoadModel(path); err != nil {
		t.Fatal(err)
	}
	p, why := m.PredictObservation(cfg, observationFixture())
	q, issue := n.PredictObservation(cfg, observationFixture())
	if why != "" || issue != "" || p != q {
		t.Fatal("model reload changed observation predictions", why, issue)
	}
	if !reflect.DeepEqual(n.strategyNames(), cfg.StrategyNames) {
		t.Fatal("saved model lost feature order")
	}
	other := cfg
	other.StrategyNames = append([]string(nil), cfg.StrategyNames...)
	other.StrategyNames[0] = "different"
	if prediction, reason := n.PredictObservation(other, observationFixture()); prediction.Action != "HOLD" || reason != "classifier_feature_order_incompatible" {
		t.Fatal("configured feature order mismatch was ignored")
	}
}

func TestObservationChangingFeatureOrderInvalidatesExistingWeights(t *testing.T) {
	m := coreFixture()
	m.SetStrategyNames([]string{"changed"})
	if m.Trained() {
		t.Fatal("weights remained trained after feature-order change")
	}
}

func TestObservationSplitRequiresMatureNonoverlappingTargets(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Model.ValDays = 1
	s := &AIStrategy{cfg: cfg}
	asOf := time.Date(2018, 1, 12, 18, 0, 0, 0, mskZone)
	cut := time.Date(2018, 1, 11, 0, 0, 0, 0, mskZone)
	row := func(at, known time.Time) LabeledBar {
		return LabeledBar{BarRecord: mkBar(at, 100), Target: TargetBuy, LabelKnownAt: known}
	}
	rows := []LabeledBar{row(cut.Add(-time.Hour), cut), row(cut.Add(time.Hour), asOf), row(cut.Add(-time.Minute), cut.Add(time.Minute)), row(cut.Add(time.Hour), asOf.Add(time.Minute)), row(cut.Add(-time.Hour), time.Time{})}
	train, val := s.splitVal(rows, asOf)
	if len(train) != 1 || len(val) != 1 {
		t.Fatal("maturity/purge rules failed", len(train), len(val))
	}
}

func TestObservationDatasetMetadataAndStrictLabelParsing(t *testing.T) {
	r := observationFixture()
	lb := LabeledBar{BarRecord: r, Target: TargetHold, NoBuy: true, LabelKnownAt: r.Bar.Time.Add(time.Hour)}
	got, ok := decodeDatasetLine(r.Ticker, encodeDatasetLine(lb))
	if !ok || !got.NoBuy || !got.LabelKnownAt.Equal(lb.LabelKnownAt) {
		t.Fatal("label metadata lost")
	}
	for _, line := range []string{strings.TrimSpace(encodeLine(r)) + "\t0.9", strings.Replace(encodeDatasetLine(lb), `"noBuy":true`, `"noBuy":true,"noBuy":false`, 1), strings.Replace(encodeDatasetLine(lb), `"noBuy":true`, `"noBuy":true,"authorize":true`, 1)} {
		if _, ok := decodeDatasetLine(r.Ticker, line); ok {
			t.Fatal("invalid label accepted")
		}
	}
}

func TestObservationBatchLabelAvailabilityIncludesSelectionEndpoint(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AnalysisIntervalMin = 1
	a := NewDayAnalyzer(cfg, nil, nil)
	var recs []BarRecord
	for i, b := range denseRegressionBars()[:25] {
		b.Open, b.High, b.Low, b.Close = 100, 100.01, 99.99, 100
		r := mkBar(b.Time, 100)
		r.Bar = b
		if i > 0 {
			r.Observation = observationContext(&recs[i-1].Bar)
		}
		recs = append(recs, r)
	}
	rows := a.TrainingBars(recs)
	if len(rows) == 0 {
		t.Fatal("fixture produced no NO_BUY labels")
	}
	want := recs[len(recs)-1].Bar.Time.Add(time.Minute)
	for _, r := range rows {
		if !r.LabelKnownAt.Equal(want) {
			t.Fatal("selection endpoint missing from label availability")
		}
	}
}

func TestObservationFutureSuffixCannotChangeEarlierDenseFeatures(t *testing.T) {
	s, recs := regressionRecords(t)
	bars := denseRegressionBars()
	prefix := s.AnalyzeBars("A", bars[:140])
	if len(prefix) == 0 {
		t.Fatal("no prefix observations")
	}
	index := map[time.Time]BarRecord{}
	for _, r := range recs {
		index[r.Bar.Time] = r
	}
	for _, r := range prefix {
		a, err := BuildFeaturesChecked(s.cfg, r)
		b, other := BuildFeaturesChecked(s.cfg, index[r.Bar.Time])
		if err != nil || other != nil || !reflect.DeepEqual(a, b) {
			t.Fatal("future suffix changed an earlier observation", err, other)
		}
	}
}

func TestObservationCurrentPollingDoesNotReplaceDensePredecessor(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.AnalysisIntervalMin = 1
	s := NewAIStrategy(cfg, nil)
	s.mdl.buyTrees = []*gbNode{{Leaf: 5}}
	s.mdl.sellTrees = []*gbNode{{Leaf: -5}}
	s.mdl.trained = true
	bars := denseRegressionBars()
	at := bars[len(bars)-1].Time.Add(time.Minute)
	one := s.ProcessCandlesAt("A", bars, 1, at)
	two := s.ProcessCandlesAt("A", bars, 1, at)
	if one == nil || two == nil || one.Action != two.Action || one.Probs != two.Probs || one.VetoReason != two.VetoReason {
		t.Fatal("repeat poll changed the same observation")
	}
}
