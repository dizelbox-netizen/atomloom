package std

import (
	"math"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const parcelMaxBands = 4096

func registerParcel(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   handler
	}{
		{"parcel.volumetric_weight_g", al.Ports{"length_mm": al.Int, "width_mm": al.Int, "height_mm": al.Int, "divisor_cm3_per_kg": al.Int}, al.Int, parcelVolumetricWeight},
		{"parcel.dimension_check_mm", al.Ports{"length_mm": al.Int, "width_mm": al.Int, "height_mm": al.Int,
			"max_length_mm": al.Int, "max_width_mm": al.Int, "max_height_mm": al.Int, "max_length_plus_girth_mm": al.Int}, al.Object, parcelDimensionCheck},
		{"parcel.billable_weight_g", al.Ports{"actual_g": al.Int, "volumetric_g": al.Int, "increment_g": al.Int, "minimum_g": al.Int, "rounding": al.String}, al.Int, parcelBillableWeight},
		{"parcel.weight_band_price", al.Ports{"billable_g": al.Int, "bands": al.Records}, al.Money, parcelWeightBandPrice},
		{"parcel.incremental_price", al.Ports{"billable_g": al.Int, "included_g": al.Int, "increment_g": al.Int, "base_price": al.Money, "increment_price": al.Money}, al.Money, parcelIncrementalPrice},
	} {
		if err := add(r, op.name, op.in, op.out, op.fn); err != nil {
			return err
		}
	}
	return nil
}

func parcelSides(in al.Inputs, prefix string) [3]int64 {
	return [3]int64{in[prefix+"length_mm"].(int64), in[prefix+"width_mm"].(int64), in[prefix+"height_mm"].(int64)}
}

func parcelVolumetricWeight(in al.Inputs) (any, error) {
	sides := parcelSides(in, "")
	divisor := in["divisor_cm3_per_kg"].(int64)
	if divisor <= 0 || slices.Min(sides[:]) <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	// The mm³ to cm³ conversion cancels the kg to g conversion. Multiply
	// first and round up only once. The intermediate product can exceed int64.
	volume := big.NewInt(sides[0])
	volume.Mul(volume, big.NewInt(sides[1]))
	volume.Mul(volume, big.NewInt(sides[2]))
	volume.Add(volume, big.NewInt(divisor-1))
	volume.Quo(volume, big.NewInt(divisor))
	if !volume.IsInt64() {
		return nil, al.Reject(al.Invalid)
	}
	return volume.Int64(), nil
}

func parcelDimensionCheck(in al.Inputs) (any, error) {
	box, limit := parcelSides(in, ""), parcelSides(in, "max_")
	capMM := in["max_length_plus_girth_mm"].(int64)
	// A right-angle rotation exists iff the sorted sides fit pairwise.
	// Measure girth around the longest side regardless of the input order.
	slices.Sort(box[:])
	slices.Sort(limit[:])
	if box[0] <= 0 || limit[0] <= 0 || capMM <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if box[0] > (math.MaxInt64-box[2])/2-box[1] {
		return nil, al.Reject(al.Invalid)
	}
	girth := 2 * (box[0] + box[1])
	total := box[2] + girth
	fits := box[0] <= limit[0] && box[1] <= limit[1] && box[2] <= limit[2]
	return al.Inputs{"longest_mm": box[2], "middle_mm": box[1], "shortest_mm": box[0],
		"girth_mm": girth, "length_plus_girth_mm": total, "fits_axes": fits,
		"fits_length_plus_girth": total <= capMM, "accepted": fits && total <= capMM}, nil
}

func parcelBillableWeight(in al.Inputs) (any, error) {
	actual, dimensional := in["actual_g"].(int64), in["volumetric_g"].(int64)
	step, minimum := in["increment_g"].(int64), in["minimum_g"].(int64)
	mode := in["rounding"].(string)
	if actual <= 0 || dimensional < 0 || step <= 0 || minimum <= 0 || (mode != "up" && mode != "half_up") {
		return nil, al.Reject(al.Invalid)
	}
	weight := max(actual, dimensional)
	rem := weight % step
	rounded := weight - rem
	// Compare the two distances instead of doubling a large remainder.
	if rem != 0 && (mode == "up" || rem >= step-rem) {
		if rounded > math.MaxInt64-step {
			return nil, al.Reject(al.Invalid)
		}
		rounded += step
	}
	// A contractual minimum may lie between two points on the rounding grid.
	return max(minimum, rounded), nil
}

func parcelWeightBandPrice(in al.Inputs) (any, error) {
	weight := in["billable_g"].(int64)
	rows := in["bands"].([]any)
	if len(rows) > parcelMaxBands {
		return nil, al.Reject(al.Limit)
	}
	if weight <= 0 || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	var last int64
	var currency string
	var selected al.Inputs
	// Validate the complete rate card even if the first band covers the parcel.
	for _, raw := range rows {
		row := raw.(al.Inputs)
		upper, ok := row["up_to_g"].(int64)
		if len(row) != 2 || !ok || upper <= last || !al.Matches(al.Money, row["price"]) {
			return nil, al.Reject(al.Invalid)
		}
		amount := row["price"].(al.Inputs)
		if amount["minor"].(int64) < 0 || (currency != "" && amount["currency"] != currency) {
			return nil, al.Reject(al.Invalid)
		}
		currency = amount["currency"].(string)
		if selected == nil && weight <= upper {
			selected = amount
		}
		last = upper
	}
	if selected == nil {
		return nil, al.Reject(al.Invalid)
	}
	return arithmeticMoneyValue(currency, selected["minor"].(int64)), nil
}

func parcelIncrementalPrice(in al.Inputs) (any, error) {
	weight, included, step := in["billable_g"].(int64), in["included_g"].(int64), in["increment_g"].(int64)
	base, extra := in["base_price"].(al.Inputs), in["increment_price"].(al.Inputs)
	a, b := base["minor"].(int64), extra["minor"].(int64)
	if weight <= 0 || included < 0 || step <= 0 || a < 0 || b < 0 || base["currency"] != extra["currency"] {
		return nil, al.Reject(al.Invalid)
	}
	var count int64
	if weight > included {
		count = 1 + (weight-included-1)/step
	}
	if count > 0 && b > (math.MaxInt64-a)/count {
		return nil, al.Reject(al.Invalid)
	}
	return arithmeticMoneyValue(base["currency"].(string), a+count*b), nil
}
