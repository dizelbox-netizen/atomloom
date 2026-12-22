package std

import (
	"cmp"
	"maps"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const arithmeticMoneyMaxAmounts = 16384

func moneyArithmetic(r *al.Registry) error {
	pair := al.Ports{"left": al.Money, "right": al.Money}
	for _, d := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   handler
	}{
		{"money.add", pair, al.Money, arithmeticMoneyPair("add")},
		{"money.subtract", pair, al.Money, arithmeticMoneyPair("subtract")},
		{"money.compare", pair, al.Int, arithmeticMoneyPair("compare")},
		{"money.multiply", al.Ports{"amount": al.Money, "factor": al.Int}, al.Money, arithmeticMoneyMultiply},
		{"money.sum", al.Ports{"amounts": al.Array, "currency": al.String}, al.Money, arithmeticMoneySum},
		{"money.totals_by_currency", al.Ports{"amounts": al.Array}, al.Records, arithmeticMoneyTotals},
	} {
		if err := add(r, d.name, d.in, d.out, d.fn); err != nil {
			return err
		}
	}
	return nil
}

func arithmeticMoneyValue(currency string, minor int64) al.Inputs {
	return al.Inputs{"currency": currency, "minor": minor}
}

func arithmeticMoneyResult(currency string, amount *big.Int) (al.Inputs, error) {
	if !amount.IsInt64() {
		return nil, al.Reject(al.Invalid)
	}
	return arithmeticMoneyValue(currency, amount.Int64()), nil
}

func arithmeticMoneyPair(op string) handler {
	return func(in al.Inputs) (any, error) {
		left, right := in["left"].(al.Inputs), in["right"].(al.Inputs)
		currency := left["currency"].(string)
		if currency != right["currency"].(string) {
			return nil, al.Reject(al.Invalid)
		}
		a, b := left["minor"].(int64), right["minor"].(int64)
		if op == "compare" {
			return int64(cmp.Compare(a, b)), nil
		}
		var x big.Int
		if op == "add" {
			x.Add(big.NewInt(a), big.NewInt(b))
		} else {
			x.Sub(big.NewInt(a), big.NewInt(b))
		}
		return arithmeticMoneyResult(currency, &x)
	}
}

func arithmeticMoneyMultiply(in al.Inputs) (any, error) {
	amount := in["amount"].(al.Inputs)
	var x big.Int
	x.Mul(big.NewInt(amount["minor"].(int64)), big.NewInt(in["factor"].(int64)))
	return arithmeticMoneyResult(amount["currency"].(string), &x)
}

func arithmeticMoneyVisit(in al.Inputs, visit func(string, *big.Int) error) error {
	list := in["amounts"].([]any)
	if len(list) > arithmeticMoneyMaxAmounts {
		return al.Reject(al.Limit)
	}
	var minor big.Int
	for _, v := range list {
		if !al.Matches(al.Money, v) {
			return al.Reject(al.Invalid)
		}
		row := v.(al.Inputs)
		minor.SetInt64(row["minor"].(int64))
		if err := visit(row["currency"].(string), &minor); err != nil {
			return err
		}
	}
	return nil
}

func arithmeticMoneySum(in al.Inputs) (any, error) {
	currency := in["currency"].(string)
	if !al.Matches(al.Money, arithmeticMoneyValue(currency, 0)) {
		return nil, al.Reject(al.Invalid)
	}
	var total big.Int
	if err := arithmeticMoneyVisit(in, func(code string, minor *big.Int) error {
		if code != currency {
			return al.Reject(al.Invalid)
		}
		total.Add(&total, minor)
		return nil
	}); err != nil {
		return nil, err
	}
	return arithmeticMoneyResult(currency, &total)
}

func arithmeticMoneyTotals(in al.Inputs) (any, error) {
	totals := map[string]*big.Int{}
	if err := arithmeticMoneyVisit(in, func(code string, minor *big.Int) error {
		t := totals[code]
		if t == nil {
			t = new(big.Int)
			totals[code] = t
		}
		t.Add(t, minor)
		return nil
	}); err != nil {
		return nil, err
	}
	out := make([]any, 0, len(totals))
	for _, code := range slices.Sorted(maps.Keys(totals)) {
		value, err := arithmeticMoneyResult(code, totals[code])
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}
