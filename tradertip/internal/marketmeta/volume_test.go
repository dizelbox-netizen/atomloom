package marketmeta

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func volumeFixture() []moex.Candle {
	return []moex.Candle{{Begin: fixtureTime, Open: 100, High: 102, Low: 99, Close: 101, Volume: 5, VolumeUnit: moex.VolumeLots},
		{Begin: fixtureTime.Add(time.Minute), Open: 101, High: 103, Low: 100, Close: 102, Volume: 7, VolumeUnit: moex.VolumeLots}}
}

func TestCausalVolumeHandConversionAcrossDeclaredLotChange(t *testing.T) {
	bars := volumeFixture()
	original := append([]moex.Candle(nil), bars...)
	a := declaredFixture(t, func(d *Declaration) { d.EffectiveUntil = fixtureTime.Add(time.Minute) })
	b := declaredFixture(t, func(d *Declaration) { d.EffectiveFrom = fixtureTime.Add(time.Minute); d.Lot = 100 })
	got, audit, err := NormalizeVolumes("A", 1, bars, []*Snapshot{a, b})
	if err != nil || len(got) != 2 || got[0].Volume != 50 || got[1].Volume != 700 || got[0].VolumeUnit != moex.VolumeShares ||
		audit.ConvertedRows != 2 || len(audit.Segments) != 2 || audit.Segments[0].MetadataID != a.Info().ID || audit.Segments[1].MetadataID != b.Info().ID {
		t.Fatal("hand-calculated 5*10=50 and7*100=700 differ", got, audit, err)
	}
	if !reflect.DeepEqual(bars, original) || audit.SourceIndependentlyAttested || audit.HistoricalValidityVerified || audit.EconomicsValidated || audit.ExecutionAuthorized || audit.LiveAuthorized {
		t.Fatal("input changed or authority invented", audit)
	}
	again, same, err := NormalizeVolumes("A", 1, bars, []*Snapshot{b, a})
	if err != nil || !reflect.DeepEqual(got, again) || !reflect.DeepEqual(audit, same) {
		t.Fatal("snapshot order changed conversion", same, err)
	}
}

func TestCausalVolumeRejectsCurrentFutureGapAndAmbiguity(t *testing.T) {
	current, err := Current(referenceFixture, "A", fixtureTime.Add(-time.Hour), fixtureTime.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	base := declaredFixture(t, nil)
	for _, tc := range []struct {
		name string
		meta []*Snapshot
	}{
		{"missing", nil}, {"nil", []*Snapshot{nil}}, {"current", []*Snapshot{current}},
		{"future", []*Snapshot{declaredFixture(t, func(d *Declaration) { d.KnownAt = fixtureTime.Add(time.Second) })}},
		{"gap", []*Snapshot{declaredFixture(t, func(d *Declaration) { d.EffectiveFrom = fixtureTime.Add(time.Minute) })}},
		{"straddles", []*Snapshot{declaredFixture(t, func(d *Declaration) { d.EffectiveUntil = fixtureTime.Add(30 * time.Second) })}},
		{"duplicate", []*Snapshot{base, base}},
		{"different-lots-overlap", []*Snapshot{base, declaredFixture(t, func(d *Declaration) { d.Lot = 100 })}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, audit, err := NormalizeVolumes("A", 1, volumeFixture(), tc.meta)
			if err == nil || got != nil || audit.Schema != "" {
				t.Fatal("uncovered/ambiguous lot conversion accepted", got, audit, err)
			}
		})
	}
}

func TestCausalVolumeFailureReturnsNoPartialResult(t *testing.T) {
	snapshot := declaredFixture(t, func(d *Declaration) { d.EffectiveUntil = fixtureTime.Add(time.Minute) })
	bars := volumeFixture()
	got, audit, err := NormalizeVolumes("A", 1, bars, []*Snapshot{snapshot})
	failure, ok := err.(*VolumeNormalizationError)
	if !ok || failure.Row != 1 || got != nil || audit.Schema != "" || bars[0].Volume != 5 {
		t.Fatal("partial conversion leaked after later failure", got, audit, err)
	}
}

func TestCausalVolumeRejectsInvalidObservationsAndOverflow(t *testing.T) {
	changes := []func([]moex.Candle){
		func(b []moex.Candle) { b[0].VolumeUnit = "unknown" },
		func(b []moex.Candle) { b[0].Volume = -1 },
		func(b []moex.Candle) { b[0].Volume = int(^uint(0) >> 1) },
		func(b []moex.Candle) { b[0].Volume = (1<<53)/10 + 1 },
		func(b []moex.Candle) { b[0].Open = math.NaN() },
		func(b []moex.Candle) { b[0].High = math.Inf(1) },
		func(b []moex.Candle) { b[0].Low = 102 },
		func(b []moex.Candle) { b[0].Begin = time.Time{} },
		func(b []moex.Candle) { b[0].Begin = b[0].Begin.Add(time.Second) },
		func(b []moex.Candle) { b[1].Begin = b[0].Begin },
	}
	for index, change := range changes {
		b := volumeFixture()
		change(b)
		if got, _, err := NormalizeVolumes("A", 1, b, []*Snapshot{declaredFixture(t, nil)}); err == nil || got != nil {
			t.Fatal("invalid row became normalized data", index, got)
		}
	}
	if got, _, err := NormalizeVolumes("OTHER", 1, volumeFixture(), []*Snapshot{declaredFixture(t, nil)}); err == nil || got != nil {
		t.Fatal("foreign metadata accepted", got)
	}
}

func TestCausalVolumeSharePassthroughAndZeroNeedNoInventedLot(t *testing.T) {
	b := volumeFixture()
	for i := range b {
		b[i].VolumeUnit = moex.VolumeShares
	}
	b[0].Volume = 0
	got, audit, err := NormalizeVolumes("A", 1, b, nil)
	if err != nil || got[0].Volume != 0 || got[1].Volume != 7 || audit.ConvertedRows != 0 || len(audit.Segments) != 1 || audit.Segments[0].MetadataID != "" {
		t.Fatal("declared shares multiplied again", got, audit, err)
	}
	b[0].VolumeUnit = moex.VolumeLots
	if got, _, err = NormalizeVolumes("A", 1, b, nil); err == nil || got != nil {
		t.Fatal("zero lot volume silently bypassed metadata", got)
	}
}

func TestCausalVolumeReceiptStableAcrossTimezonesAndBoundToInputs(t *testing.T) {
	b := volumeFixture()
	meta := []*Snapshot{declaredFixture(t, nil)}
	_, first, err := NormalizeVolumes("A", 1, b, meta)
	if err != nil {
		t.Fatal(err)
	}
	for i := range b {
		b[i].Begin = b[i].Begin.In(time.FixedZone("MSK", 3*3600))
	}
	_, second, err := NormalizeVolumes("A", 1, b, meta)
	a, _ := json.Marshal(first)
	c, _ := json.Marshal(second)
	if err != nil || string(a) != string(c) {
		t.Fatal("time display changed exact conversion receipt", string(a), string(c), err)
	}
	b[0].Volume++
	_, changed, err := NormalizeVolumes("A", 1, b, meta)
	if err != nil || changed.InputID == first.InputID || changed.OutputID == first.OutputID {
		t.Fatal("receipt did not bind volume", changed, err)
	}
}
