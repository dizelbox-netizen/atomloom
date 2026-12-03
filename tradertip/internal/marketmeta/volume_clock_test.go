package marketmeta

import (
	"testing"
	"time"

	"tradertip/internal/moex"
)

func TestCausalVolumeUTCClockBounds(t *testing.T) {
	// A local year can be valid while the same instant is outside the UTC
	// serialization contract. No nil JSON hash may become a valid receipt.
	for _, at := range []time.Time{
		time.Date(1, 1, 1, 0, 0, 0, 0, time.FixedZone("PLUS3", 3*3600)),
		time.Date(9999, 12, 31, 23, 0, 0, 0, time.FixedZone("MINUS12", -12*3600)),
	} {
		b := volumeFixture()[0]
		b.Begin, b.VolumeUnit = at, moex.VolumeShares
		got, audit, err := NormalizeVolumes("A", 1, []moex.Candle{b}, nil)
		if err == nil || got != nil || audit.Schema != "" {
			t.Errorf("out-of-contract UTC instant became a receipt: local=%v UTC=%v got=%v audit=%+v err=%v", at, at.UTC(), got, audit, err)
		}
	}
}
