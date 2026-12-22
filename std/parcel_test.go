package std

import (
	"context"
	"maps"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func parcelTester(t *testing.T) func(string, al.Inputs, any, al.Code) {
	t.Helper()
	var r al.Registry
	if err := registerParcel(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	return func(name string, in al.Inputs, want any, code al.Code) {
		t.Helper()
		got, err := c.Invoke(context.Background(), "parcel."+name+"@1.0.0", in, al.Limits{})
		if !reflect.DeepEqual(got, want) || code == "" && err != nil || code != "" && !al.Is(err, code) {
			t.Fatalf("%s got %v (%v), want %v (%s)", name, got, err, want, code)
		}
	}
}

func TestParcelVolume(t *testing.T) {
	call := parcelTester(t)
	for _, tc := range []struct{ x, y, z, d, result int64 }{
		{400, 300, 210, 5000, 5040}, {90, 90, 50, 6000, 68}, {1, 1, 1, 5000, 1},
		{math.MaxInt64, 2, 1, 2, math.MaxInt64}, {math.MaxInt64, 1, 2, math.MaxInt64, 2},
	} {
		call("volumetric_weight_g", al.Inputs{"length_mm": tc.x, "width_mm": tc.y, "height_mm": tc.z, "divisor_cm3_per_kg": tc.d}, tc.result, "")
	}
	valid := al.Inputs{"length_mm": int64(1), "width_mm": int64(2), "height_mm": int64(3), "divisor_cm3_per_kg": int64(1)}
	for key := range valid {
		for _, v := range []int64{0, -1} {
			in := maps.Clone(valid)
			in[key] = v
			call("volumetric_weight_g", in, nil, al.Invalid)
		}
	}
	valid["length_mm"] = int64(math.MaxInt64)
	call("volumetric_weight_g", valid, nil, al.Invalid)
}

func TestParcelAxisPermutationsAndGirth(t *testing.T) {
	call := parcelTester(t)
	in := al.Inputs{"max_length_mm": int64(300), "max_width_mm": int64(220), "max_height_mm": int64(400), "max_length_plus_girth_mm": int64(1420)}
	want := al.Inputs{"longest_mm": int64(400), "middle_mm": int64(300), "shortest_mm": int64(210),
		"girth_mm": int64(1020), "length_plus_girth_mm": int64(1420), "fits_axes": true, "fits_length_plus_girth": true, "accepted": true}
	for _, dims := range [][3]int64{{400, 300, 210}, {400, 210, 300}, {300, 210, 400}, {300, 400, 210}, {210, 400, 300}, {210, 300, 400}} {
		in["length_mm"], in["width_mm"], in["height_mm"] = dims[0], dims[1], dims[2]
		call("dimension_check_mm", in, want, "")
	}
	in["max_length_plus_girth_mm"] = int64(1419)
	want["fits_length_plus_girth"], want["accepted"] = false, false
	call("dimension_check_mm", in, want, "")
	in["max_length_plus_girth_mm"], in["max_width_mm"] = int64(1420), int64(209)
	want["fits_length_plus_girth"], want["fits_axes"] = true, false
	call("dimension_check_mm", in, want, "")
	for key := range in {
		invalid := maps.Clone(in)
		invalid[key] = int64(0)
		call("dimension_check_mm", invalid, nil, al.Invalid)
	}
	in["length_mm"] = int64(math.MaxInt64)
	call("dimension_check_mm", in, nil, al.Invalid)
}

func TestParcelRoundingAndMinimum(t *testing.T) {
	call := parcelTester(t)
	for _, tc := range []struct {
		actual, volume, step, minimum int64
		mode                          string
		want                          int64
	}{
		{1, 5040, 500, 1000, "up", 5500}, {1000, 1000, 500, 1, "up", 1000},
		{2249, 68, 500, 1, "half_up", 2000}, {2250, 68, 500, 1, "half_up", 2500},
		{7, 0, 5, 1, "half_up", 5}, {8, 0, 5, 1, "half_up", 10}, {1, 0, 500, 775, "up", 775},
		{math.MaxInt64, 0, math.MaxInt64, 1, "up", math.MaxInt64},
		{math.MaxInt64 - 1, 0, math.MaxInt64, 1, "half_up", math.MaxInt64},
		{0, 1, 1, 1, "up", 0}, {1, -1, 1, 1, "up", 0}, {1, 1, 0, 1, "up", 0}, {1, 1, 1, 0, "up", 0},
		{1, 1, 1, 1, "nearest", 0}, {math.MaxInt64, 0, 2, 1, "up", 0}, {math.MaxInt64, 0, 2, 1, "half_up", 0},
	} {
		in := al.Inputs{"actual_g": tc.actual, "volumetric_g": tc.volume, "increment_g": tc.step, "minimum_g": tc.minimum, "rounding": tc.mode}
		if tc.want == 0 {
			call("billable_weight_g", in, nil, al.Invalid)
		} else {
			call("billable_weight_g", in, tc.want, "")
		}
	}
}

func parcelUSD(minor int64) al.Inputs { return al.Inputs{"currency": "USD", "minor": minor} }
func TestParcelBandValidation(t *testing.T) {
	call := parcelTester(t)
	band := func(upper, price int64) al.Inputs { return al.Inputs{"up_to_g": upper, "price": parcelUSD(price)} }
	card := []any{band(500, 0), band(1000, 125), band(1500, 156)}
	for _, tc := range []struct{ weight, price int64 }{{1, 0}, {500, 0}, {501, 125}, {1000, 125}, {1500, 156}} {
		call("weight_band_price", al.Inputs{"billable_g": tc.weight, "bands": card}, parcelUSD(tc.price), "")
	}
	for _, weight := range []int64{0, -1, 1501} {
		call("weight_band_price", al.Inputs{"billable_g": weight, "bands": card}, nil, al.Invalid)
	}
	for _, bad := range []any{
		band(500, 123), band(400, 123), band(600, -1),
		al.Inputs{"up_to_g": int64(600), "price": al.Inputs{"currency": "EUR", "minor": int64(3)}},
		al.Inputs{"up_to_g": int64(600), "price": parcelUSD(1), "extra": true},
		al.Inputs{"up_to_g": int64(600), "price": nil}, al.Inputs{"up_to_g": "600", "price": parcelUSD(1)},
	} {
		call("weight_band_price", al.Inputs{"billable_g": int64(1), "bands": []any{card[0], bad}}, nil, al.Invalid)
	}
	call("weight_band_price", al.Inputs{"billable_g": int64(1), "bands": []any{}}, nil, al.Invalid)
	large := make([]any, parcelMaxBands+1)
	for i := range large {
		large[i] = band(int64(i+1), 1)
	}
	call("weight_band_price", al.Inputs{"billable_g": int64(1), "bands": large}, nil, al.Limit)
}

func TestParcelIncrementalPrices(t *testing.T) {
	call := parcelTester(t)
	in := al.Inputs{"billable_g": int64(2500), "included_g": int64(1000), "increment_g": int64(400), "base_price": parcelUSD(675), "increment_price": parcelUSD(90)}
	for _, tc := range []struct{ weight, price int64 }{{500, 675}, {1000, 675}, {1001, 765}, {1400, 765}, {1401, 855}, {2500, 1035}} {
		in["billable_g"] = tc.weight
		call("incremental_price", in, parcelUSD(tc.price), "")
	}
	for key, v := range (al.Inputs{"included_g": int64(-1), "billable_g": int64(0), "increment_g": int64(0), "base_price": parcelUSD(-1),
		"increment_price": al.Inputs{"currency": "EUR", "minor": int64(2)}}) {
		bad := maps.Clone(in)
		bad[key] = v
		call("incremental_price", bad, nil, al.Invalid)
	}
	in["billable_g"], in["included_g"], in["increment_g"] = int64(math.MaxInt64), int64(0), int64(1)
	in["base_price"], in["increment_price"] = parcelUSD(0), parcelUSD(1)
	call("incremental_price", in, parcelUSD(math.MaxInt64), "")
	in["base_price"] = parcelUSD(1)
	call("incremental_price", in, nil, al.Invalid)
	in["base_price"], in["increment_price"] = parcelUSD(0), parcelUSD(2)
	call("incremental_price", in, nil, al.Invalid)
}
