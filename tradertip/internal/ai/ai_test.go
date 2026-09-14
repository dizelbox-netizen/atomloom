package ai

import (
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSnapshotFeatures(t *testing.T) {
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	cs := make([]Candle, 80)
	for i := range cs {
		p := 100 + float64(i)*0.05
		cs[i] = Candle{Open: p, High: p * 1.01, Low: p * 0.99, Close: p * 1.002, Volume: float64(1000 + i*7), Begin: base.Add(time.Duration(i) * time.Minute)}
	}
	s := SnapshotFromCandles("SBER", cs, 1, 0.0005)
	if len(s.Features) != NumFeatures() {
		t.Fatalf("features = %d, want %d", len(s.Features), NumFeatures())
	}
	if s.Timestamp.Before(cs[len(cs)-1].Begin) {
		t.Fatalf("timestamp should follow candle begin: %v", s.Timestamp)
	}
	if s.Price <= 0 || s.Bid >= s.Ask {
		t.Fatalf("invalid snapshot: price=%v bid=%v ask=%v", s.Price, s.Bid, s.Ask)
	}
}

func TestStoreAppendDeduplicates(t *testing.T) {
	root := filepath.Join(t.TempDir(), "stockdata")
	st, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	mk := func(v float64, min int) Snapshot {
		f := make([]float64, NumFeatures())
		return Snapshot{Ticker: "SBER", Timestamp: ts.Add(time.Duration(min) * time.Minute), Price: v, Features: f}
	}
	if err := st.Append(mk(100, 0), mk(101, 1)); err != nil {
		t.Fatal(err)
	}
	if err := st.Append(mk(101, 1), mk(102, 2)); err != nil {
		t.Fatal(err)
	}
	items, err := st.Day(ts, "SBER")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("items=%d want 3", len(items))
	}
}

func TestStoreTailReturnsRecentAscending(t *testing.T) {
	root := filepath.Join(t.TempDir(), "stockdata")
	st, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	mk := func(v float64, min int) Snapshot {
		return Snapshot{Ticker: "SBER", Timestamp: ts.Add(time.Duration(min) * time.Minute), Price: v, Features: make([]float64, NumFeatures())}
	}
	if err := st.Append(mk(100, 0), mk(101, 1), mk(102, 2), mk(103, 3)); err != nil {
		t.Fatal(err)
	}
	got, err := st.Tail("SBER", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("tail=%d want 2", len(got))
	}
	if got[0].Timestamp.After(got[1].Timestamp) {
		t.Fatalf("tail должен быть в хронологическом порядке: %v -> %v", got[0].Timestamp, got[1].Timestamp)
	}
	if got[0].Price != 102 || got[1].Price != 103 {
		t.Fatalf("ожидали последние два снимка, got prices=%v,%v", got[0].Price, got[1].Price)
	}
}

func TestStoreSummaryCountsByTicker(t *testing.T) {
	root := filepath.Join(t.TempDir(), "stockdata")
	st, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		ticker string
		count  int
	}{{"SBER", 3}, {"GAZP", 2}} {
		for i := 0; i < tc.count; i++ {
			snap := Snapshot{Ticker: tc.ticker, Timestamp: base.Add(time.Duration(i) * time.Minute), Price: 100, Features: make([]float64, NumFeatures())}
			if i == 0 {
				snap.Labeled = true
			}
			if err := st.Append(snap); err != nil {
				t.Fatal(err)
			}
		}
	}
	sum, err := st.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 5 || sum.Labeled != 2 {
		t.Fatalf("summary total=%d labeled=%d, want 5/2", sum.Total, sum.Labeled)
	}
	if sum.ByTicker["SBER"].Snapshots != 3 || sum.ByTicker["GAZP"].Snapshots != 2 {
		t.Fatalf("per-ticker counts=%+v", sum.ByTicker)
	}
	if sum.ByTicker["SBER"].Last != base.Add(2*time.Minute).Format(time.RFC3339) {
		t.Fatalf("SBER last=%s", sum.ByTicker["SBER"].Last)
	}
}

func TestLabelSnapshotsHindsight(t *testing.T) {
	cfg := DefaultConfig()
	cfg.FutureWindow = 3
	cfg.ProfitThreshold = 0.005
	cfg.CommissionPerTrade = 0
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	snaps := []Snapshot{
		{Timestamp: base, Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(time.Minute), Price: 100, High: 110, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(2 * time.Minute), Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(3 * time.Minute), Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
	}
	out := LabelSnapshots(snaps, cfg, base.Add(10*time.Minute))
	if !out[0].Labeled || out[0].PositionSignal != "BUY" || out[0].ProfitPotential == nil || *out[0].ProfitPotential <= 0 {
		t.Fatalf("first snapshot not buy-labeled: %+v", out[0])
	}
	if out[len(out)-1].Labeled {
		t.Fatalf("last snapshot must stay unlabeled")
	}
	if out[0].LabelBuy == nil || *out[0].LabelBuy != 1 || out[0].LabelSell == nil || *out[0].LabelSell != 0 {
		t.Fatalf("invalid one-hot labels: %+v", out[0])
	}
}

func TestLSTMModelLearnsSeparablePatterns(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	cfg := DefaultConfig()
	cfg.FeatureWindow = 5
	cfg.Epochs = 30
	cfg.EarlyStopping = 20
	cfg.FutureWindow = 1
	cfg.CandleInterval = 1
	cfg.LearningRate = 0.05
	cfg.HiddenSize = 8
	cfg.DenseSize = 8
	var samples []Sample
	for i := 0; i < 45; i++ {
		label := i % 3
		X := make([][]float64, cfg.FeatureWindow)
		for j := range X {
			x := []float64{0, 0, rng.Float64()}
			switch label {
			case 0:
				x[0] = 1
			case 1:
				x[1] = 1
			default:
				x[2] = 1
			}
			X[j] = x
		}
		end := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Minute)
		samples = append(samples, Sample{
			Start: end.Add(-time.Duration(cfg.FeatureWindow) * time.Minute),
			End:   end,
			Y:     label, X: X, Weight: 1,
		})
	}
	m := NewLSTMModel(3, cfg.HiddenSize, cfg.DenseSize, 7)
	res := m.Train(samples, cfg, 7)
	if res.ValidAccuracy < 0.8 {
		t.Fatalf("model did not learn: %+v", res)
	}
}

func TestServiceObserveAndRecommend(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.FeatureWindow = 4
	cfg.FutureWindow = 2
	cfg.ProfitThreshold = 0.001
	svc, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	svc.model.TrainedAt = base
	for i := 0; i < cfg.FeatureWindow; i++ {
		p := 100 + float64(i)*0.2
		c := []Candle{{Open: p, High: p * 1.005, Low: p * 0.995, Close: p, Volume: 1000, Begin: base.Add(time.Duration(i) * time.Minute)}}
		if _, err := svc.ObserveBatch([]Snapshot{SnapshotFromCandles("SBER", c, 1, 0.0005)}, base.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	rec := svc.Recommend("SBER", base.Add(time.Duration(cfg.FeatureWindow)*time.Minute))
	if rec.Ticker != "SBER" || rec.Action == "" || rec.Confidence <= 0 {
		t.Fatalf("bad recommendation: %+v", rec)
	}
	items, err := svc.store.Day(base, "SBER")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != cfg.FeatureWindow {
		t.Fatalf("stored=%d want %d", len(items), cfg.FeatureWindow)
	}
}

func TestServiceLoadsTrainedModelAfterRestart(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.FeatureWindow = 4
	cfg.HiddenSize = 6
	cfg.DenseSize = 6
	first, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	trainedAt := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	first.model.TrainedAt = trainedAt
	first.model.AvgProfit[LabelBuy] = 0.012
	if err := first.model.Save(filepath.Join(root, "stockdata", "model_weights.json")); err != nil {
		t.Fatal(err)
	}
	second, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if second.model == nil {
		t.Fatal("обученная модель не восстановлена")
	}
	if !second.model.TrainedAt.Equal(trainedAt) {
		t.Fatalf("trained_at=%v, want %v", second.model.TrainedAt, trainedAt)
	}
	if second.model.AvgProfit[LabelBuy] != 0.012 {
		t.Fatalf("avg_profit=%v, want 0.012", second.model.AvgProfit[LabelBuy])
	}
}

func TestServiceRestoresRingsFromDisk(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.FeatureWindow = 3
	cfg.Tickers = []string{"SBER"}
	svc, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	for i := 0; i < cfg.FeatureWindow; i++ {
		p := 100 + float64(i)*0.2
		c := []Candle{{Open: p, High: p * 1.005, Low: p * 0.995, Close: p, Volume: 1000, Begin: base.Add(time.Duration(i) * time.Minute)}}
		if _, err := svc.Observe(SnapshotFromCandles("SBER", c, 1, 0.0005), base); err != nil {
			t.Fatal(err)
		}
	}
	// Новый экземпляр сервиса эмулирует перезапуск: он не имеет ring buffer в памяти.
	restored, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	restored.model.TrainedAt = base
	restored.RestoreRings(context.Background())
	if got := restored.Recommend("SBER", base.Add(time.Duration(cfg.FeatureWindow)*time.Minute)); got.Ticker == "" {
		t.Fatalf("после восстановления ring buffer рекомендация не рассчитана: %+v", got)
	}
}

func TestConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ai.json")
	cfg := DefaultConfig()
	cfg.ProfitThreshold = 0.004
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProfitThreshold != 0.004 || got.ModelType != "BiLSTM" {
		t.Fatalf("bad config: %+v", got)
	}
	_ = os.Remove(path)
	_ = context.Background()
}

func TestLabelSnapshotsWaitsForCandleClose(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CandleInterval = 1
	cfg.FutureWindow = 1
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	items := []Snapshot{
		{Timestamp: base, Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(time.Minute), Price: 110, High: 110, Low: 110, Features: make([]float64, NumFeatures())},
	}
	// Snapshot timestamp is the close time, so the horizon is unavailable only
	// strictly before base+1m.
	out := LabelSnapshots(items, cfg, base)
	if out[0].Labeled {
		t.Fatalf("future candle close not reached: %+v", out[0])
	}
	out = LabelSnapshots(items, cfg, base.Add(time.Minute))
	if !out[0].Labeled || out[0].PositionSignal != "BUY" {
		t.Fatalf("expected label exactly at candle close: %+v", out[0])
	}
}

func TestLabelSnapshotsDoesNotCrossDay(t *testing.T) {
	cfg := DefaultConfig()
	cfg.FeatureWindow = 2
	cfg.FutureWindow = 2
	cfg.ProfitThreshold = 0.001
	base := time.Date(2026, 9, 12, 18, 40, 0, 0, time.UTC)
	items := []Snapshot{
		{Timestamp: base, Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(time.Minute), Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.AddDate(0, 0, 1), Price: 120, High: 120, Low: 120, Features: make([]float64, NumFeatures())},
		{Timestamp: base.AddDate(0, 0, 1).Add(time.Minute), Price: 120, High: 120, Low: 120, Features: make([]float64, NumFeatures())},
	}
	out := LabelSnapshots(items, cfg, base.AddDate(0, 0, 1).Add(2*time.Minute))
	if out[0].Labeled {
		t.Fatalf("day boundary horizon must stay unlabeled: %+v", out[0])
	}
	if out[0].LabelBuy != nil || out[0].LabelSell != nil || out[0].LabelHold != nil {
		t.Fatalf("labels must be nil when horizon is incomplete: %+v", out[0])
	}
}

func TestUpdateFeedbackBuy(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.FutureWindow = 2
	cfg.CommissionPerTrade = 0.001
	svc, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	pnl := 0.0
	rec := Recommendation{
		ID: "SBER-test", Ticker: "SBER", Timestamp: base,
		WindowStart: base, WindowEnd: base, Action: "BUY",
		Confidence: 0.9, SignalPrice: 100, EvaluateAt: base.Add(2 * time.Minute),
		RealizedPnL: &pnl, Evaluated: false,
	}
	if err := svc.recs.Append(rec); err != nil {
		t.Fatal(err)
	}
	svc.rings["SBER"] = []Snapshot{{
		Timestamp: base.Add(2 * time.Minute), Price: 110,
		Features: make([]float64, NumFeatures()),
	}}
	got, err := svc.UpdateFeedback(base.Add(2 * time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got.Samples != 1 || got.WinRate != 1 {
		t.Fatalf("bad feedback metrics: %+v", got)
	}
	items, err := svc.recs.Range(base, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].RealizedPnL == nil || *items[0].RealizedPnL < 0.098 || *items[0].RealizedPnL > 0.099 {
		t.Fatalf("bad realized pnl: %+v", items)
	}
}

func TestLabelSnapshotsRequiresContinuousFuture(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CandleInterval = 1
	cfg.FutureWindow = 2
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	items := []Snapshot{
		{Timestamp: base, Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(time.Minute), Price: 110, High: 110, Low: 110, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(20 * time.Minute), Price: 120, High: 120, Low: 120, Features: make([]float64, NumFeatures())},
	}
	out := LabelSnapshots(items, cfg, base.Add(21*time.Minute))
	if out[0].Labeled {
		t.Fatalf("discontinuous future must not be labeled: %+v", out[0])
	}
	if out[0].LabelBuy != nil || out[0].LabelSell != nil || out[0].LabelHold != nil {
		t.Fatalf("labels must be cleared on gap: %+v", out[0])
	}
}

func TestRecStoreKeepsFirstSignal(t *testing.T) {
	root := t.TempDir()
	rs, err := NewRecStore(root)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	first := Recommendation{ID: "SBER-x", Ticker: "SBER", Timestamp: ts, Action: "BUY", SignalPrice: 100}
	if err := rs.Append(first); err != nil {
		t.Fatal(err)
	}
	duplicate := first
	duplicate.Timestamp = ts.Add(time.Minute)
	duplicate.SignalPrice = 999
	if err := rs.Append(duplicate); err != nil {
		t.Fatal(err)
	}
	items, err := rs.Range(ts, ts)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].SignalPrice != 100 {
		t.Fatalf("duplicate must not overwrite original signal: %+v", items)
	}
	evaluated := first
	pnl := 0.02
	evaluated.Evaluated = true
	evaluated.RealizedPnL = &pnl
	if err := rs.Append(evaluated); err != nil {
		t.Fatal(err)
	}
	items, err = rs.Range(ts, ts)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !items[0].Evaluated || items[0].RealizedPnL == nil || *items[0].RealizedPnL != 0.02 {
		t.Fatalf("feedback must update unevaluated recommendation: %+v", items)
	}
}

func TestRecommendRejectsDiscontinuousWindow(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.FeatureWindow = 3
	svc, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	svc.model.TrainedAt = base
	mk := func(min int, price float64) Snapshot {
		return Snapshot{
			Ticker: "SBER", Timestamp: base.Add(time.Duration(min) * time.Minute),
			Price: price, Features: make([]float64, NumFeatures()),
		}
	}
	svc.rings["SBER"] = []Snapshot{mk(0, 100), mk(1, 101), mk(30, 102)}
	if rec := svc.Recommend("SBER", base.Add(31*time.Minute)); rec.ID != "" {
		t.Fatalf("gap in window must suppress recommendation: %+v", rec)
	}
	svc.rings["SBER"] = []Snapshot{mk(0, 100), mk(1, 101), mk(2, 102)}
	if rec := svc.Recommend("SBER", base.Add(3*time.Minute)); rec.ID == "" {
		t.Fatal("continuous window must produce recommendation")
	}
}

func TestLabelSnapshotsIgnoresInvalidFutureOHLC(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CandleInterval = 1
	cfg.FutureWindow = 2
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	items := []Snapshot{
		{Timestamp: base, Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(time.Minute), Price: 110, High: 0, Low: 0},
		{Timestamp: base.Add(2 * time.Minute), Price: 120, High: 0, Low: 0},
	}
	out := LabelSnapshots(items, cfg, base.Add(3*time.Minute))
	if !out[0].Labeled || out[0].PositionSignal != "BUY" || out[0].ProfitPotential == nil || *out[0].ProfitPotential < 0.19 {
		t.Fatalf("zero high/low must fall back to close and label: %+v", out[0])
	}
}

func TestObserveBatchDeduplicatesRing(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.FeatureWindow = 3
	svc, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	mk := func(min int) Snapshot {
		return Snapshot{
			Ticker: "SBER", Timestamp: base.Add(time.Duration(min) * time.Minute),
			Price: float64(100 + min), Features: make([]float64, NumFeatures()),
		}
	}
	for cycle := 0; cycle < 2; cycle++ {
		if _, err := svc.ObserveBatch([]Snapshot{mk(0), mk(1), mk(2)}, base.Add(3*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(svc.rings["SBER"]); got != 3 {
		t.Fatalf("ring length after repeated batch = %d, want 3", got)
	}
	for i := 1; i < len(svc.rings["SBER"]); i++ {
		if !svc.rings["SBER"][i].Timestamp.After(svc.rings["SBER"][i-1].Timestamp) {
			t.Fatalf("ring is not strictly chronological: %+v", svc.rings["SBER"])
		}
	}
}

func TestDedupeSnapshotsPrefersLabeled(t *testing.T) {
	ts := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	unlabeled := Snapshot{Ticker: "SBER", Timestamp: ts, Price: 100}
	labeled := unlabeled
	labeled.Labeled = true
	got := dedupeSnapshots([]Snapshot{unlabeled, labeled, unlabeled})
	if len(got) != 1 || !got[0].Labeled {
		t.Fatalf("dedupe should keep labeled snapshot: %+v", got)
	}
}

func TestLabelSnapshotsAllowsDailyHorizon(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CandleInterval = 1440
	cfg.FutureWindow = 2
	base := time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)
	items := []Snapshot{
		{Timestamp: base, Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(24 * time.Hour), Price: 105, High: 105, Low: 105, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(48 * time.Hour), Price: 110, High: 110, Low: 110, Features: make([]float64, NumFeatures())},
	}
	out := LabelSnapshots(items, cfg, base.Add(72*time.Hour))
	if !out[0].Labeled || out[0].PositionSignal != "BUY" {
		t.Fatalf("daily horizon must be labeled: %+v", out[0])
	}
}

func TestRecommendAllowsDailyWindow(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.CandleInterval = 1440
	cfg.FeatureWindow = 3
	svc, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "stockdata/ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	svc.model.TrainedAt = base
	mk := func(day int) Snapshot {
		return Snapshot{
			Ticker: "SBER", Timestamp: base.AddDate(0, 0, day),
			Price: 100 + float64(day), Features: make([]float64, NumFeatures()),
		}
	}
	svc.rings["SBER"] = []Snapshot{mk(0), mk(1), mk(4)}
	if rec := svc.Recommend("SBER", base.AddDate(0, 0, 4)); rec.ID == "" {
		t.Fatal("daily window across weekend must produce recommendation")
	}
}

func TestRecommendationHorizonUsesSignalTime(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.CandleInterval = 1440
	cfg.FutureWindow = 30
	svc, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "stockdata/ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	svc.model.TrainedAt = base
	snaps := make([]Snapshot, cfg.FeatureWindow)
	for i := range snaps {
		snaps[i] = Snapshot{
			Ticker: "SBER", Timestamp: base.AddDate(0, 0, i),
			Price: 100, Features: make([]float64, NumFeatures()),
		}
	}
	svc.rings["SBER"] = snaps
	rec := svc.Recommend("SBER", base.AddDate(0, 0, 100))
	if !rec.Timestamp.Equal(base.AddDate(0, 0, int(cfg.FeatureWindow)-1)) {
		t.Fatalf("timestamp should use signal bar: %v", rec.Timestamp)
	}
	want := rec.WindowEnd.AddDate(0, 0, cfg.FutureWindow)
	if !rec.EvaluateAt.Equal(want) {
		t.Fatalf("evaluateAt should be signal + horizon: %v != %v", rec.EvaluateAt, want)
	}
}

func TestRecommendRejectsUntrainedModel(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.FeatureWindow = 2
	svc, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "stockdata/ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	svc.rings["SBER"] = []Snapshot{
		{Ticker: "SBER", Timestamp: base, Price: 100, Features: make([]float64, NumFeatures())},
		{Ticker: "SBER", Timestamp: base.Add(time.Minute), Price: 101, Features: make([]float64, NumFeatures())},
	}
	if rec := svc.Recommend("SBER", base.Add(2*time.Minute)); rec.ID != "" {
		t.Fatalf("untrained model must not emit recommendation: %+v", rec)
	}
	svc.model.TrainedAt = base
	if rec := svc.Recommend("SBER", base.Add(2*time.Minute)); rec.ID == "" {
		t.Fatal("trained model should emit recommendation when window is ready")
	}
}

func TestLabelSnapshotsRejectsEmptyFutureBar(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CandleInterval = 1
	cfg.FutureWindow = 2
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	items := []Snapshot{
		{Timestamp: base, Price: 100, High: 100, Low: 100, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(time.Minute), Price: 110, High: 110, Low: 110, Features: make([]float64, NumFeatures())},
		{Timestamp: base.Add(2 * time.Minute), Price: 0, High: 0, Low: 0, Features: make([]float64, NumFeatures())},
	}
	out := LabelSnapshots(items, cfg, base.Add(3*time.Minute))
	if out[0].Labeled {
		t.Fatalf("empty future bar must invalidate horizon: %+v", out[0])
	}
	if out[0].LabelBuy != nil || out[0].LabelSell != nil || out[0].LabelHold != nil {
		t.Fatalf("labels must be nil after invalid future bar: %+v", out[0])
	}
}

func TestLoadLSTMModelRejectsCorruptDimensions(t *testing.T) {
	m := NewLSTMModel(NumFeatures(), 4, 4, 1)
	m.Dense2W[0] = append(m.Dense2W[0], 0.1)
	path := filepath.Join(t.TempDir(), "model.json")
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLSTMModel(path); err == nil {
		t.Fatal("corrupt dense dimensions must be rejected")
	}
}

func TestFeedbackMetricsExcludesHold(t *testing.T) {
	pnl := 0.02
	recs := []Recommendation{
		{Action: "BUY", Evaluated: true, RealizedPnL: &pnl},
		{Action: "HOLD", Evaluated: true, RealizedPnL: &pnl},
	}
	got := feedbackMetrics(recs)
	if got.Samples != 1 || got.WinRate != 1 || got.AvgProfit != 0.02 {
		t.Fatalf("HOLD must not dilute actionable feedback: %+v", got)
	}
}

func TestChronologicalSplitUsesEmbargo(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CandleInterval = 1
	cfg.FutureWindow = 2
	cfg.FeatureWindow = 1
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	var samples []Sample
	for i := 0; i < 20; i++ {
		// End — момент сигнала; Start — начало окна признаков.
		end := base.Add(time.Duration(i) * time.Minute)
		samples = append(samples, Sample{
			Start: end.Add(-time.Duration(cfg.FeatureWindow) * time.Minute),
			End:   end,
			Y:     i % 3,
		})
	}
	train, valid := chronologicalSplit(samples, cfg)
	if len(train) == 0 || len(valid) == 0 {
		t.Fatal("split must produce both sets")
	}
	horizon := time.Duration(cfg.FutureWindow*cfg.CandleInterval) * time.Minute
	for _, s := range train {
		if s.End.Add(horizon).After(valid[0].Start) {
			t.Fatalf("train label overlaps validation window: end=%v valid_start=%v", s.End, valid[0].Start)
		}
	}
}

func TestEMAValueAppliesEachBarOnce(t *testing.T) {
	prices := []float64{100, 102, 104, 106, 108}
	got := EMAValue(prices, 3)
	seed := (100.0 + 102.0 + 104.0) / 3
	mult := 2.0 / 4.0
	seed = (106.0-seed)*mult + seed
	seed = (108.0-seed)*mult + seed
	if mathAbs(got-seed) > 1e-9 {
		t.Fatalf("EMA = %.12f, want %.12f", got, seed)
	}
}

func mathAbs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func TestLoadLSTMModelRejectsOldFeatureSchema(t *testing.T) {
	m := NewLSTMModel(NumFeatures(), 4, 4, 1)
	m.FeatureSchema = "old"
	path := filepath.Join(t.TempDir(), "model.json")
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLSTMModel(path); err == nil {
		t.Fatal("model with old feature schema must be rejected")
	}
}

func TestTrainAvgProfitUsesTrainOnly(t *testing.T) {
	cfg := DefaultConfig()
	cfg.FeatureWindow = 2
	cfg.FutureWindow = 1
	cfg.CandleInterval = 1
	cfg.Epochs = 1
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	var samples []Sample
	for i := 0; i < 10; i++ {
		end := base.Add(time.Duration(i) * time.Minute)
		X := make([][]float64, cfg.FeatureWindow)
		for j := range X {
			X[j] = []float64{0, 0, 0}
		}
		profit := 0.01
		// Последний валидационный пример имеет аномально большой profit.
		if i == 9 {
			profit = 100
		}
		samples = append(samples, Sample{
			Start:  end.Add(-time.Duration(cfg.FeatureWindow) * time.Minute),
			End:    end,
			X:      X,
			Y:      int(LabelBuy),
			Profit: profit,
		})
	}
	m := NewLSTMModel(3, 2, 2, 1)
	res := m.Train(samples, cfg, 1)
	if res.TrainSamples == 0 || m.AvgProfit[LabelBuy] > 0.02 {
		t.Fatalf("AvgProfit leaked validation: metrics=%+v avg=%v", res, m.AvgProfit)
	}
}

func TestHoldRecommendationHasZeroExpectedProfit(t *testing.T) {
	root := t.TempDir()
	cfg := DefaultConfig()
	cfg.FeatureWindow = 2
	svc, err := NewService(filepath.Join(root, "stockdata"), filepath.Join(root, "stockdata/ai.json"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	svc.model.TrainedAt = base
	svc.model.AvgProfit = [3]float64{0.01, 0.02, 0.99}
	svc.rings["SBER"] = []Snapshot{
		{Ticker: "SBER", Timestamp: base, Price: 100, Features: make([]float64, NumFeatures())},
		{Ticker: "SBER", Timestamp: base.Add(time.Minute), Price: 100.1, Features: make([]float64, NumFeatures())},
	}
	rec := svc.Recommend("SBER", base.Add(2*time.Minute))
	if rec.Action != "HOLD" {
		t.Skipf("model produced actionable recommendation; hold expectation not applicable")
	}
	if rec.ExpectedProfit != 0 {
		t.Fatalf("HOLD expected profit = %v, want 0", rec.ExpectedProfit)
	}
}

// TestTrainingLogOldFormat — чтение старого 10-колоночного журнала без class_*.
func TestTrainingLogOldFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "training_log.csv")
	hdr := "finished_at,epoch,train_loss,train_accuracy,val_loss,val_accuracy,val_f1_buy,val_f1_sell,val_f1_hold,samples\n"
	row := "2026-09-12T15:31:07Z,8,0.5,0.70,0.76,0.56,0.0,0.72,0.0,20000\n"
	if err := os.WriteFile(path, []byte(hdr+row), 0o644); err != nil {
		t.Fatal(err)
	}
	got := readTrainingLog(path, 10)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	m := got[0]
	if m.Epoch != 8 || m.Samples != 20000 || !m.FinishedAt.Equal(time.Date(2026, 9, 12, 15, 31, 7, 0, time.UTC)) {
		t.Fatalf("недостаточно разобраны поля: %+v", m)
	}
	if m.ClassBuy != 0 || m.ClassSell != 0 || m.ClassHold != 0 || m.TrainSamples != 0 {
		t.Fatalf("старые строки должны давать нули классов: %+v", m)
	}
}

// TestTrainingLogNewFormat — чтение 13-колоночного журнала с составом классов.
func TestTrainingLogNewFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "training_log.csv")
	hdr := "finished_at,epoch,train_loss,train_accuracy,val_loss,val_accuracy,val_f1_buy,val_f1_sell,val_f1_hold,samples,class_buy,class_sell,class_hold\n"
	row := "2026-09-13T08:49:07Z,3,0.45,0.84,1.23,0.56,0.12,0.10,0.72,1200,80,40,1080\n"
	if err := os.WriteFile(path, []byte(hdr+row), 0o644); err != nil {
		t.Fatal(err)
	}
	got := readTrainingLog(path, 10)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	m := got[0]
	if m.ClassBuy != 80 || m.ClassSell != 40 || m.ClassHold != 1080 {
		t.Fatalf("классы разобраны неверно: %+v", m)
	}
	if m.TrainSamples != 0 || m.ValidSamples != 0 {
		t.Fatalf("train/valid не пишутся в журнал и должны быть 0: %+v", m)
	}
	if m.Epoch != 3 || m.Samples != 1200 {
		t.Fatalf("поля неверны: %+v", m)
	}
}

// TestAppendTrainingLogHeaderCompatibility — к старому журналу дописываем строку
// старого формата, к новому — нового; разбор в обоих случаях валиден.
func TestAppendTrainingLogHeaderCompatibility(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.csv")
	if err := os.WriteFile(old, []byte("finished_at,epoch,train_loss,train_accuracy,val_loss,val_accuracy,val_f1_buy,val_f1_sell,val_f1_hold,samples\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := TrainMetrics{Samples: 5, ClassBuy: 1, ClassSell: 2, ClassHold: 3, FinishedAt: time.Now().UTC()}
	if err := appendTrainingLog(old, m); err != nil {
		t.Fatal(err)
	}
	got := readTrainingLog(old, 10)
	if len(got) != 1 || got[0].Samples != 5 || got[0].Epoch != 0 {
		t.Fatalf("старый формат: %+v", got)
	}

	neu := filepath.Join(dir, "new.csv")
	if err := appendTrainingLog(neu, m); err != nil {
		t.Fatal(err)
	}
	got = readTrainingLog(neu, 10)
	if len(got) != 1 || got[0].ClassBuy != 1 || got[0].ClassSell != 2 || got[0].ClassHold != 3 {
		t.Fatalf("новый формат: %+v", got)
	}
}
