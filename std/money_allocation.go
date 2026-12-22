package std

import (
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

const moneyAllocationMaxWeights = 4096

func moneyAllocation(r *al.Registry) error {
	if e := add(r, "money.scale", al.Ports{"amount": al.Money, "numerator": al.Int, "denominator": al.Int, "rounding": al.String}, al.Money, moneyScaleExact); e != nil {
		return e
	}
	return add(r, "money.allocate", al.Ports{"amount": al.Money, "weights": al.Array}, al.Records, moneyAllocateExact)
}

func moneyScaleExact(in al.Inputs) (any, error) {
	amount := in["amount"].(al.Inputs)
	d := in["denominator"].(int64)
	mode := in["rounding"].(string)
	if d <= 0 || (mode != "toward_zero" && mode != "half_away" && mode != "half_even") {
		return nil, al.Reject(al.Invalid)
	}
	product := big.NewInt(amount["minor"].(int64))
	product.Mul(product, big.NewInt(in["numerator"].(int64)))
	sign := product.Sign()
	product.Abs(product)
	denom := big.NewInt(d)
	var quotient, rem big.Int
	quotient.QuoRem(product, denom, &rem)
	if mode != "toward_zero" {
		rem.Lsh(&rem, 1)
		c := rem.Cmp(denom)
		if c > 0 || (c == 0 && (mode == "half_away" || quotient.Bit(0) != 0)) {
			quotient.Add(&quotient, big.NewInt(1))
		}
	}
	if sign < 0 {
		quotient.Neg(&quotient)
	}
	if !quotient.IsInt64() {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"currency": amount["currency"], "minor": quotient.Int64()}, nil
}

func moneyAllocateExact(in al.Inputs) (any, error) {
	amount := in["amount"].(al.Inputs)
	weights := in["weights"].([]any)
	if len(weights) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(weights) > moneyAllocationMaxWeights {
		return nil, al.Reject(al.Limit)
	}
	var sum, weight big.Int
	for _, x := range weights {
		w, ok := x.(int64)
		if !ok || w < 0 {
			return nil, al.Reject(al.Invalid)
		}
		sum.Add(&sum, weight.SetInt64(w))
	}
	if sum.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	total := big.NewInt(amount["minor"].(int64))
	sign := total.Sign()
	total.Abs(total)
	var distributed, product big.Int
	quotient := make([]big.Int, len(weights))
	remainders := make([]big.Int, len(weights))
	order := make([]int, 0, len(weights))
	for i, x := range weights {
		w := x.(int64)
		if w == 0 {
			continue
		}
		product.Mul(total, weight.SetInt64(w))
		quotient[i].QuoRem(&product, &sum, &remainders[i])
		distributed.Add(&distributed, &quotient[i])
		order = append(order, i)
	}
	// Largest remainder, then lowest original index. Zero weights never compete.
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if c := remainders[a].Cmp(&remainders[b]); c != 0 {
			return c > 0
		}
		return a < b
	})
	rest := distributed.Sub(total, &distributed)
	if !rest.IsInt64() || rest.Sign() < 0 || rest.Int64() >= int64(len(order)) {
		return nil, al.Reject(al.Invalid)
	}
	one := big.NewInt(1)
	for _, index := range order[:int(rest.Int64())] {
		quotient[index].Add(&quotient[index], one)
	}
	out := make([]any, len(weights))
	for i := range quotient {
		q := &quotient[i]
		if sign < 0 {
			q.Neg(q)
		}
		if !q.IsInt64() {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = al.Inputs{"currency": amount["currency"], "minor": q.Int64()}
	}
	return out, nil
}
