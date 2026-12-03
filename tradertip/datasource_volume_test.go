package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/candlevolume"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
)

type sandboxVolumeFixture struct{ bars []moex.Candle }

func (s *sandboxVolumeFixture) Live() bool { return false }
func (s *sandboxVolumeFixture) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return s.bars, nil
}

func TestSandboxVolumeAdapterFeedsExistingAICollector(t *testing.T) {
	var _ CandleSource = (*candlevolume.Adapter)(nil)
	// pollOnce observes with the actual runtime clock. Supply a freshly closed
	// analysis bucket, rather than expecting a 2024 fixture to become current.
	at := time.Now().UTC().Truncate(5 * time.Minute).Add(-350 * time.Minute)
	source := &sandboxVolumeFixture{}
	for i := 0; i < 350; i++ {
		source.bars = append(source.bars, moex.Candle{Begin: at.Add(time.Duration(i) * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 5, VolumeUnit: moex.VolumeLots})
	}
	metaRaw, _ := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.AddDate(0, 0, 1)})
	meta, err := marketmeta.Declared(metaRaw, at.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	stored := 0
	adapted, err := candlevolume.NewSandbox(source, strings.Repeat("c", 64), []*marketmeta.Snapshot{meta}, func(_ context.Context, raw []byte) (string, error) {
		stored++
		var r candlevolume.Receipt
		if json.Unmarshal(raw, &r) != nil || r.Original[0].Volume != 5 || r.Original[0].VolumeUnit != moex.VolumeLots {
			t.Fatal("original tape not retained")
		}
		sum := sha256.Sum256(raw)
		return hex.EncodeToString(sum[:]), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	// The original source is intentionally rejected by the existing share gate.
	if pollOnce(context.Background(), source, []Stock{{Ticker: "A"}}, ai, 1, 350, time.Now) {
		t.Fatal("lots bypassed existing collector gate")
	}
	if !pollOnce(context.Background(), adapted, []Stock{{Ticker: "A"}}, ai, 1, 350, time.Now) {
		t.Fatal("recorded conversion did not reach actual collector")
	}
	recs := ai.Recommendations()
	if stored != 1 || len(recs) != 1 || recs[0].DataAvailableAt.IsZero() {
		t.Fatal("normalized observation unavailable", stored, recs)
	}
	// A later bad row must invalidate, rather than retain, the previous signal.
	source.bars[349].VolumeUnit = "unknown"
	if pollOnce(context.Background(), adapted, []Stock{{Ticker: "A"}}, ai, 1, 350, time.Now) {
		t.Fatal("late conversion failure admitted")
	}
	recs = ai.Recommendations()
	if stored != 2 || len(recs) != 1 || !recs[0].DataAvailableAt.IsZero() || recs[0].Action != "HOLD" {
		t.Fatal("conversion outage retained stale observation", stored, recs)
	}
}
