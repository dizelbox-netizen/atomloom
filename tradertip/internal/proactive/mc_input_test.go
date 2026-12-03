package proactive

import (
	"math"
	"reflect"
	"testing"
	"time"
	"tradertip/internal/moex"
)

func mcInputFixture() ([]moex.Candle, MCObservation) {
	at := time.Date(2026, 11, 10, 16, 0, 0, 0, msk)
	cs := make([]moex.Candle, 72)
	for i := range cs {
		price := 100 + float64(i%3)*.1
		cs[i] = moex.Candle{Begin: at.Add(time.Duration(i-72) * 5 * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 1000}
	}
	return cs, MCObservation{Ticker: "SBER", AsOf: at, ObservedAt: at, IntervalMinutes: 5}
}

func TestMCInputUsesReceiptTimeAndDoesNotInspectUnavailableValues(t *testing.T) {
	cs, obs := mcInputFixture()
	prefix := PrepareMC(cs, obs)
	if prefix.Issue != "" {
		t.Fatal(prefix.Issue)
	}
	for _, price := range []float64{1, 100000, math.NaN()} {
		rows := append([]moex.Candle(nil), cs...)
		rows = append(rows, moex.Candle{Begin: obs.ObservedAt.Add(-time.Minute), Close: price})
		later := obs
		later.AsOf = later.AsOf.Add(90 * time.Second)
		got := PrepareMC(rows, later)
		if got.Issue != "" || got.DataID != prefix.DataID || !reflect.DeepEqual(got.Increments, prefix.Increments) || got.IgnoredUnavailable != 1 {
			t.Fatal("forming values entered the completed sample", got.Issue)
		}
	}
}

func TestMCInputRejectsConflictsOrderAndInvalidClosedData(t *testing.T) {
	for _, kind := range []string{"conflict", "order", "nan", "zero", "volume", "missing time"} {
		cs, obs := mcInputFixture()
		switch kind {
		case "conflict":
			c := cs[10]
			c.Close++
			c.High++
			cs = append(cs[:11], append([]moex.Candle{c}, cs[11:]...)...)
		case "order":
			cs[10], cs[11] = cs[11], cs[10]
		case "nan":
			cs[10].Close = math.NaN()
		case "zero":
			cs[10].Close = 0
		case "volume":
			cs[10].Volume = -1
		case "missing time":
			cs[10].Begin = time.Time{}
		}
		if got := PrepareMC(cs, obs); got.Issue == "" {
			t.Fatal("invalid closed data accepted", kind)
		}
	}
}

func TestMCInputDuplicateDoesNotCreateObservationAndOwnsData(t *testing.T) {
	cs, obs := mcInputFixture()
	original := PrepareMC(cs, obs)
	duplicate := append([]moex.Candle(nil), cs[:11]...)
	duplicate = append(duplicate, cs[10])
	duplicate = append(duplicate, cs[11:]...)
	got := PrepareMC(duplicate, obs)
	if got.Issue != "" || got.DataID != original.DataID || len(got.Increments) != len(original.Increments) || got.Duplicates != 1 {
		t.Fatal("duplicate changed sample", got.Issue)
	}
	cs[0].Close = 999
	if got.Bars[0].Close == 999 || original.Bars[0].Close == 999 {
		t.Fatal("prepared input aliases source")
	}
}

func TestMCInputNeverBridgesMissingOrZeroVolumeBars(t *testing.T) {
	cs, obs := mcInputFixture()
	cs = append(cs[:10], cs[11:]...)
	cs[15].Volume = 0
	got := PrepareMC(cs, obs)
	if got.Issue != "" || got.SkippedTransitions != 3 || len(got.Increments) != 67 {
		t.Fatal("gaps/illiquid bars became normal steps", got.Issue, got.SkippedTransitions, len(got.Increments))
	}
	cs[len(cs)-1].Volume = 0
	if PrepareMC(cs, obs).Issue != "mc_closed_tail_stale_or_illiquid" {
		t.Fatal("illiquid latest bar approved")
	}
}

func TestMCInputRejectsUnknownClockExpiredReceiptAndInterval(t *testing.T) {
	for _, kind := range []string{"missing", "future", "expired", "interval", "daily", "stale"} {
		cs, obs := mcInputFixture()
		switch kind {
		case "missing":
			obs.ObservedAt = time.Time{}
		case "future":
			obs.ObservedAt = obs.AsOf.Add(time.Second)
		case "expired":
			obs.AsOf = obs.AsOf.Add(3 * time.Minute)
		case "interval":
			obs.IntervalMinutes = 7
		case "daily":
			obs.IntervalMinutes = 1440
		case "stale":
			obs.AsOf = obs.AsOf.Add(time.Hour)
			obs.ObservedAt = obs.AsOf
		}
		if PrepareMC(cs, obs).Issue == "" {
			t.Fatal("unavailable context accepted", kind)
		}
	}
}

func TestMCInputSeedDoesNotRerollWhenOnlyReceiptClockChanges(t *testing.T) {
	cs, obs := mcInputFixture()
	cfg := DefaultCfg()
	cfg.MCSim = 100
	cfg.MCScale = true
	a := EvaluateMC(cfg, PrepareMC(cs, obs), 100, .01, .02, true, 0)
	obs.AsOf = obs.AsOf.Add(time.Second)
	obs.ObservedAt = obs.ObservedAt.Add(time.Second)
	b := EvaluateMC(cfg, PrepareMC(cs, obs), 100, .01, .02, true, 0)
	if a.Status != "EVALUATED" || b.Status != "EVALUATED" || a.Seed != b.Seed || a.Result != b.Result || a.Scale != b.Scale {
		t.Fatal("same market data rerolled", a.Status, b.Status)
	}
	in := PrepareMC(cs, obs)
	in.Increments[0] = 2
	if EvaluateMC(cfg, in, 100, .01, .02, true, 0).Status != "NO_TRADE" {
		t.Fatal("changed increments retained somebody else's data ID")
	}
}
