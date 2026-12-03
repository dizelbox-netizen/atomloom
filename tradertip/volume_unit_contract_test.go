package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// Reflection keeps exactly these regression inputs runnable on the frozen
// parent that did not yet have an explicit candle volume unit.
func volumeContractMark(c moex.Candle, unit string) moex.Candle {
	if f := reflect.ValueOf(&c).Elem().FieldByName("VolumeUnit"); f.IsValid() {
		f.SetString(unit)
	}
	return c
}

func TestVolumeContractLiquidityRefusesUnconvertedOrInvalid(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, mskZone)
	for _, tc := range []struct {
		unit   string
		volume int
	}{{"lots", 7}, {"unknown", 7}, {"", -1}, {"", (1 << 53) + 1}} {
		cs := []moex.Candle{volumeContractMark(moex.Candle{Begin: at, Close: 100, Volume: tc.volume}, tc.unit)}
		if pm, day := liquidityMetrics(cs); pm != 0 || day != 0 {
			t.Errorf("unusable volume became RUB: %+v pm=%v day=%v", tc, pm, day)
		}
	}
}

func TestVolumeContractLiquidityMoscowClock(t *testing.T) {
	at := time.Date(2020, 1, 2, 6, 0, 0, 0, mskZone)
	local := []moex.Candle{{Begin: at, Close: 100, Volume: 10}, {Begin: at.Add(time.Minute), Close: 100, Volume: 10}}
	utc := append([]moex.Candle(nil), local...)
	for i := range utc {
		utc[i].Begin = utc[i].Begin.UTC()
	}
	a, b := liquidityMetrics(local)
	c, d := liquidityMetrics(utc)
	if a != 1000 || b != 2000 || c != a || d != b {
		t.Fatal("same source instants changed RUB turnover across timezones", a, b, c, d)
	}
}

func TestVolumeContractQuoteRefusesBeforeProviderKeepsProtection(t *testing.T) {
	cs, ctx := quoteVWAPFixture()
	for i := range cs {
		cs[i] = volumeContractMark(cs[i], "lots")
	}
	probe := &regimeIntegrityProbe{}
	q := baseQuote(probe, Stock{Ticker: "TST"}, cs, 0, 0, 0, 0, nil, 0, nil, .01, strategy.MTFCandles{}, ctx)
	raw, err := json.Marshal(q)
	if err != nil || probe.calls != 0 || q.Price != 110 || q.Error != "" || q.Raw != strategy.Hold || q.TurnoverPM != 0 || q.DayTurnover != 0 || !strings.Contains(string(raw), "volumeDataIssue") {
		t.Fatal("lot volume reached provider or erased protective price", probe.calls, q, string(raw), err)
	}
	q.Signal, q.Raw, q.Score, q.StopLoss = strategy.Buy, strategy.Buy, 1, 111
	blocked, why := entrySessionBlocked(EngineConfig{}, &q, ctx.AsOf)
	if !blocked || why == "" {
		t.Fatal("copied BUY bypassed explicit volume failure", why)
	}
	acts := decide(EngineConfig{}, []Quote{q}, map[string]int{"TST": 10}, 10000, 11000, constLot(""), nil, ctx.AsOf, map[string]float64{"TST": 112}, nil, 1.001, nil, stopVetoCtx())
	if !hasStop(acts) {
		t.Fatal("volume refusal suppressed an existing protective exit", acts)
	}
}

func TestVolumeContractTurnoverCapCannotDisableItself(t *testing.T) {
	for _, value := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		q := Quote{Price: 100, DayTurnover: value}
		if blocked, why := entrySessionBlocked(EngineConfig{MaxOrderShare: .01}, &q, time.Now()); !blocked || why == "" {
			t.Errorf("enabled turnover cap bypassed by %v", value)
		}
	}
	q := Quote{Price: 100, DayTurnover: 10000}
	if blocked, why := entrySessionBlocked(EngineConfig{MaxOrderShare: .01}, &q, time.Now()); blocked {
		t.Fatal("known turnover refused", why)
	}
}

func TestVolumeContractCollectorCannotEraseLotUnits(t *testing.T) {
	now := time.Now()
	at := now.Truncate(time.Minute).Add(-350 * time.Minute)
	source := aiClosedSource{}
	for i := 0; i < 350; i++ {
		source.bars = append(source.bars, volumeContractMark(moex.Candle{Begin: at.Add(time.Duration(i) * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 7}, "lots"))
	}
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	complete := pollOnce(context.Background(), source, []Stock{{Ticker: "A"}}, ai, 1, 350, func() time.Time { return now })
	files := 0
	err := filepath.WalkDir(cfg.Storage.Path, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".txt") {
			files++
		}
		return err
	})
	if err != nil || complete || files != 0 {
		t.Fatal("unconverted lot volume entered durable raw/model flow", complete, files, err)
	}
}

func TestVolumeContractRawAggregationCannotMixUnits(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, mskZone)
	cs := []moex.Candle{volumeContractMark(moex.Candle{Begin: at, Open: 100, High: 100, Low: 100, Close: 100, Volume: 7}, "lots"), {Begin: at.Add(time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 10}}
	for _, got := range [][]moex.Candle{resampleRaw(cs, 5), resampleRawDaily(cs)} {
		if len(got) != 1 || got[0].Volume != 0 || reflect.ValueOf(got[0]).FieldByName("VolumeUnit").String() != "unknown" {
			t.Fatal("mixed raw units became shares", got)
		}
	}
	if got, err := resampleSimulationRaw(cs, 5); err == nil || got != nil {
		t.Fatal("strict raw aggregation accepted mixed volume units", got, err)
	}
}
