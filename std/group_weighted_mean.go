package std

import (
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const weightedMeanMaxRows = 4096

type weightedMeanAccum struct {
	sum, weight big.Int
}

func registerGroupedWeightedMean(r *al.Registry) error {
	return add(r, "records.group_weighted_mean_int", al.Ports{"rows": al.Records, "key": al.String, "value": al.String, "weight": al.String}, al.Records, groupedWeightedMean)
}
func groupedWeightedMean(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	key, field, weight := in["key"].(string), in["value"].(string), in["weight"].(string)
	if key == "" || field == "" || weight == "" || key == field || key == weight || field == weight {
		return bad()
	}
	if len(rows) > weightedMeanMaxRows || len(key) > 256 || len(field) > 256 || len(weight) > 256 {
		return nil, al.Reject(al.Limit)
	}
	groups := make(map[any]*weightedMeanAccum)
	order := []any{}
	var v, w, p big.Int
	for _, raw := range rows {
		row := raw.(al.Inputs)
		g := row[key]
		switch x := g.(type) {
		case string:
			if x == "" {
				return bad()
			}
			if len(x) > 256 {
				return nil, al.Reject(al.Limit)
			}
		case int64:
		default:
			return bad()
		}
		n, nOK := row[field].(int64)
		nw, wOK := row[weight].(int64)
		if !nOK || !wOK || nw <= 0 {
			return bad()
		}
		acc := groups[g]
		if acc == nil {
			acc = &weightedMeanAccum{}
			groups[g] = acc
			order = append(order, g)
		}
		w.SetInt64(nw)
		acc.sum.Add(&acc.sum, p.Mul(v.SetInt64(n), &w))
		acc.weight.Add(&acc.weight, &w)
	}
	out := make([]any, 0, len(order))
	for _, g := range order {
		a := groups[g]
		var ratio big.Rat
		var integer big.Int
		ratio.SetFrac(&a.sum, &a.weight)
		integer.Quo(&a.sum, &a.weight)
		if !integer.IsInt64() {
			return bad()
		}
		out = append(out, al.Inputs{"key": g, "numerator": ratio.Num().String(), "denominator": ratio.Denom().String(), "toward_zero": integer.Int64()})
	}
	return out, nil
}
