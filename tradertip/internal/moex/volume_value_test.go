package moex

import (
	"strconv"
	"testing"
)

func TestVolumeScalarBoundaryMatchesCandleContract(t *testing.T) {
	values := []int{-1, 0, 1, 12345}
	if strconv.IntSize == 64 {
		boundary := int64(1 << 53)
		values = append(values, int(boundary-1), int(boundary), int(boundary+1))
	}
	for _, volume := range values {
		want := volume >= 0 && uint64(volume) <= 1<<53
		issue := ShareVolumeIssue([]Candle{{Volume: volume}})
		if ValidShareVolume(volume) != want || (issue == "") != want {
			t.Fatal("scalar/candle count contracts diverged", volume, issue)
		}
	}
	if ShareVolumeIssue([]Candle{{Volume: 1, VolumeUnit: VolumeUnknown}}) != "candle_volume_unit_not_shares" {
		t.Fatal("valid scalar inferred unknown units")
	}
}
