package std

import (
	"context"
	"encoding/json"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

const pAdjustCap = 2048
const pAdjustDigits = 320
const pAdjustOutputCap = 1 << 20

func registerPValueAdjustment(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "metrics.adjust_p_values", Version: "1.0.0",
		Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: adjustPValues})
}

func readPAdjustInteger(v any) (*big.Int, error) {
	s, ok := v.(string)
	if !ok || len(s) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > pAdjustDigits {
		return nil, al.Reject(al.Limit)
	}
	if len(s) > 1 && s[0] == '0' {
		return nil, al.Reject(al.Invalid)
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return nil, al.Reject(al.Invalid)
		}
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return n, nil
}

type pAdjustItem struct {
	ordinal int
	value   *big.Rat
}

func adjustPValues(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > pAdjustCap {
		return nil, al.Reject(al.Limit)
	}
	values := make([]pAdjustItem, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		n, e := readPAdjustInteger(row["numerator"])
		if e != nil {
			return nil, e
		}
		d, e := readPAdjustInteger(row["denominator"])
		if e != nil {
			return nil, e
		}
		if d.Sign() == 0 || n.Cmp(d) > 0 {
			return nil, al.Reject(al.Invalid)
		}
		values[i] = pAdjustItem{i, new(big.Rat).SetFrac(n, d)}
	}
	sort.SliceStable(values, func(i, j int) bool { return values[i].value.Cmp(values[j].value) < 0 })
	m := int64(len(values))
	one := big.NewRat(1, 1)
	holm, bh := make([]*big.Rat, len(values)), make([]*big.Rat, len(values))
	max := new(big.Rat)
	for i, item := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := new(big.Rat).Mul(item.value, big.NewRat(m-int64(i), 1))
		if v.Cmp(one) > 0 {
			v.Set(one)
		}
		if v.Cmp(max) > 0 {
			max.Set(v)
		}
		holm[item.ordinal] = new(big.Rat).Set(max)
	}
	min := new(big.Rat).Set(one)
	for i := len(values) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		item := values[i]
		v := new(big.Rat).Mul(item.value, big.NewRat(m, int64(i)+1))
		if v.Cmp(min) < 0 {
			min.Set(v)
		}
		bh[item.ordinal] = new(big.Rat).Set(min)
	}
	ratio := func(v *big.Rat) al.Inputs {
		return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
	}
	out := make([]any, len(values))
	size := 2
	for _, item := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := item.ordinal
		row := al.Inputs{"ordinal": int64(i), "p": ratio(item.value), "holm": ratio(holm[i]), "benjamini_hochberg": ratio(bh[i])}
		wire, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(wire)
		if i > 0 {
			size++
		}
		if size > pAdjustOutputCap {
			return nil, al.Reject(al.Limit)
		}
		out[i] = row
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
