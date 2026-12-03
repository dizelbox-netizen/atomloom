package intraday

import (
	"reflect"
	"testing"
)

func TestVolumeContractVWAPRefusesLots(t *testing.T) {
	cs, ctx := vwapTestInput()
	for i := range cs {
		if f := reflect.ValueOf(&cs[i]).Elem().FieldByName("VolumeUnit"); f.IsValid() {
			f.SetString("lots")
		}
	}
	got := ProgramVWAP(cs, ctx)
	if got.Available() || got.Value != 0 || got.Issue != "vwap_volume_unit_unavailable" {
		t.Fatal("lot-weighted feature claimed canonical share volume", got)
	}
}
