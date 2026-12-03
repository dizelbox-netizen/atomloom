package moex

import (
	"reflect"
	"testing"
	"time"
)

func TestVolumeContractResamplingPreservesUnits(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, mixed := range []bool{false, true} {
		cs := []Candle{{Begin: at, Close: 100, High: 100, Low: 100, Volume: 7}, {Begin: at.Add(time.Minute), Close: 100, High: 100, Low: 100, Volume: 7}}
		for i := range cs {
			if !mixed || i == 0 {
				if f := reflect.ValueOf(&cs[i]).Elem().FieldByName("VolumeUnit"); f.IsValid() {
					f.SetString("lots")
				}
			}
		}
		got := resampleMinutes(cs, 5)
		wantUnit, wantVolume := "lots", 14
		if mixed {
			wantUnit, wantVolume = "unknown", 0
		}
		if len(got) != 1 || got[0].Volume != wantVolume || reflect.ValueOf(got[0]).FieldByName("VolumeUnit").String() != wantUnit {
			t.Errorf("mixed=%v lost source units: %v", mixed, got)
		}
	}
}
